package quality

import (
	"os"
	"path/filepath"
	"strings"
	"time"
	"testing"

	"github.com/Cookieboty/nomi-ai/apps/desktop-go/internal/core/foundation/deps"
	u "github.com/Cookieboty/nomi-ai/apps/desktop-go/internal/jsutil"
)

func addReq(t *testing.T, svc *Service, id string, ts float64, model string) {
	t.Helper()
	rec := u.NewObj("id", id, "ts", ts, "layer", "gateway",
		"client", "x", "source", "nomi", "stream", true, "status", 200.0, "outcome", "ok",
		"timing", u.NewObj("endMs", 1.0), "tokens", u.NewObj(), "model", model)
	if !svc.Add(rec) {
		t.Fatalf("add %s rejected", id)
	}
}

// #566：请求明细导出 CSV 要包含当前筛选范围内的全部请求（超过单页 1000 条不能悄悄截断）。
func TestExportCsvRequestsExportsAllRowsBeyondPageLimit(t *testing.T) {
	now := 1_800_000_000_000.0
	out := filepath.Join(t.TempDir(), "requests.csv")
	svc := New(ServiceDeps{
		Dir:     t.TempDir(),
		FlushMs: -1,
		Now:     func() float64 { return now },
		SaveFile: func(_ string, _ string, _ []deps.FileFilter) (string, error) {
			return out, nil
		},
	})
	defer svc.Dispose()
	// 1001 条同一筛选范围内的网关请求：最早一条模型名为 oldest，其余 sample
	addReq(t, svc, "g-oldest", now-1000*1000, "oldest")
	for i := 1; i < 1001; i++ {
		addReq(t, svc, "g-"+u.FormatNumber(float64(i)), now-float64(i)*1000, "sample")
	}
	filtered := svc.Requests(u.NewObj("from", now-dayMs, "to", now+1, "layer", "gateway", "limit", 1000.0))
	if filtered.Get("total") != 1001.0 {
		t.Fatalf("filtered total: %v", filtered.Get("total"))
	}
	res, err := svc.ExportCsv(u.NewObj("kind", "requests", "query", u.NewObj(
		"from", now-dayMs, "to", now+1, "layer", "gateway", "limit", 1000.0)))
	if err != nil {
		t.Fatalf("export: %v", err)
	}
	if res.Get("ok") != true || res.Get("rows") != 1001.0 {
		t.Fatalf("export result: %v", res)
	}
	b, err := os.ReadFile(out)
	if err != nil {
		t.Fatal(err)
	}
	lines := strings.Split(strings.TrimRight(string(b), "\n"), "\n")
	if len(lines)-1 != 1001 {
		t.Fatalf("csv data rows = %d, want 1001", len(lines)-1)
	}
	if !strings.Contains(string(b), "oldest") {
		t.Fatal("oldest request missing from exported CSV")
	}
}

// 只有 1000 条时导出也正好是 1000 行（边界对照）。
func TestExportCsvRequestsExactlyPageLimit(t *testing.T) {
	now := 1_800_000_000_000.0
	out := filepath.Join(t.TempDir(), "requests.csv")
	svc := New(ServiceDeps{
		Dir:     t.TempDir(),
		FlushMs: -1,
		Now:     func() float64 { return now },
		SaveFile: func(_ string, _ string, _ []deps.FileFilter) (string, error) {
			return out, nil
		},
	})
	defer svc.Dispose()
	for i := 0; i < 1000; i++ {
		addReq(t, svc, "g-"+u.FormatNumber(float64(i)), now-float64(i+1)*1000, "sample")
	}
	res, err := svc.ExportCsv(u.NewObj("kind", "requests", "query", u.NewObj(
		"from", now-dayMs, "to", now+1, "layer", "gateway", "limit", 1000.0)))
	if err != nil {
		t.Fatalf("export: %v", err)
	}
	if res.Get("rows") != 1000.0 {
		t.Fatalf("rows: %v", res.Get("rows"))
	}
}

// #569：跨夏令时结束日清理过量记录，保留 7 天后应仍有 7 个本地日历日（最早不能少一天）。
func TestPruneRetentionAcrossDSTEndKeepsLocalCalendarDays(t *testing.T) {
	loc, err := time.LoadLocation("America/New_York")
	if err != nil {
		t.Skipf("tzdata unavailable: %v", err)
	}
	old := time.Local
	time.Local = loc
	defer func() { time.Local = old }()

	// 当地 2026-11-02 12:00（11-01 02:00 夏令时结束，11-01 有 25 小时）
	now, _ := time.ParseInLocation("2006-01-02 15:04", "2026-11-02 12:00", loc)
	nowMs := float64(now.UnixMilli())
	svc := New(ServiceDeps{Dir: t.TempDir(), FlushMs: -1, Now: func() float64 { return nowMs }})
	defer svc.Dispose()
	for i := 0; i < 8; i++ {
		day := now.AddDate(0, 0, -i)
		addReq(t, svc, "g-"+u.FormatNumber(float64(i)), float64(day.UnixMilli()), "sample")
	}
	if keys := svc.Ledger.DayKeys(); len(keys) != 8 {
		t.Fatalf("seeded days: %v", keys)
	}
	svc.SetSettings(u.NewObj("retentionDays", 7.0))
	keys := svc.Ledger.DayKeys()
	if len(keys) != 7 {
		t.Fatalf("expected 7 kept days, got %d: %v", len(keys), keys)
	}
	if keys[0] != "2026-10-27" {
		t.Fatalf("earliest kept day = %s, want 2026-10-27", keys[0])
	}
	if keys[len(keys)-1] != "2026-11-02" {
		t.Fatalf("latest kept day = %s, want 2026-11-02", keys[len(keys)-1])
	}
}

// 对照：非夏令时的普通一周 / 上海时区仍保留 7 天。
func TestPruneRetentionPlainWeekAndShanghai(t *testing.T) {
	for _, tc := range []struct {
		name string
		loc  string
		now  string
		want string
	}{
		{"new-york-plain", "America/New_York", "2026-10-26 12:00", "2026-10-20"},
		{"shanghai", "Asia/Shanghai", "2026-11-02 12:00", "2026-10-27"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			loc, err := time.LoadLocation(tc.loc)
			if err != nil {
				t.Skipf("tzdata unavailable: %v", err)
			}
			old := time.Local
			time.Local = loc
			defer func() { time.Local = old }()
			now, _ := time.ParseInLocation("2006-01-02 15:04", tc.now, loc)
			nowMs := float64(now.UnixMilli())
			svc := New(ServiceDeps{Dir: t.TempDir(), FlushMs: -1, Now: func() float64 { return nowMs }})
			defer svc.Dispose()
			for i := 0; i < 8; i++ {
				day := now.AddDate(0, 0, -i)
				addReq(t, svc, "g-"+u.FormatNumber(float64(i)), float64(day.UnixMilli()), "sample")
			}
			svc.SetSettings(u.NewObj("retentionDays", 7.0))
			keys := svc.Ledger.DayKeys()
			if len(keys) != 7 || keys[0] != tc.want {
				t.Fatalf("kept days: %v (want 7 starting %s)", keys, tc.want)
			}
		})
	}
}
