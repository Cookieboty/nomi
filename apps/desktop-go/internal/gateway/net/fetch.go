package net

import (
	"context"
	"crypto/tls"
	"errors"
	gonet "net"
	"net/http"
	"os"
	"strconv"
	"sync"
	"time"
)

// Timeouts / pool sizes of the upstream fetch.
const (
	ConnectTimeout   = 10 * time.Second
	HeadersTimeout   = 60 * time.Second
	KeepAliveTimeout = 30 * time.Second
	MaxConnsPerHost  = 32
)

type pinKey struct{}
type targetKey struct{}

type target struct {
	scheme, host string
	port         int
}

type pin struct {
	host  string
	addrs []LookupAddress
}

var timeZero time.Time

// FallbackProxyEnv optionally supplies proxy env vars (e.g. from macOS/Windows system proxy
// or login shell) when FetchOptions.Env is nil and process env has no proxy configured.
var FallbackProxyEnv func() map[string]string

// ProxyEnvActive reports whether any HTTP/HTTPS/ALL proxy variable is set.
func ProxyEnvActive(env func(string) (string, bool)) bool {
	if env == nil {
		env = os.LookupEnv
	}
	for _, k := range []string{"HTTPS_PROXY", "https_proxy", "HTTP_PROXY", "http_proxy", "ALL_PROXY", "all_proxy"} {
		if v, _ := env(k); v != "" {
			return true
		}
	}
	return false
}

// FetchOptions is CreateUpstreamFetchOptions.
type FetchOptions struct {
	GetGuard       func() GuardOpts
	ConnectTimeout time.Duration
	HeadersTimeout time.Duration
	// Env overrides os.LookupEnv (tests).
	Env func(string) (string, bool)
}

// UpstreamFetch sends req after validating its URL, dialing only the
// addresses validated for this request (no second DNS lookup, no redirects).
type UpstreamFetch func(req *http.Request) (*http.Response, error)

// NewTransport is createUpstreamDispatcher.
func NewTransport(o FetchOptions) *http.Transport {
	getGuard := o.GetGuard
	if getGuard == nil {
		getGuard = func() GuardOpts { return GuardOpts{} }
	}
	ct := o.ConnectTimeout
	if ct == 0 {
		ct = ConnectTimeout
	}
	ht := o.HeadersTimeout
	if ht == 0 {
		ht = HeadersTimeout
	}
	d := &gonet.Dialer{Timeout: ct, KeepAlive: KeepAliveTimeout}
	var staticEP *envProxy
	if o.Env != nil && ProxyEnvActive(o.Env) {
		staticEP = newEnvProxy(o.Env)
	}
	var tr *http.Transport
	var proxySigMu sync.Mutex
	var hasLastProxySig bool
	var lastProxySig string
	resolveProxy := func() *envProxy {
		var ep *envProxy
		if o.Env != nil {
			ep = staticEP
		} else {
			ep = activeEnvProxy()
		}
		sig := ep.signature()
		proxySigMu.Lock()
		changed := hasLastProxySig && sig != lastProxySig
		hasLastProxySig = true
		lastProxySig = sig
		proxySigMu.Unlock()
		if changed && tr != nil {
			tr.CloseIdleConnections()
		}
		return ep
	}
	direct := func(ctx context.Context, network, addr string) (gonet.Conn, error) {
		host, port, err := gonet.SplitHostPort(addr)
		if err != nil {
			return nil, err
		}
		var addrs []LookupAddress
		if p, ok := ctx.Value(pinKey{}).(*pin); ok && p.host == host && len(p.addrs) > 0 {
			addrs = p.addrs
		} else {
			raw := "http://" + URLHost(host) + "/"
			_, addrs, err = ResolveUpstreamAddresses(ctx, raw, getGuard())
			if err != nil {
				return nil, err
			}
		}
		var last error
		for _, a := range addrs {
			c, err := d.DialContext(ctx, network, gonet.JoinHostPort(a.Address, port))
			if err == nil {
				return c, nil
			}
			last = err
		}
		if last == nil {
			last = errors.New("ENOTFOUND " + host)
		}
		return nil, last
	}
	dial := func(ctx context.Context, network, addr string) (gonet.Conn, error) {
		if ep := resolveProxy(); ep != nil {
			if ep.err != nil {
				return nil, ep.err
			}
			if t, ok := ctx.Value(targetKey{}).(*target); ok {
				if px := ep.pick(t.scheme, t.host, t.port); px != nil {
					cctx, cancel := context.WithTimeout(ctx, ct)
					defer cancel()
					return dialViaProxy(cctx, d, px, addr)
				}
			}
		}
		return direct(ctx, network, addr)
	}
	tr = &http.Transport{
		Proxy:                 nil,
		DialContext:           dial,
		MaxConnsPerHost:       MaxConnsPerHost,
		MaxIdleConnsPerHost:   MaxConnsPerHost,
		IdleConnTimeout:       KeepAliveTimeout,
		ResponseHeaderTimeout: ht,
		TLSHandshakeTimeout:   ct,
		// undici speaks HTTP/1.1 only (allowH2 defaults to false)
		ForceAttemptHTTP2: false,
		// accept-encoding 与解码按 undici 自己做（decode.go），不用 net/http 的透明 gzip
		DisableCompression: true,
		TLSNextProto:       map[string]func(string, *tls.Conn) http.RoundTripper{},
	}
	return tr
}

