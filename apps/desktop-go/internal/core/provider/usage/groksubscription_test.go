package usage

import (
	"bufio"
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"sync/atomic"
	"testing"

	"github.com/Cookieboty/nomi-ai/apps/desktop-go/internal/jsutil"
)

func TestGrokBillingHelperProcess(t *testing.T) {
	mode := os.Getenv("NOMI_TEST_GROK_BILLING")
	if mode == "" {
		return
	}
	sc := bufio.NewScanner(os.Stdin)
	for sc.Scan() {
		line := strings.TrimSpace(sc.Text())
		if line == "" {
			continue
		}
		var req map[string]any
		if err := json.Unmarshal([]byte(line), &req); err != nil {
			continue
		}
		method, _ := req["method"].(string)
		switch method {
		case "initialize":
			switch mode {
			case "signed-out-init":
				fmt.Println(`{"jsonrpc":"2.0","id":1,"result":{"protocolVersion":1,"authMethods":[{"id":"grok.com"}],"_meta":{"defaultAuthMethodId":"grok.com"}}}`)
			default:
				fmt.Println(`{"jsonrpc":"2.0","id":1,"result":{"protocolVersion":1,"authMethods":[{"id":"cached_token"},{"id":"grok.com"}],"_meta":{"defaultAuthMethodId":"cached_token"}}}`)
			}
		case "_x.ai/billing":
			switch mode {
			case "ok", "ok-reset":
				fmt.Println(`{"jsonrpc":"2.0","id":2,"result":{"subscription_tier":"SuperGrok Heavy","config":{"creditUsagePercent":null,"currentPeriod":{"type":"weekly","start":"2026-12-09T00:00:00Z","end":"2026-12-16T00:00:00Z"}}}}`)
			case "auth-error":
				fmt.Println(`{"jsonrpc":"2.0","id":2,"error":{"code":-32000,"message":"Authentication required","data":"Authentication required to fetch billing data"}}`)
			case "unsupported":
				fmt.Println(`{"jsonrpc":"2.0","id":2,"error":{"code":-32601,"message":"Method not found"}}`)
			}
		}
	}
	os.Exit(0)
}

func TestParseGrokBilling(t *testing.T) {
	now := 1_796_800_000_000.0

	t.Run("standard payload", func(t *testing.T) {
		raw, _ := util.Parse([]byte(`{
			"subscription_tier": "SuperGrok Heavy",
			"config": {
				"creditUsagePercent": 32.5,
				"currentPeriod": {
					"type": "weekly",
					"start": "2026-12-08T00:00:00Z",
					"end": "2026-12-15T00:00:00Z"
				}
			}
		}`))
		r := ParseGrokBilling(raw, now)
		if r == nil || len(r.Windows) != 1 {
			t.Fatalf("expected 1 window, got %+v", r)
		}
		if r.Plan != "SuperGrok Heavy" || r.Origin != "grok-acp" {
			t.Fatalf("unexpected metadata: %+v", r)
		}
		w := r.Windows[0]
		if w.ID != "weekly" || w.UsedPercent != 32.5 || w.WindowMinutes == nil || *w.WindowMinutes != 10080 {
			t.Fatalf("unexpected window: %+v", w)
		}
	})

	t.Run("new reset period with null creditUsagePercent defaults to zero used", func(t *testing.T) {
		raw, _ := util.Parse([]byte(`{
			"subscriptionTier": "SuperGrok Heavy",
			"config": {
				"creditUsagePercent": null,
				"currentPeriod": {
					"type": "weekly",
					"start": "2026-12-09T00:00:00Z",
					"end": "2026-12-16T00:00:00Z"
				}
			}
		}`))
		r := ParseGrokBilling(raw, now)
		if r == nil || len(r.Windows) != 1 {
			t.Fatalf("expected valid reset reading, got %+v", r)
		}
		if r.Windows[0].UsedPercent != 0 || r.Plan != "SuperGrok Heavy" {
			t.Fatalf("expected 0%% used and SuperGrok Heavy, got %+v", r)
		}
	})

	t.Run("fallback to billingPeriodStart and billingPeriodEnd with numeric seconds", func(t *testing.T) {
		raw, _ := util.Parse([]byte(`{
			"config": {
				"subscription_tier": "SuperGrok",
				"billingPeriodStart": 1796800000,
				"billingPeriodEnd": 1797404800
			}
		}`))
		r := ParseGrokBilling(raw, now)
		if r == nil || len(r.Windows) != 1 {
			t.Fatalf("expected valid fallback window, got %+v", r)
		}
		if r.Windows[0].ID != "current-period" || r.Windows[0].UsedPercent != 0 || r.Plan != "SuperGrok" {
			t.Fatalf("unexpected fallback reading: %+v", r)
		}
		if r.Windows[0].WindowMinutes == nil || *r.Windows[0].WindowMinutes != 10080 {
			t.Fatalf("expected 10080 minutes, got %v", r.Windows[0].WindowMinutes)
		}
	})

	t.Run("invalid values still return nil", func(t *testing.T) {
		for _, body := range []string{
			`{"config":{"creditUsagePercent":-5,"currentPeriod":{"start":"2026-12-08T00:00:00Z","end":"2026-12-15T00:00:00Z"}}}`,
			`{"config":{"creditUsagePercent":10,"currentPeriod":{"start":"2026-12-15T00:00:00Z","end":"2026-12-08T00:00:00Z"}}}`,
			`{}`,
		} {
			raw, _ := util.Parse([]byte(body))
			if got := ParseGrokBilling(raw, now); got != nil {
				t.Fatalf("expected nil for %s, got %+v", body, got)
			}
		}
	})
}

