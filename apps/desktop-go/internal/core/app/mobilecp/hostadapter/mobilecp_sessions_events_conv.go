package hostadapter

// 手机侧消息与批准卡的转换（历史 / 快照共用，与 mobilecp_sessions_events.go 同包）。

import (
	"encoding/json"
	"strconv"
	"strings"
	"sync/atomic"
	"time"

	"github.com/Cookieboty/nomi-ai/apps/desktop-go/internal/core/app/mobilecp"
	cr "github.com/Cookieboty/nomi-ai/apps/desktop-go/internal/core/chat/conversationruntime"
	"github.com/Cookieboty/nomi-ai/apps/desktop-go/internal/core/coding/cli/harness"
	"github.com/Cookieboty/nomi-ai/apps/desktop-go/internal/jsutil"
)

type convMetaInfo struct {
	ID              string `json:"id"`
	Name            string `json:"name"`
	Backend         string `json:"backend"`
	ProjectID       string `json:"projectId"`
	TabID           string `json:"tabId"`
	CliSessionID    string `json:"cliSessionId"`
	Cwd             string `json:"cwd"`
	CliSource       string `json:"cliSource"`
	ModelOverride   string `json:"modelOverride"`
	ReasoningEffort string `json:"reasoningEffort"`
	PermissionMode  string `json:"permissionMode"`
	AccountID       string `json:"accountId"`
	UpdatedAt       int64  `json:"updatedAt"`
	PinnedAt        *int64 `json:"pinnedAt"`
	ArchivedAt      *int64 `json:"archivedAt"`
}

// Archived：归档与否（视图的 ChatSession.archivedAt 为空 = 没归档）。
func (c convMetaInfo) Archived() bool { return c.ArchivedAt != nil }

// IsPinned：置顶与否。
func (c convMetaInfo) IsPinned() bool { return c.PinnedAt != nil && *c.PinnedAt > 0 }

func decodeMeta(raw json.RawMessage) convMetaInfo {
	var out convMetaInfo
	_ = json.Unmarshal(raw, &out)
	return out
}

// conversationTitle：会话名；还没起名的用预览（第一条用户消息的前 300 字，与侧栏一致）；
// 都没有时给一个通用标题——不写死角色名（AGENTS.md 的角色名规则）。
func conversationTitle(meta convMetaInfo, preview string) string {
	if n := strings.TrimSpace(meta.Name); n != "" {
		return clipRunes(n, 200)
	}
	if p := strings.TrimSpace(preview); p != "" {
		return clipRunes(strings.Join(strings.Fields(p), " "), 120)
	}
	return mobilecpDefaultTitle
}

// convMessageID：jsonl 里的一行没有 id（视图的 ChatMessage 有的带、旧的不带）：
// 带 id 用 id，否则「会话 + 角色 + 时间」——同一个会话里稳定，同一条消息只推一次。
func convMessageID(cid string, raw json.RawMessage, _ int) string {
	var m struct {
		ID        string  `json:"id"`
		Role      string  `json:"role"`
		Timestamp float64 `json:"timestamp"`
	}
	_ = json.Unmarshal(raw, &m)
	if m.ID != "" {
		return m.ID
	}
	return cid + "-" + m.Role + "-" + strconv.FormatFloat(m.Timestamp, 'f', -1, 64)
}

// convStoredMessage：conversations.messages 里的一行（视图的 ChatMessage，内核不解析）→ 手机上的纯文本。
// 图片只计数（图片本身不经过手机协议）。
func convStoredMessage(cid string, idx int, raw json.RawMessage) mobilecp.HistoryMessage {
	var m struct {
		ID        string            `json:"id"`
		Role      string            `json:"role"`
		Content   json.RawMessage   `json:"content"`
		Timestamp float64           `json:"timestamp"`
		Images    []json.RawMessage `json:"images"`
	}
	_ = json.Unmarshal(raw, &m)
	text := contentText(m.Content)
	imgItems := extractMessageImagesFromRaw(m.Images)
	trace, durMs, stopped := extractTraceFromManagedJSON(raw)
	if text == "" && len(m.Images) > 0 {
		text = "[" + stritoa(len(m.Images)) + " image]"
	}
	return mobilecp.HistoryMessage{
		ID:         convMessageID(cid, raw, idx),
		Role:       m.Role,
		Text:       clipRunes(text, mobilecpTextLimit),
		Timestamp:  int64(m.Timestamp),
		Images:     len(m.Images),
		ImageItems: imgItems,
		Trace:      trace,
		DurationMs: durMs,
		Stopped:    stopped,
	}
}

