package botrt

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"time"

	"github.com/Cookieboty/nomi-ai/apps/desktop-go/internal/ai/bundleigbase/tools"
	"github.com/Cookieboty/nomi-ai/apps/desktop-go/internal/cliplugins/builtin"
	"github.com/Cookieboty/nomi-ai/apps/desktop-go/internal/core/foundation/deps"
	"github.com/Cookieboty/nomi-ai/apps/desktop-go/internal/core/intelligence/bots"
	"github.com/Cookieboty/nomi-ai/apps/desktop-go/internal/core/workspace/computer/mcpserve"
	util "github.com/Cookieboty/nomi-ai/apps/desktop-go/internal/jsutil"
	"github.com/google/uuid"
)

const (
	botCliMcpDir     = "bot-cli-mcp"
	botCliTokenFile  = "bot-cli.json"
	botCliSessionID  = "local-cli"
	botCliServerName = "nomi-bots"
)

var botCliMcpSrv *mcpserve.Server

// IsBotReadTool classifies read-only / draft-only Bot MCP tools safe in plan mode.
func IsBotReadTool(name string) bool { return isBotReadTool(name) }

// isBotReadTool classifies read-only / draft-only Bot MCP tools safe in plan mode.
func isBotReadTool(name string) bool {
	switch name {
	case "bot_list", "bot_get", "bot_generate", "bot_runs", "bot_run_detail":
		return true
	}
	return false
}

type botMcpDeps struct {
	Bots            func() *bots.Service
	GenerateCLI     func(ctx context.Context, rt bots.BotRuntimeSpec, prompt string) (string, error)
	Complete        func(ctx context.Context, msgs []deps.Msg) (string, error)
	DefaultCLI      func() *bots.BotRuntimeSpec
	HasGatewayModel func() bool
	IsDelegatedTab  func(ctx context.Context) bool
}

func botCliTokenPath(userData string) string {
	return filepath.Join(userData, "harness", botCliTokenFile)
}

func writeBotCliTokenAtomic(path, url, token string) error {
	if err := os.MkdirAll(filepath.Dir(path), 0o700); err != nil {
		return err
	}
	data, err := json.Marshal(map[string]string{"url": url, "token": token})
	if err != nil {
		return err
	}
	tmp := path + ".tmp"
	if err := os.WriteFile(tmp, data, 0o600); err != nil {
		return err
	}
	return os.Rename(tmp, path)
}

func (a *Runtime) isDelegatedCliContext(ctx context.Context) bool {
	conv := tools.ConversationFrom(ctx)
	if strings.HasPrefix(conv, "bot:") {
		return true
	}
	if !strings.HasPrefix(conv, "cli-tab:") {
		return false
	}
	tabID := strings.TrimPrefix(conv, "cli-tab:")
	if tabID == "" || strings.HasPrefix(tabID, "mainchat:") {
		return false
	}
	o := a.getHarnessOrch()
	if o == nil {
		return false
	}
	tabs, _ := o.ListTabs().Get("tabs").([]any)
	for _, raw := range tabs {
		t, _ := raw.(*util.Obj)
		if t == nil || util.Str(t.Get("id")) != tabID {
			continue
		}
		if d := t.Get("delegation"); d != nil {
			return true
		}
		return false
	}
	return false
}

func objStr(o *util.Obj, key string) string {
	if o == nil {
		return ""
	}
	if s, ok := o.Get(key).(string); ok {
		return strings.TrimSpace(s)
	}
	return ""
}

func objBool(o *util.Obj, key string) (bool, bool) {
	if o == nil {
		return false, false
	}
	b, ok := o.Get(key).(bool)
	return b, ok
}

func objInt(o *util.Obj, key string) (int, bool) {
	if o == nil {
		return 0, false
	}
	switch v := o.Get(key).(type) {
	case float64:
		return int(v), true
	case int:
		return v, true
	case int64:
		return int(v), true
	case json.Number:
		if n, err := v.Int64(); err == nil {
			return int(n), true
		}
	}
	return 0, false
}

