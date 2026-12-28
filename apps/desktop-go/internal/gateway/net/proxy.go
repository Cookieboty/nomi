package net

import (
	"bufio"
	"context"
	"crypto/tls"
	"encoding/base64"
	"errors"
	"fmt"
	gonet "net"
	"net/http"
	"net/url"
	"os"
	"regexp"
	"strconv"
	"strings"

	xproxy "golang.org/x/net/proxy"
)

// Proxy handling extends undici 7 EnvHttpProxyAgent + ProxyAgent:
//   - http_proxy ?? HTTP_PROXY (lowercase wins; an empty value counts as set),
//     https_proxy ?? HTTPS_PROXY, falling back to the http proxy;
//   - when neither http nor https proxy is set, falls back to all_proxy ?? ALL_PROXY;
//   - no_proxy ?? NO_PROXY re-read on every request; `*`, `host`, `.host`,
//     `*.host`, `host:port`, CIDR (including macOS short IPv4 like `169.254/16`),
//     and wildcard prefix (like `127.*`), split on comma / whitespace;
//   - every target (http and https) is tunnelled with CONNECT; socks5://,
//     socks5h:// and socks:// proxies are supported; Basic auth only when user and password.

type envFn func(string) (string, bool)

func coalesce(env envFn, keys ...string) string {
	for _, k := range keys {
		if v, ok := env(k); ok {
			return v
		}
	}
	return ""
}

func parseNoProxyCIDR(raw string) *gonet.IPNet {
	addr, bitsStr, ok := strings.Cut(raw, "/")
	if !ok || addr == "" || bitsStr == "" {
		return nil
	}
	if _, ipnet, err := gonet.ParseCIDR(raw); err == nil {
		return ipnet
	}
	// macOS scutil --proxy emits shorthand IPv4 CIDRs like "169.254/16" or "10/8".
	if strings.Contains(addr, ":") {
		return nil
	}
	parts := strings.Split(addr, ".")
	if len(parts) == 0 || len(parts) >= 4 {
		return nil
	}
	for _, p := range parts {
		n, err := strconv.Atoi(p)
		if err != nil || n < 0 || n > 255 {
			return nil
		}
	}
	for len(parts) < 4 {
		parts = append(parts, "0")
	}
	if _, ipnet, err := gonet.ParseCIDR(strings.Join(parts, ".") + "/" + bitsStr); err == nil {
		return ipnet
	}
	return nil
}

func matchNoProxyHost(entry noProxyEntry, hostname string, hostIP gonet.IP, port int) bool {
	if entry.port != 0 && entry.port != port {
		return false
	}
	if entry.cidr != nil {
		return hostIP != nil && entry.cidr.Contains(hostIP)
	}
	if entry.prefix != "" {
		return strings.HasPrefix(hostname, entry.prefix)
	}
	return hostname == entry.host || strings.HasSuffix(hostname, "."+entry.host)
}

type noProxyEntry struct {
	host   string
	port   int
	cidr   *gonet.IPNet
	prefix string
}

var hostPortRe = regexp.MustCompile(`^(.+):(\d+)$`)
var leadDotRe = regexp.MustCompile(`^\*?\.`)
var splitRe = regexp.MustCompile(`[,\s]`)

func parseNoProxy(v string) []noProxyEntry {
	var out []noProxyEntry
	for _, e := range splitRe.Split(v, -1) {
		if e == "" {
			continue
		}
		if e == "*" {
			out = append(out, noProxyEntry{host: "*"})
			continue
		}
		if cidr := parseNoProxyCIDR(e); cidr != nil {
			out = append(out, noProxyEntry{cidr: cidr})
			continue
		}
		h, p := e, 0
		if m := hostPortRe.FindStringSubmatch(e); m != nil && !strings.HasPrefix(e, "[") {
			h = m[1]
			p, _ = strconv.Atoi(m[2])
		} else if strings.HasPrefix(e, "[") {
			if idx := strings.Index(e, "]:"); idx > 0 {
				h = e[1:idx]
				p, _ = strconv.Atoi(e[idx+2:])
			}
		}
		hl := strings.ToLower(h)
		if strings.HasSuffix(hl, "*") && !strings.HasPrefix(hl, "*.") {
			out = append(out, noProxyEntry{prefix: strings.TrimSuffix(hl, "*"), port: p})
			continue
		}
		out = append(out, noProxyEntry{host: strings.ToLower(leadDotRe.ReplaceAllString(stripBrackets(h), "")), port: p})
	}
	return out
}

func shouldProxy(noProxy, hostname string, port int) bool {
	entries := parseNoProxy(noProxy)
	if len(entries) == 0 {
		return true
	}
	bare := strings.ToLower(stripBrackets(hostname))
	hostIP := gonet.ParseIP(bare)
	for _, e := range entries {
		if e.host == "*" {
			return false
		}
		if matchNoProxyHost(e, bare, hostIP, port) {
			return false
		}
	}
	return true
}

