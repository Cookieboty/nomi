package bootstrap

import (
	"context"
	"encoding/json"
	"errors"
	"math"
	"regexp"
	"strings"
	"time"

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
	if st, rerr := m.runtimeState(cid); rerr == nil {
		if st.Backend != "" {
			backend = st.Backend
		}
		sm, _, _ := m.summarizeConvModel(meta, &st)
		if sm != "" {
			model = sm
		}
		if st.ContextTokens != nil && *st.ContextTokens > 0 {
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
			if active[i].backend == "" || p.backend == "" || strings.EqualFold(active[i].backend, p.backend) {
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
	} else {
		for i := len(active) - 1; i >= 0; i-- {
			if active[i].role == "assistant" && active[i].hasUsage && active[i].ctxTokens > 0 {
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

	cats := make([]mobilecp.ContextCategory, 0, 6)
	if len(lastBreakdown) > 0 && basis == "actual" {
		order := []string{"systemPrompt", "toolDefs", "memory", "system", "user", "assistant", "tools", "thinking"}
		for _, k := range order {
			if v := lastBreakdown[k]; v > 0 {
				cats = append(cats, mobilecp.ContextCategory{Key: k, Tokens: v})
			}
		}
	}
	if len(cats) == 0 {
		estSum := totalEst.sum()
		if basis == "actual" && used > estSum {
			cats = append(cats, mobilecp.ContextCategory{Key: "system", Tokens: used - estSum})
		}
		if totalEst.user > 0 {
			cats = append(cats, mobilecp.ContextCategory{Key: "user", Tokens: totalEst.user})
		}
		if totalEst.assistant > 0 {
			cats = append(cats, mobilecp.ContextCategory{Key: "assistant", Tokens: totalEst.assistant})
		}
		if totalEst.tools > 0 {
			cats = append(cats, mobilecp.ContextCategory{Key: "tools", Tokens: totalEst.tools})
		}
		if totalEst.thinking > 0 {
			cats = append(cats, mobilecp.ContextCategory{Key: "thinking", Tokens: totalEst.thinking})
		}
	}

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

func isNomiLikeBackend(b string) bool {
	b = strings.ToLower(strings.TrimSpace(b))
	return b == "" || b == "api" || b == "nomi"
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
		if backend != "" && m.backend != "" && !strings.EqualFold(m.backend, backend) {
			break
		}
		if !m.hasUsage {
			continue
		}
		if m.cacheRead > 0 || m.cacheWrite > 0 || m.inputTokens > 0 {
			cacheRead += m.cacheRead
			totalInput += m.inputTokens + m.cacheRead + m.cacheWrite
		}
	}
	if totalInput <= 0 || cacheRead <= 0 {
		return nil
	}
	pct := int(math.Min(100, math.Round(float64(cacheRead)/float64(totalInput)*100)))
	return &pct
}

func estimateContextTokens(text string) int64 {
	if text == "" {
		return 0
	}
	var cjk, other int64
	for _, r := range text {
		if isCJKRune(r) {
			cjk++
		} else {
			other++
		}
	}
	return cjk + (other+3)/4
}

func isCJKRune(r rune) bool {
	return (r >= 0x2e80 && r <= 0x9fff) ||
		(r >= 0xac00 && r <= 0xd7af) ||
		(r >= 0xff00 && r <= 0xffef) ||
		(r >= 0x3040 && r <= 0x30ff)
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

func parseConvJSONContextMsg(raw json.RawMessage) parsedContextMsg {
	var doc map[string]any
	if json.Unmarshal(raw, &doc) != nil || doc == nil {
		return parsedContextMsg{}
	}
	strOf := func(m map[string]any, keys ...string) string {
		for _, k := range keys {
			if s, ok := m[k].(string); ok && strings.TrimSpace(s) != "" {
				return s
			}
		}
		return ""
	}
	var contentRaw json.RawMessage
	if c, ok := doc["content"]; ok {
		contentRaw, _ = json.Marshal(c)
	}
	text := contentText(contentRaw)
	if text == "" {
		text = strOf(doc, "text")
	}

	out := parsedContextMsg{
		role:          strOf(doc, "role"),
		origin:        strOf(doc, "origin"),
		text:          text,
		backend:       strOf(doc, "runtimeBackend"),
		model:         strOf(doc, "model"),
		responseModel: strOf(doc, "responseModel"),
	}

	if traceArr, ok := doc["trace"].([]any); ok {
		out.traceCounts = sumTraceSliceCounts(traceArr)
	}

	if usageMap, ok := doc["usage"].(map[string]any); ok && usageMap != nil {
		out.hasUsage = true
		out.usageModel = strOf(usageMap, "model")
		out.ctxTokens = numField(usageMap, "contextTokens", "context_tokens")
		out.ctxWindow = numField(usageMap, "contextWindow", "context_window")
		out.inputTokens = numField(usageMap, "inputTokens", "input_tokens")
		out.cacheRead = numField(usageMap, "cacheReadTokens", "cache_read_tokens", "cache_read_input_tokens", "cachedInputTokens")
		out.cacheWrite = numField(usageMap, "cacheWriteTokens", "cache_write_tokens", "cache_creation_input_tokens")
		if bd, ok := usageMap["breakdown"].(map[string]any); ok {
			out.breakdown = extractMapBreakdown(bd)
		}
	}
	return out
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
	if out.text == "" {
		out.text = util.Str(o.Get("text"))
	}
	if tr, ok := o.Get("trace").([]any); ok {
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
				if util.Str(ev.Get("status")) == "start" {
					out.traceCounts.tools += estimateContextTokens(
						util.Str(ev.Get("name")) + " " + firstNonEmptyStr(util.Str(ev.Get("input")), util.Str(ev.Get("detail"))),
					)
				} else {
					out.traceCounts.tools += estimateContextTokens(anyToString(ev.Get("output")))
				}
			}
		}
	}
	if u, ok := o.Get("usage").(*util.Obj); ok && u != nil {
		out.hasUsage = true
		out.usageModel = util.Str(u.Get("model"))
		out.ctxTokens = objNumField(u, "contextTokens", "context_tokens")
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

func sumTraceSliceCounts(arr []any) ctxCounts {
	var out ctxCounts
	strOf := func(m map[string]any, keys ...string) string {
		for _, k := range keys {
			if s, ok := m[k].(string); ok && s != "" {
				return s
			}
		}
		return ""
	}
	for _, item := range arr {
		m, _ := item.(map[string]any)
		if m == nil {
			continue
		}
		switch strOf(m, "type") {
		case "thinking":
			out.thinking += estimateContextTokens(strOf(m, "text"))
		case "interject":
			out.user += estimateContextTokens(strOf(m, "text"))
		case "plan":
			var sb strings.Builder
			if ents, ok := m["entries"].([]any); ok {
				for _, e := range ents {
					if em, ok := e.(map[string]any); ok {
						sb.WriteString(strOf(em, "content"))
						sb.WriteByte(' ')
					}
				}
			}
			sb.WriteString(strOf(m, "markdown"))
			out.tools += estimateContextTokens(sb.String())
		case "agent-text", "agent-input":
			out.tools += estimateContextTokens(strOf(m, "text"))
		default:
			if strOf(m, "status") == "start" {
				out.tools += estimateContextTokens(strOf(m, "name") + " " + firstNonEmptyStr(strOf(m, "input"), strOf(m, "detail")))
			} else {
				out.tools += estimateContextTokens(anyToString(m["output"]))
			}
		}
	}
	return out
}

func numField(m map[string]any, keys ...string) int64 {
	for _, k := range keys {
		if v, ok := m[k]; ok {
			if n, ok := asInt64(v); ok {
				return n
			}
		}
	}
	return 0
}

func objNumField(o *util.Obj, keys ...string) int64 {
	for _, k := range keys {
		if n, ok := util.Num(o.Get(k)); ok {
			return int64(math.Round(n))
		}
	}
	return 0
}

func asInt64(v any) (int64, bool) {
	switch x := v.(type) {
	case float64:
		return int64(math.Round(x)), true
	case int64:
		return x, true
	case int:
		return int64(x), true
	case json.Number:
		if n, err := x.Int64(); err == nil {
			return n, true
		}
	}
	return 0, false
}

func extractMapBreakdown(m map[string]any) map[string]int64 {
	out := make(map[string]int64, len(m))
	for k, v := range m {
		if n, ok := asInt64(v); ok && n > 0 {
			out[k] = n
		}
	}
	if len(out) == 0 {
		return nil
	}
	return out
}

func extractObjBreakdown(o *util.Obj) map[string]int64 {
	keys := []string{"systemPrompt", "toolDefs", "memory", "system", "user", "assistant", "tools", "thinking"}
	out := make(map[string]int64, len(keys))
	for _, k := range keys {
		if n, ok := util.Num(o.Get(k)); ok && n > 0 {
			out[k] = int64(math.Round(n))
		}
	}
	if len(out) == 0 {
		return nil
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
