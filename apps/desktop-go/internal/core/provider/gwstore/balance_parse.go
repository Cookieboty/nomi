package gwstore

// balance_parse.go：余额与多窗口 Coding Plan 配额响应 JSON 路径解析。

import (
	"encoding/json"
	"errors"
	"fmt"
	"math"
	"strconv"
	"strings"
	"time"

	u "github.com/Cookieboty/nomi-ai/apps/desktop-go/internal/jsutil"
)

func clampPercent(p float64) float64 {
	if p < 0 {
		return 0
	}
	if p > 100 {
		return 100
	}
	return roundBalance(p)
}

func parseQuotaMetrics(root any, totalPath, usedPath, remainingPath, usedPctPath, remPctPath, resetAtPath string, scale float64) (total, used, remaining, usedPct *float64, resetAt *int64, ok bool) {
	if scale == 0 {
		scale = 1
	}
	if totalPath != "" {
		if raw, exists := lookupJSONPath(root, totalPath); exists {
			if n, good := parseBalanceNumber(raw); good {
				v := roundBalance(n * scale)
				total = &v
			}
		}
	}
	if usedPath != "" {
		if raw, exists := lookupJSONPath(root, usedPath); exists {
			if n, good := parseBalanceNumber(raw); good {
				v := roundBalance(n * scale)
				used = &v
			}
		}
	}
	if remainingPath != "" {
		if raw, exists := lookupJSONPath(root, remainingPath); exists {
			if n, good := parseBalanceNumber(raw); good {
				v := roundBalance(n * scale)
				remaining = &v
			}
		}
	}
	if total != nil && used != nil && remaining == nil {
		v := roundBalance(math.Max(0, *total-*used))
		remaining = &v
	} else if total != nil && remaining != nil && used == nil {
		v := roundBalance(math.Max(0, *total-*remaining))
		used = &v
	}

	if usedPctPath != "" {
		if raw, exists := lookupJSONPath(root, usedPctPath); exists {
			if n, good := parseBalanceNumber(raw); good {
				v := clampPercent(n)
				usedPct = &v
			}
		}
	}
	if usedPct == nil && remPctPath != "" {
		if raw, exists := lookupJSONPath(root, remPctPath); exists {
			if n, good := parseBalanceNumber(raw); good {
				v := clampPercent(100 - n)
				usedPct = &v
			}
		}
	}
	if usedPct == nil && total != nil && *total > 0 && used != nil {
		v := clampPercent((*used / *total) * 100)
		usedPct = &v
	}

	if resetAtPath != "" {
		if raw, exists := lookupJSONPath(root, resetAtPath); exists {
			if ts, good := parseResetTimestampMs(raw); good {
				resetAt = &ts
			}
		}
	}

	ok = usedPct != nil || (total != nil && (used != nil || remaining != nil))
	return total, used, remaining, usedPct, resetAt, ok
}

func parseResetTimestampMs(v any) (int64, bool) {
	if n, ok := parseBalanceNumber(v); ok && n > 0 {
		if n < 1e11 {
			return int64(math.Round(n * 1000)), true
		}
		return int64(math.Round(n)), true
	}
	s, ok := v.(string)
	if !ok {
		return 0, false
	}
	s = strings.TrimSpace(s)
	if s == "" {
		return 0, false
	}
	for _, layout := range []string{time.RFC3339Nano, time.RFC3339, "2006-01-02 15:04:05", "2006-01-02"} {
		if ts, err := time.Parse(layout, s); err == nil {
			return ts.UnixMilli(), true
		}
	}
	return 0, false
}

