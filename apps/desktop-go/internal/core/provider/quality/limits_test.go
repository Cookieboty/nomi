package quality

import (
	"strings"
	"testing"

	u "github.com/Cookieboty/nomi-ai/apps/desktop-go/internal/jsutil"
)

// 回放用例覆盖不到的边界常量。
func TestQualityLimits(t *testing.T) {
	if CsvCell("@SUM(A1)") != "'@SUM(A1)" {
		t.Fatalf("formula @ not escaped: %q", CsvCell("@SUM(A1)"))
	}
	long := strings.Repeat("x", 301)
	if r, _ := CleanError(long); r != strings.Repeat("x", 300)+"…" {
		t.Fatal("error clip != 300")
	}
	if r, _ := CleanError(strings.Repeat("x", 300)); r != strings.Repeat("x", 300) {
		t.Fatal("300 chars must not clip")
	}
	now := 1_800_000_000_000.0
	svc := New(ServiceDeps{Dir: t.TempDir(), FlushMs: -1, Now: func() float64 { return now }})
	defer svc.Dispose()
	q := svc.cleanQuery(u.NewObj("from", 0.0, "to", now, "groupPath", []any{"provider", "model", "client", "outcome"}))
	if q.To-q.From != 366*dayMs {
		t.Fatalf("range clamp %v", (q.To-q.From)/dayMs)
	}
	if len(q.GroupPath) != 3 {
		t.Fatalf("groupPath %v", q.GroupPath)
	}
	for i := 0; i < 120; i++ {
		svc.Ledger.Append(u.NewObj("id", "r"+u.FormatNumber(float64(i)), "ts", now-float64(i)*1000, "layer", "gateway",
			"client", "x", "source", "nomi", "stream", true, "status", 200.0, "outcome", "ok", "timing", u.NewObj("endMs", 1.0), "tokens", u.NewObj(), "model", "m"))
	}
	res := svc.Requests(u.NewObj("from", now-dayMs, "to", now+1))
	if items, _ := res.Get("items").([]any); len(items) != 100 {
		t.Fatalf("default limit: %d", len(items))
	}
	if n := len(svc.Ledger.Range(now-119_000, now)); n != 119 {
		t.Fatalf("range must be [from,to): %d", n)
	}
}

// 开发者工具：quality.requests 按标签筛（tabId）
func TestRequestsTabFilter(t *testing.T) {
	now := 1_800_000_000_000.0
	svc := New(ServiceDeps{Dir: t.TempDir(), FlushMs: -1, Now: func() float64 { return now }})
	defer svc.Dispose()
	for i, tab := range []string{"tab-a", "tab-b", ""} {
		r := u.NewObj("id", "r"+u.FormatNumber(float64(i)), "ts", now-float64(i+1)*1000, "layer", "gateway",
			"client", "x", "source", "thirdParty", "stream", true, "status", 200.0, "outcome", "ok",
			"timing", u.NewObj("endMs", 1.0), "tokens", u.NewObj(), "model", "m")
		if tab != "" {
			r.Set("tabId", tab)
		}
		svc.Ledger.Append(r)
	}
	res := svc.Requests(u.NewObj("from", now-dayMs, "to", now+1, "limit", 10.0, "tabId", "tab-a"))
	items, _ := res.Get("items").([]any)
	if len(items) != 1 || res.Get("total") != 1.0 {
		t.Fatalf("tab filter: %d items, total %v", len(items), res.Get("total"))
	}
	if id, _ := items[0].(*u.Obj).Get("id").(string); id != "r0" {
		t.Fatalf("got %s", id)
	}
	// 不合法的标签 id 忽略（不筛）
	all := svc.Requests(u.NewObj("from", now-dayMs, "to", now+1, "limit", 10.0, "tabId", "../x"))
	if all.Get("total") != 3.0 {
		t.Fatalf("bad tab id must not filter: %v", all.Get("total"))
	}
}

func TestTabGatewayUsage(t *testing.T) {
	now := 1_800_000_000_000.0
	svc := New(ServiceDeps{Dir: t.TempDir(), FlushMs: -1, Now: func() float64 { return now }})
	defer svc.Dispose()

	// 只应汇总 layer=="gateway" 且匹配 tabId 的记录
	svc.Ledger.Append(u.NewObj("id", "g-1", "ts", now-3000, "layer", "gateway",
		"client", "claude", "source", "thirdParty", "stream", true, "status", 200.0, "outcome", "ok",
		"timing", u.NewObj("endMs", 1.0), "tabId", "tab-target",
		"tokens", u.NewObj("input", 1000.0, "output", 200.0, "cacheRead", 800.0, "cacheWrite", 0.0),
		"cost", 0.015, "model", "deepseek-v4.1-flash"))
	svc.Ledger.Append(u.NewObj("id", "g-2", "ts", now-2000, "layer", "gateway",
		"client", "claude", "source", "thirdParty", "stream", true, "status", 200.0, "outcome", "ok",
		"timing", u.NewObj("endMs", 1.0), "tabId", "tab-target",
		"tokens", u.NewObj("input", 2000.0, "output", 100.0, "cacheRead", 1000.0, "cacheWrite", 50.0),
		"cost", 0.025, "model", "deepseek-v4.1-flash"))
	// 同 tabId 的 CLI 虚高汇总记录必须被排除
	svc.Ledger.Append(u.NewObj("id", "c-1", "ts", now-1500, "layer", "cli",
		"client", "claude", "source", "thirdParty", "stream", true, "status", 200.0, "outcome", "ok",
		"timing", u.NewObj("endMs", 1.0), "tabId", "tab-target",
		"tokens", u.NewObj("input", 5000.0, "output", 500.0),
		"cost", 99.0, "model", "deepseek-v4.1-flash"))
	// 其他 tabId 的记录必须被排除
	svc.Ledger.Append(u.NewObj("id", "g-other", "ts", now-1000, "layer", "gateway",
		"client", "claude", "source", "thirdParty", "stream", true, "status", 200.0, "outcome", "ok",
		"timing", u.NewObj("endMs", 1.0), "tabId", "tab-other",
		"tokens", u.NewObj("input", 9999.0, "output", 999.0),
		"cost", 12.0, "model", "deepseek-v4.1-flash"))

	got := svc.TabGatewayUsage("tab-target", now-10_000, now)
	if got == nil {
		t.Fatal("expected non-nil TabGatewayUsage")
	}
	if got.Calls != 2 || got.InputTokens != 3000 || got.OutputTokens != 300 || got.CacheReadTokens != 1800 || got.CacheWriteTokens != 50 {
		t.Fatalf("unexpected token aggregation: %+v", got)
	}
	if got.CostUsd < 0.0399 || got.CostUsd > 0.0401 {
		t.Fatalf("expected cost 0.04, got %v", got.CostUsd)
	}
}
