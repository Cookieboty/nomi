package extagents

import (
	"context"
	"net"
	"net/http"
	"net/url"
	"os/exec"
	"strings"
	"sync"
	"time"

	"github.com/Cookieboty/nomi-ai/apps/desktop-go/internal/core/coding/cli"
	gatewaynet "github.com/Cookieboty/nomi-ai/apps/desktop-go/internal/gateway/net"
	"github.com/Cookieboty/nomi-ai/apps/desktop-go/internal/jsutil"
)

// Probe checks availability of a CLI executable or HTTP endpoint for the given driver.
func (s *Service) Probe(ctx context.Context, id string) ProbeResult {
	start := time.Now()
	d, ok := s.Get(id)
	if !ok {
		return ProbeResult{
			ID:        id,
			Available: false,
			LatencyMs: time.Since(start).Milliseconds(),
			Error:     ErrNotFound.Error(),
		}
	}

	timeout := time.Duration(d.TimeoutMs) * time.Millisecond
	if timeout <= 0 || timeout > 10*time.Second {
		timeout = 5 * time.Second
	}
	probeCtx, cancel := context.WithTimeout(ctx, timeout)
	defer cancel()

	if IsHTTPProtocol(d.Protocol) {
		return probeHTTP(probeCtx, d, start)
	}
	return probeCLI(probeCtx, d, start)
}

func probeCLI(ctx context.Context, d ExternalAgentDriver, start time.Time) ProbeResult {
	res := ProbeResult{
		ID:       d.ID,
		Protocol: d.Protocol,
	}
	resolved := cli.ResolveExecutable(d.Command, cli.WithCliPath(nil), "")
	if resolved == "" {
		res.LatencyMs = time.Since(start).Milliseconds()
		res.Error = "executable not found on PATH"
		return res
	}
	res.Available = true
	res.BinaryPath = resolved

	// Best-effort version probe without failing availability if --version is unsupported.
	cmd := exec.CommandContext(ctx, resolved, "--version")
	if out, err := cmd.Output(); err == nil {
		line := strings.TrimSpace(string(out))
		if idx := strings.IndexByte(line, '\n'); idx >= 0 {
			line = strings.TrimSpace(line[:idx])
		}
		if len(line) > 120 {
			line = line[:120]
		}
		res.Version = line
	}
	res.LatencyMs = time.Since(start).Milliseconds()
	return res
}

func probeHTTP(ctx context.Context, d ExternalAgentDriver, start time.Time) ProbeResult {
	res := ProbeResult{
		ID:       d.ID,
		Protocol: d.Protocol,
	}
	client, targetURL, err := NewGuardedHTTPClient(ctx, d.Endpoint, d.Source, d.AllowLoopback, 5*time.Second)
	if err != nil {
		res.LatencyMs = time.Since(start).Milliseconds()
		res.Error = err.Error()
		return res
	}

	req, err := http.NewRequestWithContext(ctx, http.MethodGet, targetURL, nil)
	if err != nil {
		res.LatencyMs = time.Since(start).Milliseconds()
		res.Error = err.Error()
		return res
	}
	for k, v := range d.Headers {
		if strings.TrimSpace(k) != "" {
			req.Header.Set(k, v)
		}
	}

	resp, err := client.Do(req)
	if err != nil {
		res.LatencyMs = time.Since(start).Milliseconds()
		res.Error = err.Error()
		return res
	}
	defer resp.Body.Close()

	res.HTTPStatus = resp.StatusCode
	res.Available = resp.StatusCode >= 200 && resp.StatusCode < 500
	res.LatencyMs = time.Since(start).Milliseconds()
	return res
}

// NewGuardedHTTPClient builds an HTTP client that resolves and pins upstream IPs via gateway/net
// and disables HTTP redirects. Loopback access is permitted only for user-defined drivers.
func NewGuardedHTTPClient(
	ctx context.Context,
	rawEndpoint string,
	source string,
	allowLoopback bool,
	timeout time.Duration,
) (*http.Client, string, error) {
	parsed, err := url.Parse(strings.TrimSpace(rawEndpoint))
	if err != nil || parsed.Hostname() == "" {
		return nil, "", ErrInvalidDriver
	}
	isUser := source == "user" || source == ""
	allowLB := isUser && allowLoopback
	guard := gatewaynet.GuardOpts{}
	if IsLoopbackHost(rawEndpoint) {
		if !allowLB {
			return nil, "", ErrLoopbackBlocked
		}
		guard.AllowedPrivateHosts = []string{gatewaynet.HostPort(parsed)}
	}
	u, addrs, err := gatewaynet.ResolveUpstreamAddresses(ctx, rawEndpoint, guard)
	if err != nil {
		if IsLoopbackHost(rawEndpoint) {
			return nil, "", ErrLoopbackBlocked
		}
		return nil, "", err
	}
	var mu sync.Mutex
	pinned := map[string][]gatewaynet.LookupAddress{
		gatewaynet.HostPort(u): addrs,
	}
	dialer := &net.Dialer{Timeout: 10 * time.Second}
	transport := http.DefaultTransport.(*http.Transport).Clone()
	transport.Proxy = nil
	transport.DialContext = func(dctx context.Context, network, addr string) (net.Conn, error) {
		key := strings.ToLower(addr)
		_, port, splitErr := net.SplitHostPort(addr)
		if splitErr != nil {
			return nil, splitErr
		}
		mu.Lock()
		list := pinned[key]
		mu.Unlock()
		if len(list) == 0 {
			return nil, ErrLoopbackBlocked
		}
		var lastErr error
		for _, a := range list {
			conn, dialErr := dialer.DialContext(dctx, network, net.JoinHostPort(a.Address, port))
			if dialErr == nil {
				return conn, nil
			}
			lastErr = dialErr
		}
		return nil, lastErr
	}
	return &http.Client{
		Timeout:   timeout,
		Transport: transport,
		CheckRedirect: func(*http.Request, []*http.Request) error {
			return ErrLoopbackBlocked
		},
	}, u.String(), nil
}

// Unused import guard for jsutil (referenced via cli.WithCliPath signature if needed).
var _ *util.Obj
