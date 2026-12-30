package hostadapter

import (
	"context"
	"path/filepath"
	"runtime"
	"strings"
	"time"

	"github.com/Cookieboty/nomi-ai/apps/desktop-go/internal/core/app/mobilecp"
	"github.com/Cookieboty/nomi-ai/apps/desktop-go/internal/core/coding/agents"
	"github.com/Cookieboty/nomi-ai/apps/desktop-go/internal/core/intelligence/bots"
	"github.com/Cookieboty/nomi-ai/apps/desktop-go/internal/core/intelligence/knowledge"
	"github.com/Cookieboty/nomi-ai/apps/desktop-go/internal/core/intelligence/memory"
	"github.com/Cookieboty/nomi-ai/apps/desktop-go/internal/core/provider/gwstore"
	util "github.com/Cookieboty/nomi-ai/apps/desktop-go/internal/jsutil"
)

// SetIntelligence 注入记忆与知识库服务，用于手机端只读检索与轻量管理。
func (m *mobilecpSessionSource) SetIntelligence(mem *memory.Service, kb *knowledge.Service, userDataDir string) {
	m.memSvc = mem
	m.kbSvc = kb
	m.userDataDir = strings.TrimSpace(userDataDir)
}

func (m *mobilecpSessionSource) GatewayBalances(ctx context.Context, providerID string, refresh bool) (mobilecp.GatewayBalancesReport, error) {
	if err := ctx.Err(); err != nil {
		return mobilecp.GatewayBalancesReport{}, err
	}
	if m.gatewaySvc == nil {
		return mobilecp.GatewayBalancesReport{}, mobilecp.NewError(mobilecp.CodeUnavailable, "桌面端统一网关未就绪")
	}
	var refreshed map[string]gwstore.BalanceResult
	if refresh {
		refreshed = m.gatewaySvc.RefreshBalances(ctx, providerID, true)
	}
	state := m.gatewaySvc.State()
	report := mobilecp.GatewayBalancesReport{
		Entries: []mobilecp.GatewayBalanceEntryView{},
	}
	if state == nil {
		return report, nil
	}
	if tr, ok := util.Num(state.Get("todayRequests")); ok {
		report.TodayRequests = int(tr)
	}
	provs, _ := state.Get("providers").([]any)
	for _, raw := range provs {
		p, _ := raw.(*util.Obj)
		if p == nil {
			continue
		}
		id := util.Str(p.Get("id"))
		if id == "" || (providerID != "" && id != providerID) {
			continue
		}
		entry := mobilecp.GatewayBalanceEntryView{
			ProviderID:       id,
			Name:             util.Str(p.Get("name")),
			Enabled:          util.Truthy(p.Get("enabled")),
			BalanceSupported: util.Truthy(p.Get("balanceSupported")),
			CodingPlan:       util.Truthy(p.Get("codingPlan")),
			Status:           "unsupported",
		}
		if entry.Name == "" {
			entry.Name = id
		}
		if entry.BalanceSupported {
			entry.Status = "pending"
		}
		if r, ok := refreshed[id]; ok {
			applyBalanceResult(&entry, r)
		} else if cache, _ := p.Get("balanceCache").(*util.Obj); cache != nil {
			applyBalanceObj(&entry, cache)
		}
		if entry.BalanceSupported || entry.Status == "ok" || entry.Status == "error" || entry.Status == "no_key" {
			report.Entries = append(report.Entries, entry)
		}
	}
	return report, nil
}

func applyBalanceResult(e *mobilecp.GatewayBalanceEntryView, r gwstore.BalanceResult) {
	e.Status = r.Status
	e.Amount = r.Amount
	e.Currency = r.Currency
	e.Plan = r.Plan
	e.Total = r.Total
	e.Used = r.Used
	e.Remaining = r.Remaining
	e.UsedPercent = r.UsedPercent
	e.Unit = r.Unit
	e.ResetAt = r.ResetAt
	e.CheckedAt = r.CheckedAt
	e.Error = clipRunes(r.Error, 240)
	if len(r.Windows) > 0 {
		e.Windows = make([]mobilecp.GatewayBalanceWindowView, 0, len(r.Windows))
		for _, w := range r.Windows {
			e.Windows = append(e.Windows, mobilecp.GatewayBalanceWindowView{
				ID:            w.ID,
				Label:         w.Label,
				UsedPercent:   w.UsedPercent,
				Total:         w.Total,
				Used:          w.Used,
				Remaining:     w.Remaining,
				Unit:          w.Unit,
				WindowMinutes: w.WindowMinutes,
				ResetAt:       w.ResetAt,
			})
		}
	}
}

