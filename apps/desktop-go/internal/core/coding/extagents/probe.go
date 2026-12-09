package extagents

import (
	"context"
	"net/http"
	"os/exec"
	"strings"
	"time"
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
	resolved, err := exec.LookPath(d.Command)
	if err != nil {
		res.LatencyMs = time.Since(start).Milliseconds()
		res.Error = err.Error()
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
	if IsLoopbackHost(d.Endpoint) && !d.AllowLoopback {
		res.LatencyMs = time.Since(start).Milliseconds()
		res.Error = ErrLoopbackBlocked.Error()
		return res
	}

	req, err := http.NewRequestWithContext(ctx, http.MethodGet, d.Endpoint, nil)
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

	client := &http.Client{Timeout: 5 * time.Second}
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
