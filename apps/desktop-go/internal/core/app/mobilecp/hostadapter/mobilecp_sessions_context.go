package hostadapter

import (
	"context"
	"encoding/json"
	"errors"
	"math"
	"regexp"
	"strings"
	"time"

	"github.com/Cookieboty/nomi-ai/apps/desktop-go/internal/cliplugins/builtin"
	"github.com/Cookieboty/nomi-ai/apps/desktop-go/internal/clisdk"
	"github.com/Cookieboty/nomi-ai/apps/desktop-go/internal/core/app/mobilecp"
	"github.com/Cookieboty/nomi-ai/apps/desktop-go/internal/core/chat/convstore"
	"github.com/Cookieboty/nomi-ai/apps/desktop-go/internal/jsutil"
)

const (
	defaultContextWindow int64 = 262_144
	compactSummaryPrefix       = "This session is being continued from a previous conversation"
)

type contextWindowRule struct {
	re   *regexp.Regexp
	size int64
}

var contextWindowRules = []contextWindowRule{
	{regexp.MustCompile(`(?i)\[1m\]|[-_]1m\b|gpt-4\.1|gemini|opus-5|sonnet-5`), 1_000_000},
	{regexp.MustCompile(`(?i)claude|opus|sonnet|haiku`), 200_000},
	{regexp.MustCompile(`(?i)gpt-5|codex|\bo[134]\b`), 400_000},
	{regexp.MustCompile(`(?i)grok-4|grok-code|grok-3|kimi`), 256_000},
	{regexp.MustCompile(`(?i)qwen|gpt-4o|gpt-4`), 128_000},
}

var contextWindowTiers = []int64{128_000, 200_000, 256_000, 400_000, 1_000_000}

type ctxCounts struct {
	user      int64
	assistant int64
	tools     int64
	thinking  int64
}

func (c ctxCounts) sum() int64 {
	return c.user + c.assistant + c.tools + c.thinking
}

func (c *ctxCounts) add(o ctxCounts) {
	c.user += o.user
	c.assistant += o.assistant
	c.tools += o.tools
	c.thinking += o.thinking
}

type parsedContextMsg struct {
	role          string
	origin        string
	text          string
	backend       string
	model         string
	responseModel string
	traceCounts   ctxCounts
	hasUsage      bool
	contextReset  bool
	ctxTokens     int64
	ctxWindow     int64
	usageModel    string
	inputTokens   int64
	cacheRead     int64
	cacheWrite    int64
	breakdown     map[string]int64
}

// SessionContext 计算并返回指定会话（对话或 CLI 标签）的实时/估算上下文用量与构成明细。
func (m *mobilecpSessionSource) SessionContext(ctx context.Context, id string) (mobilecp.SessionContext, error) {
	if err := ctx.Err(); err != nil {
		return mobilecp.SessionContext{}, err
	}
	switch {
	case strings.HasPrefix(id, mobilecpConvPrefix):
		return m.convSessionContext(ctx, id[len(mobilecpConvPrefix):])
	case strings.HasPrefix(id, mobilecpTabPrefix):
		return m.tabSessionContext(ctx, id[len(mobilecpTabPrefix):])
	default:
		return mobilecp.SessionContext{}, mobilecp.ErrSessionNotFound
	}
}

