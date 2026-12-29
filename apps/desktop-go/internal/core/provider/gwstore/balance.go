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
	maxBalanceWindows    = 6
	maxBalancePlanChars  = 64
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

// BalanceWindowSpec 描述一个声明式配额窗口（如 5 小时 / 每周 / 每月 Coding Plan 配额）。
type BalanceWindowSpec struct {
	ID                   string  `json:"id"`
	Label                string  `json:"label,omitempty"`
	WindowMinutes        float64 `json:"windowMinutes,omitempty"`
	TotalPath            string  `json:"totalPath,omitempty"`
	UsedPath             string  `json:"usedPath,omitempty"`
	RemainingPath        string  `json:"remainingPath,omitempty"`
	UsedPercentPath      string  `json:"usedPercentPath,omitempty"`
	RemainingPercentPath string  `json:"remainingPercentPath,omitempty"`
	ResetAtPath          string  `json:"resetAtPath,omitempty"`
	Unit                 string  `json:"unit,omitempty"`
	Scale                float64 `json:"scale,omitempty"`
}

// BalanceQuotaWindow 为前端消费的已解析配额窗口。
type BalanceQuotaWindow struct {
	ID            string   `json:"id"`
	Label         string   `json:"label,omitempty"`
	UsedPercent   float64  `json:"usedPercent"`
	Total         *float64 `json:"total,omitempty"`
	Used          *float64 `json:"used,omitempty"`
	Remaining     *float64 `json:"remaining,omitempty"`
	Unit          string   `json:"unit,omitempty"`
	WindowMinutes *float64 `json:"windowMinutes,omitempty"`
	ResetAt       *int64   `json:"resetAt,omitempty"`
}

// BalanceSpec 描述一个供应商如何通过 HTTP 接口查询并提取账户余额或 Coding Plan 订阅配额。
type BalanceSpec struct {
	URL                  string              `json:"url"`
	Method               string              `json:"method,omitempty"`
	Auth                 string              `json:"auth,omitempty"`
	AuthHeader           string              `json:"authHeader,omitempty"`
	Headers              map[string]string   `json:"headers,omitempty"`
	Mode                 string              `json:"mode,omitempty"`
	ValuePath            string              `json:"valuePath,omitempty"`
	TotalPath            string              `json:"totalPath,omitempty"`
	UsedPath             string              `json:"usedPath,omitempty"`
	RemainingPath        string              `json:"remainingPath,omitempty"`
	UsedPercentPath      string              `json:"usedPercentPath,omitempty"`
	RemainingPercentPath string              `json:"remainingPercentPath,omitempty"`
	ResetAtPath          string              `json:"resetAtPath,omitempty"`
	Currency             string              `json:"currency,omitempty"`
	CurrencyPath         string              `json:"currencyPath,omitempty"`
	Unit                 string              `json:"unit,omitempty"`
	Plan                 string              `json:"plan,omitempty"`
	PlanPath             string              `json:"planPath,omitempty"`
	Scale                float64             `json:"scale,omitempty"`
	Windows              []BalanceWindowSpec `json:"windows,omitempty"`
}