// envProxy is the proxy selection captured when the dispatcher is created.
type envProxy struct {
	env   envFn
	http  *url.URL
	https *url.URL
	err   error
}

func newEnvProxy(env envFn) *envProxy {
	if env == nil {
		env = os.LookupEnv
	}
	p := &envProxy{env: env}
	parse := func(s string) *url.URL {
		if s == "" {
			return nil
		}
		u, err := url.Parse(s)
		if err != nil || u.Host == "" {
			p.err = fmt.Errorf("invalid proxy url %q", s)
			return nil
		}
		return u
	}
	p.http = parse(coalesce(env, "http_proxy", "HTTP_PROXY"))
	p.https = parse(coalesce(env, "https_proxy", "HTTPS_PROXY"))
	if p.http == nil && p.https == nil && p.err == nil {
		rawAll := ""
		for _, k := range []string{"all_proxy", "ALL_PROXY"} {
			if v, ok := env(k); ok && strings.TrimSpace(v) != "" {
				rawAll = v
				break
			}
		}
		if all := parse(rawAll); all != nil {
			p.http = all
			p.https = all
		}
	}
	if p.https == nil && p.err == nil {
		p.https = p.http
	}
	return p
}

func (p *envProxy) signature() string {
	if p == nil {
		return ""
	}
	var hs, hss string
	if p.http != nil {
		hs = p.http.String()
	}
	if p.https != nil {
		hss = p.https.String()
	}
	return hs + "|" + hss + "|" + coalesce(p.env, "no_proxy", "NO_PROXY")
}

func normalizeStdProxyURL(u *url.URL) *url.URL {
	if u == nil {
		return nil
	}
	if strings.EqualFold(u.Scheme, "socks") {
		cp := *u
		cp.Scheme = "socks5"
		return &cp
	}
	return u
}

func activeEnvProxy() *envProxy {
	if ProxyEnvActive(os.LookupEnv) {
		return newEnvProxy(os.LookupEnv)
	}
	if FallbackProxyEnv != nil {
		if m := FallbackProxyEnv(); len(m) > 0 {
			return newEnvProxy(func(k string) (string, bool) {
				v, ok := m[k]
				return v, ok
			})
		}
	}
	return nil
}

// pick returns the proxy for a target (nil = direct). host is lowercase,
// IPv6 keeps its brackets (undici strips the port from url.host).
func (p *envProxy) pick(scheme, host string, port int) *url.URL {
	if !shouldProxy(coalesce(p.env, "no_proxy", "NO_PROXY"), strings.ToLower(host), port) {
		return nil
	}
	if scheme == "https" {
		return p.https
	}
	return p.http
}

func proxyAuth(u *url.URL) string {
	if u.User == nil {
		return ""
	}
	user := u.User.Username()
	pass, _ := u.User.Password()
	if user == "" || pass == "" {
		return ""
	}
	return "Basic " + base64.StdEncoding.EncodeToString([]byte(user+":"+pass))
}

func defaultPort(scheme string) string {
	if scheme == "https" {
		return "443"
	}
	return "80"
}

// dialViaProxy opens a tunnel to target (host:port) through proxy.
func dialViaProxy(ctx context.Context, d *gonet.Dialer, proxy *url.URL, target string) (gonet.Conn, error) {
	switch strings.ToLower(proxy.Scheme) {
	case "socks5", "socks5h", "socks":
		var auth *xproxy.Auth
		if proxy.User != nil {
			pw, _ := proxy.User.Password()
			auth = &xproxy.Auth{User: proxy.User.Username(), Password: pw}
		}
		pp := proxy.Port()
		if pp == "" {
			pp = "1080"
		}
		s, err := xproxy.SOCKS5("tcp", gonet.JoinHostPort(proxy.Hostname(), pp), auth, d)
		if err != nil {
			return nil, err
		}
		return s.(xproxy.ContextDialer).DialContext(ctx, "tcp", target)
	}
	pp := proxy.Port()
	if pp == "" {
		pp = defaultPort(proxy.Scheme)
	}
	conn, err := d.DialContext(ctx, "tcp", gonet.JoinHostPort(proxy.Hostname(), pp))
	if err != nil {
		return nil, err
	}
	if proxy.Scheme == "https" {
		tc := tls.Client(conn, &tls.Config{ServerName: proxy.Hostname()})
		if err := tc.HandshakeContext(ctx); err != nil {
			conn.Close()
			return nil, err
		}
		conn = tc
	}
	// header order exactly as undici writes it
	req := "CONNECT " + target + " HTTP/1.1\r\nhost: " + target + "\r\nconnection: close\r\n"
	if a := proxyAuth(proxy); a != "" {
		req += "proxy-authorization: " + a + "\r\n"
	}
	req += "proxy-connection: keep-alive\r\n\r\n"
	if dl, ok := ctx.Deadline(); ok {
		conn.SetDeadline(dl)
		defer conn.SetDeadline(timeZero)
	}
	if _, err := conn.Write([]byte(req)); err != nil {
		conn.Close()
		return nil, err
	}
	br := bufio.NewReader(conn)
	resp, err := http.ReadResponse(br, &http.Request{Method: http.MethodConnect})
	if err != nil {
		conn.Close()
		return nil, err
	}
	if resp.StatusCode != 200 {
		conn.Close()
		return nil, errors.New("Proxy response (" + strconv.Itoa(resp.StatusCode) + ") !== 200 when HTTP Tunneling")
	}
	if br.Buffered() > 0 {
		return &bufConn{Conn: conn, r: br}, nil
	}
	return conn, nil
}