func resolveBotByIDOrName(svc *bots.Service, raw string) (bots.BotSpec, error) {
	target := strings.TrimSpace(raw)
	if target == "" {
		return bots.BotSpec{}, fmt.Errorf("botId is required")
	}
	if b, err := svc.GetBot(target); err == nil {
		return b, nil
	}
	all, err := svc.ListBots()
	if err != nil {
		return bots.BotSpec{}, err
	}
	lower := strings.ToLower(target)
	var matches []bots.BotSpec
	for _, b := range all {
		if strings.EqualFold(strings.TrimSpace(b.Name), lower) {
			matches = append(matches, b)
		}
	}
	if len(matches) == 1 {
		return matches[0], nil
	}
	if len(matches) > 1 {
		return bots.BotSpec{}, fmt.Errorf("ambiguous bot name %q (%d matches); use bot ID", target, len(matches))
	}
	return bots.BotSpec{}, fmt.Errorf("%w: %s", bots.ErrNotFound, target)
}

func hasUnboundExternalTrigger(triggers []bots.TriggerSpec) bool {
	for _, tr := range triggers {
		if !tr.Enabled {
			continue
		}
		if tr.Kind == "github" || tr.Kind == "email" || tr.Kind == "webhook" {
			cid, _ := tr.Config["connectorId"].(string)
			if strings.TrimSpace(cid) == "" {
				return true
			}
		}
	}
	return false
}

func validateBotProjectID(svc *bots.Service, projectID string) error {
	id := strings.TrimSpace(projectID)
	if id == "" {
		return nil
	}
	projs := svc.ListProjects()
	for _, p := range projs {
		if p.ID == id {
			return nil
		}
	}
	return fmt.Errorf("project %q not found in registered workspace projects", id)
}

func parseRuntimeFromObj(o *util.Obj, fallback *bots.BotRuntimeSpec) (*bots.BotRuntimeSpec, error) {
	cliID := strings.ToLower(objStr(o, "cli"))
	modelRef := objStr(o, "modelRef")
	if cliID != "" && modelRef != "" {
		return nil, errors.New("specify either cli or modelRef, not both")
	}
	if cliID != "" {
		if !builtin.IsBuiltinCliID(cliID) || builtin.InteractiveOnly(cliID) {
			return nil, fmt.Errorf("unsupported CLI %q", cliID)
		}
		src := objStr(o, "source")
		if src == "" {
			src = "official"
		}
		if src != "local" && src != "official" && src != "thirdParty" {
			return nil, fmt.Errorf("invalid CLI source %q (expected local, official, or thirdParty)", src)
		}
		return &bots.BotRuntimeSpec{
			Kind:            "cli",
			Cli:             cliID,
			Source:          src,
			AccountID:       objStr(o, "accountId"),
			Model:           objStr(o, "model"),
			ReasoningEffort: objStr(o, "reasoningEffort"),
		}, nil
	}
	if modelRef != "" {
		return &bots.BotRuntimeSpec{
			Kind:     "nomi",
			ModelRef: modelRef,
		}, nil
	}
	return fallback, nil
}

func applySchedulePatch(triggers []bots.TriggerSpec, triggerKind, cron string, everyMin int, hasEvery bool) []bots.TriggerSpec {
	cron = strings.TrimSpace(cron)
	kind := strings.ToLower(strings.TrimSpace(triggerKind))
	if cron != "" || (hasEvery && everyMin > 0) {
		kind = "schedule"
	}
	if kind == "" {
		return triggers
	}
	cfg := map[string]any{}
	if kind == "schedule" {
		if cron != "" {
			cfg["cron"] = cron
		} else if hasEvery && everyMin > 0 {
			cfg["everyMinutes"] = everyMin
		} else {
			cfg["everyMinutes"] = 60
		}
	}
	if len(triggers) == 0 {
		return []bots.TriggerSpec{{ID: "tr1", Kind: kind, Enabled: true, Config: cfg}}
	}
	out := slices.Clone(triggers)
	if len(out) == 1 && (out[0].Kind == "manual" || out[0].Kind == "schedule") {
		out[0].Kind = kind
		out[0].Enabled = true
		if kind == "schedule" {
			out[0].Config = cfg
		} else {
			out[0].Config = nil
		}
		return out
	}
	if kind == "schedule" {
		for i := range out {
			if out[i].Kind == "schedule" {
				out[i].Enabled = true
				out[i].Config = cfg
				return out
			}
		}
		return append(out, bots.TriggerSpec{ID: "tr-" + uuid.NewString()[:6], Kind: "schedule", Enabled: true, Config: cfg})
	}
	return out
}