// contentText：content 可能是字符串或内容块数组（[{type:"text",text}]）。
func contentText(raw json.RawMessage) string {
	var s string
	if json.Unmarshal(raw, &s) == nil {
		return s
	}
	var parts []struct {
		Type string `json:"type"`
		Text string `json:"text"`
	}
	if json.Unmarshal(raw, &parts) != nil {
		return ""
	}
	var b strings.Builder
	for _, p := range parts {
		if p.Type == "text" || p.Type == "" {
			b.WriteString(p.Text)
		}
	}
	return b.String()
}

func convApproval(id string, info cr.ApprovalInfo) mobilecp.PendingApproval {
	p := mobilecp.PendingApproval{
		ID:              id,
		Kind:            "tool",
		Tool:            info.Tool,
		CanAllowSession: true,
	}
	switch {
	case info.Summary != "":
		p.Summary = info.Summary
	case info.ArgsPreview != "":
		p.Summary = info.ArgsPreview
	case info.Tool != "":
		p.Summary = info.Tool
	}
	if len(info.Options) > 0 {
		opts := make([]mobilecp.ApprovalOption, 0, len(info.Options))
		for _, o := range info.Options {
			if o.ID == "" {
				continue
			}
			opts = append(opts, mobilecp.ApprovalOption{ID: o.ID, Kind: o.Kind, Name: o.Name})
		}
		p.Options = opts
	} else {
		p.Options = []mobilecp.ApprovalOption{
			{ID: "allow_once", Kind: "allow_once", Name: "仅本次"},
			{ID: "allow_session", Kind: "allow_always", Name: "本会话允许"},
		}
	}
	return p
}

func partialMessageID(cid string) string    { return "partial-" + cid }
func tabPartialMessageID(tid string) string { return "partial-tab-" + tid }

// tabMessage：标签转录里的一条（HarnessTabMessage）→ 结构化文本 + 轨迹 + 图片元信息。
func tabMessage(m *util.Obj) mobilecp.HistoryMessage {
	if m == nil {
		return mobilecp.HistoryMessage{}
	}
	id := util.Str(m.Get("id"))
	text := util.Str(m.Get("content"))
	var traces []mobilecp.TraceItem
	if tr, ok := m.Get("trace").([]any); ok && len(tr) > 0 {
		for _, x := range tr {
			ev, _ := x.(*util.Obj)
			if ev == nil {
				continue
			}
			typ := util.Str(ev.Get("type"))
			switch typ {
			case "tool":
				name := util.Str(ev.Get("name"))
				title := util.Str(ev.Get("title"))
				detail := util.Str(ev.Get("detail"))
				if title == "" {
					title = detail
				}
				tid := util.Str(ev.Get("id"))
				if tid == "" {
					tid = name + ":" + detail
				}
				at, _ := util.Num(ev.Get("at"))
				endAt, _ := util.Num(ev.Get("endedAt"))
				dur := int64(0)
				if endAt > at && at > 0 {
					dur = int64(endAt - at)
				}
				traces = append(traces, mobilecp.TraceItem{
					ID:         tid,
					Kind:       "tool",
					Name:       name,
					Title:      clipRunes(title, 200),
					Detail:     clipRunes(detail, 800),
					Input:      clipRunes(anyToString(ev.Get("input")), 2000),
					Output:     clipRunes(anyToString(ev.Get("output")), 3200),
					Status:     normalizeTraceStatus(util.Str(ev.Get("status"))),
					At:         int64(at),
					EndedAt:    int64(endAt),
					DurationMs: dur,
				})
			case "thinking":
				if util.Str(ev.Get("parentId")) != "" {
					continue
				}
				if txt := strings.TrimSpace(util.Str(ev.Get("text"))); txt != "" {
					at, _ := util.Num(ev.Get("at"))
					endAt, _ := util.Num(ev.Get("endedAt"))
					dur := int64(0)
					if endAt > at && at > 0 {
						dur = int64(endAt - at)
					}
					traces = append(traces, mobilecp.TraceItem{
						Kind:       "thinking",
						Detail:     clipRunes(txt, 2400),
						Status:     "done",
						At:         int64(at),
						EndedAt:    int64(endAt),
						DurationMs: dur,
					})
				}
			case "plan":
				md := strings.TrimSpace(util.Str(ev.Get("markdown")))
				if md != "" {
					at, _ := util.Num(ev.Get("at"))
					traces = append(traces, mobilecp.TraceItem{
						ID:     util.Str(ev.Get("planId")),
						Kind:   "plan",
						Title:  "Plan",
						Detail: clipRunes(md, 2400),
						At:     int64(at),
					})
				}
			case "agent-text", "agent-input":
				continue
			}
		}
	}
	imgs := 0
	var imgItems []mobilecp.MessageImage
	if arr, ok := m.Get("images").([]any); ok {
		imgs = len(arr)
		imgItems = extractMessageImagesFromTab(arr)
	}
	if text == "" && imgs > 0 {
		text = "[" + stritoa(imgs) + " image]"
	}
	ts, _ := util.Num(m.Get("timestamp"))
	durMs, _ := util.Num(m.Get("durationMs"))
	stopped := util.Truthy(m.Get("stopped"))
	if len(traces) > 0 {
		traces = reduceTraceItems(traces, true, stopped)
	}
	return mobilecp.HistoryMessage{
		ID:         id,
		Role:       util.Str(m.Get("role")),
		Text:       clipRunes(text, mobilecpTextLimit),
		Timestamp:  int64(ts),
		Images:     imgs,
		ImageItems: imgItems,
		Trace:      traces,
		DurationMs: int64(durMs),
		Stopped:    stopped,
	}
}

