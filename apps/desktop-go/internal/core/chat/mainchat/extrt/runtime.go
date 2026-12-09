// Package extrt connects enabled external agent drivers (exec / HTTP / stream-json) to managed main chat.
// ACP drivers are registered through acprt with BackendID "ext.<id>" instead.
package extrt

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
	"path/filepath"
	"strings"
	"sync"
	"time"

	cr "github.com/Cookieboty/nomi-ai/apps/desktop-go/internal/core/chat/conversationruntime"
	"github.com/Cookieboty/nomi-ai/apps/desktop-go/internal/core/coding/extagents"
	"github.com/google/uuid"
)

const backendPrefix = "ext."

// BackendID returns the managed-runtime backend id for a driver.
func BackendID(driverID string) string {
	id := extagents.NormalizeID(driverID)
	if id == "" {
		return ""
	}
	return backendPrefix + id
}

// ParseDriverID extracts the driver id from a managed backend id.
func ParseDriverID(backend string) (string, bool) {
	if !strings.HasPrefix(backend, backendPrefix) {
		return "", false
	}
	id := extagents.NormalizeID(strings.TrimPrefix(backend, backendPrefix))
	if id == "" {
		return "", false
	}
	return id, true
}

// IsExternalBackend reports whether backend is an external-driver managed id.
func IsExternalBackend(backend string) bool {
	_, ok := ParseDriverID(backend)
	return ok
}

// CheckWorkspaceFn validates a working directory before spawning native processes.
type CheckWorkspaceFn func(dir string) string

// Factory builds managed Targets for one external driver snapshot.
type Factory struct {
	driver   extagents.ExternalAgentDriver
	cwd      func(convID string) (string, error)
	checkCwd CheckWorkspaceFn
	launch   func(id, prompt, cwd string) (extagents.LaunchSpec, error)
}

// NewFactory wires an enabled non-ACP driver into managed chat.
func NewFactory(d extagents.ExternalAgentDriver, cwd func(string) (string, error), check CheckWorkspaceFn, launch func(string, string, string) (extagents.LaunchSpec, error)) *Factory {
	return &Factory{driver: d, cwd: cwd, checkCwd: check, launch: launch}
}

// Target implements mainchat.Factory.
func (f *Factory) Target(convID string) (cr.Target, error) {
	if !f.driver.Enabled {
		return cr.Target{}, errors.New("external agent driver disabled")
	}
	switch f.driver.Protocol {
	case extagents.ProtocolExec, extagents.ProtocolHTTPOpenAI, extagents.ProtocolHTTPSSE, extagents.ProtocolStreamJSON:
	default:
		return cr.Target{}, fmt.Errorf("protocol %q is not handled by extrt", f.driver.Protocol)
	}
	cwd := "ext"
	if f.cwd != nil {
		if dir, err := f.cwd(convID); err == nil && dir != "" {
			cwd = dir
		}
	}
	rt := &runtime{f: f, convID: convID}
	return cr.Target{
		Runtime: rt,
		Identity: cr.NativeIdentity{
			DriverID:       BackendID(f.driver.ID),
			Transport:      "ext-" + f.driver.Protocol,
			DriverVersion:  "1",
			ResumeProtocol: "stateless",
			Executable:     firstNonEmpty(f.driver.Command, f.driver.Endpoint, "ext-agent"),
			Source:         f.driver.Source,
			AccountID:      "external",
			ConfigDir:      "ext",
			Cwd:            cwd,
			ConfigGen:      1,
		},
		Env: cr.CompatibilityKey{Model: "ext-default", PermissionMode: "ask"},
	}, nil
}

type runtime struct {
	f      *Factory
	convID string
	mu     sync.Mutex
	cancel context.CancelFunc
}

func (r *runtime) Capabilities() cr.Capabilities {
	return cr.Capabilities{
		Cancel:          true,
		PermissionModes: []string{"ask"},
		Budget:          cr.DefaultHandoffBudget,
		RequestBudget:   cr.DefaultStreamRequestBudget,
		Degraded: []string{
			"External agent driver: one-shot turns without native resume/approvals/tool bridging",
		},
	}
}