func buildStarterBotPlaybook(role, triggerKind string, rt *bots.BotRuntimeSpec) bots.PlaybookDAG {
	input := "{{ trigger.payload.message }}"
	if triggerKind != "manual" {
		input = "{{ trigger.payload }}"
	}
	var replyNode bots.DAGNode
	if rt != nil && rt.Kind == "cli" && builtin.IsBuiltinCliID(rt.Cli) {
		brief := input
		if role != "" {
			brief = role + "\n\n" + input
		}
		cfg := map[string]any{
			"driver":   rt.Cli,
			"agentId":  rt.Cli,
			"source":   nonEmptyStr(rt.Source, "official"),
			"brief":    brief,
			"worktree": false,
		}
		if rt.AccountID != "" {
			cfg["accountId"] = rt.AccountID
		}
		if rt.Model != "" {
			cfg["model"] = rt.Model
		}
		if rt.ReasoningEffort != "" {
			cfg["reasoningEffort"] = rt.ReasoningEffort
		}
		replyNode = bots.DAGNode{
			ID:       "n_reply",
			Type:     bots.NodeAgent,
			Label:    "Reply",
			Position: bots.NodePosition{X: 380, Y: 140},
			Config:   cfg,
		}
	} else {
		prompt := "Respond clearly and directly to the user message:\n\n{{ trigger.payload.message }}"
		if triggerKind != "manual" {
			prompt = "Complete the task based on the following event:\n\n{{ trigger.payload }}"
		}
		cfg := map[string]any{"prompt": prompt}
		if role != "" {
			cfg["system"] = role
		}
		if rt != nil && rt.Kind == "nomi" && rt.ModelRef != "" {
			cfg["model"] = rt.ModelRef
		}
		replyNode = bots.DAGNode{
			ID:       "n_reply",
			Type:     bots.NodeLLM,
			Label:    "Reply",
			Position: bots.NodePosition{X: 380, Y: 140},
			Config:   cfg,
		}
	}
	return bots.PlaybookDAG{
		SchemaVersion: bots.SchemaVersion,
		Nodes: []bots.DAGNode{
			{ID: "n_trigger", Type: bots.NodeTrigger, Label: "Trigger", Position: bots.NodePosition{X: 80, Y: 140}, Config: map[string]any{"kind": triggerKind}},
			replyNode,
		},
		Edges: []bots.DAGEdge{{ID: "e_starter_1", Source: "n_trigger", Target: "n_reply"}},
	}
}

func nonEmptyStr(vals ...string) string {
	for _, v := range vals {
		if strings.TrimSpace(v) != "" {
			return strings.TrimSpace(v)
		}
	}
	return ""
}

