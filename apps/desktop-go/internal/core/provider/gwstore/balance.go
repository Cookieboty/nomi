package gwstore

// balance.go：三方供应商声明式余额查询规范、JSON 路径解析、5 分钟缓存与 singleflight 拉取。

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"math"
	"net/http"
	"strconv"
	"strings"
	"sync"
	"time"

	"github.com/Cookieboty/nomi-ai/apps/desktop-go/internal/ai/providers"
	"github.com/Cookieboty/nomi-ai/apps/desktop-go/internal/gateway/config"
	gwnet "github.com/Cookieboty/nomi-ai/apps/desktop-go/internal/gateway/net"
	"github.com/Cookieboty/nomi-ai/apps/desktop-go/internal/gateway/server"
	u "github.com/Cookieboty/nomi-ai/apps/desktop-go/internal/jsutil"
)

const (
	BalanceCacheTTL      = 5 * time.Minute
	balanceFetchTimeout  = 10 * time.Second
	balanceMaxBodyBytes  = 512 << 10
	balanceMaxErrorChars = 240
)

var forbiddenBalanceHeaders = map[string]bool{
	"authorization":       true,
	"proxy-authorization": true,
	"x-api-key":           true,
	"api-key":             true,
	"x-goog-api-key":      true,
	"host":                true,
	"content-length":      true,
	"transfer-encoding":   true,
	"cookie":              true,
	"set-cookie":          true,
	"connection":          true,
}

// BalanceSpec 描述一个供应商如何通过 HTTP 接口查询并提取账户余额。
type BalanceSpec struct {
	URL          string            `json:"url"`
	Method       string            `json:"method,omitempty"`
	Auth         string            `json:"auth,omitempty"`
	AuthHeader   string            `json:"authHeader,omitempty"`
	Headers      map[string]string `json:"headers,omitempty"`
	Mode         string            `json:"mode,omitempty"`
	ValuePath    string            `json:"valuePath,omitempty"`
	TotalPath    string            `json:"totalPath,omitempty"`
	UsedPath     string            `json:"usedPath,omitempty"`
	Currency     string            `json:"currency,omitempty"`
	CurrencyPath string            `json:"currencyPath,omitempty"`
	Scale        float64           `json:"scale,omitempty"`
}

// BalanceResult 为前端消费的余额查询结果（只包含脱敏摘要与状态，不含任何 Key）。
type BalanceResult struct {
	ProviderID string   `json:"providerId"`
	Status     string   `json:"status"` // "ok" | "unsupported" | "no_key" | "error"
	Amount     *float64 `json:"amount,omitempty"`
	Currency   string   `json:"currency,omitempty"`
	CheckedAt  int64    `json:"checkedAt"`
	Error      string   `json:"error,omitempty"`
}

// Obj 转为有序 JS 对象（用于写入 store.json 与视图）。
func (s *BalanceSpec) Obj() *u.Obj {
	if s == nil {
		return nil
	}
	o := u.NewObj("url", s.URL)
	if s.Method != "" && s.Method != "GET" {
		o.Set("method", s.Method)
	}
	if s.Auth != "" && s.Auth != "bearer" {
		o.Set("auth", s.Auth)
	}
	if s.AuthHeader != "" {
		o.Set("authHeader", s.AuthHeader)
	}
	if len(s.Headers) > 0 {
		hs := u.NewObj()
		for k, v := range s.Headers {
			hs.Set(k, v)
		}
		o.Set("headers", hs)
	}
	if s.Mode != "" && s.Mode != "field" {
		o.Set("mode", s.Mode)
	}
	if s.ValuePath != "" {
		o.Set("valuePath", s.ValuePath)
	}
	if s.TotalPath != "" {
		o.Set("totalPath", s.TotalPath)
	}
	if s.UsedPath != "" {
		o.Set("usedPath", s.UsedPath)
	}
	if s.Currency != "" {
		o.Set("currency", s.Currency)
	}
	if s.CurrencyPath != "" {
		o.Set("currencyPath", s.CurrencyPath)
	}
	if s.Scale != 0 && s.Scale != 1 {
		o.Set("scale", s.Scale)
	}
	return o
}