func (m *mobilecpSessionSource) convSessionContext(ctx context.Context, cid string) (mobilecp.SessionContext, error) {
	meta, _, ok := m.convMeta(cid)
	if !ok {
		return mobilecp.SessionContext{}, mobilecp.ErrSessionNotFound
	}
	if m.store != nil && isLegacyCLIMirror(meta, m.store.IsManaged(cid)) {
		if tid := m.lookupMirrorTab(cid, meta); tid != "" {
			return m.tabSessionContext(ctx, tid)
		}
	}

	var rawMsgs []json.RawMessage
	if m.store != nil {
		msgs, err := m.store.Messages(cid, 0)
		if err != nil {
			if errors.Is(err, convstore.ErrNotFound) || errors.Is(err, convstore.ErrBadID) {
				return mobilecp.SessionContext{}, mobilecp.ErrSessionNotFound
			}
			return mobilecp.SessionContext{}, err
		}
		rawMsgs = msgs
	}

	backend := meta.Backend
	model, _, _ := m.summarizeConvModel(meta, nil)
	var liveCtxTokens, liveCtxWindow int64
	var liveReset bool
	if st, rerr := m.runtimeState(cid); rerr == nil {
		if st.Backend != "" {
			backend = st.Backend
		}
		sm, _, _ := m.summarizeConvModel(meta, &st)
		if sm != "" {
			model = sm
		}
		if st.ContextTokens != nil {
			liveReset = *st.ContextTokens == 0
			liveCtxTokens = *st.ContextTokens
		}
		if st.ContextWindow != nil && *st.ContextWindow > 0 {
			liveCtxWindow = *st.ContextWindow
		}
	}

	parsed := make([]parsedContextMsg, 0, len(rawMsgs))
	for _, raw := range rawMsgs {
		parsed = append(parsed, parseConvJSONContextMsg(raw))
	}

	var nomiWin int64
	var nomiSource string
	if isNomiLikeBackend(backend) && m.gatewaySvc != nil {
		if nc := m.gatewaySvc.NomiContext("chat"); nc != nil {
			if w, ok := util.Num(nc.Get("window")); ok && w > 0 {
				nomiWin = int64(w)
				nomiSource = util.Str(nc.Get("source"))
				if nomiSource == "" {
					nomiSource = "default"
				}
			}
			if model == "" {
				model = util.Str(nc.Get("model"))
			}
		}
	}

	return buildSessionContextResult(parsed, buildContextParams{
		backend:       backend,
		model:         model,
		liveCtxTokens: liveCtxTokens,
		liveReset:     liveReset,
		liveCtxWindow: liveCtxWindow,
		nomiWindow:    nomiWin,
		nomiSource:    nomiSource,
	}), nil
}

func (m *mobilecpSessionSource) tabSessionContext(ctx context.Context, tid string) (mobilecp.SessionContext, error) {
	orch := m.orchestrator()
	if orch == nil {
		return mobilecp.SessionContext{}, mobilecp.ErrSessionNotFound
	}
	var exists bool
	var backend, model string
	var objs []*util.Obj
	_ = callOrchSafe(func() {
		if !orch.HasTab(tid) {
			return
		}
		exists = true
		if list := orch.ListTabs(); list != nil {
			items, _ := list.Get("tabs").([]any)
			for _, x := range items {
				o, _ := x.(*util.Obj)
				if o != nil && util.Str(o.Get("id")) == tid {
					backend = util.Str(o.Get("backend"))
					model, _, _ = m.summarizeTabModel(o)
					break
				}
			}
		}
		objs = orch.TabMessages(tid)
	})
	if !exists {
		return mobilecp.SessionContext{}, mobilecp.ErrSessionNotFound
	}

	parsed := make([]parsedContextMsg, 0, len(objs))
	for _, o := range objs {
		if o != nil {
			parsed = append(parsed, parseTabObjContextMsg(o))
		}
	}

	var recordTokens int64
	var recordModel string
	var recordCompacted bool
	var recordBreakdown map[string]int64
	if backend == "claude" {
		tctx, cancel := context.WithTimeout(ctx, 2*time.Second)
		fut := orch.TabContext(tid)
		obj, ferr := fut.WaitContext(tctx)
		cancel()
		if ferr == nil && obj != nil {
			if n, ok := util.Num(obj.Get("contextTokens")); ok && n > 0 {
				recordTokens = int64(math.Round(n))
			}
			recordModel = strings.TrimSpace(util.Str(obj.Get("model")))
			recordCompacted = util.Truthy(obj.Get("compacted"))
			if bd, ok := obj.Get("breakdown").(*util.Obj); ok && bd != nil {
				recordBreakdown = extractObjBreakdown(bd)
			}
		}
	}

	if model == "" && recordModel != "" {
		model = recordModel
	}

	return buildSessionContextResult(parsed, buildContextParams{
		backend:         backend,
		model:           model,
		liveCtxTokens:   recordTokens,
		liveCompacted:   recordCompacted,
		recordBreakdown: recordBreakdown,
	}), nil
}

type buildContextParams struct {
	backend         string
	model           string
	liveCtxTokens   int64
	liveReset       bool
	liveCtxWindow   int64
	liveCompacted   bool
	recordBreakdown map[string]int64
	nomiWindow      int64
	nomiSource      string
}

