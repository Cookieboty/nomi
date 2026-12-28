package cli

import (
	"io"
	"net"
	"net/http"
	"net/url"
	"regexp"
	"strings"
	"time"
)

var pacDirectiveRe = regexp.MustCompile(`(?i)\b(PROXY|HTTP|HTTPS|SOCKS5|SOCKS)\s+([^\s;"'` + "`" + `,)]+)`)

func normalizeProxyURL(raw, defaultScheme string) string {
	s := strings.TrimSpace(raw)
	if s == "" {
		return ""
	}
	if strings.Contains(s, "://") {
		return s
	}
	return defaultScheme + "://" + s
}

func formatProxyOverrideEntry(raw string) string {
	s := strings.TrimSpace(raw)
	if s == "" || strings.EqualFold(s, "<local>") {
		return ""
	}
	if strings.HasPrefix(s, "*.") {
		return "." + s[2:]
	}
	return s
}

func mirrorAllProxyToHTTP(res map[string]string) {
	all := res["all_proxy"]
	if all == "" {
		all = res["ALL_PROXY"]
	}
	if all == "" || res["http_proxy"] != "" || res["https_proxy"] != "" {
		return
	}
	low := strings.ToLower(all)
	if strings.HasPrefix(low, "socks5h://") {
		all = "socks5://" + all[len("socks5h://"):]
	} else if !strings.HasPrefix(low, "http://") && !strings.HasPrefix(low, "https://") && !strings.HasPrefix(low, "socks5://") {
		return
	}
	res["http_proxy"] = all
	res["HTTP_PROXY"] = all
	res["https_proxy"] = all
	res["HTTPS_PROXY"] = all
}

// ParsePACProxy extracts proxy endpoints from a PAC JavaScript payload.
func ParsePACProxy(pacBody string) map[string]string {
	if strings.TrimSpace(pacBody) == "" {
		return nil
	}
	res := map[string]string{}
	for _, m := range pacDirectiveRe.FindAllStringSubmatch(pacBody, -1) {
		kind := strings.ToUpper(m[1])
		hp := strings.TrimSpace(m[2])
		host, port, err := net.SplitHostPort(hp)
		if err != nil || host == "" || port == "" {
			continue
		}
		target := net.JoinHostPort(host, port)
		switch kind {
		case "PROXY", "HTTP", "HTTPS":
			if res["http_proxy"] == "" {
				u := "http://" + target
				res["http_proxy"] = u
				res["HTTP_PROXY"] = u
				res["https_proxy"] = u
				res["HTTPS_PROXY"] = u
			}
		case "SOCKS5", "SOCKS":
			if res["all_proxy"] == "" {
				u := "socks5://" + target
				res["all_proxy"] = u
				res["ALL_PROXY"] = u
			}
		}
	}
	if len(res) == 0 {
		return nil
	}
	mirrorAllProxyToHTTP(res)
	return res
}

func isLoopbackPACURL(raw string) (*url.URL, bool) {
	u, err := url.Parse(strings.TrimSpace(raw))
	if err != nil || !strings.EqualFold(u.Scheme, "http") || u.Host == "" {
		return nil, false
	}
	h := strings.ToLower(strings.TrimSpace(u.Hostname()))
	if h == "localhost" || h == "127.0.0.1" || h == "::1" {
		return u, true
	}
	if ip := net.ParseIP(h); ip != nil && ip.IsLoopback() {
		return u, true
	}
	return nil, false
}

func fetchLoopbackPAC(raw string) string {
	u, ok := isLoopbackPACURL(raw)
	if !ok {
		return ""
	}
	client := &http.Client{
		Timeout:   500 * time.Millisecond,
		Transport: &http.Transport{Proxy: nil},
	}
	resp, err := client.Get(u.String())
	if err != nil {
		return ""
	}
	defer resp.Body.Close()
	if resp.StatusCode < 200 || resp.StatusCode >= 300 {
		return ""
	}
	b, err := io.ReadAll(io.LimitReader(resp.Body, 256*1024))
	if err != nil {
		return ""
	}
	return string(b)
}