func extractBotRunReply(detail bots.RunDetail) string {
	if detail.Run.Status == bots.RunFailed || detail.Run.Status == bots.RunCancelled || detail.Run.Status == bots.RunDeadLettered {
		if strings.TrimSpace(detail.Run.Error) != "" {
			return strings.TrimSpace(detail.Run.Error)
		}
	}
	for i := len(detail.Checkpoints) - 1; i >= 0; i-- {
		cp := detail.Checkpoints[i]
		if cp.Status == bots.StepFailed && strings.TrimSpace(cp.Error) != "" {
			return strings.TrimSpace(cp.Error)
		}
		if (cp.Status == bots.StepCompleted || cp.Status == bots.StepWaitingApproval) && cp.Output != nil && cp.NodeID != "n_trigger" {
			switch v := cp.Output.(type) {
			case string:
				if strings.TrimSpace(v) != "" {
					return strings.TrimSpace(v)
				}
			case map[string]any:
				for _, k := range []string{"output", "reply", "text", "summary", "message"} {
					if s, ok := v[k].(string); ok && strings.TrimSpace(s) != "" {
						return strings.TrimSpace(s)
					}
				}
			}
		}
	}
	return strings.TrimSpace(detail.Run.Error)
}

func toUtilObj(v any) *util.Obj {
	b, err := json.Marshal(v)
	if err != nil {
		return util.NewObj()
	}
	parsed, err := util.Parse(b)
	if err != nil {
		return util.NewObj()
	}
	if o, ok := parsed.(*util.Obj); ok && o != nil {
		return o
	}
	return util.NewObj()
}

func compileBotWithDeps(ctx context.Context, prompt string, requestedRT *bots.BotRuntimeSpec, d botMcpDeps) (bots.BotSpec, bots.ValidationResult, *bots.BotRuntimeSpec, error) {
	effectiveRT := requestedRT
	if effectiveRT == nil && (d.HasGatewayModel == nil || !d.HasGatewayModel()) && d.DefaultCLI != nil {
		effectiveRT = d.DefaultCLI()
	}
	var comp bots.PromptCompleteFunc
	var usedRT *bots.BotRuntimeSpec
	if effectiveRT != nil && effectiveRT.Kind == "cli" && d.GenerateCLI != nil {
		rtCopy := *effectiveRT
		usedRT = &rtCopy
		comp = func(c context.Context, sys, usr string) (string, error) {
			c, cancel := context.WithTimeout(c, 2*time.Minute)
			defer cancel()
			out, err := d.GenerateCLI(c, rtCopy, sys+"\nDo not call tools. Return JSON only.\nUser request:\n"+usr)
			if err != nil {
				return "", err
			}
			if strings.TrimSpace(out) != "" {
				if _, reason, ok := bots.PreviewCompiledSpec(usr, out); !ok {
					if repaired, rerr := d.GenerateCLI(c, rtCopy, sys+"\nYour previous output failed validation ("+reason+"). Do not call tools. Return fixed raw JSON only.\nUser request:\n"+usr); rerr == nil && strings.TrimSpace(repaired) != "" {
						return repaired, nil
					}
				}
			}
			return out, nil
		}
	} else if d.Complete != nil {
		comp = func(c context.Context, sys, usr string) (string, error) {
			c, cancel := context.WithTimeout(c, 2*time.Minute)
			defer cancel()
			return d.Complete(c, []deps.Msg{{Role: "system", Content: sys}, {Role: "user", Content: usr}})
		}
		if effectiveRT != nil && effectiveRT.Kind == "nomi" {
			rtCopy := *effectiveRT
			usedRT = &rtCopy
		}
	}
	spec, val, err := bots.CompilePromptToDAG(ctx, prompt, comp)
	if err != nil {
		return bots.BotSpec{}, bots.ValidationResult{}, nil, err
	}
	if usedRT != nil {
		spec.Runtime = usedRT
	}
	return spec, val, usedRT, nil
}

func schemaProps(fields ...any) *util.Obj {
	return util.NewObj("type", "object", "properties", util.NewObj(fields...))
}

func strProp(desc string) *util.Obj {
	return util.NewObj("type", "string", "description", desc)
}

func boolProp(desc string) *util.Obj {
	return util.NewObj("type", "boolean", "description", desc)
}

func intProp(desc string) *util.Obj {
	return util.NewObj("type", "integer", "description", desc)
}

func objProp(desc string) *util.Obj {
	return util.NewObj("type", "object", "description", desc)
}