func buildSessionContextResult(msgs []parsedContextMsg, p buildContextParams) mobilecp.SessionContext {
	compacted := p.liveCompacted
	startIdx := 0
	for i := len(msgs) - 1; i >= 0; i-- {
		if isCompactBoundary(msgs[i]) {
			startIdx = i
			compacted = true
			break
		}
	}
	active := msgs[startIdx:]

	var reportedWin int64
	for i := len(active) - 1; i >= 0; i-- {
		if active[i].role == "assistant" && active[i].ctxWindow > 0 {
			if sameContextBackend(active[i].backend, p.backend) {
				reportedWin = active[i].ctxWindow
				break
			}
		}
	}
	if p.liveCtxWindow > 0 {
		reportedWin = p.liveCtxWindow
	}

	effModel := strings.TrimSpace(p.model)
	if effModel == "" {
		for i := len(active) - 1; i >= 0; i-- {
			if active[i].usageModel != "" {
				effModel = active[i].usageModel
				break
			}
			if active[i].model != "" {
				effModel = active[i].model
				break
			}
			if active[i].responseModel != "" {
				effModel = active[i].responseModel
				break
			}
		}
	}

	var winSize int64
	var winSource string
	switch {
	case reportedWin > 0:
		winSize = reportedWin
		winSource = "reported"
	case p.nomiWindow > 0 && isNomiLikeBackend(p.backend):
		winSize = p.nomiWindow
		if p.nomiSource == "default" {
			winSource = "default"
		} else {
			winSource = "reported"
		}
	default:
		winSize, winSource = modelContextWindow(effModel, 0)
	}

	// 计算每个分类估算 + 寻找最近一条真实 contextTokens
	var totalEst ctxCounts
	var afterActualEst ctxCounts
	lastActualIdx := -1
	var lastActualTokens int64
	var lastBreakdown map[string]int64

	if p.liveCtxTokens > 0 {
		lastActualTokens = p.liveCtxTokens
		lastBreakdown = p.recordBreakdown
	} else if !p.liveReset {
		for i := len(active) - 1; i >= 0; i-- {
			if active[i].role != "assistant" {
				continue
			}
			if active[i].contextReset || !sameContextBackend(active[i].backend, p.backend) {
				break
			}
			if active[i].hasUsage && active[i].ctxTokens > 0 {
				lastActualIdx = i
				lastActualTokens = active[i].ctxTokens
				lastBreakdown = active[i].breakdown
				break
			}
		}
	}

	for i, m := range active {
		mc := estimateParsedMsgCounts(m)
		totalEst.add(mc)
		if lastActualIdx >= 0 && i > lastActualIdx {
			afterActualEst.add(mc)
		}
	}

	var used int64
	basis := "estimate"
	if lastActualTokens > 0 {
		used = lastActualTokens
		if lastActualIdx >= 0 {
			used += afterActualEst.sum()
		}
		basis = "actual"
		// 异常单位保护：真实值若远超窗口与估算，回退估算（对齐 slash/tokens.ts）
		if winSize > 0 && used > winSize*5 && totalEst.sum() < winSize {
			used = totalEst.sum()
			basis = "estimate"
			lastBreakdown = nil
		}
	} else {
		used = totalEst.sum()
	}

	winSize, widened := fitContextWindow(winSize, winSource, used)
	pct := 0
	if len(active) > 0 || used > 0 {
		if winSize > 0 {
			pct = int(math.Min(100, math.Round(float64(used)/float64(winSize)*100)))
		}
	}
	overWindow := winSize > 0 && used > winSize

	cacheHitPct := estimateCacheHitRate(active, p.backend)

	cats := contextCategories(active, used, totalEst, afterActualEst, lastBreakdown)

	return mobilecp.SessionContext{
		Available:     true,
		UsedTokens:    used,
		WindowTokens:  winSize,
		Percent:       pct,
		OverWindow:    overWindow,
		Basis:         basis,
		WindowSource:  winSource,
		WindowWidened: widened,
		CacheHitPct:   cacheHitPct,
		Model:         effModel,
		Backend:       p.backend,
		MessageCount:  len(active),
		Compacted:     compacted,
		Categories:    cats,
	}
}

