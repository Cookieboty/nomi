package plugins

import (
	"bytes"
	"context"
	"encoding/base64"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"regexp"
	"slices"
	"strings"
	"time"
)

const (
	maxNetRespBytes        = 2 << 20   // 2 MiB
	maxSecretRespBytes     = 256 << 10 // 256 KiB
	maxUploadPresignBytes  = 25 << 20  // 25 MiB
	maxPresignTicketsCount = 16
	presignTicketTTL       = 5 * time.Minute
	defaultNetTimeoutMs    = 15000
	maxNetTimeoutMs        = 60000
)

var sensitiveJSONKeySet = map[string]bool{
	"plaintext":    true,
	"secret":       true,
	"secretkey":    true,
	"clientsecret": true,
	"apikey":       true,
	"accesstoken":  true,
	"refreshtoken": true,
	"idtoken":      true,
	"sessiontoken": true,
	"privatekey":   true,
	"authorization": true,
}

var (
	sensitiveTokenValueRe = regexp.MustCompile(`(?i)(?:r1-[A-Za-z0-9_-]{10,}|sk-[A-Za-z0-9_-]{14,}|ghp_[A-Za-z0-9]{20,}|github_pat_[A-Za-z0-9_]{20,}|AKIA[0-9A-Z]{16}|Bearer\s+[A-Za-z0-9._~+/=-]{12,})`)
	sensitiveJSONFieldRe  = regexp.MustCompile(`(?i)"(plaintext|access_token|refresh_token|id_token|session_token|api_key|client_secret|secret_key|private_key|secret|authorization)"\s*:\s*"[^"]*"?`)
)

func normalizeSensitiveKeyName(k string) string {
	s := strings.ToLower(strings.TrimSpace(k))
	s = strings.ReplaceAll(s, "_", "")
	s = strings.ReplaceAll(s, "-", "")
	return s
}

func isSensitiveSecretValue(s string) bool {
	if strings.Contains(s, "-----BEGIN ") {
		return true
	}
	return sensitiveTokenValueRe.MatchString(s)
}

func redactSensitiveNetText(s, injectedSecret string) string {
	out := s
	if injectedSecret != "" {
		out = strings.ReplaceAll(out, injectedSecret, "[REDACTED]")
	}
	if strings.Contains(out, "-----BEGIN ") {
		if idx := strings.Index(out, "-----BEGIN "); idx >= 0 {
			out = out[:idx] + "[REDACTED]"
		}
	}
	out = sensitiveJSONFieldRe.ReplaceAllString(out, `"$1":"[REDACTED]"`)
	out = sensitiveTokenValueRe.ReplaceAllString(out, "[REDACTED]")
	return out
}

func redactSensitiveNetJSON(v any, injectedSecret string) any {
	switch cur := v.(type) {
	case map[string]any:
		for k, val := range cur {
			if sensitiveJSONKeySet[normalizeSensitiveKeyName(k)] {
				if _, ok := val.(string); ok {
					cur[k] = "[REDACTED]"
					continue
				}
			}
			cur[k] = redactSensitiveNetJSON(val, injectedSecret)
		}
		return cur
	case []any:
		for i, item := range cur {
			cur[i] = redactSensitiveNetJSON(item, injectedSecret)
		}
		return cur
	case string:
		if injectedSecret != "" && strings.Contains(cur, injectedSecret) {
			cur = strings.ReplaceAll(cur, injectedSecret, "[REDACTED]")
		}
		if isSensitiveSecretValue(cur) {
			return "[REDACTED]"
		}
		return cur
	default:
		return v
	}
}

func (s *Service) issuePresignTicket(pluginID, rawUploadURL string, allowLoopback bool) bool {
	u, err := url.Parse(strings.TrimSpace(rawUploadURL))
	if err != nil || u.Hostname() == "" || u.User != nil {
		return false
	}
	host := normalizeSecretHost(u.Hostname())
	schemeOK := u.Scheme == "https" || (allowLoopback && u.Scheme == "http" && isLoopbackHost(host))
	if !schemeOK || isBlockedMarketplaceHost(host, allowLoopback) {
		return false
	}
	nowMs := time.Now().UnixMilli()
	expMs := nowMs + presignTicketTTL.Milliseconds()
	exact := u.String()

	s.presignMu.Lock()
	defer s.presignMu.Unlock()
	if s.presignTickets == nil {
		s.presignTickets = make(map[string]map[string]int64)
	}
	pm := s.presignTickets[pluginID]
	if pm == nil {
		pm = make(map[string]int64)
		s.presignTickets[pluginID] = pm
	}
	for k, exp := range pm {
		if exp < nowMs {
			delete(pm, k)
		}
	}
	for len(pm) >= maxPresignTicketsCount {
		var oldestKey string
		var oldestExp int64
		for k, exp := range pm {
			if oldestKey == "" || exp < oldestExp {
				oldestKey, oldestExp = k, exp
			}
		}
		if oldestKey == "" {
			break
		}
		delete(pm, oldestKey)
	}
	pm[exact] = expMs
	return true
}

