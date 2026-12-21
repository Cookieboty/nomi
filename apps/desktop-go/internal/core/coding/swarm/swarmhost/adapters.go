package swarmhost

import (
	"context"
	"fmt"
	"strings"

	"github.com/Cookieboty/nomi-ai/apps/desktop-go/internal/core/coding/cli/harness"
	"github.com/Cookieboty/nomi-ai/apps/desktop-go/internal/core/coding/shadowgit"
	"github.com/Cookieboty/nomi-ai/apps/desktop-go/internal/core/coding/swarm"
	"github.com/Cookieboty/nomi-ai/apps/desktop-go/internal/core/provider/usage"
	"github.com/Cookieboty/nomi-ai/apps/desktop-go/internal/core/workspace/computer/mcpserve"
	"github.com/Cookieboty/nomi-ai/apps/desktop-go/internal/core/workspace/desktop"
	util "github.com/Cookieboty/nomi-ai/apps/desktop-go/internal/jsutil"
)

// GatewayUsage carries aggregated gateway token/cost metrics for a tab window.
type GatewayUsage struct {
	Calls            int64
	InputTokens      float64
	OutputTokens     float64
	CacheReadTokens  float64
	CacheWriteTokens float64
	CostUsd          float64
}

// UsageResolver supplies gateway usage and model pricing lookup from the host.
type UsageResolver struct {
	TabGatewayUsage func(tabID string, fromMs, toMs float64) *GatewayUsage
	CostTokens      func(model string, in usage.CostInput) (float64, bool)
}

func catchErr[T any](fn func() T) (out T, err error) {
	defer func() {
		if r := recover(); r != nil {
			if e, ok := r.(error); ok {
				err = e
			} else {
				err = fmt.Errorf("%v", r)
			}
		}
	}()
	return fn(), nil
}

// HarnessAdapter adapts harness.Orchestrator to swarm.Harness.
type HarnessAdapter struct {
	Orch  *harness.Orchestrator
	Usage UsageResolver
}

func (a HarnessAdapter) CreateTab(opts harness.CreateTabOpts) (*util.Obj, error) {
	return catchErr(func() *util.Obj { return a.Orch.CreateTabWithOpts(opts) })
}

func (a HarnessAdapter) SendTab(id, prompt string) (*util.Obj, error) {
	f, err := catchErr(func() *util.Future[*util.Obj] { return a.Orch.SendTab(id, prompt, nil, false) })
	if err != nil {
		return nil, err
	}
	return f.Wait()
}

func (a HarnessAdapter) CancelTab(id string) { a.Orch.CancelTab(id) }

func (a HarnessAdapter) FreezeTab(id string, pids []int, by string) bool {
	return a.Orch.FreezeTab(id, pids, by)
}

func (a HarnessAdapter) ThawTab(id string) bool { return a.Orch.ThawTab(id) }

func (a HarnessAdapter) TabPids(id string) []int { return a.Orch.TabPids(id) }

func (a HarnessAdapter) ListTabs() *util.Obj { return a.Orch.ListTabs() }

func (a HarnessAdapter) RecentCwds() []string { return a.Orch.RecentCwds() }

func (a HarnessAdapter) LastTabUsage(id string) *swarm.Usage {
	return ResolveTabUsage(a.Orch, id, "", 0, 0, a.Usage)
}