// BalanceResult 为前端消费的余额/配额查询结果（只包含脱敏摘要与状态，不含任何 Key）。
type BalanceResult struct {
	ProviderID  string               `json:"providerId"`
	Status      string               `json:"status"` // "ok" | "unsupported" | "no_key" | "error"
	Amount      *float64             `json:"amount,omitempty"`
	Currency    string               `json:"currency,omitempty"`
	Plan        string               `json:"plan,omitempty"`
	Total       *float64             `json:"total,omitempty"`
	Used        *float64             `json:"used,omitempty"`
	Remaining   *float64             `json:"remaining,omitempty"`
	UsedPercent *float64             `json:"usedPercent,omitempty"`
	Unit        string               `json:"unit,omitempty"`
	ResetAt     *int64               `json:"resetAt,omitempty"`
	Windows     []BalanceQuotaWindow `json:"windows,omitempty"`
	CheckedAt   int64                `json:"checkedAt"`
	Error       string               `json:"error,omitempty"`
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
	if s.RemainingPath != "" {
		o.Set("remainingPath", s.RemainingPath)
	}
	if s.UsedPercentPath != "" {
		o.Set("usedPercentPath", s.UsedPercentPath)
	}
	if s.RemainingPercentPath != "" {
		o.Set("remainingPercentPath", s.RemainingPercentPath)
	}
	if s.ResetAtPath != "" {
		o.Set("resetAtPath", s.ResetAtPath)
	}
	if s.Currency != "" {
		o.Set("currency", s.Currency)
	}
	if s.CurrencyPath != "" {
		o.Set("currencyPath", s.CurrencyPath)
	}
	if s.Unit != "" {
		o.Set("unit", s.Unit)
	}
	if s.Plan != "" {
		o.Set("plan", s.Plan)
	}
	if s.PlanPath != "" {
		o.Set("planPath", s.PlanPath)
	}
	if s.Scale != 0 && s.Scale != 1 {
		o.Set("scale", s.Scale)
	}
	if len(s.Windows) > 0 {
		ws := make([]any, 0, len(s.Windows))
		for _, w := range s.Windows {
			wo := u.NewObj("id", w.ID)
			if w.Label != "" {
				wo.Set("label", w.Label)
			}
			if w.WindowMinutes > 0 {
				wo.Set("windowMinutes", w.WindowMinutes)
			}
			if w.TotalPath != "" {
				wo.Set("totalPath", w.TotalPath)
			}
			if w.UsedPath != "" {
				wo.Set("usedPath", w.UsedPath)
			}
			if w.RemainingPath != "" {
				wo.Set("remainingPath", w.RemainingPath)
			}
			if w.UsedPercentPath != "" {
				wo.Set("usedPercentPath", w.UsedPercentPath)
			}
			if w.RemainingPercentPath != "" {
				wo.Set("remainingPercentPath", w.RemainingPercentPath)
			}
			if w.ResetAtPath != "" {
				wo.Set("resetAtPath", w.ResetAtPath)
			}
			if w.Unit != "" {
				wo.Set("unit", w.Unit)
			}
			if w.Scale != 0 && w.Scale != 1 {
				wo.Set("scale", w.Scale)
			}
			ws = append(ws, wo)
		}
		o.Set("windows", ws)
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
	if r.Plan != "" {
		o.Set("plan", r.Plan)
	}
	if r.Total != nil {
		o.Set("total", *r.Total)
	}
	if r.Used != nil {
		o.Set("used", *r.Used)
	}
	if r.Remaining != nil {
		o.Set("remaining", *r.Remaining)
	}
	if r.UsedPercent != nil {
		o.Set("usedPercent", *r.UsedPercent)
	}
	if r.Unit != "" {
		o.Set("unit", r.Unit)
	}
	if r.ResetAt != nil {
		o.Set("resetAt", float64(*r.ResetAt))
	}
	if len(r.Windows) > 0 {
		ws := make([]any, 0, len(r.Windows))
		for _, w := range r.Windows {
			wo := u.NewObj("id", w.ID, "usedPercent", w.UsedPercent)
			if w.Label != "" {
				wo.Set("label", w.Label)
			}
			if w.Total != nil {
				wo.Set("total", *w.Total)
			}
			if w.Used != nil {
				wo.Set("used", *w.Used)
			}
			if w.Remaining != nil {
				wo.Set("remaining", *w.Remaining)
			}
			if w.Unit != "" {
				wo.Set("unit", w.Unit)
			}
			if w.WindowMinutes != nil {
				wo.Set("windowMinutes", *w.WindowMinutes)
			}
			if w.ResetAt != nil {
				wo.Set("resetAt", float64(*w.ResetAt))
			}
			ws = append(ws, wo)
		}
		o.Set("windows", ws)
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
	if rp, ok := strOf(obj.Get("remainingPath")); ok {
		sp.RemainingPath = strings.TrimSpace(rp)
	}
	if upp, ok := strOf(obj.Get("usedPercentPath")); ok {
		sp.UsedPercentPath = strings.TrimSpace(upp)
	}
	if rpp, ok := strOf(obj.Get("remainingPercentPath")); ok {
		sp.RemainingPercentPath = strings.TrimSpace(rpp)
	}
	if rap, ok := strOf(obj.Get("resetAtPath")); ok {
		sp.ResetAtPath = strings.TrimSpace(rap)
	}
	if cur, ok := strOf(obj.Get("currency")); ok {
		sp.Currency = strings.ToUpper(strings.TrimSpace(cur))
	}
	if cp, ok := strOf(obj.Get("currencyPath")); ok {
		sp.CurrencyPath = strings.TrimSpace(cp)
	}
	if unit, ok := strOf(obj.Get("unit")); ok {
		sp.Unit = strings.TrimSpace(unit)
	}
	if plan, ok := strOf(obj.Get("plan")); ok {
		sp.Plan = strings.TrimSpace(plan)
	}
	if pp, ok := strOf(obj.Get("planPath")); ok {
		sp.PlanPath = strings.TrimSpace(pp)
	}
	if sc, ok := obj.Get("scale").(float64); ok && !math.IsNaN(sc) && !math.IsInf(sc, 0) {
		sp.Scale = sc
	}
	if rawWins := obj.Get("windows"); rawWins != nil && rawWins != u.Undefined {
		for _, rw := range arr(rawWins) {
			wo := asObj(rw)
			if wo == nil {
				continue
			}
			var ws BalanceWindowSpec
			if v, ok := strOf(wo.Get("id")); ok {
				ws.ID = v
			}
			if v, ok := strOf(wo.Get("label")); ok {
				ws.Label = v
			}
			if n, ok := parseBalanceNumber(wo.Get("windowMinutes")); ok {
				ws.WindowMinutes = n
			}
			if v, ok := strOf(wo.Get("totalPath")); ok {
				ws.TotalPath = v
			}
			if v, ok := strOf(wo.Get("usedPath")); ok {
				ws.UsedPath = v
			}
			if v, ok := strOf(wo.Get("remainingPath")); ok {
				ws.RemainingPath = v
			}
			if v, ok := strOf(wo.Get("usedPercentPath")); ok {
				ws.UsedPercentPath = v
			}
			if v, ok := strOf(wo.Get("remainingPercentPath")); ok {
				ws.RemainingPercentPath = v
			}
			if v, ok := strOf(wo.Get("resetAtPath")); ok {
				ws.ResetAtPath = v
			}
			if v, ok := strOf(wo.Get("unit")); ok {
				ws.Unit = v
			}
			if sc, ok := parseBalanceNumber(wo.Get("scale")); ok {
				ws.Scale = sc
			}
			sp.Windows = append(sp.Windows, ws)
			if len(sp.Windows) >= maxBalanceWindows {
				break
			}
		}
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
	sp.RemainingPath = strings.TrimSpace(sp.RemainingPath)
	sp.UsedPercentPath = strings.TrimSpace(sp.UsedPercentPath)
	sp.RemainingPercentPath = strings.TrimSpace(sp.RemainingPercentPath)
	sp.ResetAtPath = strings.TrimSpace(sp.ResetAtPath)
	sp.Currency = strings.ToUpper(strings.TrimSpace(sp.Currency))
	sp.CurrencyPath = strings.TrimSpace(sp.CurrencyPath)
	sp.Unit = strings.TrimSpace(sp.Unit)
	sp.Plan = strings.TrimSpace(sp.Plan)
	sp.PlanPath = strings.TrimSpace(sp.PlanPath)
	if sp.Scale == 0 {
		sp.Scale = 1
	}
	if len(sp.Windows) > 0 {
		norm := make([]BalanceWindowSpec, len(sp.Windows))
		for i, w := range sp.Windows {
			w.ID = strings.TrimSpace(w.ID)
			w.Label = strings.TrimSpace(w.Label)
			w.TotalPath = strings.TrimSpace(w.TotalPath)
			w.UsedPath = strings.TrimSpace(w.UsedPath)
			w.RemainingPath = strings.TrimSpace(w.RemainingPath)
			w.UsedPercentPath = strings.TrimSpace(w.UsedPercentPath)
			w.RemainingPercentPath = strings.TrimSpace(w.RemainingPercentPath)
			w.ResetAtPath = strings.TrimSpace(w.ResetAtPath)
			w.Unit = strings.TrimSpace(w.Unit)
			if w.Scale == 0 {
				w.Scale = 1
			}
			norm[i] = w
		}
		sp.Windows = norm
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

	if len(sp.Windows) > maxBalanceWindows {
		return fmt.Errorf("balance.windows: at most %d windows are allowed", maxBalanceWindows)
	}
	for i, w := range sp.Windows {
		if strings.TrimSpace(w.ID) == "" {
			return fmt.Errorf("balance.windows[%d].id: required", i)
		}
		if math.IsNaN(w.Scale) || math.IsInf(w.Scale, 0) || w.Scale < 0 {
			return fmt.Errorf("balance.windows[%d].scale: must be a positive finite number", i)
		}
		if math.IsNaN(w.WindowMinutes) || math.IsInf(w.WindowMinutes, 0) || w.WindowMinutes < 0 {
			return fmt.Errorf("balance.windows[%d].windowMinutes: must be a non-negative finite number", i)
		}
		hasWinMetric := strings.TrimSpace(w.UsedPercentPath) != "" ||
			strings.TrimSpace(w.RemainingPercentPath) != "" ||
			(strings.TrimSpace(w.TotalPath) != "" && strings.TrimSpace(w.UsedPath) != "") ||
			(strings.TrimSpace(w.TotalPath) != "" && strings.TrimSpace(w.RemainingPath) != "")
		if !hasWinMetric {
			return fmt.Errorf("balance.windows[%d]: at least one quota metric path is required", i)
		}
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
	case "quota":
		hasTopMetric := sp.UsedPercentPath != "" ||
			sp.RemainingPercentPath != "" ||
			(sp.TotalPath != "" && sp.UsedPath != "") ||
			(sp.TotalPath != "" && sp.RemainingPath != "")
		if !hasTopMetric && len(sp.Windows) == 0 {
			return errors.New("balance: quota mode requires usedPercentPath, remainingPercentPath, totalPath+usedPath/remainingPath, or windows")
		}
	default:
		return fmt.Errorf("balance.mode: unsupported %q", sp.Mode)
	}
	return nil
}

func clampPercent(p float64) float64 {
	if p < 0 {
		return 0
	}
	if p > 100 {
		return 100
	}
	return roundBalance(p)
}

func parseQuotaMetrics(root any, totalPath, usedPath, remainingPath, usedPctPath, remPctPath, resetAtPath string, scale float64) (total, used, remaining, usedPct *float64, resetAt *int64, ok bool) {
	if scale == 0 {
		scale = 1
	}
	if totalPath != "" {
		if raw, exists := lookupJSONPath(root, totalPath); exists {
			if n, good := parseBalanceNumber(raw); good {
				v := roundBalance(n * scale)
				total = &v
			}
		}
	}
	if usedPath != "" {
		if raw, exists := lookupJSONPath(root, usedPath); exists {
			if n, good := parseBalanceNumber(raw); good {
				v := roundBalance(n * scale)
				used = &v
			}
		}
	}
	if remainingPath != "" {
		if raw, exists := lookupJSONPath(root, remainingPath); exists {
			if n, good := parseBalanceNumber(raw); good {
				v := roundBalance(n * scale)
				remaining = &v
			}
		}
	}
	if total != nil && used != nil && remaining == nil {
		v := roundBalance(math.Max(0, *total-*used))
		remaining = &v
	} else if total != nil && remaining != nil && used == nil {
		v := roundBalance(math.Max(0, *total-*remaining))
		used = &v
	}

	if usedPctPath != "" {
		if raw, exists := lookupJSONPath(root, usedPctPath); exists {
			if n, good := parseBalanceNumber(raw); good {
				v := clampPercent(n)
				usedPct = &v
			}
		}
	}
	if usedPct == nil && remPctPath != "" {
		if raw, exists := lookupJSONPath(root, remPctPath); exists {
			if n, good := parseBalanceNumber(raw); good {
				v := clampPercent(100 - n)
				usedPct = &v
			}
		}
	}
	if usedPct == nil && total != nil && *total > 0 && used != nil {
		v := clampPercent((*used / *total) * 100)
		usedPct = &v
	}

	if resetAtPath != "" {
		if raw, exists := lookupJSONPath(root, resetAtPath); exists {
			if ts, good := parseResetTimestampMs(raw); good {
				resetAt = &ts
			}
		}
	}

	ok = usedPct != nil || (total != nil && (used != nil || remaining != nil))
	return total, used, remaining, usedPct, resetAt, ok
}

func parseResetTimestampMs(v any) (int64, bool) {
	if n, ok := parseBalanceNumber(v); ok && n > 0 {
		if n < 1e11 {
			return int64(math.Round(n * 1000)), true
		}
		return int64(math.Round(n)), true
	}
	s, ok := v.(string)
	if !ok {
		return 0, false
	}
	s = strings.TrimSpace(s)
	if s == "" {
		return 0, false
	}
	for _, layout := range []string{time.RFC3339Nano, time.RFC3339, "2006-01-02 15:04:05", "2006-01-02"} {
		if ts, err := time.Parse(layout, s); err == nil {
			return ts.UnixMilli(), true
		}
	}
	return 0, false
}

// ParseBalanceResponse 按 spec 解析上游 JSON 响应体中的余额及可选 Coding Plan 配额信息。
func ParseBalanceResponse(sp *BalanceSpec, body []byte) (BalanceResult, error) {
	if sp == nil {
		return BalanceResult{}, errors.New("balance spec is nil")
	}
	var root any
	if err := json.Unmarshal(body, &root); err != nil {
		return BalanceResult{}, fmt.Errorf("invalid JSON response: %w", err)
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
	plan := strings.TrimSpace(sp.Plan)
	if sp.PlanPath != "" {
		if v, ok := lookupJSONPath(root, sp.PlanPath); ok {
			if s, ok := v.(string); ok && strings.TrimSpace(s) != "" {
				plan = strings.TrimSpace(s)
			}
		}
	}
	if u.UTF16Len(plan) > maxBalancePlanChars {
		plan = u.UTF16Slice0(plan, maxBalancePlanChars)
	}

	res := BalanceResult{
		Currency: cur,
		Plan:     plan,
		Unit:     strings.TrimSpace(sp.Unit),
	}

	switch sp.Mode {
	case "", "field", "subtract", "deepseek":
		amt, parsedCur, err := parseBalanceAmountFromRoot(sp, root, cur, scale)
		if err != nil {
			return BalanceResult{}, err
		}
		res.Amount = &amt
		res.Currency = parsedCur
	case "quota":
		if sp.ValuePath != "" {
			if raw, ok := lookupJSONPath(root, sp.ValuePath); ok {
				if n, good := parseBalanceNumber(raw); good {
					amt := roundBalance(n * scale)
					res.Amount = &amt
				}
			}
		}
	default:
		return BalanceResult{}, fmt.Errorf("unsupported balance mode %q", sp.Mode)
	}

	total, used, remaining, usedPct, resetAt, hasTopQuota := parseQuotaMetrics(
		root,
		sp.TotalPath,
		sp.UsedPath,
		sp.RemainingPath,
		sp.UsedPercentPath,
		sp.RemainingPercentPath,
		sp.ResetAtPath,
		scale,
	)
	if hasTopQuota || total != nil || used != nil || remaining != nil || usedPct != nil || resetAt != nil {
		res.Total = total
		res.Used = used
		res.Remaining = remaining
		res.UsedPercent = usedPct
		res.ResetAt = resetAt
	}

	if len(sp.Windows) > 0 {
		wins := make([]BalanceQuotaWindow, 0, len(sp.Windows))
		for _, ws := range sp.Windows {
			wScale := ws.Scale
			if wScale == 0 {
				wScale = 1
			}
			wt, wu, wr, wp, wreset, ok := parseQuotaMetrics(
				root,
				ws.TotalPath,
				ws.UsedPath,
				ws.RemainingPath,
				ws.UsedPercentPath,
				ws.RemainingPercentPath,
				ws.ResetAtPath,
				wScale,
			)
			if !ok || wp == nil {
				continue
			}
			qw := BalanceQuotaWindow{
				ID:          ws.ID,
				Label:       ws.Label,
				UsedPercent: *wp,
				Total:       wt,
				Used:        wu,
				Remaining:   wr,
				Unit:        ws.Unit,
				ResetAt:     wreset,
			}
			if qw.Unit == "" {
				qw.Unit = res.Unit
			}
			if ws.WindowMinutes > 0 {
				wm := ws.WindowMinutes
				qw.WindowMinutes = &wm
			}
			wins = append(wins, qw)
		}
		if len(wins) > 0 {
			res.Windows = wins
		}
	}

	if sp.Mode == "quota" && !hasTopQuota && len(res.Windows) == 0 && res.Amount == nil {
		return BalanceResult{}, errors.New("quota response missing usable quota fields")
	}
	return res, nil
}

func parseBalanceAmountFromRoot(sp *BalanceSpec, root any, cur string, scale float64) (float64, string, error) {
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

// ParseBalanceBody 按 spec 解析上游 JSON 响应体中的余额金额与币种。
func ParseBalanceBody(sp *BalanceSpec, body []byte) (float64, string, error) {
	res, err := ParseBalanceResponse(sp, body)
	if err != nil {
		return 0, res.Currency, err
	}
	if res.Amount == nil {
		return 0, res.Currency, errors.New("balance response has no numeric amount")
	}
	return *res.Amount, res.Currency, nil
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
