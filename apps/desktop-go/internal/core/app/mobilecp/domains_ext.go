package mobilecp

import (
	"context"
	"encoding/json"
	"strings"
)

// ---- 网关供应商余额（只读脱敏，绝不含 API Key） ----

// GatewayBalanceWindowView：Coding Plan 配额窗口视图。
type GatewayBalanceWindowView struct {
	ID            string   `json:"id"`
	Label         string   `json:"label,omitempty"`
	UsedPercent   float64  `json:"usedPercent"`
	Total         *float64 `json:"total,omitempty"`
	Used          *float64 `json:"used,omitempty"`
	Remaining     *float64 `json:"remaining,omitempty"`
	Unit          string   `json:"unit,omitempty"`
	WindowMinutes *float64 `json:"windowMinutes,omitempty"`
	ResetAt       *int64   `json:"resetAt,omitempty"`
}

// GatewayBalanceEntryView：单个供应商余额摘要。
type GatewayBalanceEntryView struct {
	ProviderID       string                     `json:"providerId"`
	Name             string                     `json:"name"`
	Enabled          bool                       `json:"enabled"`
	BalanceSupported bool                       `json:"balanceSupported"`
	CodingPlan       bool                       `json:"codingPlan,omitempty"`
	Status           string                     `json:"status"` // ok | unsupported | no_key | error | pending
	Amount           *float64                   `json:"amount,omitempty"`
	Currency         string                     `json:"currency,omitempty"`
	Plan             string                     `json:"plan,omitempty"`
	Total            *float64                   `json:"total,omitempty"`
	Used             *float64                   `json:"used,omitempty"`
	Remaining        *float64                   `json:"remaining,omitempty"`
	UsedPercent      *float64                   `json:"usedPercent,omitempty"`
	Unit             string                     `json:"unit,omitempty"`
	ResetAt          *int64                     `json:"resetAt,omitempty"`
	Windows          []GatewayBalanceWindowView `json:"windows,omitempty"`
	CheckedAt        int64                      `json:"checkedAt,omitempty"`
	Error            string                     `json:"error,omitempty"`
}

// GatewayBalancesReport：gateway.balances 返回载荷。
type GatewayBalancesReport struct {
	TodayRequests int                       `json:"todayRequests"`
	Entries       []GatewayBalanceEntryView `json:"entries"`
}

// ---- 主机系统指标 ----

// HostMetricsView：host.metrics 实时主机健康指标。
type HostMetricsView struct {
	CPUPercent      float64 `json:"cpuPercent"` // < 0 = unknown
	MemLevel        string  `json:"memLevel"`   // normal | warn | critical | unknown
	MemAvailPercent float64 `json:"memAvailPercent"`
	DiskTotalBytes  uint64  `json:"diskTotalBytes"`
	DiskFreeBytes   uint64  `json:"diskFreeBytes"`
	OS              string  `json:"os"`
	Arch            string  `json:"arch"`
	NumCPU          int     `json:"numCpu"`
	UptimeSec       int64   `json:"uptimeSec"`
	GoAllocBytes    uint64  `json:"goAllocBytes"`
	ActiveSessions  int     `json:"activeSessions"`
	ActiveBotRuns   int     `json:"activeBotRuns"`
}

// ---- 记忆（memory.*） ----

type MemoryFactView struct {
	ID        string `json:"id"`
	Kind      string `json:"kind"`
	Text      string `json:"text"`
	Source    string `json:"source,omitempty"`
	CreatedAt int64  `json:"createdAt"`
	UpdatedAt int64  `json:"updatedAt"`
}

type MemoryEpisodeView struct {
	ID        string   `json:"id"`
	Title     string   `json:"title"`
	Summary   string   `json:"summary"`
	Keywords  []string `json:"keywords,omitempty"`
	Pinned    bool     `json:"pinned,omitempty"`
	UpdatedAt int64    `json:"updatedAt"`
}

type MemorySettingsView struct {
	Enabled       bool `json:"enabled"`
	AutoSummarize bool `json:"autoSummarize"`
	Recall        bool `json:"recall"`
}