func TestGrokBillingFetcherSingleHandshakeAndAuth(t *testing.T) {
	exe, err := os.Executable()
	if err != nil {
		t.Fatal(err)
	}
	now := 1_796_800_000_000.0
	runMode := func(mode string, extra ...func(*GrokBillingFetcher)) (FetchOutcome, *GrokBillingFetcher) {
		f := NewGrokBillingFetcher(GrokBillingDeps{
			ResolveBin: func() (string, bool) { return "/usr/local/bin/grok", true },
			Invocation: func(kind, _ string, _ []string) (string, []string, error) {
				if kind != "grok" {
					t.Fatalf("unexpected kind %q", kind)
				}
				return exe, []string{"-test.run=^TestGrokBillingHelperProcess$"}, nil
			},
			Env:       func() *util.Obj { return util.NewObj("NOMI_TEST_GROK_BILLING", mode) },
			Now:       func() float64 { return now },
			TimeoutMs: 5_000,
		})
		for _, fn := range extra {
			fn(f)
		}
		out, err := f.Fetch()
		if err != nil {
			t.Fatalf("mode %s returned err: %v", mode, err)
		}
		return out, f
	}

	outOK, _ := runMode("ok")
	if outOK.Kind != "ok" || outOK.Reading == nil || len(outOK.Reading.Windows) != 1 || outOK.Reading.Plan != "SuperGrok Heavy" {
		t.Fatalf("expected ok billing outcome, got %+v", outOK)
	}

	outInitAuth, _ := runMode("signed-out-init")
	if outInitAuth.Kind != "auth" || outInitAuth.Reason != "not-signed-in" {
		t.Fatalf("expected auth outcome from signed-out initialize, got %+v", outInitAuth)
	}

	outErrAuth, _ := runMode("auth-error")
	if outErrAuth.Kind != "auth" || outErrAuth.Reason != "not-signed-in" {
		t.Fatalf("expected auth outcome from -32000 billing error, got %+v", outErrAuth)
	}

	outUnsup, f := runMode("unsupported")
	if outUnsup.Kind != "transient" || outUnsup.Reason != "unsupported" {
		t.Fatalf("expected unsupported outcome, got %+v", outUnsup)
	}
	if second, _ := f.Fetch(); second.Kind != "transient" || second.Reason != "unsupported" {
		t.Fatalf("expected cached unsupported on second call, got %+v", second)
	}
}