func floatPtrFromAny(v any) *float64 {
	if n, ok := util.Num(v); ok {
		return &n
	}
	return nil
}

func int64PtrFromAny(v any) *int64 {
	if n, ok := util.Num(v); ok {
		iv := int64(n)
		return &iv
	}
	return nil
}

func applyBalanceObj(e *mobilecp.GatewayBalanceEntryView, o *util.Obj) {
	if st := util.Str(o.Get("status")); st != "" {
		e.Status = st
	}
	e.Amount = floatPtrFromAny(o.Get("amount"))
	e.Currency = util.Str(o.Get("currency"))
	e.Plan = util.Str(o.Get("plan"))
	e.Total = floatPtrFromAny(o.Get("total"))
	e.Used = floatPtrFromAny(o.Get("used"))
	e.Remaining = floatPtrFromAny(o.Get("remaining"))
	e.UsedPercent = floatPtrFromAny(o.Get("usedPercent"))
	e.Unit = util.Str(o.Get("unit"))
	e.ResetAt = int64PtrFromAny(o.Get("resetAt"))
	if ts, ok := util.Num(o.Get("checkedAt")); ok {
		e.CheckedAt = int64(ts)
	}
	e.Error = clipRunes(util.Str(o.Get("error")), 240)
	if ws, ok := o.Get("windows").([]any); ok && len(ws) > 0 {
		e.Windows = make([]mobilecp.GatewayBalanceWindowView, 0, len(ws))
		for _, rw := range ws {
			wo, _ := rw.(*util.Obj)
			if wo == nil {
				continue
			}
			up, _ := util.Num(wo.Get("usedPercent"))
			e.Windows = append(e.Windows, mobilecp.GatewayBalanceWindowView{
				ID:            util.Str(wo.Get("id")),
				Label:         util.Str(wo.Get("label")),
				UsedPercent:   up,
				Total:         floatPtrFromAny(wo.Get("total")),
				Used:          floatPtrFromAny(wo.Get("used")),
				Remaining:     floatPtrFromAny(wo.Get("remaining")),
				Unit:          util.Str(wo.Get("unit")),
				WindowMinutes: floatPtrFromAny(wo.Get("windowMinutes")),
				ResetAt:       int64PtrFromAny(wo.Get("resetAt")),
			})
		}
	}
}

func (m *mobilecpSessionSource) sampleCPUPercent() float64 {
	b, tot, ok := agents.SystemCPU()
	if !ok {
		return -1
	}
	m.mu.Lock()
	hasPrev := m.hasCPUSample
	prevB, prevTot := m.lastCPUBusy, m.lastCPUTotal
	m.lastCPUBusy, m.lastCPUTotal = b, tot
	m.hasCPUSample = true
	m.mu.Unlock()

	if !hasPrev || tot <= prevTot {
		time.Sleep(60 * time.Millisecond)
		b2, tot2, ok2 := agents.SystemCPU()
		if !ok2 || tot2 <= tot {
			return -1
		}
		m.mu.Lock()
		m.lastCPUBusy, m.lastCPUTotal = b2, tot2
		m.mu.Unlock()
		pct := (b2 - b) / (tot2 - tot) * 100
		if pct < 0 {
			return 0
		}
		if pct > 100 {
			return 100
		}
		return pct
	}
	pct := (b - prevB) / (tot - prevTot) * 100
	if pct < 0 {
		return 0
	}
	if pct > 100 {
		return 100
	}
	return pct
}