type MemoryListView struct {
	Settings     MemorySettingsView  `json:"settings"`
	FactCount    int                 `json:"factCount"`
	EpisodeCount int                 `json:"episodeCount"`
	Facts        []MemoryFactView    `json:"facts"`
	Episodes     []MemoryEpisodeView `json:"episodes"`
}

// ---- 知识库（kb.*） ----

type KbSourceView struct {
	ID          string `json:"id"`
	Label       string `json:"label"`
	Kind        string `json:"kind"`
	Enabled     bool   `json:"enabled"`
	Docs        int    `json:"docs"`
	Chunks      int    `json:"chunks"`
	Errors      int    `json:"errors"`
	LastIndexed int64  `json:"lastIndexed"`
}

type KbProgressView struct {
	Running bool   `json:"running"`
	Phase   string `json:"phase,omitempty"`
	Done    int    `json:"done"`
	Total   int    `json:"total"`
	Added   int    `json:"added"`
	Updated int    `json:"updated"`
	Removed int    `json:"removed"`
	Failed  int    `json:"failed"`
	Error   string `json:"error,omitempty"`
}

type KbStateView struct {
	Sources     []KbSourceView `json:"sources"`
	Docs        int            `json:"docs"`
	Chunks      int            `json:"chunks"`
	LocalOnly   bool           `json:"localOnly"`
	Progress    KbProgressView `json:"progress"`
	EmbedStatus string         `json:"embedStatus,omitempty"`
}

type KbSearchHitView struct {
	DocID string  `json:"docId"`
	Title string  `json:"title"`
	Page  int     `json:"page,omitempty"`
	Text  string  `json:"text"`
	Score float64 `json:"score"`
}

type KbSearchResultView struct {
	Mode string            `json:"mode"`
	Hits []KbSearchHitView `json:"hits"`
}

// ---- Bot 管理增强（bots.updateMeta / bots.delete） ----

type BotUpdateMetaReq struct {
	BotID        string  `json:"botId"`
	Name         *string `json:"name,omitempty"`
	Description  *string `json:"description,omitempty"`
	SystemPrompt *string `json:"systemPrompt,omitempty"`
	ModelRef     *string `json:"modelRef,omitempty"`
}

// ---- 扩展端口 ----

type DomainExtensions interface {
	GatewayBalances(ctx context.Context, providerID string, refresh bool) (GatewayBalancesReport, error)
	HostMetrics(ctx context.Context) (HostMetricsView, error)

	MemoryList(ctx context.Context, filter string) (MemoryListView, error)
	MemoryUpsertFact(ctx context.Context, id, kind, text string) (MemoryFactView, error)
	MemoryRemove(ctx context.Context, kind, id string) (bool, error)
	MemorySetEnabled(ctx context.Context, enabled bool, recall *bool) (MemorySettingsView, error)

	KbState(ctx context.Context) (KbStateView, error)
	KbSearch(ctx context.Context, query string, topK int) (KbSearchResultView, error)
	KbToggleSource(ctx context.Context, id string, enabled bool) (bool, error)
	KbReindex(ctx context.Context, force bool) (KbProgressView, error)
}

type BotsManageExtensions interface {
	BotsUpdateMeta(ctx context.Context, req BotUpdateMetaReq) (BotSummaryView, error)
	BotsDelete(ctx context.Context, botID string) (bool, error)
}

func (s *Service) domainExt() (DomainExtensions, error) {
	src, err := s.source()
	if err != nil {
		return nil, err
	}
	ext, ok := src.(DomainExtensions)
	if !ok {
		return nil, errCode(CodeUnavailable, "domain extension is not available")
	}
	return ext, nil
}

