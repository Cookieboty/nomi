package hooks

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net"
	"net/http"
	"net/url"
	"os"
	"os/exec"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"sync"
	"time"

	"github.com/Cookieboty/nomi-ai/apps/desktop-go/internal/core/coding/cli"
	gatewaynet "github.com/Cookieboty/nomi-ai/apps/desktop-go/internal/gateway/net"
	util "github.com/Cookieboty/nomi-ai/apps/desktop-go/internal/jsutil"
	"github.com/Cookieboty/nomi-ai/apps/desktop-go/internal/procbox"
)

const (
	maxOutputBytes   = 64 * 1024
	processWaitDelay = 2 * time.Second
)

type limitedBuffer struct {
	buf       bytes.Buffer
	limit     int
	truncated bool
}

func (w *limitedBuffer) Write(p []byte) (int, error) {
	if w.limit <= 0 {
		return len(p), nil
	}
	rem := w.limit - w.buf.Len()
	if rem > 0 {
		if len(p) <= rem {
			_, _ = w.buf.Write(p)
		} else {
			_, _ = w.buf.Write(p[:rem])
			w.truncated = true
		}
	} else {
		w.truncated = true
	}
	return len(p), nil
}

func (w *limitedBuffer) String() string {
	return w.buf.String()
}

type osTreeChild struct {
	proc *os.Process
}

func (c osTreeChild) PID() int {
	if c.proc == nil {
		return 0
	}
	return c.proc.Pid
}

func (c osTreeChild) Kill(_ string) bool {
	if c.proc == nil {
		return false
	}
	return c.proc.Kill() == nil
}

func runHookRule(
	ctx context.Context,
	rule HookRule,
	payload map[string]string,
	workDir string,
	wasmEng *wasmEngine,
	wasmFn WasmInvoker,
) (HookExecution, bool, string) {
	start := time.Now()
	timeout := time.Duration(rule.TimeoutMs) * time.Millisecond
	if timeout <= 0 || timeout > MaxTimeoutMs*time.Millisecond {
		timeout = DefaultTimeoutMs * time.Millisecond
	}
	runCtx, cancel := context.WithTimeout(ctx, timeout)
	defer cancel()

	step := HookExecution{
		HookID:   rule.ID,
		HookName: rule.Name,
		Runtime:  rule.Runtime,
	}

	switch rule.Runtime {
	case RuntimeDeclarative:
		status, out, blocked, err := runDeclarative(rule, payload)
		step.Status = status
		step.Output = out
		if err != nil {
			step.Status = "error"
			step.Error = err.Error()
		}
		step.DurationMs = time.Since(start).Milliseconds()
		return step, blocked, out

	case RuntimeProcess:
		out, err := runProcess(runCtx, rule, payload, workDir)
		if err != nil {
			step.Status = "error"
			step.Error = err.Error()
		} else {
			step.Status = "applied"
			step.Output = out
		}
		step.DurationMs = time.Since(start).Milliseconds()
		return step, false, ""

	case RuntimeHTTP:
		out, err := runHTTP(runCtx, rule, payload, timeout)
		if err != nil {
			step.Status = "error"
			step.Error = err.Error()
		} else {
			step.Status = "applied"
			step.Output = out
		}
		step.DurationMs = time.Since(start).Milliseconds()
		return step, false, ""

	case RuntimeWasm:
		out, err := runWasm(runCtx, rule, payload, wasmEng, wasmFn)
		if err != nil {
			if errors.Is(err, errWasmBlocked) {
				step.Status = "blocked"
				step.Output = out
				step.DurationMs = time.Since(start).Milliseconds()
				return step, true, out
			}
			step.Status = "error"
			step.Error = err.Error()
		} else {
			step.Status = "applied"
			step.Output = out
		}
		step.DurationMs = time.Since(start).Milliseconds()
		return step, false, ""

	default:
		step.Status = "error"
		step.Error = "unsupported runtime"
		step.DurationMs = time.Since(start).Milliseconds()
		return step, false, ""
	}
}

func runDeclarative(rule HookRule, payload map[string]string) (status, out string, blocked bool, err error) {
	text := payload["text"]
	var re *regexp.Regexp
	if rule.Pattern != "" {
		re, err = regexp.Compile(rule.Pattern)
		if err != nil {
			return "error", "", false, err
		}
		if !re.MatchString(text) {
			return "skipped", "", false, nil
		}
	}

	switch rule.Action {
	case ActionPrepend:
		payload["text"] = rule.Value + text
		return "applied", payload["text"], false, nil
	case ActionAppend:
		payload["text"] = text + rule.Value
		return "applied", payload["text"], false, nil
	case ActionReplace:
		if re != nil {
			payload["text"] = re.ReplaceAllString(text, rule.Value)
		} else {
			payload["text"] = rule.Value
		}
		return "applied", payload["text"], false, nil
	case ActionBlock:
		reason := rule.Value
		if reason == "" {
			reason = "blocked by hook " + rule.ID
		}
		return "blocked", reason, true, nil
	default:
		return "applied", rule.Value, false, nil
	}
}

