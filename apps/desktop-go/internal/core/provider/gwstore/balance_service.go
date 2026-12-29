package gwstore

// balance_service.go：供应商余额 5 分钟缓存、singleflight 合并拉取与视图挂载。

import (
	"context"
	"fmt"
	"io"
	"net/http"
	"strings"
	"sync"

	"github.com/Cookieboty/nomi-ai/apps/desktop-go/internal/ai/providers"
	"github.com/Cookieboty/nomi-ai/apps/desktop-go/internal/gateway/config"
	gwnet "github.com/Cookieboty/nomi-ai/apps/desktop-go/internal/gateway/net"
	"github.com/Cookieboty/nomi-ai/apps/desktop-go/internal/gateway/server"
	u "github.com/Cookieboty/nomi-ai/apps/desktop-go/internal/jsutil"
)

type balanceFlight struct {
	done chan struct{}
	res  BalanceResult
}

func normalizeBoundHost(raw string) string {
	h := strings.ToLower(strings.TrimSpace(raw))
	h = strings.TrimPrefix(strings.TrimSuffix(h, "]"), "[")
	return h
}

func providerBoundHosts(p *u.Obj) []string {
	if p == nil {
		return nil
	}
	raw := arr(p.Get("boundHosts"))
	if len(raw) == 0 {
		return nil
	}
	out := make([]string, 0, len(raw))
	for _, item := range raw {
		if h, ok := strOf(item); ok {
			if nh := normalizeBoundHost(h); nh != "" {
				out = append(out, nh)
			}
		}
	}
	return out
}

func (s *Service) allowedPrivateHostsList() []string {
	var hosts []string
	for _, h := range arr(s.Store.View().Snapshot().Get("allowedPrivateHosts")) {
		if hs, ok := h.(string); ok && hs != "" {
			hosts = append(hosts, hs)
		}
	}
	return hosts
}

func isLoopbackBalanceHost(host string) bool {
	h := normalizeBoundHost(host)
	return h == "localhost" || h == "127.0.0.1" || h == "::1"
}

func validateBalanceTarget(rawURL string, boundHosts []string, allowedPrivateHosts []string) error {
	pu, err := gwnet.ParseURL(rawURL)
	if err != nil || pu == nil || pu.Hostname() == "" {
		return fmt.Errorf("balance.url: invalid URL %q", rawURL)
	}
	if pu.User != nil {
		return fmt.Errorf("balance.url: URL credentials are not allowed")
	}
	host := normalizeBoundHost(pu.Hostname())
	guardHost := host
	if strings.Contains(guardHost, ":") {
		guardHost = "[" + guardHost + "]"
	}
	allowedPriv := false
	for _, ah := range allowedPrivateHosts {
		if normalizeBoundHost(ah) == host {
			allowedPriv = true
			break
		}
	}
	if pu.Scheme != "https" {
		if pu.Scheme != "http" || (!isLoopbackBalanceHost(host) && !allowedPriv) {
			return fmt.Errorf("balance.url: https:// required for %q", host)
		}
	}
	if gwnet.IsPrivateHost(guardHost) && !isLoopbackBalanceHost(host) && !allowedPriv {
		return fmt.Errorf("balance.url: private host %q is not allowed", host)
	}
	if len(boundHosts) > 0 {
		matched := false
		for _, bh := range boundHosts {
			if normalizeBoundHost(bh) == host {
				matched = true
				break
			}
		}
		if !matched {
			return fmt.Errorf("balance.url: host %q does not match provider boundHosts", host)
		}
	}
	return nil
}