func (s *Service) consumePresignTicket(pluginID, exactURL string) bool {
	nowMs := time.Now().UnixMilli()
	s.presignMu.Lock()
	defer s.presignMu.Unlock()
	pm := s.presignTickets[pluginID]
	if pm == nil {
		return false
	}
	exp, ok := pm[exactURL]
	if !ok {
		return false
	}
	// 一次性票据：无论是否过期都立即销毁
	delete(pm, exactURL)
	if len(pm) == 0 {
		delete(s.presignTickets, pluginID)
	}
	return exp >= nowMs
}

func (s *Service) clearPluginPresignTickets(pluginID string) {
	if s == nil {
		return
	}
	s.presignMu.Lock()
	delete(s.presignTickets, pluginID)
	s.presignMu.Unlock()
}

var blockedNetHeaders = map[string]bool{
	"host":              true,
	"content-length":    true,
	"transfer-encoding": true,
	"connection":        true,
	"cookie":            true,
}

func getJSONPath(root any, dotted string) (any, bool) {
	parts := strings.Split(strings.TrimSpace(dotted), ".")
	cur := root
	for _, p := range parts {
		if p == "" {
			return nil, false
		}
		m, ok := cur.(map[string]any)
		if !ok {
			return nil, false
		}
		next, exists := m[p]
		if !exists {
			return nil, false
		}
		cur = next
	}
	return cur, true
}

func setJSONPath(root any, dotted string, value any) bool {
	parts := strings.Split(strings.TrimSpace(dotted), ".")
	if len(parts) == 0 {
		return false
	}
	cur := root
	for _, p := range parts[:len(parts)-1] {
		m, ok := cur.(map[string]any)
		if !ok {
			return false
		}
		next, exists := m[p]
		if !exists {
			return false
		}
		cur = next
	}
	last, ok := cur.(map[string]any)
	if !ok {
		return false
	}
	if _, exists := last[parts[len(parts)-1]]; !exists {
		return false
	}
	last[parts[len(parts)-1]] = value
	return true
}

func (s *Service) registerNetBridgeMethods(r *BridgeRouter) {
	r.Register(BridgeMethodSpec{
		Method:             "net.request",
		RequiredPermission: "bridge:net.fetch",
		Handler: func(ctx context.Context, call BridgeCallContext, params map[string]any) (any, error) {
			return s.handleNetRequest(ctx, call, params)
		},
	})
	r.Register(BridgeMethodSpec{
		Method:             "secrets.captureFromEndpoint",
		RequiredPermission: "bridge:net.fetch",
		Handler: func(ctx context.Context, call BridgeCallContext, params map[string]any) (any, error) {
			return s.handleSecretCaptureFromEndpoint(ctx, call, params)
		},
	})
	r.Register(BridgeMethodSpec{
		Method: "secrets.deleteSlot",
		Handler: func(_ context.Context, call BridgeCallContext, params map[string]any) (any, error) {
			if !HasGrantedPermission(call.Plugin, "bridge:net.fetch") &&
				!HasGrantedPermission(call.Plugin, "bridge:auth.oauth") &&
				!HasGrantedPermission(call.Plugin, "bridge:providers.connect") {
				return nil, codedBridgeErr("PERMISSION_DENIED", "missing required permission to manage secret slots")
			}
			slot, _ := params["slot"].(string)
			slot = strings.TrimSpace(slot)
			if !isValidSecretSlot(slot) {
				return nil, fmt.Errorf("%w: invalid secret slot", ErrInvalid)
			}
			if err := s.secrets.Delete(call.Plugin.ID, slot); err != nil {
				return nil, err
			}
			return map[string]any{"deleted": true, "slot": slot}, nil
		},
	})
	r.Register(BridgeMethodSpec{
		Method:             "net.uploadPresigned",
		RequiredPermission: "bridge:net.fetch",
		Handler: func(ctx context.Context, call BridgeCallContext, params map[string]any) (any, error) {
			return s.handleNetUploadPresigned(ctx, call, params)
		},
	})
}