func (r *runtime) Recover(context.Context, cr.RecoveryRequest) cr.RecoveryResult {
	return cr.RecoveryResult{Kind: cr.RecoveryNew, NativeSessionID: "ext-" + uuid.NewString()}
}

func (r *runtime) Approve(context.Context, cr.ApprovalDecision) error { return nil }

func (r *runtime) Cancel(_ context.Context, _ cr.AttemptToken) cr.CancelResult {
	r.mu.Lock()
	cancel := r.cancel
	r.mu.Unlock()
	if cancel != nil {
		cancel()
	}
	return cr.CancelResult{Kind: cr.CancelStopped}
}

func (r *runtime) Start(ctx context.Context, req cr.RuntimeRequest, accept func(cr.Event) error) cr.SubmitResult {
	operation, cancel := context.WithCancel(ctx)
	r.mu.Lock()
	r.cancel = cancel
	r.mu.Unlock()

	go func() {
		defer cancel()
		event := func(kind cr.EventKind) cr.Event {
			return cr.Event{Token: req.Token, NativeSessionID: req.NativeSessionID, Kind: kind}
		}
		delivered := false
		ack := func() bool {
			if delivered {
				return true
			}
			e := event(cr.EventDelivered)
			e.Delivery = cr.Delivery{PlanID: req.Plan.ID, NativeSessionID: req.NativeSessionID, Kind: cr.DeliveredFull}
			if accept(e) != nil {
				cancel()
				return false
			}
			delivered = true
			return true
		}
		emitText := func(chunk string) {
			if chunk == "" || !ack() {
				return
			}
			se := event(cr.EventStream)
			se.Text = chunk
			_ = accept(se)
		}

		var err error
		switch r.f.driver.Protocol {
		case extagents.ProtocolExec:
			err = r.runExec(operation, req.Payload(), emitText)
		case extagents.ProtocolHTTPOpenAI, extagents.ProtocolHTTPSSE:
			err = r.runHTTP(operation, req.Payload(), emitText)
		case extagents.ProtocolStreamJSON:
			err = r.runStreamJSON(operation, req.Payload(), emitText)
		default:
			err = fmt.Errorf("unsupported protocol %q", r.f.driver.Protocol)
		}
		if err != nil {
			e := event(cr.EventFailed)
			e.Detail = err.Error()
			_ = accept(e)
			return
		}
		_ = ack()
		_ = accept(event(cr.EventCompleted))
	}()
	return cr.SubmitResult{Kind: cr.SubmitAccepted}
}

func (r *runtime) runExec(ctx context.Context, prompt string, emit func(string)) error {
	cwd := ""
	if r.f.cwd != nil {
		dir, err := r.f.cwd(r.convID)
		if err != nil {
			return err
		}
		cwd = dir
	}
	if cwd == "" {
		return errors.New("external exec agent requires a project working directory")
	}
	if r.f.checkCwd != nil {
		if reason := r.f.checkCwd(cwd); reason != "" {
			return errors.New(reason)
		}
	}
	if r.f.launch == nil {
		return errors.New("launch builder unavailable")
	}
	spec, err := r.f.launch(r.f.driver.ID, prompt, cwd)
	if err != nil {
		return err
	}
	cmd := exec.CommandContext(ctx, spec.Command, spec.Args...)
	cmd.Dir = cwd
	cmd.Env = spec.Env
	var stdout, stderr bytes.Buffer
	cmd.Stdout = &stdout
	cmd.Stderr = &stderr
	if err := cmd.Run(); err != nil {
		msg := strings.TrimSpace(stderr.String())
		if msg == "" {
			msg = err.Error()
		}
		return fmt.Errorf("external exec agent failed: %s", msg)
	}
	out := strings.TrimSpace(stdout.String())
	if out == "" {
		out = strings.TrimSpace(stderr.String())
	}
	if out == "" {
		out = "(external agent produced no output)"
	}
	emit(out)
	return nil
}