// 保留上报分项，后续新增消息按类型追加。未知差额不能推断成系统指令或记忆。
func contextCategories(active []parsedContextMsg, used int64, total, added ctxCounts, bd map[string]int64) []mobilecp.ContextCategory {
	cats := make([]mobilecp.ContextCategory, 0, 8)
	appendCategory := func(key string, n int64) {
		if n > 0 {
			cats = append(cats, mobilecp.ContextCategory{Key: key, Tokens: n})
		}
	}
	counts := total
	var known int64
	for _, key := range contextBreakdownKeys {
		known += bd[key]
	}
	if known > 0 && known <= used-added.sum() {
		appendCategory("systemPrompt", bd["systemPrompt"])
		appendCategory("system", bd["system"])
		appendCategory("toolDefs", bd["toolDefs"])
		appendCategory("memory", bd["memory"])
		counts = added
		counts.add(ctxCounts{user: bd["user"], assistant: bd["assistant"], tools: bd["tools"], thinking: bd["thinking"]})
		appendCategory("unclassified", bd["unclassified"]+used-known-added.sum())
	} else if total.sum() > used {
		// 压缩后的上下文可能小于已保存的历史。优先保留最近的消息，边界消息按比例分摊。
		counts = ctxCounts{}
		for i := len(active) - 1; i >= 0 && counts.sum() < used; i-- {
			m := estimateParsedMsgCounts(active[i])
			if left, size := used-counts.sum(), m.sum(); size > left {
				var cumulative, allocated int64
				for _, n := range []*int64{&m.user, &m.assistant, &m.tools, &m.thinking} {
					cumulative += *n
					next := int64(math.Round(float64(cumulative) * float64(left) / float64(size)))
					*n, allocated = next-allocated, next
				}
			}
			counts.add(m)
		}
	} else {
		appendCategory("unclassified", used-total.sum())
	}
	appendCategory("user", counts.user)
	appendCategory("assistant", counts.assistant)
	appendCategory("tools", counts.tools)
	appendCategory("thinking", counts.thinking)
	return cats
}

func isNomiLikeBackend(b string) bool {
	b = strings.ToLower(strings.TrimSpace(b))
	return b == "" || b == "api" || b == "nomi"
}

func sameContextBackend(a, b string) bool {
	return a == "" || b == "" || strings.EqualFold(a, b) || (isNomiLikeBackend(a) && isNomiLikeBackend(b))
}

func isCompactBoundary(m parsedContextMsg) bool {
	if m.origin == "compaction" {
		return true
	}
	return m.role == "user" && strings.HasPrefix(strings.TrimSpace(m.text), compactSummaryPrefix)
}

func estimateParsedMsgCounts(m parsedContextMsg) ctxCounts {
	out := m.traceCounts
	txtTokens := estimateContextTokens(m.text)
	if m.role == "user" {
		out.user += txtTokens
	} else {
		out.assistant += txtTokens
	}
	return out
}

func estimateCacheHitRate(msgs []parsedContextMsg, backend string) *int {
	var cacheRead, totalInput int64
	for i := len(msgs) - 1; i >= 0; i-- {
		m := msgs[i]
		if m.role != "assistant" {
			continue
		}
		if !sameContextBackend(m.backend, backend) {
			break
		}
		if !m.hasUsage {
			continue
		}
		// Nomi 和 app-server 的 inputTokens 已包含缓存。其他底座沿用分开上报的口径。
		source := firstNonEmptyStr(backend, m.backend)
		input := m.inputTokens
		if !isNomiLikeBackend(source) && builtin.Transport(strings.ToLower(source)) != "app-server" {
			input += m.cacheRead + m.cacheWrite
		}
		if input > 0 {
			cacheRead += m.cacheRead
			totalInput += input
		}
	}
	if totalInput <= 0 || cacheRead <= 0 {
		return nil
	}
	pct := int(math.Min(100, math.Round(float64(cacheRead)/float64(totalInput)*100)))
	return &pct
}

func estimateContextTokens(text string) int64 {
	return int64(clisdk.EstimateTraceTokens(text))
}

func modelContextWindow(model string, reported int64) (int64, string) {
	if reported > 0 {
		return reported, "reported"
	}
	if model != "" {
		for _, rule := range contextWindowRules {
			if rule.re.MatchString(model) {
				return rule.size, "table"
			}
		}
	}
	return defaultContextWindow, "default"
}

func fitContextWindow(size int64, source string, used int64) (int64, bool) {
	if source == "reported" || used <= size {
		return size, false
	}
	for _, tier := range contextWindowTiers {
		if tier >= used {
			return tier, true
		}
	}
	step := int64(100_000)
	return ((used + step - 1) / step) * step, true
}

// 托管会话和旧 CLI 标签走同一套解析，避免两处工具计数与用量字段漂移。
func parseConvJSONContextMsg(raw json.RawMessage) parsedContextMsg {
	v, err := util.Parse(raw)
	if err != nil {
		return parsedContextMsg{}
	}
	return parseTabObjContextMsg(util.AsObj(v))
}

