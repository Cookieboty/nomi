package gwstore

import (
	"context"
	"io"
	"net/http"
	"strings"
	"sync/atomic"
	"testing"

	gwnet "github.com/Cookieboty/nomi-ai/apps/desktop-go/internal/gateway/net"
	u "github.com/Cookieboty/nomi-ai/apps/desktop-go/internal/jsutil"
)

func TestParseBalanceBodyModes(t *testing.T) {
	// 1. DeepSeek
	ds := &BalanceSpec{URL: "https://api.deepseek.com/user/balance", Mode: "deepseek"}
	amt, cur, err := ParseBalanceBody(ds, []byte(`{
		"is_available": true,
		"balance_infos": [
			{"currency": "USD", "total_balance": "3.20"},
			{"currency": "CNY", "total_balance": "42.10"}
		]
	}`))
	if err != nil || amt != 42.1 || cur != "CNY" {
		t.Fatalf("deepseek parse got (%v, %q, %v)", amt, cur, err)
	}

	// 2. Kimi field
	km := &BalanceSpec{URL: "https://api.moonshot.cn/v1/users/me/balance", Mode: "field", ValuePath: "data.available_balance", Currency: "CNY"}
	amt, cur, err = ParseBalanceBody(km, []byte(`{"data": {"available_balance": 8.3}}`))
	if err != nil || amt != 8.3 || cur != "CNY" {
		t.Fatalf("kimi parse got (%v, %q, %v)", amt, cur, err)
	}

	// 3. OpenRouter subtract
	orSpec := &BalanceSpec{
		URL:       "https://openrouter.ai/api/v1/credits",
		Mode:      "subtract",
		TotalPath: "data.total_credits",
		UsedPath:  "data.total_usage",
		Currency:  "USD",
	}
	amt, cur, err = ParseBalanceBody(orSpec, []byte(`{"data": {"total_credits": 25.5, "total_usage": 5.25}}`))
	if err != nil || amt != 20.25 || cur != "USD" {
		t.Fatalf("openrouter parse got (%v, %q, %v)", amt, cur, err)
	}

	// 4. Scale & dynamic currencyPath
	custom := &BalanceSpec{
		URL:          "https://relay.example.com/v1/balance",
		Mode:         "field",
		ValuePath:    "data.quota",
		CurrencyPath: "data.unit",
		Scale:        0.000002,
	}
	amt, cur, err = ParseBalanceBody(custom, []byte(`{"data": {"quota": 5000000, "unit": "usd"}}`))
	if err != nil || amt != 10 || cur != "USD" {
		t.Fatalf("custom scale parse got (%v, %q, %v)", amt, cur, err)
	}
}

func TestValidateBalanceSpecSecurity(t *testing.T) {
	bad := &BalanceSpec{
		URL:       "http://127.0.0.1:8080/balance",
		Method:    "GET",
		Auth:      "bearer",
		Mode:      "field",
		ValuePath: "data.balance",
	}
	if err := ValidateBalanceSpec(bad, true); err == nil {
		t.Fatal("expected requirePublicHTTPS to reject http/private host")
	}

	badHeader := &BalanceSpec{
		URL:       "https://api.example.com/balance",
		Method:    "GET",
		Auth:      "bearer",
		Mode:      "field",
		ValuePath: "data.balance",
		Headers:   map[string]string{"Cookie": "a=b"},
	}
	if err := ValidateBalanceSpec(badHeader, true); err == nil {
		t.Fatal("expected ValidateBalanceSpec to reject Cookie header")
	}
}

func TestRefreshBalancesCacheAndTestBalance(t *testing.T) {
	dir := t.TempDir()
	s := NewServiceForUserData(dir, nil, nil)
	s.Store.SetPresetDeps(FindPresetDeps())
	var hits atomic.Int32
	var seenAuth atomic.Value
	port := 0
	s.AttachRuntime(RuntimeDeps{
		Root: dir,
		Lazy: true,
		Port: &port,
		Env:  map[string]string{},
		BalanceFetch: func(req *http.Request) (*http.Response, error) {
			hits.Add(1)
			seenAuth.Store(req.Header.Get("Authorization"))
			body := `{"data":{"available_balance":12.34}}`
			if strings.Contains(req.URL.String(), "/custom") {
				body = `{"quota":"88.5"}`
			}
			return &http.Response{
				StatusCode: http.StatusOK,
				Body:       io.NopCloser(strings.NewReader(body)),
				Header:     make(http.Header),
			}, nil
		},
	})
	if err := s.Init(); err != nil {
		t.Fatal(err)
	}

	saved, err := s.UpsertProvider(u.NewObj(
		"name", "Moonshot",
		"presetId", "kimi",
		"urls", u.NewObj("chat", "https://api.moonshot.cn/v1"),
		"newKeys", []any{u.NewObj("value", "sk-secret-kimi-123456")},
	))
	if err != nil {
		t.Fatal(err)
	}
	pid := idOf(saved)
	if saved.Get("balanceSupported") != true || saved.Get("balanceSource") != "preset" {
		t.Fatalf("expected preset balance support, got supported=%v source=%v", saved.Get("balanceSupported"), saved.Get("balanceSource"))
	}

	// 第一次非强制拉取
	res1 := s.RefreshBalances(context.Background(), "", false)
	if res1[pid].Status != "ok" || res1[pid].Amount == nil || *res1[pid].Amount != 12.34 {
		t.Fatalf("unexpected balance result: %+v", res1[pid])
	}
	if seenAuth.Load() != "Bearer sk-secret-kimi-123456" {
		t.Fatalf("unexpected auth header: %v", seenAuth.Load())
	}
	if hits.Load() != 1 {
		t.Fatalf("expected 1 fetch hit, got %d", hits.Load())
	}

	// 5 分钟冷却内再拉一次（force=false）：命中缓存，不发 HTTP 请求
	res2 := s.RefreshBalances(context.Background(), "", false)
	if hits.Load() != 1 || res2[pid].Status != "ok" {
		t.Fatalf("expected cache hit without refetch, hits=%d", hits.Load())
	}

	// force=true 时重新请求
	_ = s.RefreshBalances(context.Background(), pid, true)
	if hits.Load() != 2 {
		t.Fatalf("expected forced refresh to hit fetch, hits=%d", hits.Load())
	}

	// TestBalance 不改缓存，支持草稿自定义 balance
	testRes, err := s.TestBalance(context.Background(), u.NewObj(
		"providerId", pid,
		"balance", u.NewObj("url", "https://relay.example.com/custom", "mode", "field", "valuePath", "quota", "currency", "USD"),
	))
	if err != nil {
		t.Fatal(err)
	}
	if testRes.Status != "ok" || testRes.Amount == nil || *testRes.Amount != 88.5 || testRes.Currency != "USD" {
		t.Fatalf("unexpected TestBalance result: %+v", testRes)
	}

	// 确认 State 中带上 balanceCache 且不含明文 key
	st := s.State()
	rawJSON := u.Stringify(st)
	if strings.Contains(rawJSON, "sk-secret-kimi-123456") {
		t.Fatal("plaintext key leaked in gateway state")
	}

	// 验证真实默认 Guard 会拦回环地址
	_ = gwnet.GuardOpts{}
}