type bufConn struct {
	gonet.Conn
	r *bufio.Reader
}

func (c *bufConn) Read(p []byte) (int, error) { return c.r.Read(p) }

// ActiveProxyURL resolves the active proxy URL for scheme://host:port from
// process env or FallbackProxyEnv. It returns (nil, nil) when direct should be used.
func ActiveProxyURL(scheme, host string, port int) (*url.URL, error) {
	ep := activeEnvProxy()
	if ep == nil {
		return nil, nil
	}
	if ep.err != nil {
		return nil, ep.err
	}
	return normalizeStdProxyURL(ep.pick(strings.ToLower(scheme), host, port)), nil
}

// HasActiveProxyForURL reports whether requests to u should tunnel through an
// active process or OS fallback proxy.
func HasActiveProxyForURL(u *url.URL) bool {
	if u == nil || u.Host == "" {
		return false
	}
	scheme := strings.ToLower(u.Scheme)
	if scheme == "wss" {
		scheme = "https"
	} else if scheme == "ws" {
		scheme = "http"
	}
	port, _ := strconv.Atoi(u.Port())
	if port == 0 {
		port, _ = strconv.Atoi(defaultPort(scheme))
	}
	px, err := ActiveProxyURL(scheme, stripBrackets(u.Hostname()), port)
	return err == nil && px != nil
}

// ProxyFromEnvOrFallback is an http.Transport.Proxy hook that prefers process
// proxy environment variables (skipping loopback when NO_PROXY is unset) and
// otherwise falls back to FallbackProxyEnv.
func ProxyFromEnvOrFallback(req *http.Request) (*url.URL, error) {
	if req == nil || req.URL == nil {
		return nil, nil
	}
	scheme := strings.ToLower(req.URL.Scheme)
	if scheme == "wss" {
		scheme = "https"
	} else if scheme == "ws" {
		scheme = "http"
	}
	host := stripBrackets(req.URL.Hostname())
	port, _ := strconv.Atoi(req.URL.Port())
	if port == 0 {
		port, _ = strconv.Atoi(defaultPort(scheme))
	}
	if ProxyEnvActive(os.LookupEnv) {
		_, hasLower := os.LookupEnv("no_proxy")
		_, hasUpper := os.LookupEnv("NO_PROXY")
		if !hasLower && !hasUpper && isLoopbackName(host) {
			return nil, nil
		}
		ep := newEnvProxy(os.LookupEnv)
		if ep.err != nil {
			return nil, ep.err
		}
		return normalizeStdProxyURL(ep.pick(scheme, host, port)), nil
	}
	if FallbackProxyEnv != nil {
		if m := FallbackProxyEnv(); len(m) > 0 {
			ep := newEnvProxy(func(k string) (string, bool) {
				v, ok := m[k]
				return v, ok
			})
			if ep.err != nil {
				return nil, ep.err
			}
			return normalizeStdProxyURL(ep.pick(scheme, host, port)), nil
		}
	}
	return nil, nil
}

// InstallDefaultHTTPProxy configures http.DefaultTransport to resolve proxies
// through ProxyFromEnvOrFallback.
func InstallDefaultHTTPProxy() {
	if tr, ok := http.DefaultTransport.(*http.Transport); ok && tr != nil {
		tr.Proxy = ProxyFromEnvOrFallback
	}
}

// DialThroughActiveProxy resolves the active proxy from process env or FallbackProxyEnv
// and opens a tunnel to scheme://host:port when a proxy applies.
// It returns (nil, false, nil) when no proxy applies (direct connection should be used).
func DialThroughActiveProxy(ctx context.Context, d *gonet.Dialer, scheme, host string, port int) (gonet.Conn, bool, error) {
	ep := activeEnvProxy()
	if ep == nil {
		return nil, false, nil
	}
	if ep.err != nil {
		return nil, true, ep.err
	}
	px := ep.pick(strings.ToLower(scheme), host, port)
	if px == nil {
		return nil, false, nil
	}
	if d == nil {
		d = &gonet.Dialer{Timeout: ConnectTimeout, KeepAlive: KeepAliveTimeout}
	}
	conn, err := dialViaProxy(ctx, d, px, gonet.JoinHostPort(host, strconv.Itoa(port)))
	return conn, true, err
}