func (s *Service) handleNetRequest(ctx context.Context, call BridgeCallContext, params map[string]any) (any, error) {
	if _, hasCapture := params["captureSecret"]; hasCapture && params["captureSecret"] != nil {
		return nil, codedBridgeErr("FORBIDDEN", "secret capture is not permitted on net.request; use secrets.captureFromEndpoint")
	}
	rawURL, _ := params["url"].(string)
	granted := EffectivePermissions(call.Plugin)
	parsedURL, host, err := s.validatePluginPublicURL(rawURL, granted, s.allowLoopbackNet)
	if err != nil {
		return nil, err
	}

	method, _ := params["method"].(string)
	method = strings.ToUpper(strings.TrimSpace(method))
	if method == "" {
		method = http.MethodGet
	}
	switch method {
	case http.MethodGet, http.MethodPost, http.MethodPut, http.MethodPatch, http.MethodDelete:
	default:
		return nil, fmt.Errorf("%w: unsupported HTTP method %q", ErrInvalid, method)
	}

	if qMap, ok := params["query"].(map[string]any); ok && len(qMap) > 0 {
		q := parsedURL.Query()
		for k, v := range qMap {
			if str, okS := v.(string); okS {
				q.Set(k, str)
			} else if v != nil {
				q.Set(k, fmt.Sprint(v))
			}
		}
		parsedURL.RawQuery = q.Encode()
	}

	authSlot, _ := params["authSlot"].(string)
	authSlot = strings.TrimSpace(authSlot)
	authHeader, _ := params["authHeader"].(string)
	authHeader = strings.TrimSpace(authHeader)
	if authHeader == "" {
		authHeader = "Authorization"
	}

	var injectedSecret string
	var secretBoundHost string
	if authSlot != "" {
		secretVal, meta, found, err := s.secrets.Get(call.Plugin.ID, authSlot)
		if err != nil {
			return nil, err
		}
		if !found {
			return nil, codedBridgeErr("UNAUTHORIZED", "secret slot not signed in: "+authSlot)
		}
		if meta.BoundHost != host {
			return nil, codedBridgeErr("FORBIDDEN", "secret slot bound to another host")
		}
		injectedSecret = secretVal
		secretBoundHost = meta.BoundHost
	}

	var bodyReader io.Reader
	hasJSONBody := false
	if bVal, exists := params["body"]; exists && bVal != nil && method != http.MethodGet && method != http.MethodDelete {
		rawBody, err := json.Marshal(bVal)
		if err != nil {
			return nil, fmt.Errorf("%w: marshal body: %v", ErrInvalid, err)
		}
		bodyReader = bytes.NewReader(rawBody)
		hasJSONBody = true
	}

	timeoutMs := defaultNetTimeoutMs
	if tRaw, ok := params["timeoutMs"].(float64); ok && tRaw > 0 {
		timeoutMs = int(tRaw)
		if timeoutMs > maxNetTimeoutMs {
			timeoutMs = maxNetTimeoutMs
		}
	}
	reqCtx, cancel := context.WithTimeout(ctx, time.Duration(timeoutMs)*time.Millisecond)
	defer cancel()

	req, err := http.NewRequestWithContext(reqCtx, method, parsedURL.String(), bodyReader)
	if err != nil {
		return nil, fmt.Errorf("%w: invalid request", ErrInvalid)
	}
	req.Header.Set("Accept", "application/json")
	if hasJSONBody {
		req.Header.Set("Content-Type", "application/json")
	}
	if hdrs, ok := params["headers"].(map[string]any); ok {
		for k, v := range hdrs {
			lk := strings.ToLower(strings.TrimSpace(k))
			if lk == "" || blockedNetHeaders[lk] {
				continue
			}
			if injectedSecret != "" && lk == strings.ToLower(authHeader) {
				continue
			}
			if str, okS := v.(string); okS {
				req.Header.Set(k, str)
			}
		}
	}
	if injectedSecret != "" {
		if strings.EqualFold(authHeader, "Authorization") {
			req.Header.Set("Authorization", "Bearer "+injectedSecret)
		} else {
			req.Header.Set(authHeader, injectedSecret)
		}
	}

	client := newMarketplaceHTTPClient(s.allowLoopbackNet, time.Duration(timeoutMs)*time.Millisecond)
	client.CheckRedirect = func(nextReq *http.Request, via []*http.Request) error {
		if len(via) >= 5 {
			return errors.New("too many redirects")
		}
		_, nextHost, rErr := s.validatePluginPublicURL(nextReq.URL.String(), granted, s.allowLoopbackNet)
		if rErr != nil {
			return rErr
		}
		if injectedSecret != "" && nextHost != secretBoundHost {
			return codedBridgeErr("FORBIDDEN", "cross-host redirect blocked for authenticated request")
		}
		return nil
	}
	defer client.CloseIdleConnections()
	resp, err := client.Do(req)
	if err != nil {
		msg := redactSensitiveNetText(SanitizeMarketplaceError(err), injectedSecret)
		return nil, codedBridgeErr("NETWORK", msg)
	}
	defer func() { _ = resp.Body.Close() }()

	respBody, err := io.ReadAll(io.LimitReader(resp.Body, maxNetRespBytes+1))
	if err != nil {
		return nil, codedBridgeErr("NETWORK", redactSensitiveNetText(SanitizeMarketplaceError(err), injectedSecret))
	}
	truncated := len(respBody) > maxNetRespBytes
	if truncated {
		respBody = respBody[:maxNetRespBytes]
	}

	var parsed any
	isJSON := !truncated && json.Unmarshal(respBody, &parsed) == nil
	if isJSON {
		parsed = redactSensitiveNetJSON(parsed, injectedSecret)
	} else {
		parsed = redactSensitiveNetText(string(respBody), injectedSecret)
	}

	result := map[string]any{
		"status": resp.StatusCode,
		"ok":     resp.StatusCode >= 200 && resp.StatusCode < 300,
		"data":   parsed,
	}

	// 内核态预签名上传票据签发：仅本插件白名单控制面返回的一次性 URL 可被 uploadPresigned 消费
	if isJSON && resp.StatusCode >= 200 && resp.StatusCode < 300 {
		if preRaw, ok := params["capturePresignedUrl"].(map[string]any); ok {
			jsonPath, _ := preRaw["jsonPath"].(string)
			if strings.TrimSpace(jsonPath) == "" {
				jsonPath = "uploadUrl"
			}
			if rawVal, exists := getJSONPath(parsed, jsonPath); exists {
				if urlStr, okS := rawVal.(string); okS && strings.TrimSpace(urlStr) != "" {
					if s.issuePresignTicket(call.Plugin.ID, urlStr, s.allowLoopbackNet) {
						result["presignedCaptured"] = true
					}
				}
			}
		}
	}
	return result, nil
}