func (m *mobilecpSessionSource) HostMetrics(ctx context.Context) (mobilecp.HostMetricsView, error) {
	if err := ctx.Err(); err != nil {
		return mobilecp.HostMetricsView{}, err
	}
	mem := agents.SystemMemory()
	diskPath := m.userDataDir
	if diskPath == "" {
		diskPath = "."
	}
	diskTotal, diskFree := diskSpaceForPath(diskPath)
	var ms runtime.MemStats
	runtime.ReadMemStats(&ms)

	activeSessions := 0
	if list, err := m.List(ctx); err == nil {
		for _, s := range list {
			if s.Status == mobilecp.StatusRunning || s.Status == mobilecp.StatusWaitingApproval {
				activeSessions++
			}
		}
	}
	activeBots := 0
	if m.botsSvc != nil {
		if runs, err := m.botsSvc.ListRuns("", 30); err == nil {
			for _, r := range runs {
				if r.Status == bots.RunQueued || r.Status == bots.RunRunning || r.Status == bots.RunWaitingApproval {
					activeBots++
				}
			}
		}
	}
	uptime := int64(0)
	if !m.startedAt.IsZero() {
		uptime = int64(time.Since(m.startedAt).Seconds())
	}
	return mobilecp.HostMetricsView{
		CPUPercent:      m.sampleCPUPercent(),
		MemLevel:        mem.Level,
		MemAvailPercent: mem.AvailablePercent,
		DiskTotalBytes:  diskTotal,
		DiskFreeBytes:   diskFree,
		OS:              runtime.GOOS,
		Arch:            runtime.GOARCH,
		NumCPU:          runtime.NumCPU(),
		UptimeSec:       uptime,
		GoAllocBytes:    ms.Alloc,
		ActiveSessions:  activeSessions,
		ActiveBotRuns:   activeBots,
	}, nil
}

func (m *mobilecpSessionSource) MemoryList(ctx context.Context, filter string) (mobilecp.MemoryListView, error) {
	if err := ctx.Err(); err != nil {
		return mobilecp.MemoryListView{}, err
	}
	if m.memSvc == nil {
		return mobilecp.MemoryListView{}, mobilecp.NewError(mobilecp.CodeUnavailable, "桌面端记忆服务未就绪")
	}
	st := m.memSvc.State()
	lr := m.memSvc.List(filter)
	out := mobilecp.MemoryListView{
		Settings: mobilecp.MemorySettingsView{
			Enabled:       st.Settings.Enabled,
			AutoSummarize: st.Settings.AutoSummarize,
			Recall:        st.Settings.Recall,
		},
		FactCount:    len(lr.Facts),
		EpisodeCount: len(lr.Episodes),
		Facts:        make([]mobilecp.MemoryFactView, 0, min(len(lr.Facts), 100)),
		Episodes:     make([]mobilecp.MemoryEpisodeView, 0, min(len(lr.Episodes), 60)),
	}
	for i, f := range lr.Facts {
		if i >= 100 {
			break
		}
		out.Facts = append(out.Facts, mobilecp.MemoryFactView{
			ID:        f.ID,
			Kind:      f.Kind,
			Text:      clipRunes(f.Text, 800),
			Source:    f.Source,
			CreatedAt: f.CreatedAt,
			UpdatedAt: f.UpdatedAt,
		})
	}
	for i, e := range lr.Episodes {
		if i >= 60 {
			break
		}
		out.Episodes = append(out.Episodes, mobilecp.MemoryEpisodeView{
			ID:        e.ID,
			Title:     clipRunes(e.Title, 160),
			Summary:   clipRunes(e.Summary, 600),
			Keywords:  e.Keywords,
			Pinned:    e.Pinned,
			UpdatedAt: e.UpdatedAt,
		})
	}
	return out, nil
}

func (m *mobilecpSessionSource) MemoryUpsertFact(ctx context.Context, id, kind, text string) (mobilecp.MemoryFactView, error) {
	if err := ctx.Err(); err != nil {
		return mobilecp.MemoryFactView{}, err
	}
	if m.memSvc == nil {
		return mobilecp.MemoryFactView{}, mobilecp.NewError(mobilecp.CodeUnavailable, "桌面端记忆服务未就绪")
	}
	p := map[string]any{"text": text}
	if id != "" {
		p["id"] = id
	}
	if kind != "" {
		p["kind"] = kind
	}
	f, err := m.memSvc.UpsertFact(ctx, p)
	if err != nil {
		return mobilecp.MemoryFactView{}, mobilecp.NewError(mobilecp.CodeBadInput, err.Error())
	}
	return mobilecp.MemoryFactView{
		ID:        f.ID,
		Kind:      f.Kind,
		Text:      f.Text,
		Source:    f.Source,
		CreatedAt: f.CreatedAt,
		UpdatedAt: f.UpdatedAt,
	}, nil
}