// ParseWindowsSystemProxy keeps compatibility with callers expecting the legacy parser name.
func ParseWindowsSystemProxy(enable uint64, server, override string) map[string]string {
	return ParseWindowsProxySettingsWithPAC(enable, server, override, "", nil)
}

// ParseWindowsProxySettings parses WinINet Registry values (ProxyEnable, ProxyServer, ProxyOverride)
// into lowercase and uppercase HTTP/HTTPS/ALL/NO_PROXY variables suitable for CLI subprocesses.
func ParseWindowsProxySettings(enable uint64, server, override string) map[string]string {
	return ParseWindowsProxySettingsWithPAC(enable, server, override, "", nil)
}

// ParseWindowsProxySettingsWithPAC parses WinINet Registry values and falls back to AutoConfigURL PAC when ProxyEnable is 0.
func ParseWindowsProxySettingsWithPAC(enable uint64, server, override, autoConfigURL string, fetchPAC func(string) string) map[string]string {
	server = strings.TrimSpace(server)
	res := map[string]string{}
	if enable != 0 && server != "" {
		if strings.Contains(server, "=") {
			var socks string
			for _, part := range strings.Split(server, ";") {
				k, v, ok := strings.Cut(part, "=")
				if !ok {
					continue
				}
				v = strings.TrimSpace(v)
				if v == "" {
					continue
				}
				switch strings.ToLower(strings.TrimSpace(k)) {
				case "http":
					if u := normalizeProxyURL(v, "http"); u != "" {
						res["http_proxy"] = u
						res["HTTP_PROXY"] = u
					}
				case "https":
					// Windows WinINet "https=host:port" specifies an HTTP CONNECT proxy, not TLS-to-proxy.
					if u := normalizeProxyURL(v, "http"); u != "" {
						res["https_proxy"] = u
						res["HTTPS_PROXY"] = u
					}
				case "socks", "socks5":
					if u := normalizeProxyURL(v, "socks5"); u != "" {
						socks = u
					}
				}
			}
			// Only emit all_proxy when HTTP/HTTPS are unset so CLIs without SOCKS5 support do not fail.
			if len(res) == 0 && socks != "" {
				res["all_proxy"] = socks
				res["ALL_PROXY"] = socks
			}
		} else if u := normalizeProxyURL(server, "http"); u != "" {
			res["http_proxy"] = u
			res["HTTP_PROXY"] = u
			res["https_proxy"] = u
			res["HTTPS_PROXY"] = u
		}
	}
	if len(res) == 0 && strings.TrimSpace(autoConfigURL) != "" && fetchPAC != nil {
		if pac := ParsePACProxy(fetchPAC(autoConfigURL)); len(pac) > 0 {
			res = pac
		}
	}
	if len(res) == 0 {
		return nil
	}
	mirrorAllProxyToHTTP(res)

	var noProxy []string
	for _, entry := range strings.Split(override, ";") {
		if formatted := formatProxyOverrideEntry(entry); formatted != "" {
			noProxy = append(noProxy, formatted)
		}
	}
	if len(noProxy) > 0 {
		joined := strings.Join(noProxy, ",")
		res["no_proxy"] = joined
		res["NO_PROXY"] = joined
	}
	return res
}

// ParseDarwinScutilProxy parses `scutil --proxy` output into proxy environment variables.
func ParseDarwinScutilProxy(out string) map[string]string {
	return ParseDarwinScutilProxyWithPAC(out, nil)
}