// Obj 转为有序 JS 对象（用于注入 ProviderView.balanceCache）。
func (r BalanceResult) Obj() *u.Obj {
	o := u.NewObj("providerId", r.ProviderID, "status", r.Status, "checkedAt", float64(r.CheckedAt))
	if r.Amount != nil {
		o.Set("amount", *r.Amount)
	}
	if r.Currency != "" {
		o.Set("currency", r.Currency)
	}
	if r.Error != "" {
		o.Set("error", r.Error)
	}
	return o
}

type balanceFlight struct {
	done chan struct{}
	res  BalanceResult
}

// ParseBalanceSpec 将原始 map / *u.Obj / BalanceSpec 解析为规范化后的 BalanceSpec。
func ParseBalanceSpec(raw any) (*BalanceSpec, bool) {
	if raw == nil || raw == u.Undefined {
		return nil, false
	}
	if sp, ok := raw.(*BalanceSpec); ok {
		if sp == nil || strings.TrimSpace(sp.URL) == "" {
			return nil, false
		}
		cp := *sp
		return normalizeBalanceSpec(&cp), true
	}
	var obj *u.Obj
	switch t := raw.(type) {
	case *u.Obj:
		obj = t
	case map[string]any:
		obj = u.NewObj()
		for k, v := range t {
			obj.Set(k, v)
		}
	default:
		b, err := json.Marshal(raw)
		if err != nil {
			return nil, false
		}
		v, perr := u.Parse(b)
		if perr != nil {
			return nil, false
		}
		obj, _ = v.(*u.Obj)
	}
	if obj == nil || obj.Len() == 0 {
		return nil, false
	}
	urlStr, _ := strOf(obj.Get("url"))
	urlStr = strings.TrimSpace(urlStr)
	if urlStr == "" {
		return nil, false
	}
	sp := &BalanceSpec{URL: urlStr}
	if m, ok := strOf(obj.Get("method")); ok {
		sp.Method = strings.ToUpper(strings.TrimSpace(m))
	}
	if a, ok := strOf(obj.Get("auth")); ok {
		sp.Auth = strings.ToLower(strings.TrimSpace(a))
	}
	if ah, ok := strOf(obj.Get("authHeader")); ok {
		sp.AuthHeader = strings.TrimSpace(ah)
	}
	if hs := asObj(obj.Get("headers")); hs != nil && hs.Len() > 0 {
		sp.Headers = map[string]string{}
		for _, k := range hs.Keys() {
			if val, ok := strOf(hs.Get(k)); ok {
				sp.Headers[strings.TrimSpace(k)] = val
			}
		}
	}
	if md, ok := strOf(obj.Get("mode")); ok {
		sp.Mode = strings.ToLower(strings.TrimSpace(md))
	}
	if vp, ok := strOf(obj.Get("valuePath")); ok {
		sp.ValuePath = strings.TrimSpace(vp)
	}
	if tp, ok := strOf(obj.Get("totalPath")); ok {
		sp.TotalPath = strings.TrimSpace(tp)
	}
	if up, ok := strOf(obj.Get("usedPath")); ok {
		sp.UsedPath = strings.TrimSpace(up)
	}
	if cur, ok := strOf(obj.Get("currency")); ok {
		sp.Currency = strings.ToUpper(strings.TrimSpace(cur))
	}
	if cp, ok := strOf(obj.Get("currencyPath")); ok {
		sp.CurrencyPath = strings.TrimSpace(cp)
	}
	if sc, ok := obj.Get("scale").(float64); ok && !math.IsNaN(sc) && !math.IsInf(sc, 0) {
		sp.Scale = sc
	}
	return normalizeBalanceSpec(sp), true
}