func (m *mobilecpSessionSource) MemoryRemove(ctx context.Context, kind, id string) (bool, error) {
	if err := ctx.Err(); err != nil {
		return false, err
	}
	if m.memSvc == nil {
		return false, mobilecp.NewError(mobilecp.CodeUnavailable, "桌面端记忆服务未就绪")
	}
	return m.memSvc.Remove(kind, id), nil
}

func (m *mobilecpSessionSource) MemorySetEnabled(ctx context.Context, enabled bool, recall *bool) (mobilecp.MemorySettingsView, error) {
	if err := ctx.Err(); err != nil {
		return mobilecp.MemorySettingsView{}, err
	}
	if m.memSvc == nil {
		return mobilecp.MemorySettingsView{}, mobilecp.NewError(mobilecp.CodeUnavailable, "桌面端记忆服务未就绪")
	}
	patch := map[string]any{"enabled": enabled}
	if recall != nil {
		patch["recall"] = *recall
	}
	st := m.memSvc.SetSettings(patch)
	return mobilecp.MemorySettingsView{
		Enabled:       st.Enabled,
		AutoSummarize: st.AutoSummarize,
		Recall:        st.Recall,
	}, nil
}

func (m *mobilecpSessionSource) KbState(ctx context.Context) (mobilecp.KbStateView, error) {
	if err := ctx.Err(); err != nil {
		return mobilecp.KbStateView{}, err
	}
	if m.kbSvc == nil {
		return mobilecp.KbStateView{}, mobilecp.NewError(mobilecp.CodeUnavailable, "桌面端知识库未就绪")
	}
	st := m.kbSvc.State()
	embedStatus := "inactive"
	if st.EmbedStatus.Active {
		embedStatus = "active"
	} else if st.EmbedStatus.Reason != "" {
		embedStatus = st.EmbedStatus.Reason
	}
	out := mobilecp.KbStateView{
		Sources:     make([]mobilecp.KbSourceView, 0, len(st.Sources)),
		Docs:        st.Stats.Docs,
		Chunks:      st.Stats.Chunks,
		LocalOnly:   st.LocalOnly,
		EmbedStatus: embedStatus,
		Progress: mobilecp.KbProgressView{
			Running: st.Progress.Running,
			Phase:   st.Progress.Phase,
			Done:    st.Progress.Done,
			Total:   st.Progress.Total,
			Added:   st.Progress.Added,
			Updated: st.Progress.Updated,
			Removed: st.Progress.Removed,
			Failed:  st.Progress.Failed,
			Error:   st.Progress.Error,
		},
	}
	for _, s := range st.Sources {
		label := filepath.Base(filepath.Clean(s.Path))
		if label == "" || label == "." {
			label = s.ID
		}
		out.Sources = append(out.Sources, mobilecp.KbSourceView{
			ID:          s.ID,
			Label:       label,
			Kind:        s.Kind,
			Enabled:     s.Enabled,
			Docs:        s.Docs,
			Chunks:      s.Chunks,
			Errors:      s.Errors,
			LastIndexed: s.LastIndexed,
		})
	}
	return out, nil
}

func (m *mobilecpSessionSource) KbSearch(ctx context.Context, query string, topK int) (mobilecp.KbSearchResultView, error) {
	if err := ctx.Err(); err != nil {
		return mobilecp.KbSearchResultView{}, err
	}
	if m.kbSvc == nil {
		return mobilecp.KbSearchResultView{}, mobilecp.NewError(mobilecp.CodeUnavailable, "桌面端知识库未就绪")
	}
	sr := m.kbSvc.Search(ctx, query, topK)
	out := mobilecp.KbSearchResultView{
		Mode: sr.Mode,
		Hits: make([]mobilecp.KbSearchHitView, 0, min(len(sr.Hits), 12)),
	}
	for i, h := range sr.Hits {
		if i >= 12 {
			break
		}
		title := h.Title
		if title == "" {
			title = filepath.Base(h.Path)
		}
		out.Hits = append(out.Hits, mobilecp.KbSearchHitView{
			DocID: h.DocID,
			Title: clipRunes(title, 160),
			Page:  h.Page,
			Text:  clipRunes(h.Text, 600),
			Score: h.Score,
		})
	}
	return out, nil
}

