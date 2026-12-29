package plugins

import (
	"errors"
	"fmt"
	"math"
	"regexp"
	"strings"

	"github.com/Cookieboty/nomi-ai/apps/desktop-go/internal/gateway/config"
	gwnet "github.com/Cookieboty/nomi-ai/apps/desktop-go/internal/gateway/net"
)

var (
	pluginIDRe  = regexp.MustCompile(`^[a-z0-9][a-z0-9-]{1,47}$`)
	sha256Re    = regexp.MustCompile(`^[0-9a-f]{64}$`)
	commitSHARe = regexp.MustCompile(`^[0-9a-f]{40}$`)
	repoRe      = regexp.MustCompile(`^[A-Za-z0-9_.-]+/[A-Za-z0-9_.-]+$`)
	iconFileRe  = regexp.MustCompile(`^[a-zA-Z0-9._-]+\.svg$`)

	svgTagRe    = regexp.MustCompile(`(?i)<svg[\s>]`)
	svgBadTagRe = regexp.MustCompile(`(?i)<(?:script|foreignObject)\b`)
	svgOnAttrRe = regexp.MustCompile(`(?i)\bon[a-z]+\s*=`)
	svgProtoRe  = regexp.MustCompile(`(?i)(?:javascript|data):`)
	svgHTTPRe   = regexp.MustCompile(`(?i)https?://`)
)

var reservedProviderIDs = map[string]bool{
	"custom":       true,
	"openai":       true,
	"anthropic":    true,
	"gemini":       true,
	"deepseek":     true,
	"kimi":         true,
	"zhipu":        true,
	"zhipu-coding": true,
	"qwen":         true,
	"qwen-coding":  true,
	"doubao":       true,
	"minimax":      true,
	"xai":          true,
	"ollama":       true,
	"lmstudio":     true,
	"amux":         true,
	"routerone":    true,
	"nomi":         true,
	"nomi-gateway": true,
}

var protectedOfficialHosts = []string{
	"api.openai.com",
	"api.anthropic.com",
	"generativelanguage.googleapis.com",
	"api.deepseek.com",
	"api.moonshot.cn",
	"api.moonshot.ai",
	"open.bigmodel.cn",
	"dashscope.aliyuncs.com",
	"coding.dashscope.aliyuncs.com",
	"ark.cn-beijing.volces.com",
	"api.minimax.cn",
	"api.minimaxi.com",
	"api.minimax.io",
	"api.x.ai",
}

var allowedLicenses = map[string]bool{
	"MIT":          true,
	"MIT-0":        true,
	"ISC":          true,
	"0BSD":         true,
	"BSD-2-Clause": true,
	"BSD-3-Clause": true,
	"Apache-2.0":   true,
	"Unlicense":    true,
	"CC0-1.0":      true,
	"CC-BY-4.0":    true,
}