// ParseBalanceResponse 按 spec 解析上游 JSON 响应体中的余额及可选 Coding Plan 配额信息。
func ParseBalanceResponse(sp *BalanceSpec, body []byte) (BalanceResult, error) {
	if sp == nil {
		return BalanceResult{}, errors.New("balance spec is nil")
	}
	var root any
	if err := json.Unmarshal(body, &root); err != nil {
		return BalanceResult{}, fmt.Errorf("invalid JSON response: %w", err)
	}
	scale := sp.Scale
	if scale == 0 {
		scale = 1
	}
	cur := sp.Currency
	if sp.CurrencyPath != "" {
		if v, ok := lookupJSONPath(root, sp.CurrencyPath); ok {
			if s, ok := v.(string); ok && strings.TrimSpace(s) != "" {
				cur = strings.ToUpper(strings.TrimSpace(s))
			}
		}
	}
	plan := strings.TrimSpace(sp.Plan)
	if sp.PlanPath != "" {
		if v, ok := lookupJSONPath(root, sp.PlanPath); ok {
			if s, ok := v.(string); ok && strings.TrimSpace(s) != "" {
				plan = strings.TrimSpace(s)
			}
		}
	}
	if u.UTF16Len(plan) > maxBalancePlanChars {
		plan = u.UTF16Slice0(plan, maxBalancePlanChars)
	}

	res := BalanceResult{
		Currency: cur,
		Plan:     plan,
		Unit:     strings.TrimSpace(sp.Unit),
	}

	switch sp.Mode {
	case "", "field", "subtract", "deepseek":
		amt, parsedCur, err := parseBalanceAmountFromRoot(sp, root, cur, scale)
		if err != nil {
			return BalanceResult{}, err
		}
		res.Amount = &amt
		res.Currency = parsedCur
	case "quota":
		if sp.ValuePath != "" {
			if raw, ok := lookupJSONPath(root, sp.ValuePath); ok {
				if n, good := parseBalanceNumber(raw); good {
					amt := roundBalance(n * scale)
					res.Amount = &amt
				}
			}
		}
	default:
		return BalanceResult{}, fmt.Errorf("unsupported balance mode %q", sp.Mode)
	}

	total, used, remaining, usedPct, resetAt, hasTopQuota := parseQuotaMetrics(
		root,
		sp.TotalPath,
		sp.UsedPath,
		sp.RemainingPath,
		sp.UsedPercentPath,
		sp.RemainingPercentPath,
		sp.ResetAtPath,
		scale,
	)
	if hasTopQuota || total != nil || used != nil || remaining != nil || usedPct != nil || resetAt != nil {
		res.Total = total
		res.Used = used
		res.Remaining = remaining
		res.UsedPercent = usedPct
		res.ResetAt = resetAt
	}

	if len(sp.Windows) > 0 {
		wins := make([]BalanceQuotaWindow, 0, len(sp.Windows))
		for _, ws := range sp.Windows {
			wScale := ws.Scale
			if wScale == 0 {
				wScale = 1
			}
			wt, wu, wr, wp, wreset, ok := parseQuotaMetrics(
				root,
				ws.TotalPath,
				ws.UsedPath,
				ws.RemainingPath,
				ws.UsedPercentPath,
				ws.RemainingPercentPath,
				ws.ResetAtPath,
				wScale,
			)
			if !ok || wp == nil {
				continue
			}
			qw := BalanceQuotaWindow{
				ID:          ws.ID,
				Label:       ws.Label,
				UsedPercent: *wp,
				Total:       wt,
				Used:        wu,
				Remaining:   wr,
				Unit:        ws.Unit,
				ResetAt:     wreset,
			}
			if qw.Unit == "" {
				qw.Unit = res.Unit
			}
			if ws.WindowMinutes > 0 {
				wm := ws.WindowMinutes
				qw.WindowMinutes = &wm
			}
			wins = append(wins, qw)
		}
		if len(wins) > 0 {
			res.Windows = wins
		}
	}

	if sp.Mode == "quota" && !hasTopQuota && len(res.Windows) == 0 && res.Amount == nil {
		return BalanceResult{}, errors.New("quota response missing usable quota fields")
	}
	return res, nil
}

