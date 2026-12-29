package gwstore

// balance.go：三方供应商声明式余额查询规范、解析与校验。

import (
	"encoding/json"
	"errors"
	"fmt"
	"math"
	"net/http"
	"strings"
	"time"

	"github.com/Cookieboty/nomi-ai/apps/desktop-go/internal/gateway/config"
	gwnet "github.com/Cookieboty/nomi-ai/apps/desktop-go/internal/gateway/net"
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