func normalizeBalanceSpec(sp *BalanceSpec) *BalanceSpec {
	sp.URL = strings.TrimSpace(sp.URL)
	sp.Method = strings.ToUpper(strings.TrimSpace(sp.Method))
	if sp.Method == "" {
		sp.Method = http.MethodGet
	}
	sp.Auth = strings.ToLower(strings.TrimSpace(sp.Auth))
	if sp.Auth == "" {
		sp.Auth = "bearer"
	}
	sp.AuthHeader = strings.TrimSpace(sp.AuthHeader)
	sp.Mode = strings.ToLower(strings.TrimSpace(sp.Mode))
	if sp.Mode == "" {
		sp.Mode = "field"
	}
	sp.ValuePath = strings.TrimSpace(sp.ValuePath)
	sp.TotalPath = strings.TrimSpace(sp.TotalPath)
	sp.UsedPath = strings.TrimSpace(sp.UsedPath)
	sp.Currency = strings.ToUpper(strings.TrimSpace(sp.Currency))
	sp.CurrencyPath = strings.TrimSpace(sp.CurrencyPath)
	if sp.Scale == 0 {
		sp.Scale = 1
	}
	return sp
}

// ValidateBalanceSpec 校验 BalanceSpec 合法性；requirePublicHTTPS 为 true 时只允许公网 https://。
func ValidateBalanceSpec(sp *BalanceSpec, requirePublicHTTPS bool) error {
	if sp == nil {
		return errors.New("balance: empty spec")
	}
	pu, err := gwnet.ParseURL(sp.URL)
	if err != nil || pu == nil || pu.Hostname() == "" {
		return fmt.Errorf("balance.url: invalid URL %q", sp.URL)
	}
	if pu.User != nil {
		return errors.New("balance.url: URL credentials are not allowed")
	}
	if requirePublicHTTPS {
		if pu.Scheme != "https" {
			return errors.New("balance.url: only https:// URLs are allowed")
		}
		host := pu.Hostname()
		if strings.Contains(host, ":") {
			host = "[" + host + "]"
		}
		if gwnet.IsPrivateHost(host) || !strings.Contains(host, ".") {
			return fmt.Errorf("balance.url: local or private host %q is not allowed", pu.Hostname())
		}
	} else if pu.Scheme != "http" && pu.Scheme != "https" {
		return errors.New("balance.url: only http / https URLs are allowed")
	}

	switch sp.Method {
	case http.MethodGet, http.MethodPost:
	default:
		return fmt.Errorf("balance.method: unsupported %q", sp.Method)
	}

	switch sp.Auth {
	case "bearer", "x-api-key":
	case "header":
		san := config.SanitizeHeaderName(sp.AuthHeader)
		if san == "" {
			return errors.New("balance.authHeader: valid header name is required when auth=header")
		}
		low := strings.ToLower(san)
		if low == "host" || low == "cookie" || low == "set-cookie" || low == "content-length" || low == "transfer-encoding" || low == "connection" {
			return fmt.Errorf("balance.authHeader: header %q is forbidden", sp.AuthHeader)
		}
	default:
		return fmt.Errorf("balance.auth: unsupported %q", sp.Auth)
	}

	for k := range sp.Headers {
		san := config.SanitizeHeaderName(k)
		if san == "" {
			return fmt.Errorf("balance.headers: invalid header %q", k)
		}
		if forbiddenBalanceHeaders[strings.ToLower(san)] {
			return fmt.Errorf("balance.headers: header %q is forbidden", k)
		}
	}

	if math.IsNaN(sp.Scale) || math.IsInf(sp.Scale, 0) || sp.Scale <= 0 {
		return errors.New("balance.scale: must be a positive finite number")
	}

	switch sp.Mode {
	case "field":
		if sp.ValuePath == "" {
			return errors.New("balance.valuePath: required when mode=field")
		}
	case "subtract":
		if sp.TotalPath == "" || sp.UsedPath == "" {
			return errors.New("balance.totalPath and balance.usedPath: required when mode=subtract")
		}
	case "deepseek":
	default:
		return fmt.Errorf("balance.mode: unsupported %q", sp.Mode)
	}
	return nil
}

