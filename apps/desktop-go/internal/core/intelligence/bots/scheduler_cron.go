package bots

import (
	"strconv"
	"strings"
	"time"
)

type parsedCronField struct {
	wildcard bool
	allowed  map[int]bool
}

type parsedCronExpr struct {
	minute parsedCronField
	hour   parsedCronField
	dom    parsedCronField
	month  parsedCronField
	dow    parsedCronField
}

// ParseCronExpr parses a standard 5-field cron expression (min hour dom month dow)
// or common aliases (@hourly, @daily, @midnight, @weekly, @monthly).
func ParseCronExpr(raw string) (*parsedCronExpr, bool) {
	s := strings.TrimSpace(raw)
	switch s {
	case "@hourly":
		s = "0 * * * *"
	case "@daily", "@midnight":
		s = "0 0 * * *"
	case "@weekly":
		s = "0 0 * * 0"
	case "@monthly":
		s = "0 0 1 * *"
	}
	fields := strings.Fields(s)
	if len(fields) != 5 {
		return nil, false
	}
	minF, ok := parseCronFieldSpec(fields[0], 0, 59, false)
	if !ok {
		return nil, false
	}
	hrF, ok := parseCronFieldSpec(fields[1], 0, 23, false)
	if !ok {
		return nil, false
	}
	domF, ok := parseCronFieldSpec(fields[2], 1, 31, false)
	if !ok {
		return nil, false
	}
	monF, ok := parseCronFieldSpec(fields[3], 1, 12, false)
	if !ok {
		return nil, false
	}
	dowF, ok := parseCronFieldSpec(fields[4], 0, 7, true)
	if !ok {
		return nil, false
	}
	return &parsedCronExpr{minute: minF, hour: hrF, dom: domF, month: monF, dow: dowF}, true
}

func parseCronFieldSpec(spec string, minV, maxV int, isDOW bool) (parsedCronField, bool) {
	if spec == "*" {
		return parsedCronField{wildcard: true}, true
	}
	allowed := make(map[int]bool)
	parts := strings.Split(spec, ",")
	for _, part := range parts {
		part = strings.TrimSpace(part)
		if part == "" {
			return parsedCronField{}, false
		}
		step := 1
		rangePart := part
		if idx := strings.IndexByte(part, '/'); idx >= 0 {
			rangePart = part[:idx]
			stepVal, err := strconv.Atoi(strings.TrimSpace(part[idx+1:]))
			if err != nil || stepVal <= 0 {
				return parsedCronField{}, false
			}
			step = stepVal
		}

		start, end := minV, maxV
		if rangePart == "*" {
			// Full [minV, maxV] range with step.
		} else if dash := strings.IndexByte(rangePart, '-'); dash >= 0 {
			sVal, err1 := strconv.Atoi(strings.TrimSpace(rangePart[:dash]))
			eVal, err2 := strconv.Atoi(strings.TrimSpace(rangePart[dash+1:]))
			if err1 != nil || err2 != nil || sVal > eVal || sVal < minV || eVal > maxV {
				return parsedCronField{}, false
			}
			start, end = sVal, eVal
		} else {
			val, err := strconv.Atoi(strings.TrimSpace(rangePart))
			if err != nil || val < minV || val > maxV {
				return parsedCronField{}, false
			}
			start, end = val, val
		}

		for v := start; v <= end; v += step {
			norm := v
			if isDOW && norm == 7 {
				norm = 0
			}
			allowed[norm] = true
		}
	}
	if len(allowed) == 0 {
		return parsedCronField{}, false
	}
	return parsedCronField{wildcard: false, allowed: allowed}, true
}

func (f parsedCronField) matches(val int) bool {
	if f.wildcard {
		return true
	}
	return f.allowed[val]
}

func (c *parsedCronExpr) matchesTime(tm time.Time) bool {
	if !c.minute.matches(tm.Minute()) || !c.hour.matches(tm.Hour()) || !c.month.matches(int(tm.Month())) {
		return false
	}
	domOK := c.dom.matches(tm.Day())
	dowOK := c.dow.matches(int(tm.Weekday()))
	// Standard cron semantics: when both dom and dow are constrained, either matching fires.
	if !c.dom.wildcard && !c.dow.wildcard {
		return domOK || dowOK
	}
	return domOK && dowOK
}

// EvalScheduleDue checks all enabled bots with schedule triggers and enqueues due runs
// using persistent last_fire_at baselines and local-timezone 5-field cron matching.
func (s *Scheduler) EvalScheduleDue(nowMs int64) {
	botsList, err := s.d.Store.ListBots()
	if err != nil {
		return
	}
	loc := s.d.Location
	if loc == nil {
		loc = time.Local
	}
	localNow := time.UnixMilli(nowMs).In(loc)

	for _, bot := range botsList {
		if !bot.Enabled {
			continue
		}
		for _, tr := range bot.Triggers {
			if !tr.Enabled || tr.Kind != "schedule" {
				continue
			}
			stateKey := "sched:" + bot.ID + ":" + tr.ID
			intervalMs := parseScheduleIntervalMs(tr.Config)
			if intervalMs > 0 {
				st, found, err := s.d.Store.GetTriggerState(stateKey)
				if err != nil {
					continue
				}
				if !found || st.LastFireAt == 0 {
					_ = s.d.Store.SetLastFireAt(stateKey, nowMs)
					continue
				}
				if nowMs-st.LastFireAt < intervalMs {
					continue
				}
				if err := s.d.Store.SetLastFireAt(stateKey, nowMs); err != nil {
					continue
				}
				_, _ = s.Enqueue(TriggerEvent{
					BotID:       bot.ID,
					TriggerKind: "schedule",
					Payload:     map[string]any{"triggerId": tr.ID, "scheduledAt": nowMs},
				})
				continue
			}

			cronStr, _ := configString(tr.Config, "cron")
			parsed, ok := ParseCronExpr(cronStr)
			if !ok || !parsed.matchesTime(localNow) {
				continue
			}
			curMin := nowMs / 60_000
			st, found, err := s.d.Store.GetTriggerState(stateKey)
			if err != nil {
				continue
			}
			if found && st.LastFireAt == curMin {
				continue
			}
			if err := s.d.Store.SetLastFireAt(stateKey, curMin); err != nil {
				continue
			}
			_, _ = s.Enqueue(TriggerEvent{
				BotID:       bot.ID,
				TriggerKind: "schedule",
				Payload:     map[string]any{"triggerId": tr.ID, "scheduledAt": nowMs},
			})
		}
	}
}

func parseScheduleIntervalMs(cfg map[string]any) int64 {
	if cfg == nil {
		return 0
	}
	if ms, ok := configInt(cfg, "intervalMs"); ok && ms > 0 {
		return int64(ms)
	}
	if mins, ok := configInt(cfg, "everyMinutes"); ok && mins > 0 {
		return int64(mins) * 60_000
	}
	return 0
}