func (s *Service) doGatewayBalances(ctx context.Context, raw json.RawMessage) (any, error) {
	var in struct {
		ProviderID string `json:"providerId,omitempty"`
		Refresh    bool   `json:"refresh,omitempty"`
	}
	if len(raw) > 0 && string(raw) != "null" {
		if err := json.Unmarshal(raw, &in); err != nil {
			return nil, errCode(CodeBadInput, "bad params")
		}
	}
	ext, err := s.domainExt()
	if err != nil {
		return nil, err
	}
	res, err := ext.GatewayBalances(ctx, strings.TrimSpace(in.ProviderID), in.Refresh)
	if err != nil {
		return nil, mapSourceErr(err)
	}
	if res.Entries == nil {
		res.Entries = []GatewayBalanceEntryView{}
	}
	return res, nil
}

func (s *Service) doHostMetrics(ctx context.Context) (any, error) {
	ext, err := s.domainExt()
	if err != nil {
		return nil, err
	}
	return ext.HostMetrics(ctx)
}

func (s *Service) doMemoryList(ctx context.Context, raw json.RawMessage) (any, error) {
	var in struct {
		Filter string `json:"filter,omitempty"`
	}
	if len(raw) > 0 && string(raw) != "null" {
		if err := json.Unmarshal(raw, &in); err != nil {
			return nil, errCode(CodeBadInput, "bad params")
		}
	}
	ext, err := s.domainExt()
	if err != nil {
		return nil, err
	}
	res, err := ext.MemoryList(ctx, clipText(strings.TrimSpace(in.Filter), 120))
	if err != nil {
		return nil, mapSourceErr(err)
	}
	if res.Facts == nil {
		res.Facts = []MemoryFactView{}
	}
	if res.Episodes == nil {
		res.Episodes = []MemoryEpisodeView{}
	}
	return res, nil
}

func (s *Service) doMemoryUpsertFact(ctx context.Context, raw json.RawMessage) (any, error) {
	var in struct {
		ID   string `json:"id,omitempty"`
		Kind string `json:"kind,omitempty"`
		Text string `json:"text"`
	}
	if err := decodeParams(raw, &in); err != nil {
		return nil, err
	}
	text := clipRunesSafe(strings.TrimSpace(in.Text), 1000)
	if text == "" {
		return nil, errCode(CodeBadInput, "text is required")
	}
	ext, err := s.domainExt()
	if err != nil {
		return nil, err
	}
	fact, err := ext.MemoryUpsertFact(ctx, strings.TrimSpace(in.ID), strings.TrimSpace(in.Kind), text)
	if err != nil {
		return nil, mapSourceErr(err)
	}
	return map[string]any{"fact": fact}, nil
}

func (s *Service) doMemoryRemove(ctx context.Context, raw json.RawMessage) (any, error) {
	var in struct {
		Kind string `json:"kind"`
		ID   string `json:"id"`
	}
	if err := decodeParams(raw, &in); err != nil {
		return nil, err
	}
	in.Kind = strings.TrimSpace(in.Kind)
	in.ID = strings.TrimSpace(in.ID)
	if in.Kind != "fact" && in.Kind != "episode" {
		return nil, errCode(CodeBadInput, "kind must be fact or episode")
	}
	if in.ID == "" {
		return nil, errCode(CodeBadInput, "id is required")
	}
	ext, err := s.domainExt()
	if err != nil {
		return nil, err
	}
	ok, err := ext.MemoryRemove(ctx, in.Kind, in.ID)
	if err != nil {
		return nil, mapSourceErr(err)
	}
	return map[string]any{"removed": ok}, nil
}

func (s *Service) doMemorySetEnabled(ctx context.Context, raw json.RawMessage) (any, error) {
	var in struct {
		Enabled bool  `json:"enabled"`
		Recall  *bool `json:"recall,omitempty"`
	}
	if err := decodeParams(raw, &in); err != nil {
		return nil, err
	}
	ext, err := s.domainExt()
	if err != nil {
		return nil, err
	}
	settings, err := ext.MemorySetEnabled(ctx, in.Enabled, in.Recall)
	if err != nil {
		return nil, mapSourceErr(err)
	}
	return map[string]any{"settings": settings}, nil
}