// ParseBalanceBody 按 spec 解析上游 JSON 响应体中的余额金额与币种。
func ParseBalanceBody(sp *BalanceSpec, body []byte) (float64, string, error) {
	if sp == nil {
		return 0, "", errors.New("balance spec is nil")
	}
	var root any
	if err := json.Unmarshal(body, &root); err != nil {
		return 0, "", fmt.Errorf("invalid JSON response: %w", err)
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

func (s *Service) resolveBalanceSpec(p *u.Obj) (*BalanceSpec, string) {
	if p == nil {
		return nil, ""
	}
	if raw := p.Get("balance"); raw != nil && raw != u.Undefined {
		if sp, ok := ParseBalanceSpec(raw); ok && ValidateBalanceSpec(sp, false) == nil {
			return sp, "custom"
		}
	}
	pid, _ := p.Get("presetId").(string)
	if pid == "" {
		if id, _ := p.Get("id").(string); strings.HasPrefix(id, "env-") {
			pid = strings.TrimPrefix(id, "env-")
		}
	}
	if pid != "" {
		var rawPreset any
		if s.Store.preset.Balance != nil {
			rawPreset = s.Store.preset.Balance(pid)
		} else if pr := providers.FindPreset(pid); pr != nil {
			rawPreset = pr.Get("balance")
		}
		if sp, ok := ParseBalanceSpec(rawPreset); ok && ValidateBalanceSpec(sp, false) == nil {
			return sp, "preset"
		}
	}
	return nil, ""
}

func (s *Service) firstUsableKey(p *u.Obj, view *Store) string {
	if p == nil {
		return ""
	}
	if p.Get("source") == "env" {
		id, _ := p.Get("id").(string)
		for _, ep := range s.envList() {
			if "env-"+ep.ID == id && ep.Key != "" {
				return ep.Key
			}
		}
		return ""
	}
	for _, kr := range arr(p.Get("keys")) {
		k := asObj(kr)
		if k == nil || !u.Truthy(k.Get("enabled")) {
			continue
		}
		if v, ok := view.Decrypt(k.Get("enc"), k.Get("encryption")); ok && v != "" {
			return v
		}
	}
	return ""
}

func (s *Service) clearBalanceCache(id string) {
	if s.rt == nil || id == "" {
		return
	}
	s.rt.balanceMu.Lock()
	delete(s.rt.balances, id)
	s.rt.balanceMu.Unlock()
}

func (s *Service) balanceCacheOf(id string) (BalanceResult, bool) {
	if s.rt == nil || id == "" {
		return BalanceResult{}, false
	}
	s.rt.balanceMu.Lock()
	defer s.rt.balanceMu.Unlock()
	r, ok := s.rt.balances[id]
	return r, ok
}

func (s *Service) balanceFetchFn() gwnet.UpstreamFetch {
	if s.rt != nil && s.rt.d.BalanceFetch != nil {
		return s.rt.d.BalanceFetch
	}
	getGuard := func() gwnet.GuardOpts {
		var hosts []string
		for _, h := range arr(s.Store.View().Snapshot().Get("allowedPrivateHosts")) {
			if hs, ok := h.(string); ok && hs != "" {
				hosts = append(hosts, hs)
			}
		}
		selfPort := 0
		if s.rt != nil && s.rt.proc != nil {
			if st := s.rt.proc.GetStatus(); st.State == "running" {
				selfPort = st.Port
			}
		}
		return gwnet.GuardOpts{AllowedPrivateHosts: hosts, SelfPort: selfPort}
	}
	if s.rt == nil {
		fetch, closeIdle := gwnet.CreateUpstreamFetchWithClose(gwnet.FetchOptions{GetGuard: getGuard})
		return func(req *http.Request) (*http.Response, error) {
			defer closeIdle()
			return fetch(req)
		}
	}
	s.rt.balanceMu.Lock()
	defer s.rt.balanceMu.Unlock()
	if s.rt.balanceFetch == nil {
		s.rt.balanceFetch, s.rt.balanceCloseIdle = gwnet.CreateUpstreamFetchWithClose(gwnet.FetchOptions{GetGuard: getGuard})
	}
	return s.rt.balanceFetch
}

func redactBalanceError(msg string, secrets []string) string {
	clean := server.RedactText(strings.TrimSpace(msg), secrets)
	if u.UTF16Len(clean) > balanceMaxErrorChars {
		return u.UTF16Slice0(clean, balanceMaxErrorChars) + "…"
	}
	return clean
}

func (s *Service) fetchBalance(ctx context.Context, providerID string, sp *BalanceSpec, key string, extraHeaders map[string]string) BalanceResult {
	nowMs := int64(Now())
	if sp == nil {
		return BalanceResult{ProviderID: providerID, Status: "unsupported", CheckedAt: nowMs}
	}
	if err := ValidateBalanceSpec(sp, false); err != nil {
		return BalanceResult{ProviderID: providerID, Status: "error", CheckedAt: nowMs, Error: err.Error()}
	}
	if key == "" {
		return BalanceResult{ProviderID: providerID, Status: "no_key", CheckedAt: nowMs}
	}

	reqCtx, cancel := context.WithTimeout(ctx, balanceFetchTimeout)
	defer cancel()

	method := sp.Method
	if method == "" {
		method = http.MethodGet
	}
	req, err := http.NewRequestWithContext(reqCtx, method, sp.URL, nil)
	if err != nil {
		return BalanceResult{ProviderID: providerID, Status: "error", CheckedAt: nowMs, Error: redactBalanceError(err.Error(), []string{key})}
	}
	req.Header.Set("Accept", "application/json")
	for k, v := range extraHeaders {
		if san := config.SanitizeHeaderName(k); san != "" && !forbiddenBalanceHeaders[strings.ToLower(san)] {
			req.Header.Set(san, v)
		}
	}
	for k, v := range sp.Headers {
		if san := config.SanitizeHeaderName(k); san != "" && !forbiddenBalanceHeaders[strings.ToLower(san)] {
			req.Header.Set(san, v)
		}
	}
	switch sp.Auth {
	case "", "bearer":
		req.Header.Set("Authorization", "Bearer "+key)
	case "x-api-key":
		req.Header.Set("x-api-key", key)
	case "header":
		if san := config.SanitizeHeaderName(sp.AuthHeader); san != "" {
			req.Header.Set(san, key)
		}
	}

	resp, err := s.balanceFetchFn()(req)
	if err != nil {
		return BalanceResult{
			ProviderID: providerID,
			Status:     "error",
			CheckedAt:  int64(Now()),
			Error:      redactBalanceError(err.Error(), []string{key}),
		}
	}
	defer resp.Body.Close()
	body, err := io.ReadAll(io.LimitReader(resp.Body, balanceMaxBodyBytes+1))
	if err != nil {
		return BalanceResult{
			ProviderID: providerID,
			Status:     "error",
			CheckedAt:  int64(Now()),
			Error:      redactBalanceError(err.Error(), []string{key}),
		}
	}
	if len(body) > balanceMaxBodyBytes {
		return BalanceResult{
			ProviderID: providerID,
			Status:     "error",
			CheckedAt:  int64(Now()),
			Error:      "balance response too large",
		}
	}
	if resp.StatusCode < 200 || resp.StatusCode >= 300 {
		return BalanceResult{
			ProviderID: providerID,
			Status:     "error",
			CheckedAt:  int64(Now()),
			Error:      redactBalanceError(fmt.Sprintf("HTTP %d", resp.StatusCode), []string{key}),
		}
	}
	amount, cur, err := ParseBalanceBody(sp, body)
	if err != nil {
		return BalanceResult{
			ProviderID: providerID,
			Status:     "error",
			CheckedAt:  int64(Now()),
			Error:      redactBalanceError(err.Error(), []string{key}),
		}
	}
	return BalanceResult{
		ProviderID: providerID,
		Status:     "ok",
		Amount:     &amount,
		Currency:   cur,
		CheckedAt:  int64(Now()),
	}
}

func providerHeadersOf(p *u.Obj) map[string]string {
	if p == nil {
		return nil
	}
	hs := asObj(p.Get("headers"))
	if hs == nil || hs.Len() == 0 {
		return nil
	}
	out := map[string]string{}
	for _, k := range hs.Keys() {
		if v, ok := strOf(hs.Get(k)); ok {
			out[k] = v
		}
	}
	return out
}

// RefreshBalances 拉取指定或全部已启用且支持余额查询的供应商余额（带 5 分钟缓存冷却与 singleflight）。
func (s *Service) RefreshBalances(ctx context.Context, providerID string, force bool) map[string]BalanceResult {
	view := s.Store.View()
	type target struct {
		id      string
		spec    *BalanceSpec
		key     string
		headers map[string]string
	}
	var targets []target
	candidates := []*u.Obj{}
	for _, raw := range view.Providers() {
		if p := asObj(raw); p != nil {
			candidates = append(candidates, p)
		}
	}
	for _, ep := range s.envViews() {
		candidates = append(candidates, ep)
	}
	for _, p := range candidates {
		id := idOf(p)
		if providerID != "" && id != providerID {
			continue
		}
		if providerID == "" && !u.Truthy(p.Get("enabled")) {
			continue
		}
		sp, _ := s.resolveBalanceSpec(p)
		if sp == nil {
			if providerID != "" {
				targets = append(targets, target{id: id, spec: nil})
			}
			continue
		}
		targets = append(targets, target{
			id:      id,
			spec:    sp,
			key:     s.firstUsableKey(p, view),
			headers: providerHeadersOf(p),
		})
	}

	results := make(map[string]BalanceResult, len(targets))
	var resMu sync.Mutex
	var wg sync.WaitGroup
	nowMs := int64(Now())
	ttlMs := BalanceCacheTTL.Milliseconds()

	for _, tg := range targets {
		tg := tg
		if tg.spec == nil {
			resMu.Lock()
			results[tg.id] = BalanceResult{ProviderID: tg.id, Status: "unsupported", CheckedAt: nowMs}
			resMu.Unlock()
			continue
		}
		wg.Add(1)
		go func() {
			defer wg.Done()
			res := s.refreshOneBalance(ctx, tg.id, tg.spec, tg.key, tg.headers, force, nowMs, ttlMs)
			resMu.Lock()
			results[tg.id] = res
			resMu.Unlock()
		}()
	}
	wg.Wait()
	if len(targets) > 0 {
		s.changed()
	}
	return results
}

func (s *Service) refreshOneBalance(ctx context.Context, id string, sp *BalanceSpec, key string, headers map[string]string, force bool, nowMs, ttlMs int64) BalanceResult {
	s.rt.balanceMu.Lock()
	if !force {
		if cached, ok := s.rt.balances[id]; ok && nowMs-cached.CheckedAt < ttlMs {
			s.rt.balanceMu.Unlock()
			return cached
		}
	}
	if fl, ok := s.rt.balanceInflight[id]; ok {
		s.rt.balanceMu.Unlock()
		<-fl.done
		return fl.res
	}
	fl := &balanceFlight{done: make(chan struct{})}
	s.rt.balanceInflight[id] = fl
	s.rt.balanceMu.Unlock()

	res := s.fetchBalance(ctx, id, sp, key, headers)

	s.rt.balanceMu.Lock()
	s.rt.balances[id] = res
	fl.res = res
	delete(s.rt.balanceInflight, id)
	close(fl.done)
	s.rt.balanceMu.Unlock()
	return res
}

// TestBalance 使用编辑弹窗里的草稿参数（或回退到已保存配置）即时测试余额接口，不写入缓存。
func (s *Service) TestBalance(ctx context.Context, input *u.Obj) (BalanceResult, error) {
	if input == nil {
		return BalanceResult{}, trErr("electron.common.provider-not-found")
	}
	id, _ := strOf(input.Get("providerId"))
	view := s.Store.View()
	var saved *u.Obj
	if id != "" {
		for _, raw := range view.Providers() {
			if p := asObj(raw); p != nil && idOf(p) == id {
				saved = p
				break
			}
		}
	}

	var sp *BalanceSpec
	if raw := input.Get("balance"); raw != nil && raw != u.Undefined {
		parsed, ok := ParseBalanceSpec(raw)
		if !ok {
			return BalanceResult{ProviderID: id, Status: "error", CheckedAt: int64(Now()), Error: "invalid balance spec"}, nil
		}
		if err := ValidateBalanceSpec(parsed, false); err != nil {
			return BalanceResult{ProviderID: id, Status: "error", CheckedAt: int64(Now()), Error: err.Error()}, nil
		}
		sp = parsed
	} else {
		probeObj := u.NewObj()
		if saved != nil {
			probeObj = saved.Clone()
		}
		if pid, ok := strOf(input.Get("presetId")); ok && pid != "" {
			probeObj.Set("presetId", pid)
		}
		sp, _ = s.resolveBalanceSpec(probeObj)
	}
	if sp == nil {
		return BalanceResult{ProviderID: id, Status: "unsupported", CheckedAt: int64(Now())}, nil
	}

	key := ""
	for _, kr := range arr(input.Get("keys")) {
		if ks, ok := strOf(kr); ok && strings.TrimSpace(ks) != "" {
			key = strings.TrimSpace(ks)
			break
		}
	}
	if key == "" && saved != nil {
		savedIDs := arr(input.Get("savedKeyIds"))
		for _, kr := range arr(saved.Get("keys")) {
			k := asObj(kr)
			if k == nil {
				continue
			}
			if len(savedIDs) > 0 {
				if !containsAny(savedIDs, k.Get("id")) {
					continue
				}
			} else if !u.Truthy(k.Get("enabled")) {
				continue
			}
			if v, ok := view.Decrypt(k.Get("enc"), k.Get("encryption")); ok && v != "" {
				key = v
				break
			}
		}
	}
	if key == "" && saved != nil {
		key = s.firstUsableKey(saved, view)
	}

	headers := providerHeadersOf(saved)
	if ih := asObj(input.Get("headers")); ih != nil {
		if headers == nil {
			headers = map[string]string{}
		}
		for _, k := range ih.Keys() {
			if v, ok := strOf(ih.Get(k)); ok {
				headers[k] = v
			}
		}
	}
	return s.fetchBalance(ctx, id, sp, key, headers), nil
}

func (s *Service) attachProviderBalanceView(view, provider *u.Obj) {
	if _, src := s.resolveBalanceSpec(provider); src != "" {
		view.Set("balanceSupported", true)
		view.Set("balanceSource", src)
	} else {
		view.Set("balanceSupported", false)
	}
	if cached, ok := s.balanceCacheOf(idOf(provider)); ok {
		view.Set("balanceCache", cached.Obj())
	}
}

func (s *Service) todayRequestsCount() float64 {
	if s.rt.d.TodayRequests != nil {
		return float64(s.rt.d.TodayRequests())
	}
	return 0
}

func (s *Service) applyInputBalance(p, input *u.Obj, id string) error {
	if input.Has("balance") {
		rawBal := input.Get("balance")
		if rawBal == nil || rawBal == u.Undefined {
			p.Delete("balance")
		} else if sp, ok := ParseBalanceSpec(rawBal); ok {
			if berr := ValidateBalanceSpec(sp, false); berr != nil {
				return berr
			}
			p.Set("balance", sp.Obj())
		} else {
			p.Delete("balance")
		}
	}
	s.clearBalanceCache(id)
	return nil
}
