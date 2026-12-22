package host

import (
	"context"
	"errors"
	"os"
	"strings"
	"sync"

	"github.com/Cookieboty/nomi-ai/apps/desktop-go/internal/cliplugins/builtin"
	cr "github.com/Cookieboty/nomi-ai/apps/desktop-go/internal/core/chat/conversationruntime"
	"github.com/Cookieboty/nomi-ai/apps/desktop-go/internal/core/chat/mainchat"
	"github.com/Cookieboty/nomi-ai/apps/desktop-go/internal/core/chat/mainchat/acprt"
	"github.com/Cookieboty/nomi-ai/apps/desktop-go/internal/core/chat/mainchat/claudert"
	"github.com/Cookieboty/nomi-ai/apps/desktop-go/internal/core/chat/mainchat/codexrt"
	"github.com/Cookieboty/nomi-ai/apps/desktop-go/internal/core/chat/mainchat/dshrt"
	"github.com/Cookieboty/nomi-ai/apps/desktop-go/internal/core/projects"
	"github.com/google/uuid"
)

// GenerateWorkflow uses a fresh read-only CLI session, without a project, bridges or conversation history.
func GenerateWorkflow(ctx context.Context, cliID string, pref mainchat.RuntimeConfig, deps Deps, prompt string) (string, error) {
	return GenerateWorkflowStream(ctx, cliID, pref, deps, prompt, nil)
}

// GenerateWorkflowStream runs a fresh read-only CLI session without a project, bridges, or history,
// optionally forwarding incremental output deltas to onDelta while keeping the final text contract unchanged.
func GenerateWorkflowStream(ctx context.Context, cliID string, pref mainchat.RuntimeConfig, deps Deps, prompt string, onDelta func(string)) (string, error) {
	if !builtin.IsBuiltinCliID(cliID) || builtin.InteractiveOnly(cliID) {
		return "", errors.New("unsupported workflow CLI")
	}
	if pref.Source != "official" && pref.Source != "local" && pref.Source != "thirdParty" {
		return "", errors.New("invalid CLI source")
	}
	if len(pref.Model) > 300 || len(pref.AccountID) > 256 || strings.ContainsAny(pref.Model+pref.AccountID, "\x00\r\n") || strings.HasPrefix(pref.Model, "-") {
		return "", errors.New("invalid CLI configuration")
	}
	switch pref.Effort {
	case "", "minimal", "low", "medium", "high", "xhigh", "max", "ultra":
	default:
		return "", errors.New("invalid reasoning level")
	}
	dir, err := os.MkdirTemp("", "workflow-")
	if err != nil {
		return "", err
	}
	defer os.RemoveAll(dir)
	id := "workflow-" + uuid.NewString()
	deps = Deps{Gateway: deps.Gateway, Accounts: deps.Accounts}
	cache := newManagedLaunchCache(deps.Gateway)
	defer cache.releaseConv(id)
	pref.PermissionMode = "deny"
	var factory interface {
		Target(string) (cr.Target, error)
		Release(string)
	}
	switch builtin.Transport(cliID) {
	case "stream-json":
		factory = claudert.New(func(id string) (claudert.Config, error) {
			base, err := claudert.DefaultConfig(dir)
			if err != nil {
				return base, err
			}
			return claudeConfigAt(dir, base, pref, id, deps, cache)
		})
	case "app-server":
		factory = codexrt.New(func(id string) (codexrt.Config, error) {
			base, err := codexrt.DefaultConfig(dir)
			if err != nil {
				return base, err
			}
			return codexConfigAt(dir, base, pref, id, deps, cache)
		})
	case "acp":
		factory = acprt.New(cliID, func(id string) (acprt.Config, error) {
			base, err := acprt.DefaultConfig(cliID, dir)
			if err != nil {
				return base, err
			}
			return acpConfigAt(projects.Roots{Primary: dir}, base, pref, id, deps, cache)
		})
	case "exec":
		factory = dshrt.New(cliID, func(id string) (dshrt.Config, error) {
			base, err := dshrt.DefaultConfig(cliID, dir)
			if err != nil {
				return base, err
			}
			return dshConfigAt(dir, base, pref, id, deps, cache)
		})
	default:
		return "", errors.New("unsupported CLI transport")
	}
	defer factory.Release(id)
	target, err := factory.Target(id)
	if err != nil {
		return "", err
	}
	return workflowTextWithDelta(ctx, target, id, prompt, onDelta)
}

func workflowText(ctx context.Context, target cr.Target, id, prompt string) (string, error) {
	return workflowTextWithDelta(ctx, target, id, prompt, nil)
}

func workflowTextWithDelta(ctx context.Context, target cr.Target, id, prompt string, onDelta func(string)) (string, error) {
	ctx, cancel := context.WithCancel(ctx)
	defer cancel()
	token := cr.AttemptToken{ConversationID: id, AttemptID: uuid.NewString(), Generation: 1}
	recovered := target.Runtime.Recover(ctx, cr.RecoveryRequest{Token: token, Identity: target.Identity, Env: target.Env})
	if recovered.Kind != cr.RecoveryNew {
		return "", errors.New("workflow CLI session unavailable")
	}
	var mu sync.Mutex
	var text strings.Builder
	var streamedLen int
	type result struct {
		text string
		err  error
	}
	done := make(chan result, 1)
	req := cr.RuntimeRequest{Token: token, NativeSessionID: recovered.NativeSessionID, Plan: cr.Plan{ID: token.AttemptID, Payload: prompt}}
	submitted := target.Runtime.Start(ctx, req, func(e cr.Event) error {
		mu.Lock()
		defer mu.Unlock()
		var r result
		switch e.Kind {
		case cr.EventStream:
			if onDelta != nil && e.Text != "" {
				streamedLen += len(e.Text)
				onDelta(e.Text)
			}
			return nil
		case cr.EventText:
			if text.Len()+len(e.Text) > 1024*1024 {
				r.err = errors.New("workflow response too large")
			} else {
				text.WriteString(e.Text)
				if onDelta != nil && streamedLen == 0 && e.Text != "" {
					onDelta(e.Text)
				}
				return nil
			}
		case cr.EventCompleted:
			r.text = text.String()
			if strings.TrimSpace(r.text) == "" {
				r.err = errors.New("empty workflow response")
			}
		case cr.EventApproval, cr.EventFailed:
			r.err = errors.New("workflow CLI failed or requested approval")
		default:
			return nil
		}
		select {
		case done <- r:
		default:
		}
		return r.err
	})
	if submitted.Kind != cr.SubmitAccepted {
		return "", errors.New("workflow prompt not accepted")
	}
	select {
	case r := <-done:
		return r.text, r.err
	case <-ctx.Done():
		return "", ctx.Err()
	}
}