// CreateUpstreamFetch is createUpstreamFetch.
func CreateUpstreamFetch(o FetchOptions) UpstreamFetch {
	fn, _ := CreateUpstreamFetchWithClose(o)
	return fn
}

// CreateUpstreamFetchWithClose returns an UpstreamFetch along with a close hook
// that releases idle connections held by its underlying HTTP client.
func CreateUpstreamFetchWithClose(o FetchOptions) (UpstreamFetch, func()) {
	var once sync.Once
	var client *http.Client
	var proxySigMu sync.Mutex
	var hasLastSig bool
	var lastSig string
	resolveActiveEP := func() *envProxy {
		if o.Env != nil {
			if ProxyEnvActive(o.Env) {
				return newEnvProxy(o.Env)
			}
			return nil
		}
		return activeEnvProxy()
	}
	getGuard := o.GetGuard
	if getGuard == nil {
		getGuard = func() GuardOpts { return GuardOpts{} }
	}
	fetch := func(req *http.Request) (*http.Response, error) {
		guard := getGuard()
		u, addrs, isLiteralIP, err := ValidateUpstreamURL(req.URL.String(), guard)
		if err != nil {
			return nil, err
		}
		h := u.Host
		if p := u.Port(); p != "" {
			h = h[:len(h)-len(p)-1]
		}
		port, _ := strconv.Atoi(u.Port())
		if port == 0 {
			port, _ = strconv.Atoi(defaultPort(u.Scheme))
		}
		ep := resolveActiveEP()
		sig := ep.signature()
		proxied := false
		if !isLiteralIP && guard.LookupAll == nil && ep != nil && ep.err == nil && ep.pick(u.Scheme, h, port) != nil {
			proxied = true
		}
		if !isLiteralIP && !proxied {
			u, addrs, err = ResolveUpstreamAddresses(req.Context(), req.URL.String(), guard)
			if err != nil {
				return nil, err
			}
		}
		once.Do(func() {
			client = &http.Client{
				Transport:     NewTransport(o),
				CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse },
			}
		})
		proxySigMu.Lock()
		sigChanged := hasLastSig && sig != lastSig
		hasLastSig = true
		lastSig = sig
		proxySigMu.Unlock()
		if sigChanged {
			client.CloseIdleConnections()
		}
		ctx := req.Context()
		if len(addrs) > 0 {
			ctx = context.WithValue(ctx, pinKey{}, &pin{host: stripBrackets(u.Hostname()), addrs: addrs})
		}
		ctx = context.WithValue(ctx, targetKey{}, &target{scheme: u.Scheme, host: h, port: port})
		req.URL.Host = u.Host
		fetchDefaultHeaders(req.Header)
		acceptEncodingDefaults(req)
		resp, err := client.Do(req.WithContext(ctx))
		if err != nil {
			return nil, err
		}
		if err := decodeResponse(req.Method, resp); err != nil {
			return nil, err
		}
		return resp, nil
	}
	closeIdle := func() {
		if client != nil {
			client.CloseIdleConnections()
		}
	}
	return fetch, closeIdle
}

var (
	sharedOnce  sync.Once
	sharedFetch UpstreamFetch
)

// DefaultUpstreamFetch is defaultUpstreamFetch.
func DefaultUpstreamFetch() UpstreamFetch {
	sharedOnce.Do(func() { sharedFetch = CreateUpstreamFetch(FetchOptions{}) })
	return sharedFetch
}

// fetchDefaultHeaders adds the request headers Node's fetch (undici) sends
// when the caller did not set them (accept-encoding: see decode.go).
func fetchDefaultHeaders(h http.Header) {
	for _, kv := range [][2]string{{"Accept", "*/*"}, {"Accept-Language", "*"}, {"Sec-Fetch-Mode", "cors"}, {"User-Agent", "undici"}} {
		if _, ok := h[kv[0]]; !ok && h.Get(kv[0]) == "" {
			h.Set(kv[0], kv[1])
		}
	}
}