// ResolveTabUsage computes swarm usage from gateway records first, falling back to harness totals.
func ResolveTabUsage(o *harness.Orchestrator, tabID, model string, fromMs, toMs int64, resolver UsageResolver) *swarm.Usage {
	if tabID == "" {
		return nil
	}
	if resolver.TabGatewayUsage != nil {
		if gw := resolver.TabGatewayUsage(tabID, float64(fromMs), float64(toMs)); gw != nil && gw.Calls > 0 {
			cost := gw.CostUsd
			if cost == 0 && model != "" && resolver.CostTokens != nil {
				if c, ok := resolver.CostTokens(model, usage.CostInput{
					Input:      gw.InputTokens,
					Output:     gw.OutputTokens,
					CacheRead:  gw.CacheReadTokens,
					CacheWrite: gw.CacheWriteTokens,
				}); ok {
					cost = c
				}
			}
			return &swarm.Usage{
				InputTokens:      gw.InputTokens,
				OutputTokens:     gw.OutputTokens,
				CacheReadTokens:  gw.CacheReadTokens,
				CacheWriteTokens: gw.CacheWriteTokens,
				CostUsd:          cost,
			}
		}
	}
	if o == nil {
		return nil
	}
	u := o.TabTotalUsage(tabID)
	if u == nil {
		return nil
	}
	out := &swarm.Usage{}
	if v, ok := u.Get("inputTokens").(float64); ok {
		out.InputTokens = v
	}
	if v, ok := u.Get("outputTokens").(float64); ok {
		out.OutputTokens = v
	}
	if v, ok := u.Get("cacheReadTokens").(float64); ok {
		out.CacheReadTokens = v
	}
	if v, ok := u.Get("cacheWriteTokens").(float64); ok {
		out.CacheWriteTokens = v
	}
	if v, ok := u.Get("costUsd").(float64); ok {
		out.CostUsd = v
	}
	m := strings.TrimSpace(model)
	if m == "" {
		msgs := o.TabMessages(tabID)
		for i := len(msgs) - 1; i >= 0; i-- {
			msg := msgs[i]
			if msg == nil || msg.Get("role") != "assistant" {
				continue
			}
			if mm, _ := msg.Get("model").(string); strings.TrimSpace(mm) != "" {
				m = strings.TrimSpace(mm)
				break
			}
		}
	}
	if m != "" && resolver.CostTokens != nil {
		if c, ok := resolver.CostTokens(m, usage.CostInput{
			Input:      out.InputTokens,
			Output:     out.OutputTokens,
			CacheRead:  out.CacheReadTokens,
			CacheWrite: out.CacheWriteTokens,
		}); ok {
			out.CostUsd = c
		} else if strings.HasPrefix(m, "provider/") || strings.HasPrefix(m, "proxy/") || !strings.HasPrefix(usage.NormalizeModel(m), "claude-") {
			out.CostUsd = 0
		}
	}
	return out
}

// DesktopAdapter adapts desktop.Service broker checks to swarm.Desktop.
type DesktopAdapter struct{ Service *desktop.Service }

func (a DesktopAdapter) WorkspaceOf(projectID any) desktop.Workspace {
	if a.Service == nil || a.Service.Broker == nil {
		return desktop.Workspace{}
	}
	return a.Service.Broker.WorkspaceOf(projectID)
}

func (a DesktopAdapter) Guard(p any, need string, allowMissing bool) desktop.GuardResult {
	if a.Service == nil || a.Service.Broker == nil {
		return desktop.GuardResult{OK: true}
	}
	return a.Service.Broker.Guard(p, need, allowMissing)
}

func (a DesktopAdapter) GuardIn(ws desktop.Workspace, p any, need string, allowMissing bool) desktop.GuardResult {
	if a.Service == nil || a.Service.Broker == nil {
		return desktop.GuardResult{OK: true}
	}
	return a.Service.Broker.GuardIn(ws, p, need, allowMissing)
}

// CheckpointAdapter adapts shadowgit.Store to swarm.Checkpoint.
type CheckpointAdapter struct{ Store *shadowgit.Store }

func (a CheckpointAdapter) Capture(ctx context.Context, scopeID, turnID, cwd string) (string, error) {
	if a.Store == nil {
		return "", nil
	}
	return a.Store.Capture(ctx, scopeID, turnID, cwd)
}

// EventsAdapter adapts a publish callback to swarm.Events.
type EventsAdapter struct {
	PublishFn func(channel string, payload any)
}

func (a EventsAdapter) Publish(channel string, payload any) {
	if a.PublishFn != nil {
		a.PublishFn(channel, payload)
	}
}

// McpAdapter adapts mcpserve.Server revocation to swarm.Mcp.
type McpAdapter struct{ Server *mcpserve.Server }

func (a McpAdapter) Revoke(tabID string) {
	if a.Server != nil && tabID != "" {
		a.Server.Revoke(tabID)
	}
}