func (s *Service) handleSecretCaptureFromEndpoint(ctx context.Context, call BridgeCallContext, params map[string]any) (any, error) {
	rawURL, _ := params["url"].(string)
	granted := EffectivePermissions(call.Plugin)
	parsedURL, host, err := s.validatePluginPublicURL(rawURL, granted, s.allowLoopbackNet)
	if err != nil {
		return nil, err
	}
	method, _ := params["method"].(string)
	method = strings.ToUpper(strings.TrimSpace(method))
	if method == "" {
		method = http.MethodPost
	}
	if method != http.MethodPost && method != http.MethodGet {
		return nil, fmt.Errorf("%w: unsupported HTTP method for secret capture %q", ErrInvalid, method)
	}

	jsonPath, _ := params["jsonPath"].(string)
	jsonPath = strings.TrimSpace(jsonPath)
	targetSlot, _ := params["targetSlot"].(string)
	targetSlot = strings.TrimSpace(targetSlot)
	boundHost, _ := params["boundHost"].(string)
	boundHost = normalizeSecretHost(boundHost)
	idJSONPath, _ := params["idJsonPath"].(string)
	idJSONPath = strings.TrimSpace(idJSONPath)

	if jsonPath == "" || !isValidSecretSlot(targetSlot) || boundHost == "" {
		return nil, fmt.Errorf("%w: jsonPath, targetSlot, and boundHost are required", ErrInvalid)
	}
	if !slices.Contains(granted, "network:hosts:"+boundHost) {
		return nil, codedBridgeErr("PERMISSION_DENIED", "missing required permission: network:hosts:"+boundHost)
	}

	authSlot, _ := params["authSlot"].(string)
	authSlot = strings.TrimSpace(authSlot)
	authHeader, _ := params["authHeader"].(string)
	authHeader = strings.TrimSpace(authHeader)
	if authHeader == "" {
		authHeader = "Authorization"
	}

	var injectedSecret string
	if authSlot != "" {
		secretVal, meta, found, gErr := s.secrets.Get(call.Plugin.ID, authSlot)
		if gErr != nil {
			return nil, gErr
		}
		if !found {
			return nil, codedBridgeErr("UNAUTHORIZED", "secret slot not signed in: "+authSlot)
		}
		if meta.BoundHost != host {
			return nil, codedBridgeErr("FORBIDDEN", "secret slot bound to another host")
		}
		injectedSecret = secretVal
	}

	var bodyReader io.Reader
	hasJSONBody := false
	if bVal, exists := params["body"]; exists && bVal != nil && method == http.MethodPost {
		rawBody, mErr := json.Marshal(bVal)
		if mErr != nil {
			return nil, fmt.Errorf("%w: marshal body: %v", ErrInvalid, mErr)
		}
		bodyReader = bytes.NewReader(rawBody)
		hasJSONBody = true
	}

	timeoutMs := defaultNetTimeoutMs
	if tRaw, ok := params["timeoutMs"].(float64); ok && tRaw > 0 {
		timeoutMs = int(tRaw)
		if timeoutMs > maxNetTimeoutMs {
			timeoutMs = maxNetTimeoutMs
		}
	}
	reqCtx, cancel := context.WithTimeout(ctx, time.Duration(timeoutMs)*time.Millisecond)
	defer cancel()

	req, err := http.NewRequestWithContext(reqCtx, method, parsedURL.String(), bodyReader)
	if err != nil {
		return nil, fmt.Errorf("%w: invalid request", ErrInvalid)
	}
	req.Header.Set("Accept", "application/json")
	if hasJSONBody {
		req.Header.Set("Content-Type", "application/json")
	}
	if hdrs, ok := params["headers"].(map[string]any); ok {
		for k, v := range hdrs {
			lk := strings.ToLower(strings.TrimSpace(k))
			if lk == "" || blockedNetHeaders[lk] {
				continue
			}
			if injectedSecret != "" && lk == strings.ToLower(authHeader) {
				continue
			}
			if str, okS := v.(string); okS {
				req.Header.Set(k, str)
			}
		}
	}
	if injectedSecret != "" {
		if strings.EqualFold(authHeader, "Authorization") {
			req.Header.Set("Authorization", "Bearer "+injectedSecret)
		} else {
			req.Header.Set(authHeader, injectedSecret)
		}
	}

	client := newNoRedirectAuthHTTPClient(s.allowLoopbackNet, time.Duration(timeoutMs)*time.Millisecond)
	defer client.CloseIdleConnections()
	resp, err := client.Do(req)
	if err != nil {
		msg := redactSensitiveNetText(SanitizeMarketplaceError(err), injectedSecret)
		return nil, codedBridgeErr("NETWORK", msg)
	}
	defer func() { _ = resp.Body.Close() }()

	respBody, err := io.ReadAll(io.LimitReader(resp.Body, maxSecretRespBytes+1))
	if err != nil {
		return nil, codedBridgeErr("NETWORK", redactSensitiveNetText(SanitizeMarketplaceError(err), injectedSecret))
	}
	if len(respBody) > maxSecretRespBytes {
		return nil, codedBridgeErr("BAD_GATEWAY", "secret endpoint response truncated")
	}

	// 错误响应与非 2xx 响应绝不回传 body
	if resp.StatusCode < 200 || resp.StatusCode >= 300 {
		return map[string]any{
			"status":   resp.StatusCode,
			"ok":       false,
			"slot":     targetSlot,
			"captured": false,
		}, nil
	}

	var parsed any
	if err := json.Unmarshal(respBody, &parsed); err != nil {
		return map[string]any{
			"status":   resp.StatusCode,
			"ok":       false,
			"slot":     targetSlot,
			"captured": false,
		}, nil
	}
	rawVal, exists := getJSONPath(parsed, jsonPath)
	secretStr, okS := rawVal.(string)
	secretStr = strings.TrimSpace(secretStr)
	if !exists || !okS || secretStr == "" {
		return map[string]any{
			"status":   resp.StatusCode,
			"ok":       false,
			"slot":     targetSlot,
			"captured": false,
		}, nil
	}
	meta, err := s.secrets.Set(call.Plugin.ID, targetSlot, secretStr, boundHost, "")
	if err != nil {
		return nil, err
	}
	out := map[string]any{
		"status":    resp.StatusCode,
		"ok":        true,
		"slot":      targetSlot,
		"boundHost": boundHost,
		"captured":  true,
		"mask":      meta.Mask,
	}
	if idJSONPath != "" {
		if idVal, okID := getJSONPath(parsed, idJSONPath); okID {
			if idStr, okStr := idVal.(string); okStr {
				idStr = strings.TrimSpace(idStr)
				if idStr != "" && len(idStr) <= 128 && idStr != secretStr && !isSensitiveSecretValue(idStr) {
					out["recordId"] = idStr
				}
			}
		}
	}
	return out, nil
}