func parseBalanceAmountFromRoot(sp *BalanceSpec, root any, cur string, scale float64) (float64, string, error) {
	switch sp.Mode {
	case "", "field":
		raw, ok := lookupJSONPath(root, sp.ValuePath)
		if !ok {
			return 0, cur, fmt.Errorf("missing path %q", sp.ValuePath)
		}
		n, ok := parseBalanceNumber(raw)
		if !ok {
			return 0, cur, fmt.Errorf("non-numeric value at %q", sp.ValuePath)
		}
		return roundBalance(n * scale), cur, nil

	case "subtract":
		rawTotal, ok := lookupJSONPath(root, sp.TotalPath)
		if !ok {
			return 0, cur, fmt.Errorf("missing path %q", sp.TotalPath)
		}
		rawUsed, ok := lookupJSONPath(root, sp.UsedPath)
		if !ok {
			return 0, cur, fmt.Errorf("missing path %q", sp.UsedPath)
		}
		tot, ok1 := parseBalanceNumber(rawTotal)
		used, ok2 := parseBalanceNumber(rawUsed)
		if !ok1 || !ok2 {
			return 0, cur, errors.New("non-numeric total/used values")
		}
		return roundBalance((tot - used) * scale), cur, nil

	case "deepseek":
		rawInfos, ok := lookupJSONPath(root, "balance_infos")
		if !ok {
			return 0, cur, errors.New("missing balance_infos")
		}
		arr, ok := rawInfos.([]any)
		if !ok || len(arr) == 0 {
			return 0, cur, errors.New("balance_infos is empty")
		}
		var picked map[string]any
		for _, item := range arr {
			m, ok := item.(map[string]any)
			if !ok {
				continue
			}
			if picked == nil {
				picked = m
			}
			if c, _ := m["currency"].(string); strings.EqualFold(strings.TrimSpace(c), "CNY") {
				picked = m
				break
			}
		}
		if picked == nil {
			return 0, cur, errors.New("balance_infos has no valid entry")
		}
		n, ok := parseBalanceNumber(picked["total_balance"])
		if !ok {
			return 0, cur, errors.New("invalid total_balance")
		}
		if c, _ := picked["currency"].(string); strings.TrimSpace(c) != "" {
			cur = strings.ToUpper(strings.TrimSpace(c))
		}
		return roundBalance(n * scale), cur, nil
	}
	return 0, cur, fmt.Errorf("unsupported balance mode %q", sp.Mode)
}

// ParseBalanceBody 按 spec 解析上游 JSON 响应体中的余额金额与币种。
func ParseBalanceBody(sp *BalanceSpec, body []byte) (float64, string, error) {
	res, err := ParseBalanceResponse(sp, body)
	if err != nil {
		return 0, res.Currency, err
	}
	if res.Amount == nil {
		return 0, res.Currency, errors.New("balance response has no numeric amount")
	}
	return *res.Amount, res.Currency, nil
}

func roundBalance(v float64) float64 {
	return math.Round(v*10000) / 10000
}

func lookupJSONPath(root any, path string) (any, bool) {
	if strings.TrimSpace(path) == "" {
		return nil, false
	}
	cur := root
	for _, seg := range strings.Split(path, ".") {
		seg = strings.TrimSpace(seg)
		if seg == "" {
			return nil, false
		}
		switch node := cur.(type) {
		case map[string]any:
			v, exists := node[seg]
			if !exists {
				return nil, false
			}
			cur = v
		case []any:
			idx, err := strconv.Atoi(seg)
			if err != nil || idx < 0 || idx >= len(node) {
				return nil, false
			}
			cur = node[idx]
		default:
			return nil, false
		}
	}
	return cur, true
}

func parseBalanceNumber(v any) (float64, bool) {
	switch x := v.(type) {
	case float64:
		return x, !math.IsNaN(x) && !math.IsInf(x, 0)
	case int:
		return float64(x), true
	case int64:
		return float64(x), true
	case string:
		s := strings.TrimSpace(x)
		if s == "" {
			return 0, false
		}
		f, err := strconv.ParseFloat(s, 64)
		return f, err == nil && !math.IsNaN(f) && !math.IsInf(f, 0)
	}
	return 0, false
}