func TestQuotaCacheTransientDoesNotThrottleRetry(t *testing.T) {
	now := 1_796_800_000_000.0
	c := NewIdentityQuotaCache(func() float64 { return now }, 60_000)
	fp := "grok-fp-1"
	c.Restore(&fp, &QuotaReading{
		Windows:   []QuotaWindow{{ID: "weekly", UsedPercent: 12, ResetAt: f64p(now - 68_400_000)}},
		UpdatedAt: now - 68_400_000,
		Origin:    "grok-acp",
	})

	calls := 0
	r1, err := c.Refresh(&fp, func() (FetchOutcome, error) {
		calls++
		return FetchOutcome{Kind: "transient", Reason: "timeout"}, nil
	})
	if err != nil || r1.State != "transient" || !r1.Stale {
		t.Fatalf("expected transient stale result, got %+v err=%v", r1, err)
	}

	// 仅过 5 秒后立刻重试，不得返回 throttled，应允许再次发起真实拉取并成功
	now += 5_000
	r2, err := c.Refresh(&fp, func() (FetchOutcome, error) {
		calls++
		return FetchOutcome{
			Kind: "ok",
			Reading: &QuotaReading{
				Windows:   []QuotaWindow{{ID: "weekly", UsedPercent: 0, ResetAt: f64p(now + 604_800_000)}},
				UpdatedAt: now,
				Origin:    "grok-acp",
			},
		}, nil
	})
	if err != nil || r2.State != "ok" || calls != 2 {
		t.Fatalf("expected immediate retry to succeed (calls=2), got res=%+v calls=%d err=%v", r2, calls, err)
	}

	// 成功之后 10 秒内再点刷新应按 60 秒 TTL 正常节流
	now += 10_000
	r3, err := c.Refresh(&fp, func() (FetchOutcome, error) {
		calls++
		return FetchOutcome{Kind: "ok"}, nil
	})
	if err != nil || r3.State != "throttled" || calls != 2 {
		t.Fatalf("expected throttled after ok refresh, got res=%+v calls=%d err=%v", r3, calls, err)
	}
}