func (s *Service) handleNetUploadPresigned(ctx context.Context, call BridgeCallContext, params map[string]any) (any, error) {
	uploadURL, _ := params["uploadUrl"].(string)
	granted := EffectivePermissions(call.Plugin)
	parsedURL, _, err := s.validatePluginPublicURL(uploadURL, granted, s.allowLoopbackNet)
	if err != nil {
		// 若不在 manifest 白名单域名内，仅当该精确 URL 由本插件控制面刚刚签发且未消费过的一次性票据时才放行
		u, pErr := url.Parse(strings.TrimSpace(uploadURL))
		if pErr != nil || u.Hostname() == "" || u.User != nil {
			return nil, err
		}
		host := normalizeSecretHost(u.Hostname())
		schemeOK := u.Scheme == "https" || (s.allowLoopbackNet && u.Scheme == "http" && isLoopbackHost(host))
		if !schemeOK || isBlockedMarketplaceHost(host, s.allowLoopbackNet) {
			return nil, err
		}
		if !s.consumePresignTicket(call.Plugin.ID, u.String()) {
			return nil, err
		}
		parsedURL = u
	}
	b64, _ := params["contentBase64"].(string)
	if strings.TrimSpace(b64) == "" {
		return nil, fmt.Errorf("%w: contentBase64 required", ErrInvalid)
	}
	if len(b64) > (maxUploadPresignBytes*4/3 + 4) {
		return nil, fmt.Errorf("%w: upload exceeds 25 MiB limit", ErrTooLarge)
	}
	data, err := base64.StdEncoding.DecodeString(b64)
	if err != nil {
		return nil, fmt.Errorf("%w: invalid base64", ErrInvalid)
	}
	if len(data) > maxUploadPresignBytes {
		return nil, fmt.Errorf("%w: upload exceeds 25 MiB limit", ErrTooLarge)
	}
	ct, _ := params["contentType"].(string)
	if strings.TrimSpace(ct) == "" {
		ct = "application/octet-stream"
	}

	reqCtx, cancel := context.WithTimeout(ctx, 60*time.Second)
	defer cancel()
	req, err := http.NewRequestWithContext(reqCtx, http.MethodPut, parsedURL.String(), bytes.NewReader(data))
	if err != nil {
		return nil, fmt.Errorf("%w: invalid upload request", ErrInvalid)
	}
	if hdrs, ok := params["headers"].(map[string]any); ok {
		for k, v := range hdrs {
			lk := strings.ToLower(strings.TrimSpace(k))
			if lk == "" || blockedNetHeaders[lk] ||
				lk == "authorization" || lk == "proxy-authorization" ||
				lk == "x-api-key" || lk == "api-key" {
				continue
			}
			if str, okS := v.(string); okS {
				req.Header.Set(k, str)
			}
		}
	}
	req.Header.Set("Content-Type", strings.TrimSpace(ct))

	client := newMarketplaceHTTPClient(s.allowLoopbackNet, 60*time.Second)
	// 严禁预签名 PUT 跟随任何重定向，防止签名头与文件内容被转跳泄漏
	client.CheckRedirect = func(*http.Request, []*http.Request) error {
		return http.ErrUseLastResponse
	}
	defer client.CloseIdleConnections()
	resp, err := client.Do(req)
	if err != nil {
		return nil, codedBridgeErr("NETWORK", SanitizeMarketplaceError(err))
	}
	defer func() { _ = resp.Body.Close() }()
	_, _ = io.Copy(io.Discard, io.LimitReader(resp.Body, 4096))
	return map[string]any{
		"status": resp.StatusCode,
		"ok":     resp.StatusCode >= 200 && resp.StatusCode < 300,
	}, nil
}