func (s *Service) doKbState(ctx context.Context) (any, error) {
	ext, err := s.domainExt()
	if err != nil {
		return nil, err
	}
	res, err := ext.KbState(ctx)
	if err != nil {
		return nil, mapSourceErr(err)
	}
	if res.Sources == nil {
		res.Sources = []KbSourceView{}
	}
	return res, nil
}

func (s *Service) doKbSearch(ctx context.Context, raw json.RawMessage) (any, error) {
	var in struct {
		Query string `json:"query"`
		TopK  int    `json:"topK,omitempty"`
	}
	if err := decodeParams(raw, &in); err != nil {
		return nil, err
	}
	q := clipRunesSafe(strings.TrimSpace(in.Query), 400)
	if q == "" {
		return nil, errCode(CodeBadInput, "query is required")
	}
	if in.TopK <= 0 || in.TopK > 12 {
		in.TopK = 8
	}
	ext, err := s.domainExt()
	if err != nil {
		return nil, err
	}
	res, err := ext.KbSearch(ctx, q, in.TopK)
	if err != nil {
		return nil, mapSourceErr(err)
	}
	if res.Hits == nil {
		res.Hits = []KbSearchHitView{}
	}
	return res, nil
}

func (s *Service) doKbToggleSource(ctx context.Context, raw json.RawMessage) (any, error) {
	var in struct {
		ID      string `json:"id"`
		Enabled bool   `json:"enabled"`
	}
	if err := decodeParams(raw, &in); err != nil {
		return nil, err
	}
	in.ID = strings.TrimSpace(in.ID)
	if in.ID == "" {
		return nil, errCode(CodeBadInput, "id is required")
	}
	ext, err := s.domainExt()
	if err != nil {
		return nil, err
	}
	ok, err := ext.KbToggleSource(ctx, in.ID, in.Enabled)
	if err != nil {
		return nil, mapSourceErr(err)
	}
	return map[string]any{"ok": ok}, nil
}

func (s *Service) doKbReindex(ctx context.Context, raw json.RawMessage) (any, error) {
	var in struct {
		Force bool `json:"force,omitempty"`
	}
	if len(raw) > 0 && string(raw) != "null" {
		if err := json.Unmarshal(raw, &in); err != nil {
			return nil, errCode(CodeBadInput, "bad params")
		}
	}
	ext, err := s.domainExt()
	if err != nil {
		return nil, err
	}
	return ext.KbReindex(ctx, in.Force)
}

func (s *Service) doBotsUpdateMeta(ctx context.Context, raw json.RawMessage) (any, error) {
	var in BotUpdateMetaReq
	if err := decodeParams(raw, &in); err != nil {
		return nil, err
	}
	in.BotID = strings.TrimSpace(in.BotID)
	if in.BotID == "" {
		return nil, errCode(CodeBadInput, "botId is required")
	}
	src, err := s.source()
	if err != nil {
		return nil, err
	}
	ext, ok := src.(BotsManageExtensions)
	if !ok {
		return nil, errCode(CodeUnavailable, "bot management is not available")
	}
	bot, err := ext.BotsUpdateMeta(ctx, in)
	if err != nil {
		return nil, mapSourceErr(err)
	}
	return map[string]any{"bot": bot}, nil
}

func (s *Service) doBotsDelete(ctx context.Context, raw json.RawMessage) (any, error) {
	var in struct {
		BotID string `json:"botId"`
	}
	if err := decodeParams(raw, &in); err != nil {
		return nil, err
	}
	in.BotID = strings.TrimSpace(in.BotID)
	if in.BotID == "" {
		return nil, errCode(CodeBadInput, "botId is required")
	}
	src, err := s.source()
	if err != nil {
		return nil, err
	}
	ext, ok := src.(BotsManageExtensions)
	if !ok {
		return nil, errCode(CodeUnavailable, "bot management is not available")
	}
	okDel, err := ext.BotsDelete(ctx, in.BotID)
	if err != nil {
		return nil, mapSourceErr(err)
	}
	return map[string]any{"deleted": okDel}, nil
}