func parseTabObjContextMsg(o *util.Obj) parsedContextMsg {
	out := parsedContextMsg{
		role:          util.Str(o.Get("role")),
		origin:        util.Str(o.Get("origin")),
		text:          util.Str(o.Get("content")),
		backend:       util.Str(o.Get("runtimeBackend")),
		model:         util.Str(o.Get("model")),
		responseModel: util.Str(o.Get("responseModel")),
	}
	if parts, ok := o.Get("content").([]any); ok {
		var b strings.Builder
		for _, part := range parts {
			p := util.AsObj(part)
			if kind := util.Str(p.Get("type")); kind == "" || kind == "text" {
				b.WriteString(util.Str(p.Get("text")))
			}
		}
		out.text = b.String()
	}
	if out.text == "" {
		out.text = util.Str(o.Get("text"))
	}
	if tr, ok := o.Get("trace").([]any); ok {
		started := make(map[string]bool)
		for _, item := range tr {
			ev, _ := item.(*util.Obj)
			if ev == nil {
				continue
			}
			typ := util.Str(ev.Get("type"))
			switch typ {
			case "thinking":
				out.traceCounts.thinking += estimateContextTokens(util.Str(ev.Get("text")))
			case "interject":
				out.traceCounts.user += estimateContextTokens(util.Str(ev.Get("text")))
			case "system":
			case "plan":
				var sb strings.Builder
				if ents, ok := ev.Get("entries").([]any); ok {
					for _, e := range ents {
						if eo, ok := e.(*util.Obj); ok && eo != nil {
							sb.WriteString(util.Str(eo.Get("content")))
							sb.WriteByte(' ')
						}
					}
				}
				sb.WriteString(util.Str(ev.Get("markdown")))
				out.traceCounts.tools += estimateContextTokens(sb.String())
			case "agent-text", "agent-input":
				out.traceCounts.tools += estimateContextTokens(util.Str(ev.Get("text")))
			default:
				id := firstNonEmptyStr(util.Str(ev.Get("id")), util.Str(ev.Get("detail")))
				start := ev.Get("status") == "start"
				if start || !started[id] {
					name := util.Str(ev.Get("name")) + " "
					if n := objNumField(ev, "inputTokenEstimate"); n > 0 {
						out.traceCounts.tools += estimateContextTokens(name) + n
					} else {
						input := firstNonEmptyStr(anyToString(ev.Get("input")), util.Str(ev.Get("detail")))
						out.traceCounts.tools += estimateContextTokens(name + input)
					}
				}
				if start && id != "" {
					started[id] = true
				}
				if !start {
					delete(started, id)
					if n := objNumField(ev, "outputTokenEstimate"); n > 0 {
						out.traceCounts.tools += n
					} else {
						out.traceCounts.tools += estimateContextTokens(anyToString(ev.Get("output")))
					}
				}
			}
		}
	}
	if u, ok := o.Get("usage").(*util.Obj); ok && u != nil {
		out.hasUsage = true
		out.usageModel = util.Str(u.Get("model"))
		out.ctxTokens = objNumField(u, "contextTokens", "context_tokens")
		out.contextReset = out.ctxTokens == 0 && (u.Get("contextTokens") != nil || u.Get("context_tokens") != nil)
		out.ctxWindow = objNumField(u, "contextWindow", "context_window")
		out.inputTokens = objNumField(u, "inputTokens", "input_tokens")
		out.cacheRead = objNumField(u, "cacheReadTokens", "cache_read_tokens", "cache_read_input_tokens", "cachedInputTokens")
		out.cacheWrite = objNumField(u, "cacheWriteTokens", "cache_write_tokens", "cache_creation_input_tokens")
		if bd, ok := u.Get("breakdown").(*util.Obj); ok && bd != nil {
			out.breakdown = extractObjBreakdown(bd)
		}
	}
	return out
}

func objNumField(o *util.Obj, keys ...string) int64 {
	for _, k := range keys {
		if n, ok := util.Num(o.Get(k)); ok {
			return int64(math.Round(n))
		}
	}
	return 0
}

var contextBreakdownKeys = []string{"systemPrompt", "toolDefs", "memory", "system", "unclassified", "user", "assistant", "tools", "thinking"}

func extractObjBreakdown(o *util.Obj) map[string]int64 {
	out := make(map[string]int64, len(contextBreakdownKeys))
	for _, k := range contextBreakdownKeys {
		if n := objNumField(o, k); n > 0 {
			out[k] = n
		}
	}
	// Nomi 分开上报工具定义与记忆时，system 只表示系统提示。
	if o.Has("toolDefs") || o.Has("memory") {
		if out["systemPrompt"] == 0 {
			out["systemPrompt"] = out["system"]
		}
		delete(out, "system")
	}
	return out
}

func firstNonEmptyStr(vals ...string) string {
	for _, v := range vals {
		if v != "" {
			return v
		}
	}
	return ""
}
