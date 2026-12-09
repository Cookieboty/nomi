package hooks

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"os"
	"os/exec"
	"regexp"
	"strings"
	"time"
)

const maxOutputBytes = 64 * 1024

func runHookRule(ctx context.Context, rule HookRule, payload map[string]string, wasmFn WasmInvoker) (HookExecution, bool, string) {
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
		out, err := runProcess(runCtx, rule, payload)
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
		out, err := runWasm(runCtx, rule, payload, wasmFn)
		if err != nil {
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

func runProcess(ctx context.Context, rule HookRule, payload map[string]string) (string, error) {
	cmd := exec.CommandContext(ctx, rule.Command, rule.Args...)
	cmd.Env = scrubEnv(os.Environ())

	body, _ := json.Marshal(map[string]any{
		"event":   rule.Event,
		"payload": payload,
	})
	cmd.Stdin = bytes.NewReader(body)

	var stdout bytes.Buffer
	var stderr bytes.Buffer
	cmd.Stdout = &stdout
	cmd.Stderr = &stderr

	if err := cmd.Run(); err != nil {
		errMsg := strings.TrimSpace(stderr.String())
		if errMsg == "" {
			errMsg = err.Error()
		}
		return "", errors.New(errMsg)
	}
	out := stdout.String()
	if len(out) > maxOutputBytes {
		out = out[:maxOutputBytes]
	}
	return strings.TrimSpace(out), nil
}

func runHTTP(ctx context.Context, rule HookRule, payload map[string]string, timeout time.Duration) (string, error) {
	if isLoopbackURL(rule.Endpoint) && !rule.AllowLoopback {
		return "", ErrLoopbackBlocked
	}
	body, _ := json.Marshal(map[string]any{
		"event":   rule.Event,
		"payload": payload,
	})
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, rule.Endpoint, bytes.NewReader(body))
	if err != nil {
		return "", err
	}
	req.Header.Set("Content-Type", "application/json")
	for k, v := range rule.Headers {
		if strings.TrimSpace(k) != "" {
			req.Header.Set(k, v)
		}
	}

	client := &http.Client{Timeout: timeout}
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

func runWasm(ctx context.Context, rule HookRule, payload map[string]string, wasmFn WasmInvoker) (string, error) {
	if wasmFn != nil {
		return wasmFn(ctx, rule, payload)
	}
	if strings.TrimSpace(rule.WasmEntry) == "" {
		return "", errors.New("missing wasmEntry")
	}
	raw, err := os.ReadFile(rule.WasmEntry)
	if err != nil {
		return "", err
	}
	if len(raw) < 4 || string(raw[:4]) != "\x00asm" {
		return "", errors.New("invalid wasm module magic header")
	}
	return "wasm module verified", nil
}

func scrubEnv(base []string) []string {
	out := make([]string, 0, len(base))
	for _, entry := range base {
		k, _, ok := strings.Cut(entry, "=")
		if !ok {
			continue
		}
		upper := strings.ToUpper(strings.TrimSpace(k))
		if strings.Contains(upper, "_KEY") ||
			strings.Contains(upper, "_TOKEN") ||
			strings.Contains(upper, "_SECRET") ||
			strings.Contains(upper, "_PASSWORD") ||
			strings.Contains(upper, "_CREDENTIAL") {
			continue
		}
		out = append(out, entry)
	}
	return out
}