// ParseDarwinScutilProxyWithPAC parses `scutil --proxy` output, falling back to loopback PAC when ProxyAutoConfigEnable is 1.
func ParseDarwinScutilProxyWithPAC(out string, fetchPAC func(string) string) map[string]string {
	kv := map[string]string{}
	var exceptions []string
	inExceptions := false
	for _, rawLine := range strings.Split(strings.ReplaceAll(out, "\r\n", "\n"), "\n") {
		trimmed := strings.TrimSpace(rawLine)
		if trimmed == "" {
			continue
		}
		if inExceptions {
			if trimmed == "}" {
				inExceptions = false
				continue
			}
			if _, val, ok := strings.Cut(trimmed, ":"); ok {
				if formatted := formatProxyOverrideEntry(val); formatted != "" {
					exceptions = append(exceptions, formatted)
				}
			}
			continue
		}
		if strings.HasPrefix(trimmed, "ExceptionsList") && strings.Contains(trimmed, "{") {
			inExceptions = true
			continue
		}
		if k, v, ok := strings.Cut(trimmed, ":"); ok {
			kv[strings.TrimSpace(k)] = strings.TrimSpace(v)
		}
	}

	res := map[string]string{}
	if kv["HTTPEnable"] == "1" && kv["HTTPProxy"] != "" && kv["HTTPPort"] != "" {
		u := "http://" + net.JoinHostPort(kv["HTTPProxy"], kv["HTTPPort"])
		res["http_proxy"] = u
		res["HTTP_PROXY"] = u
	}
	if kv["HTTPSEnable"] == "1" && kv["HTTPSProxy"] != "" && kv["HTTPSPort"] != "" {
		u := "http://" + net.JoinHostPort(kv["HTTPSProxy"], kv["HTTPSPort"])
		res["https_proxy"] = u
		res["HTTPS_PROXY"] = u
	}
	// Only emit all_proxy when HTTP/HTTPS are unset so CLIs without SOCKS5 support do not fail.
	if len(res) == 0 && kv["SOCKSEnable"] == "1" && kv["SOCKSProxy"] != "" && kv["SOCKSPort"] != "" && kv["SOCKSPort"] != "0" {
		u := "socks5://" + net.JoinHostPort(kv["SOCKSProxy"], kv["SOCKSPort"])
		res["all_proxy"] = u
		res["ALL_PROXY"] = u
	}
	if len(res) == 0 && kv["ProxyAutoConfigEnable"] == "1" && kv["ProxyAutoConfigURLString"] != "" && fetchPAC != nil {
		if pac := ParsePACProxy(fetchPAC(kv["ProxyAutoConfigURLString"])); len(pac) > 0 {
			res = pac
		}
	}
	if len(res) == 0 {
		return nil
	}
	mirrorAllProxyToHTTP(res)
	if len(exceptions) > 0 {
		joined := strings.Join(exceptions, ",")
		res["no_proxy"] = joined
		res["NO_PROXY"] = joined
	}
	return res
}

func trimGSettingsValue(raw string) string {
	s := strings.TrimSpace(raw)
	if len(s) >= 2 && ((s[0] == '\'' && s[len(s)-1] == '\'') || (s[0] == '"' && s[len(s)-1] == '"')) {
		return s[1 : len(s)-1]
	}
	return s
}

func parseGSettingsIgnoreHosts(raw string) string {
	s := strings.TrimSpace(raw)
	if s == "" || s == "@as []" {
		return ""
	}
	s = strings.TrimPrefix(s, "[")
	s = strings.TrimSuffix(s, "]")
	var out []string
	for _, part := range strings.Split(s, ",") {
		entry := formatProxyOverrideEntry(trimGSettingsValue(part))
		if entry != "" {
			out = append(out, entry)
		}
	}
	return strings.Join(out, ",")
}

func formatHostPortProxyURL(host, port, scheme string) string {
	h := trimGSettingsValue(host)
	p := trimGSettingsValue(port)
	if h == "" || p == "" || p == "0" {
		return ""
	}
	if strings.Contains(h, "://") {
		return h
	}
	return scheme + "://" + net.JoinHostPort(h, p)
}

// ParseGSettingsProxy parses GNOME gsettings org.gnome.system.proxy values into proxy env vars.
func ParseGSettingsProxy(mode, httpHost, httpPort, httpsHost, httpsPort, socksHost, socksPort, ignoreHosts, autoConfigURL string, fetchPAC func(string) string) map[string]string {
	m := strings.ToLower(trimGSettingsValue(mode))
	res := map[string]string{}
	switch m {
	case "manual":
		if u := formatHostPortProxyURL(httpHost, httpPort, "http"); u != "" {
			res["http_proxy"] = u
			res["HTTP_PROXY"] = u
		}
		if u := formatHostPortProxyURL(httpsHost, httpsPort, "http"); u != "" {
			res["https_proxy"] = u
			res["HTTPS_PROXY"] = u
		}
		if len(res) == 0 {
			if u := formatHostPortProxyURL(socksHost, socksPort, "socks5"); u != "" {
				res["all_proxy"] = u
				res["ALL_PROXY"] = u
			}
		}
	case "auto":
		pacURL := trimGSettingsValue(autoConfigURL)
		if pacURL != "" && fetchPAC != nil {
			if pac := ParsePACProxy(fetchPAC(pacURL)); len(pac) > 0 {
				res = pac
			}
		}
	default:
		return nil
	}
	if len(res) == 0 {
		return nil
	}
	mirrorAllProxyToHTTP(res)
	if joined := parseGSettingsIgnoreHosts(ignoreHosts); joined != "" {
		res["no_proxy"] = joined
		res["NO_PROXY"] = joined
	}
	return res
}