func runProcess(ctx context.Context, rule HookRule, payload map[string]string, workDir string) (string, error) {
	body, _ := json.Marshal(map[string]any{
		"event":   rule.Event,
		"payload": payload,
	})

	stdout := &limitedBuffer{limit: maxOutputBytes}
	stderr := &limitedBuffer{limit: maxOutputBytes}

	box := procbox.New(procbox.Config{Profile: procbox.ProfileStrict})
	defer func() { _ = box.Close() }()

	runCmd, err := box.StartFactory(func() (*exec.Cmd, error) {
		stdout.buf.Reset()
		stderr.buf.Reset()
		cmd := exec.CommandContext(ctx, rule.Command, rule.Args...)
		cmd.WaitDelay = processWaitDelay
		if workDir != "" {
			if st, statErr := os.Stat(workDir); statErr == nil && st.IsDir() {
				cmd.Dir = workDir
			}
		}
		cmd.Env = scrubEnv(os.Environ())
		cmd.Stdin = bytes.NewReader(body)
		cmd.Stdout = stdout
		cmd.Stderr = stderr
		return cmd, nil
	})
	if err != nil {
		return "", err
	}

	done := make(chan struct{})
	go func() {
		select {
		case <-ctx.Done():
			if runCmd != nil && runCmd.Process != nil {
				cli.KillProcessTree(osTreeChild{proc: runCmd.Process})
			}
			_ = box.Terminate()
		case <-done:
		}
	}()

	err = box.Wait()
	close(done)
	if err != nil {
		errMsg := strings.TrimSpace(stderr.String())
		if errMsg == "" {
			errMsg = err.Error()
		}
		return "", errors.New(errMsg)
	}
	return strings.TrimSpace(stdout.String()), nil
}

func isPluginRule(rule HookRule) bool {
	return strings.HasPrefix(rule.Source, "plugin:")
}

func matchesNetworkHostPermission(perms []string, host string) bool {
	h := strings.ToLower(strings.TrimSpace(host))
	if h == "" {
		return false
	}
	for _, perm := range perms {
		p := strings.ToLower(strings.TrimSpace(perm))
		pat, ok := strings.CutPrefix(p, "network:hosts:")
		if !ok || pat == "" {
			continue
		}
		if pat == "*" || pat == h {
			return true
		}
		if suffix, wild := strings.CutPrefix(pat, "*."); wild && suffix != "" {
			if strings.HasSuffix(h, "."+suffix) {
				return true
			}
		}
	}
	return false
}