func (m *mobilecpSessionSource) KbToggleSource(ctx context.Context, id string, enabled bool) (bool, error) {
	if err := ctx.Err(); err != nil {
		return false, err
	}
	if m.kbSvc == nil {
		return false, mobilecp.NewError(mobilecp.CodeUnavailable, "桌面端知识库未就绪")
	}
	return m.kbSvc.SetSourceEnabled(id, enabled), nil
}

func (m *mobilecpSessionSource) KbReindex(ctx context.Context, force bool) (mobilecp.KbProgressView, error) {
	if err := ctx.Err(); err != nil {
		return mobilecp.KbProgressView{}, err
	}
	if m.kbSvc == nil {
		return mobilecp.KbProgressView{}, mobilecp.NewError(mobilecp.CodeUnavailable, "桌面端知识库未就绪")
	}
	p := m.kbSvc.StartReindex(force)
	return mobilecp.KbProgressView{
		Running: p.Running,
		Phase:   p.Phase,
		Done:    p.Done,
		Total:   p.Total,
		Added:   p.Added,
		Updated: p.Updated,
		Removed: p.Removed,
		Failed:  p.Failed,
		Error:   p.Error,
	}, nil
}

func (m *mobilecpSessionSource) BotsUpdateMeta(ctx context.Context, req mobilecp.BotUpdateMetaReq) (mobilecp.BotSummaryView, error) {
	if err := ctx.Err(); err != nil {
		return mobilecp.BotSummaryView{}, err
	}
	svc, err := m.requireBots()
	if err != nil {
		return mobilecp.BotSummaryView{}, err
	}
	bot, err := svc.GetBot(req.BotID)
	if err != nil {
		return mobilecp.BotSummaryView{}, mapMobileBotErr(err)
	}
	if req.Name != nil {
		if n := strings.TrimSpace(*req.Name); n != "" {
			bot.Name = clipRunes(n, 80)
		}
	}
	if req.Description != nil {
		bot.Description = clipRunes(strings.TrimSpace(*req.Description), 400)
	}
	if req.ModelRef != nil {
		mr := strings.TrimSpace(*req.ModelRef)
		if mr == "" {
			if bot.Runtime != nil {
				bot.Runtime.ModelRef = ""
			}
		} else {
			if bot.Runtime == nil {
				bot.Runtime = &bots.BotRuntimeSpec{}
			}
			bot.Runtime.ModelRef = mr
		}
	}
	if req.SystemPrompt != nil {
		prompt := strings.TrimSpace(*req.SystemPrompt)
		for i := range bot.Playbook.Nodes {
			n := &bot.Playbook.Nodes[i]
			if n.Type == bots.NodeLLM || n.Type == bots.NodeAgent {
				if n.Config == nil {
					n.Config = map[string]any{}
				}
				n.Config["prompt"] = prompt
				break
			}
		}
	}
	saved, err := svc.UpdateBot(bot)
	if err != nil {
		return mobilecp.BotSummaryView{}, mapMobileBotErr(err)
	}
	inbox, _ := svc.ListInbox(saved.ID, bots.HITLPending)
	dlq, _ := svc.ListDLQ(saved.ID, bots.DLQOpen)
	return toBotSummaryView(saved, len(inbox), len(dlq), 0, "", saved.UpdatedAt), nil
}

func (m *mobilecpSessionSource) BotsDelete(ctx context.Context, botID string) (bool, error) {
	if err := ctx.Err(); err != nil {
		return false, err
	}
	svc, err := m.requireBots()
	if err != nil {
		return false, err
	}
	if err := svc.DeleteBot(botID); err != nil {
		return false, mapMobileBotErr(err)
	}
	return true, nil
}