func normalizeKDEProxyValue(raw, defaultScheme string) string {
	s := strings.TrimSpace(raw)
	if s == "" {
		return ""
	}
	// KDE kioslaverc writes endpoints as "http://127.0.0.1 7890" (space between host and port).
	if fields := strings.Fields(s); len(fields) == 2 {
		base, port := fields[0], fields[1]
		scheme := defaultScheme
		host := base
		if sch, rest, ok := strings.Cut(base, "://"); ok {
			scheme = strings.ToLower(sch)
			host = rest
		}
		host = strings.TrimSuffix(strings.TrimPrefix(host, "["), "]")
		if host != "" && port != "" && port != "0" {
			if scheme == "socks" {
				scheme = "socks5"
			}
			return scheme + "://" + net.JoinHostPort(host, port)
		}
	}
	return normalizeProxyURL(s, defaultScheme)
}

// ParseKDEKioslavercProxy parses KDE kioslaverc [Proxy Settings] into proxy env vars.
func ParseKDEKioslavercProxy(content string, fetchPAC func(string) string) map[string]string {
	inSection := false
	kv := map[string]string{}
	for _, rawLine := range strings.Split(strings.ReplaceAll(content, "\r\n", "\n"), "\n") {
		line := strings.TrimSpace(rawLine)
		if line == "" || strings.HasPrefix(line, "#") || strings.HasPrefix(line, ";") {
			continue
		}
		if strings.HasPrefix(line, "[") && strings.HasSuffix(line, "]") {
			inSection = strings.EqualFold(strings.TrimSpace(line[1:len(line)-1]), "Proxy Settings")
			continue
		}
		if !inSection {
			continue
		}
		if k, v, ok := strings.Cut(line, "="); ok {
			kv[strings.TrimSpace(k)] = strings.TrimSpace(v)
		}
	}

	res := map[string]string{}
	switch kv["ProxyType"] {
	case "1":
		if u := normalizeKDEProxyValue(kv["httpProxy"], "http"); u != "" {
			res["http_proxy"] = u
			res["HTTP_PROXY"] = u
		}
		if u := normalizeKDEProxyValue(kv["httpsProxy"], "http"); u != "" {
			res["https_proxy"] = u
			res["HTTPS_PROXY"] = u
		}
		if len(res) == 0 {
			if u := normalizeKDEProxyValue(kv["socksProxy"], "socks5"); u != "" {
				res["all_proxy"] = u
				res["ALL_PROXY"] = u
			}
		}
	case "2":
		if pacURL := kv["Proxy Config Script"]; pacURL != "" && fetchPAC != nil {
			if pac := ParsePACProxy(fetchPAC(pacURL)); len(pac) > 0 {
				res = pac
			}
		}
	default:
		return nil
	}
	if len(res) == 0 {
		return nil
	}
	mirrorAllProxyToHTTP(res)
	if rawNo := kv["NoProxyFor"]; rawNo != "" {
		var parts []string
		for _, p := range strings.FieldsFunc(rawNo, func(r rune) bool { return r == ',' || r == ';' }) {
			if entry := formatProxyOverrideEntry(p); entry != "" {
				parts = append(parts, entry)
			}
		}
		if len(parts) > 0 {
			joined := strings.Join(parts, ",")
			res["no_proxy"] = joined
			res["NO_PROXY"] = joined
		}
	}
	return res
}