func runHTTP(ctx context.Context, rule HookRule, payload map[string]string, timeout time.Duration) (string, error) {
	isPlugin := isPluginRule(rule)
	parsed, err := url.Parse(strings.TrimSpace(rule.Endpoint))
	if err != nil || (parsed.Scheme != "http" && parsed.Scheme != "https") || parsed.Hostname() == "" {
		return "", errors.New("hooks: invalid http endpoint")
	}
	if isPlugin {
		if !matchesNetworkHostPermission(rule.GrantedPermissions, parsed.Hostname()) {
			return "", fmt.Errorf("hooks: missing network:hosts permission for %s", parsed.Hostname())
		}
	}

	initialGuard := gatewaynet.GuardOpts{}
	if !isPlugin && isLoopbackURL(rule.Endpoint) {
		if !rule.AllowLoopback {
			return "", ErrLoopbackBlocked
		}
		initialGuard.AllowedPrivateHosts = []string{gatewaynet.HostPort(parsed)}
	}

	u, _, isLiteralIP, err := gatewaynet.ValidateUpstreamURL(rule.Endpoint, initialGuard)
	if err != nil {
		if isLoopbackURL(rule.Endpoint) {
			return "", ErrLoopbackBlocked
		}
		return "", err
	}
	var pinMu sync.Mutex
	pinned := map[string][]gatewaynet.LookupAddress{}
	proxiedHosts := map[string]string{}
	initKey := gatewaynet.HostPort(u)
	if !isLiteralIP && !gatewaynet.IsPrivateHost(u.Hostname()) && gatewaynet.HasActiveProxyForURL(u) {
		proxiedHosts[initKey] = u.Scheme
	} else {
		var addrs []gatewaynet.LookupAddress
		u, addrs, err = gatewaynet.ResolveUpstreamAddresses(ctx, rule.Endpoint, initialGuard)
		if err != nil {
			if isLoopbackURL(rule.Endpoint) {
				return "", ErrLoopbackBlocked
			}
			return "", err
		}
		pinned[gatewaynet.HostPort(u)] = addrs
	}

	dialer := &net.Dialer{Timeout: 10 * time.Second}
	transport := http.DefaultTransport.(*http.Transport).Clone()
	transport.Proxy = nil
	transport.DisableKeepAlives = true
	defer transport.CloseIdleConnections()
	transport.DialContext = func(dctx context.Context, network, addr string) (net.Conn, error) {
		key := strings.ToLower(addr)
		host, port, splitErr := net.SplitHostPort(addr)
		if splitErr != nil {
			return nil, splitErr
		}
		pinMu.Lock()
		scheme, isProxied := proxiedHosts[key]
		list := pinned[key]
		pinMu.Unlock()
		if isProxied {
			portNum, _ := strconv.Atoi(port)
			if portNum == 0 {
				if scheme == "https" {
					portNum = 443
				} else {
					portNum = 80
				}
			}
			if conn, usedProxy, perr := gatewaynet.DialThroughActiveProxy(dctx, dialer, scheme, host, portNum); usedProxy {
				return conn, perr
			}
			// Fallback to direct guarded resolution if proxy disappeared mid-flight.
			_, directAddrs, derr := gatewaynet.ResolveUpstreamAddresses(dctx, scheme+"://"+addr+"/", gatewaynet.GuardOpts{})
			if derr != nil {
				return nil, derr
			}
			list = directAddrs
		}
		if len(list) == 0 {
			return nil, errors.New("hooks: unverified upstream dial blocked")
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

	client := &http.Client{
		Timeout:   timeout,
		Transport: transport,
		CheckRedirect: func(req *http.Request, via []*http.Request) error {
			if len(via) >= 5 {
				return errors.New("hooks: too many redirects")
			}
			if isPlugin && !matchesNetworkHostPermission(rule.GrantedPermissions, req.URL.Hostname()) {
				return fmt.Errorf("hooks: redirect host %s not permitted", req.URL.Hostname())
			}
			// Redirect targets never inherit loopback opt-in.
			ru, _, rLit, rErr := gatewaynet.ValidateUpstreamURL(req.URL.String(), gatewaynet.GuardOpts{})
			if rErr != nil {
				return rErr
			}
			rKey := gatewaynet.HostPort(ru)
			if !rLit && !gatewaynet.IsPrivateHost(ru.Hostname()) && gatewaynet.HasActiveProxyForURL(ru) {
				pinMu.Lock()
				proxiedHosts[rKey] = ru.Scheme
				pinMu.Unlock()
				return nil
			}
			ru, rAddrs, rErr := gatewaynet.ResolveUpstreamAddresses(req.Context(), req.URL.String(), gatewaynet.GuardOpts{})
			if rErr != nil {
				return rErr
			}
			pinMu.Lock()
			pinned[gatewaynet.HostPort(ru)] = rAddrs
			pinMu.Unlock()
			return nil
		},
	}

	body, _ := json.Marshal(map[string]any{
		"event":   rule.Event,
		"payload": payload,
	})
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, u.String(), bytes.NewReader(body))
	if err != nil {
		return "", err
	}
	req.Header.Set("Content-Type", "application/json")
	for k, v := range rule.Headers {
		if strings.TrimSpace(k) != "" {
			req.Header.Set(k, v)
		}
	}

	resp, err := client.Do(req)
	if err != nil {
		return "", err
	}
	defer resp.Body.Close()

	rawResp, _ := io.ReadAll(io.LimitReader(resp.Body, maxOutputBytes))
	if resp.StatusCode < 200 || resp.StatusCode >= 300 {
		return "", fmt.Errorf("http status %d: %s", resp.StatusCode, strings.TrimSpace(string(rawResp)))
	}
	return strings.TrimSpace(string(rawResp)), nil
}

func runWasm(ctx context.Context, rule HookRule, payload map[string]string, wasmEng *wasmEngine, wasmFn WasmInvoker) (string, error) {
	if wasmFn != nil {
		return wasmFn(ctx, rule, payload)
	}
	return runWasmModule(ctx, wasmEng, rule, payload)
}

func scrubEnv(base []string) []string {
	obj := util.NewObj()
	for _, entry := range base {
		k, v, ok := strings.Cut(entry, "=")
		if !ok {
			continue
		}
		obj.Set(k, v)
	}
	cleaned, _ := cli.ScrubSecretEnv(obj, nil)
	keys := cleaned.Keys()
	out := make([]string, 0, len(keys))
	for _, k := range keys {
		v, _ := cleaned.Get(k).(string)
		out = append(out, k+"="+v)
	}
	return out
}

func hasPermission(perms []string, want string) bool {
	return slices.Contains(perms, want)
}