func (r *runtime) runHTTP(ctx context.Context, prompt string, emit func(string)) error {
	d := r.f.driver
	if extagents.IsLoopbackHost(d.Endpoint) && !d.AllowLoopback {
		return extagents.ErrLoopbackBlocked
	}
	timeout := time.Duration(d.TimeoutMs) * time.Millisecond
	if timeout <= 0 {
		timeout = time.Duration(extagents.DefaultTimeoutMs) * time.Millisecond
	}
	reqCtx, cancel := context.WithTimeout(ctx, timeout)
	defer cancel()

	body := map[string]any{
		"model":    "ext-default",
		"messages": []map[string]string{{"role": "user", "content": prompt}},
	}
	if d.Protocol == extagents.ProtocolHTTPSSE {
		body["stream"] = true
	}
	raw, _ := json.Marshal(body)
	httpReq, err := http.NewRequestWithContext(reqCtx, http.MethodPost, d.Endpoint, bytes.NewReader(raw))
	if err != nil {
		return err
	}
	httpReq.Header.Set("Content-Type", "application/json")
	for k, v := range d.Headers {
		if strings.TrimSpace(k) != "" {
			httpReq.Header.Set(k, v)
		}
	}
	resp, err := http.DefaultClient.Do(httpReq)
	if err != nil {
		return err
	}
	defer resp.Body.Close()
	if resp.StatusCode < 200 || resp.StatusCode >= 300 {
		slurp, _ := io.ReadAll(io.LimitReader(resp.Body, 4096))
		return fmt.Errorf("external http agent status %d: %s", resp.StatusCode, strings.TrimSpace(string(slurp)))
	}
	if d.Protocol == extagents.ProtocolHTTPSSE {
		return streamOpenAISSE(resp.Body, emit)
	}
	slurp, err := io.ReadAll(io.LimitReader(resp.Body, 2<<20))
	if err != nil {
		return err
	}
	text, err := extractOpenAIContent(slurp)
	if err != nil {
		return err
	}
	emit(text)
	return nil
}

func streamOpenAISSE(body io.Reader, emit func(string)) error {
	buf := make([]byte, 0, 4096)
	tmp := make([]byte, 1024)
	for {
		n, err := body.Read(tmp)
		if n > 0 {
			buf = append(buf, tmp[:n]...)
			for {
				idx := bytes.IndexByte(buf, '\n')
				if idx < 0 {
					break
				}
				line := strings.TrimSpace(string(buf[:idx]))
				buf = buf[idx+1:]
				if line == "" || !strings.HasPrefix(line, "data:") {
					continue
				}
				payload := strings.TrimSpace(strings.TrimPrefix(line, "data:"))
				if payload == "[DONE]" {
					return nil
				}
				var chunk struct {
					Choices []struct {
						Delta struct {
							Content string `json:"content"`
						} `json:"delta"`
					} `json:"choices"`
				}
				if json.Unmarshal([]byte(payload), &chunk) == nil && len(chunk.Choices) > 0 {
					if c := chunk.Choices[0].Delta.Content; c != "" {
						emit(c)
					}
				}
			}
		}
		if err == io.EOF {
			return nil
		}
		if err != nil {
			return err
		}
	}
}

func extractOpenAIContent(raw []byte) (string, error) {
	var parsed struct {
		Choices []struct {
			Message struct {
				Content string `json:"content"`
			} `json:"message"`
		} `json:"choices"`
	}
	if err := json.Unmarshal(raw, &parsed); err != nil {
		return "", err
	}
	if len(parsed.Choices) == 0 {
		return "", errors.New("external http agent returned no choices")
	}
	text := strings.TrimSpace(parsed.Choices[0].Message.Content)
	if text == "" {
		return "", errors.New("external http agent returned empty content")
	}
	return text, nil
}

func firstNonEmpty(vals ...string) string {
	for _, v := range vals {
		if strings.TrimSpace(v) != "" {
			return v
		}
	}
	return ""
}

// AbsExecutable resolves a driver command to an absolute path when possible.
func AbsExecutable(command string) string {
	command = strings.TrimSpace(command)
	if command == "" {
		return ""
	}
	if filepath.IsAbs(command) {
		return command
	}
	if resolved, err := exec.LookPath(command); err == nil {
		return resolved
	}
	if wd, err := os.Getwd(); err == nil {
		cand := filepath.Join(wd, command)
		if st, err := os.Stat(cand); err == nil && !st.IsDir() {
			return cand
		}
	}
	return command
}