func TestUsageServiceGrokOfficialAccountRefreshReplacesExpiredWindow(t *testing.T) {
	home, root := t.TempDir(), t.TempDir()
	accDir := filepath.Join(root, "accounts", "grok-1")
	if err := os.MkdirAll(accDir, 0o700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(accDir, "auth.json"), []byte(`{}`), 0o600); err != nil {
		t.Fatal(err)
	}

	exe, err := os.Executable()
	if err != nil {
		t.Fatal(err)
	}

	// 设定现在晚于新周期 start，早于新周期 end (2026-12-16T00:00:00Z = 1797379200000)
	now := 1_796_870_000_000.0
	zero := 0.0
	accKey := "1403632192@qq.com"
	var authRunCalls atomic.Int32
	var spawnCalls atomic.Int32

	s := NewUsageService(ServiceDeps{
		Root:   filepath.Join(root, "usage"),
		Home:   &home,
		Logger: nopLogger{},
		Now:    func() float64 { return now },
		ScanMs: &zero,
		Env:    util.NewObj(),
		GrokAccountKey: func() *string {
			k := accKey
			return &k
		},
		OfficialAccount: func(kind string, prepare bool) (*OfficialAccount, error) {
			if kind != "grok" {
				return nil, nil
			}
			return &OfficialAccount{Dir: &accDir, Args: []string{}}, nil
		},
		AccountEnv: func(kind string, base *util.Obj, dir *string) *util.Obj {
			out := base.Clone()
			if dir != nil {
				out.Set("GROK_HOME", *dir)
			}
			return out
		},
		AuthRun: func(kind string) (string, bool) {
			authRunCalls.Add(1)
			return "", false
		},
		CliInvocation: func(kind, _ string, args []string) (string, []string, error) {
			return exe, []string{"-test.run=^TestGrokBillingHelperProcess$"}, nil
		},
		GrokBilling: &GrokBillingDeps{
			ResolveBin: func() (string, bool) { return "/usr/local/bin/grok", true },
			Env:        func() *util.Obj { return util.NewObj("NOMI_TEST_GROK_BILLING", "ok-reset", "GROK_HOME", accDir) },
			TimeoutMs:  5_000,
			Now:        func() float64 { return now },
		},
	})
	t.Cleanup(s.Stop)

	// 注入 19 小时前已过期的旧周期缓存（模拟用户截图里的状态）
	fp := s.currentGrokFp()
	s.grokCache.Restore(&fp, &QuotaReading{
		Windows: []QuotaWindow{{
			ID:            "weekly",
			UsedPercent:   40,
			WindowMinutes: f64p(10080),
			ResetAt:       f64p(now - 68_400_000),
		}},
		UpdatedAt: now - 68_400_000,
		Origin:    "grok-acp",
		Plan:      "SuperGrok Heavy",
	})
	// 监控只起 1 个子进程（GrokBillingFetcher），不跑前置 detectFull 子进程
	origSpawn := s.grokFetcher.d.Invocation
	s.grokFetcher.d.Invocation = func(kind, bin string, args []string) (string, []string, error) {
		spawnCalls.Add(1)
		return origSpawn(kind, bin, args)
	}

	rep, err := s.RefreshQuota("grok")
	if err != nil {
		t.Fatalf("RefreshQuota returned error: %v", err)
	}
	if spawnCalls.Load() != 1 {
		t.Fatalf("expected exactly 1 CLI invocation, got %d", spawnCalls.Load())
	}
	if authRunCalls.Load() != 0 {
		t.Fatalf("expected 0 redundant AuthRun calls, got %d", authRunCalls.Load())
	}
	if len(rep.Tools) != 1 || rep.Tools[0].r == nil || rep.Tools[0].r.State != "ok" {
		t.Fatalf("expected grok tool refresh state ok, got %+v", rep.Tools)
	}

	var grokEntry *QuotaEntry
	for i := range rep.Entries {
		if rep.Entries[i].ID == "grok" {
			grokEntry = &rep.Entries[i]
			break
		}
	}
	if grokEntry == nil {
		t.Fatalf("expected grok entry in QuotaView, got %+v", rep.Entries)
	}
	if grokEntry.Status != "ok" || grokEntry.Auth != AuthSubscription || len(grokEntry.Windows) != 1 {
		t.Fatalf("unexpected grok entry: %+v", grokEntry)
	}
	w := grokEntry.Windows[0]
	if w.Expired != nil && *w.Expired {
		t.Fatalf("expected new period not to be expired, got %+v", w)
	}
	if w.UsedPercent != 0 || w.ResetAt == nil || *w.ResetAt <= now {
		t.Fatalf("expected refreshed 0%% window with future resetAt, got %+v", w)
	}

	// 60 秒内再次主动刷新应命中节流（不再返回 fresh-local）
	repThrottled, err := s.RefreshQuota("grok")
	if err != nil {
		t.Fatalf("second RefreshQuota returned error: %v", err)
	}
	if spawnCalls.Load() != 1 || len(repThrottled.Tools) != 1 || repThrottled.Tools[0].r.State != "throttled" {
		t.Fatalf("expected throttled within 60s, spawns=%d tools=%+v", spawnCalls.Load(), repThrottled.Tools)
	}

	// 模拟重启恢复不到 5 分钟前的缓存：后台自动刷新仍走 fresh-local，主动刷新不被拦死
	s.grokCache.lastAttemptAt = 0
	autoRes, err := s.runToolRefresh("grok", true)
	if err != nil || autoRes == nil || autoRes.State != "fresh-local" || spawnCalls.Load() != 1 {
		t.Fatalf("expected auto refresh fresh-local hit, spawns=%d res=%+v err=%v", spawnCalls.Load(), autoRes, err)
	}
	repManual, err := s.RefreshQuota("grok")
	if err != nil {
		t.Fatalf("manual RefreshQuota returned error: %v", err)
	}
	if spawnCalls.Load() != 2 || len(repManual.Tools) != 1 || repManual.Tools[0].r.State != "ok" {
		t.Fatalf("expected manual refresh to run grok CLI despite <5m cache, spawns=%d tools=%+v", spawnCalls.Load(), repManual.Tools)
	}
}