func tabApproval(p harness.PendingPerm) mobilecp.PendingApproval {
	rawKind := p.Kind
	if rawKind == "" {
		rawKind = "tool"
	}
	kind := rawKind
	if kind == "approve-plan" {
		kind = "plan"
	}
	app := mobilecp.PendingApproval{
		ID:              p.ID,
		Kind:            kind,
		Summary:         p.Summary,
		Tool:            p.ToolName,
		CanApprovePlan:  rawKind == "approve-plan",
		CanAllowSession: rawKind != "approve-plan",
	}
	if rawKind == "approve-plan" {
		app.Options = []mobilecp.ApprovalOption{
			{ID: "manual", Kind: "manual", Name: "逐项确认"},
			{ID: "acceptEdits", Kind: "acceptEdits", Name: "自动编辑"},
		}
	} else if len(p.Options) > 0 {
		opts := make([]mobilecp.ApprovalOption, 0, len(p.Options))
		for _, o := range p.Options {
			if o.ID == "" {
				continue
			}
			opts = append(opts, mobilecp.ApprovalOption{ID: o.ID, Kind: o.Kind, Name: o.Name})
		}
		app.Options = opts
	} else {
		app.Options = []mobilecp.ApprovalOption{
			{ID: "allow_once", Kind: "allow_once", Name: "仅本次"},
			{ID: "allow_session", Kind: "allow_always", Name: "本会话允许"},
		}
	}
	return app
}

func hasString(list []string, want string) bool {
	for _, s := range list {
		if s == want {
			return true
		}
	}
	return false
}

// newPhoneMessageID：手机发的一条消息的 id（时间 + 进程内单调序号，同一毫秒也不撞）。
func newPhoneMessageID() string {
	phoneMsgSeq.Add(1)
	return "m_" + strconv.FormatInt(time.Now().UnixMilli(), 10) + "_" + stritoa(int(phoneMsgSeq.Load()))
}

var phoneMsgSeq atomic.Uint64

func stritoa(n int) string { return strconv.Itoa(n) }

// clipRunes：按 rune 边界截断（中文按字数算）。
func clipRunes(s string, max int) string {
	if len(s) <= max {
		return s
	}
	r := []rune(s)
	if len(r) <= max {
		return s
	}
	return string(r[:max])
}