func (s *Service) resolveBalanceSpec(p *u.Obj) (*BalanceSpec, string) {
	if p == nil {
		return nil, ""
	}
	boundHosts := providerBoundHosts(p)
	allowedPriv := s.allowedPrivateHostsList()
	if raw := p.Get("balance"); raw != nil && raw != u.Undefined {
		if sp, ok := ParseBalanceSpec(raw); ok && ValidateBalanceSpec(sp, false) == nil &&
			validateBalanceTarget(sp.URL, boundHosts, allowedPriv) == nil {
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
		if sp, ok := ParseBalanceSpec(rawPreset); ok && ValidateBalanceSpec(sp, false) == nil &&
			validateBalanceTarget(sp.URL, boundHosts, allowedPriv) == nil {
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

func (s *Service) fetchBalance(ctx context.Context, providerID string, sp *BalanceSpec, key string, extraHeaders map[string]string, boundHosts []string) BalanceResult {
	nowMs := int64(Now())
	if sp == nil {
		return BalanceResult{ProviderID: providerID, Status: "unsupported", CheckedAt: nowMs}
	}
	if err := ValidateBalanceSpec(sp, false); err != nil {
		return BalanceResult{ProviderID: providerID, Status: "error", CheckedAt: nowMs, Error: err.Error()}
	}
	if err := validateBalanceTarget(sp.URL, boundHosts, s.allowedPrivateHostsList()); err != nil {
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
	parsed, err := ParseBalanceResponse(sp, body)
	if err != nil {
		return BalanceResult{
			ProviderID: providerID,
			Status:     "error",
			CheckedAt:  int64(Now()),
			Error:      redactBalanceError(err.Error(), []string{key}),
		}
	}
	parsed.ProviderID = providerID
	parsed.Status = "ok"
	parsed.CheckedAt = int64(Now())
	return parsed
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
		id         string
		spec       *BalanceSpec
		key        string
		headers    map[string]string
		boundHosts []string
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
			id:         id,
			spec:       sp,
			key:        s.firstUsableKey(p, view),
			headers:    providerHeadersOf(p),
			boundHosts: providerBoundHosts(p),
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
			res := s.refreshOneBalance(ctx, tg.id, tg.spec, tg.key, tg.headers, tg.boundHosts, force, nowMs, ttlMs)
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

func (s *Service) refreshOneBalance(ctx context.Context, id string, sp *BalanceSpec, key string, headers map[string]string, boundHosts []string, force bool, nowMs, ttlMs int64) BalanceResult {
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

	res := s.fetchBalance(ctx, id, sp, key, headers, boundHosts)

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

	boundHosts := providerBoundHosts(saved)
	var sp *BalanceSpec
	if raw := input.Get("balance"); raw != nil && raw != u.Undefined {
		parsed, ok := ParseBalanceSpec(raw)
		if !ok {
			return BalanceResult{ProviderID: id, Status: "error", CheckedAt: int64(Now()), Error: "invalid balance spec"}, nil
		}
		if err := ValidateBalanceSpec(parsed, false); err != nil {
			return BalanceResult{ProviderID: id, Status: "error", CheckedAt: int64(Now()), Error: err.Error()}, nil
		}
		if err := validateBalanceTarget(parsed.URL, boundHosts, s.allowedPrivateHostsList()); err != nil {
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
	return s.fetchBalance(ctx, id, sp, key, headers, boundHosts), nil
}

func (s *Service) attachProviderBalanceView(view, provider *u.Obj) {
	sp, src := s.resolveBalanceSpec(provider)
	if src != "" {
		view.Set("balanceSupported", true)
		view.Set("balanceSource", src)
	} else {
		view.Set("balanceSupported", false)
	}
	isCodingPlan := u.Truthy(provider.Get("codingPlan"))
	if !isCodingPlan {
		pid, _ := provider.Get("presetId").(string)
		if pid == "" {
			if id, _ := provider.Get("id").(string); strings.HasPrefix(id, "env-") {
				pid = strings.TrimPrefix(id, "env-")
			}
		}
		if pid != "" {
			if pr := providers.FindPreset(pid); pr != nil && u.Truthy(pr.Get("codingPlan")) {
				isCodingPlan = true
			}
		}
	}
	if !isCodingPlan && sp != nil {
		if sp.Mode == "quota" || len(sp.Windows) > 0 || sp.UsedPercentPath != "" || sp.RemainingPercentPath != "" {
			isCodingPlan = true
		}
	}
	if isCodingPlan {
		view.Set("codingPlan", true)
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
	if input.Has("managedByPlugin") && input.Get("managedByPlugin") != u.Undefined {
		if mp, ok := strOf(input.Get("managedByPlugin")); ok && strings.TrimSpace(mp) != "" {
			p.Set("managedByPlugin", strings.TrimSpace(mp))
		}
	}
	if input.Has("boundHosts") && input.Get("boundHosts") != u.Undefined {
		var bhList []any
		for _, item := range arr(input.Get("boundHosts")) {
			if h, ok := strOf(item); ok {
				if nh := normalizeBoundHost(h); nh != "" {
					bhList = append(bhList, nh)
				}
			}
		}
		if len(bhList) > 0 {
			p.Set("boundHosts", bhList)
		}
	}
	boundHosts := providerBoundHosts(p)
	allowedPriv := s.allowedPrivateHostsList()
	if input.Has("balance") {
		rawBal := input.Get("balance")
		if rawBal == nil || rawBal == u.Undefined {
			p.Delete("balance")
		} else if sp, ok := ParseBalanceSpec(rawBal); ok {
			if berr := ValidateBalanceSpec(sp, false); berr != nil {
				return berr
			}
			if berr := validateBalanceTarget(sp.URL, boundHosts, allowedPriv); berr != nil {
				return berr
			}
			p.Set("balance", sp.Obj())
		} else {
			p.Delete("balance")
		}
	} else if cur := p.Get("balance"); cur != nil && cur != u.Undefined {
		if sp, ok := ParseBalanceSpec(cur); ok {
			if berr := validateBalanceTarget(sp.URL, boundHosts, allowedPriv); berr != nil {
				return berr
			}
		}
	}
	s.clearBalanceCache(id)
	return nil
}