var forbiddenHeaders = map[string]bool{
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

var validWires = map[string]bool{
	"chat":      true,
	"responses": true,
	"messages":  true,
	"gemini":    true,
}

var validProtocols = map[string]bool{
	"openai-chat":      true,
	"openai-responses": true,
	"anthropic":        true,
}

func isOfficialHost(host string) bool {
	h := strings.ToLower(strings.Trim(strings.TrimSpace(host), "[]"))
	if h == "" {
		return false
	}
	for _, off := range protectedOfficialHosts {
		if h == off || strings.HasSuffix(h, "."+off) {
			return true
		}
	}
	return false
}

func validatePublicHTTPS(raw, field string) error {
	if strings.TrimSpace(raw) == "" {
		return fmt.Errorf("%s: must be a non-empty https:// URL", field)
	}
	pu, err := gwnet.ParseURL(raw)
	if err != nil || pu == nil {
		return fmt.Errorf("%s: invalid URL", field)
	}
	if pu.Scheme != "https" {
		return fmt.Errorf("%s: only https:// URLs are allowed", field)
	}
	if pu.User != nil {
		return fmt.Errorf("%s: URL credentials are not allowed", field)
	}
	host := pu.Hostname()
	if strings.Contains(host, ":") {
		host = "[" + host + "]"
	}
	if host == "" || gwnet.IsPrivateHost(host) || !strings.Contains(host, ".") {
		return fmt.Errorf("%s: local or private host %q is not allowed", field, pu.Hostname())
	}
	return nil
}

// ValidateSVG 校验插件图标 SVG 体积与安全性，禁止脚本与外链。
func ValidateSVG(svg string) error {
	if strings.TrimSpace(svg) == "" {
		return errors.New("icon.svg: empty content")
	}
	if len(svg) > 16*1024 {
		return errors.New("icon.svg: exceeds 16 KiB limit")
	}
	if !svgTagRe.MatchString(svg) {
		return errors.New("icon.svg: missing <svg> element")
	}
	if svgBadTagRe.MatchString(svg) {
		return errors.New("icon.svg: <script> or <foreignObject> is forbidden")
	}
	if svgOnAttrRe.MatchString(svg) {
		return errors.New("icon.svg: inline event handlers are forbidden")
	}
	if svgProtoRe.MatchString(svg) {
		return errors.New("icon.svg: javascript: or data: URIs are forbidden")
	}
	for _, idx := range svgHTTPRe.FindAllStringIndex(svg, -1) {
		rest := svg[idx[0]:]
		if !strings.HasPrefix(strings.ToLower(rest), "http://www.w3.org/2000/svg") {
			return errors.New("icon.svg: remote http(s) references are forbidden")
		}
	}
	return nil
}

// ValidateManifest 校验插件清单字段与安全边界。
func ValidateManifest(m Manifest, svg string) error {
	if m.ManifestVersion != 1 {
		return fmt.Errorf("nomi-plugin.json: unsupported manifestVersion %d", m.ManifestVersion)
	}
	if m.Kind != "model-provider" {
		return fmt.Errorf("nomi-plugin.json: unsupported kind %q", m.Kind)
	}
	if !pluginIDRe.MatchString(m.ID) {
		return fmt.Errorf("nomi-plugin.json: invalid id %q", m.ID)
	}
	if reservedProviderIDs[m.ID] {
		return fmt.Errorf("nomi-plugin.json: id %q is reserved by built-in providers", m.ID)
	}
	if strings.TrimSpace(m.Version) == "" || strings.TrimSpace(m.Name) == "" ||
		strings.TrimSpace(m.Description) == "" || strings.TrimSpace(m.Author) == "" {
		return errors.New("nomi-plugin.json: version, name, description, and author are required")
	}
	if !allowedLicenses[m.License] {
		return fmt.Errorf("nomi-plugin.json: license %q is not allow-listed", m.License)
	}
	if m.Homepage != "" {
		if err := validatePublicHTTPS(m.Homepage, "homepage"); err != nil {
			return err
		}
	}
	if m.Icon != nil {
		if !iconFileRe.MatchString(m.Icon.File) {
			return fmt.Errorf("nomi-plugin.json: invalid icon.file %q", m.Icon.File)
		}
		if svg != "" {
			if err := ValidateSVG(svg); err != nil {
				return err
			}
		}
	} else if svg != "" {
		if err := ValidateSVG(svg); err != nil {
			return err
		}
	}
	if m.Provider == nil {
		return errors.New("nomi-plugin.json: provider object is required")
	}
	p := m.Provider
	if p.Protocol != "" && !validProtocols[p.Protocol] {
		return fmt.Errorf("provider.protocol: unsupported %q", p.Protocol)
	}
	if p.BaseURL != "" {
		if err := validatePublicHTTPS(p.BaseURL, "provider.baseURL"); err != nil {
			return err
		}
		if pu, _ := gwnet.ParseURL(p.BaseURL); pu != nil && isOfficialHost(pu.Hostname()) {
			return fmt.Errorf("provider.baseURL: cannot target official host %q", pu.Hostname())
		}
	}
	if len(p.URLs) == 0 {
		return errors.New("provider.urls: at least one wire URL is required")
	}
	for wire, raw := range p.URLs {
		if !validWires[wire] {
			return fmt.Errorf("provider.urls: unknown wire %q", wire)
		}
		if err := validatePublicHTTPS(raw, "provider.urls."+wire); err != nil {
			return err
		}
		if pu, _ := gwnet.ParseURL(raw); pu != nil && isOfficialHost(pu.Hostname()) {
			return fmt.Errorf("provider.urls.%s: cannot target official host %q", wire, pu.Hostname())
		}
	}
	if p.APIKeyURL != "" {
		if err := validatePublicHTTPS(p.APIKeyURL, "provider.apiKeyUrl"); err != nil {
			return err
		}
	}
	if p.DocsURL != "" {
		if err := validatePublicHTTPS(p.DocsURL, "provider.docsUrl"); err != nil {
			return err
		}
	}
	for _, h := range p.Hosts {
		hh := strings.TrimSpace(h)
		if hh == "" || gwnet.IsPrivateHost(hh) || !strings.Contains(hh, ".") {
			return fmt.Errorf("provider.hosts: invalid host %q", h)
		}
		if isOfficialHost(hh) {
			return fmt.Errorf("provider.hosts: cannot claim official host %q", h)
		}
	}
	if p.Quirks != nil {
		if sh, ok := p.Quirks.Get("sessionHeader").(string); ok && sh != "" {
			san := config.SanitizeHeaderName(sh)
			if san == "" {
				return fmt.Errorf("provider.quirks.sessionHeader: invalid header %q", sh)
			}
			if forbiddenHeaders[strings.ToLower(san)] {
				return fmt.Errorf("provider.quirks.sessionHeader: header %q is forbidden", sh)
			}
		}
	}
	if p.Balance != nil {
		if err := validatePluginBalance(p.Balance); err != nil {
			return err
		}
	}
	return nil
}

func validatePluginBalance(b *BalanceSpec) error {
	if err := validatePublicHTTPS(b.URL, "provider.balance.url"); err != nil {
		return err
	}
	if pu, _ := gwnet.ParseURL(b.URL); pu != nil && isOfficialHost(pu.Hostname()) {
		return fmt.Errorf("provider.balance.url: cannot target official host %q", pu.Hostname())
	}
	method := strings.ToUpper(strings.TrimSpace(b.Method))
	if method != "" && method != "GET" && method != "POST" {
		return fmt.Errorf("provider.balance.method: unsupported %q", b.Method)
	}
	auth := strings.ToLower(strings.TrimSpace(b.Auth))
	switch auth {
	case "", "bearer", "x-api-key":
	case "header":
		san := config.SanitizeHeaderName(b.AuthHeader)
		if san == "" {
			return errors.New("provider.balance.authHeader: valid header name is required")
		}
		low := strings.ToLower(san)
		if low == "host" || low == "cookie" || low == "set-cookie" || low == "content-length" || low == "transfer-encoding" || low == "connection" {
			return fmt.Errorf("provider.balance.authHeader: header %q is forbidden", b.AuthHeader)
		}
	default:
		return fmt.Errorf("provider.balance.auth: unsupported %q", b.Auth)
	}
	for k := range b.Headers {
		san := config.SanitizeHeaderName(k)
		if san == "" {
			return fmt.Errorf("provider.balance.headers: invalid header %q", k)
		}
		if forbiddenHeaders[strings.ToLower(san)] {
			return fmt.Errorf("provider.balance.headers: header %q is forbidden", k)
		}
	}
	if b.Scale != 0 && (math.IsNaN(b.Scale) || math.IsInf(b.Scale, 0) || b.Scale <= 0) {
		return errors.New("provider.balance.scale: must be a positive finite number")
	}
	if len(b.Windows) > 6 {
		return errors.New("provider.balance.windows: at most 6 windows are allowed")
	}
	for i, w := range b.Windows {
		if strings.TrimSpace(w.ID) == "" {
			return fmt.Errorf("provider.balance.windows[%d].id: required", i)
		}
		if math.IsNaN(w.Scale) || math.IsInf(w.Scale, 0) || w.Scale < 0 {
			return fmt.Errorf("provider.balance.windows[%d].scale: must be a positive finite number", i)
		}
		if math.IsNaN(w.WindowMinutes) || math.IsInf(w.WindowMinutes, 0) || w.WindowMinutes < 0 {
			return fmt.Errorf("provider.balance.windows[%d].windowMinutes: must be a non-negative finite number", i)
		}
		hasWinMetric := strings.TrimSpace(w.UsedPercentPath) != "" ||
			strings.TrimSpace(w.RemainingPercentPath) != "" ||
			(strings.TrimSpace(w.TotalPath) != "" && strings.TrimSpace(w.UsedPath) != "") ||
			(strings.TrimSpace(w.TotalPath) != "" && strings.TrimSpace(w.RemainingPath) != "")
		if !hasWinMetric {
			return fmt.Errorf("provider.balance.windows[%d]: at least one quota metric path is required", i)
		}
	}
	mode := strings.ToLower(strings.TrimSpace(b.Mode))
	switch mode {
	case "", "field":
		if strings.TrimSpace(b.ValuePath) == "" {
			return errors.New("provider.balance.valuePath: required when mode=field")
		}
	case "subtract":
		if strings.TrimSpace(b.TotalPath) == "" || strings.TrimSpace(b.UsedPath) == "" {
			return errors.New("provider.balance.totalPath and usedPath: required when mode=subtract")
		}
	case "deepseek":
	case "quota":
		hasTopMetric := strings.TrimSpace(b.UsedPercentPath) != "" ||
			strings.TrimSpace(b.RemainingPercentPath) != "" ||
			(strings.TrimSpace(b.TotalPath) != "" && strings.TrimSpace(b.UsedPath) != "") ||
			(strings.TrimSpace(b.TotalPath) != "" && strings.TrimSpace(b.RemainingPath) != "")
		if !hasTopMetric && len(b.Windows) == 0 {
			return errors.New("provider.balance: quota mode requires usedPercentPath, remainingPercentPath, totalPath+usedPath/remainingPath, or windows")
		}
	default:
		return fmt.Errorf("provider.balance.mode: unsupported %q", b.Mode)
	}
	return nil
}

func validateCatalogEntry(e CatalogEntry) error {
	if e.SchemaVersion != 1 || e.Kind != "model-provider" || !pluginIDRe.MatchString(e.ID) || reservedProviderIDs[e.ID] {
		return fmt.Errorf("invalid catalog entry %q", e.ID)
	}
	if e.Tier != "official" && e.Tier != "verified" && e.Tier != "community" {
		return fmt.Errorf("catalog entry %q: invalid tier %q", e.ID, e.Tier)
	}
	if e.BundleURL != "" {
		if err := validatePublicHTTPS(e.BundleURL, "bundleUrl"); err != nil {
			return err
		}
		if !sha256Re.MatchString(e.BundleSha256) {
			return fmt.Errorf("catalog entry %q: invalid bundleSha256", e.ID)
		}
	} else {
		if !repoRe.MatchString(e.Repo) || !commitSHARe.MatchString(e.Commit) {
			return fmt.Errorf("catalog entry %q: repo and 40-char commit SHA are required", e.ID)
		}
		if !sha256Re.MatchString(e.Sha256["nomi-plugin.json"]) {
			return fmt.Errorf("catalog entry %q: invalid manifest sha256", e.ID)
		}
	}
	return nil
}
