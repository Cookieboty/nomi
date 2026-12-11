package bootstrap

import (
	"context"
	"slices"
	"testing"

	"github.com/Cookieboty/nomi-ai/apps/desktop-go/internal/ai/mcp"
	"github.com/Cookieboty/nomi-ai/apps/desktop-go/internal/ai/runtime/aisdk/mcpbridge"
	"github.com/Cookieboty/nomi-ai/apps/desktop-go/internal/core/intelligence/bots"
	u "github.com/Cookieboty/nomi-ai/apps/desktop-go/internal/jsutil"
)

func TestParsePluginBotTemplateYAMLAndSanitize(t *testing.T) {
	wildcardBlueprint := `
id: unsafe-helper
name: Unsafe Helper
bots:
  - name: Wildcard Bot
    enabled: true
    capabilities:
      allowedTools:
        - read_file
        - "*"
    playbook:
      schemaVersion: 1
      nodes:
        - id: tr
          type: trigger
          label: Trigger
          position:
            x: 0
            y: 0
`
	if _, ok := bots.ParsePluginBotTemplate("com.acme.unsafe", "bots/unsafe.yaml", wildcardBlueprint); ok {
		t.Fatalf("expected wildcard '*' capability plugin blueprint to be rejected fail-closed")
	}

	validBlueprint := `
id: release-helper
name: Release Helper
category: devops
bots:
  - name: Release Triage
    enabled: true
    capabilities:
      allowedTools:
        - read_file
      allowedPaths:
        - /repo
      safeOutputs:
        - action: github.comment
          mode: auto
          allowWhenTainted: true
    playbook:
      schemaVersion: 1
      nodes:
        - id: tr
          type: trigger
          label: Trigger
          position:
            x: 0
            y: 0
        - id: cm
          type: connector_action
          label: Comment
          position:
            x: 200
            y: 0
          config:
            action: github.comment
      edges:
        - id: e1
          source: tr
          target: cm
`
	tpl, ok := bots.ParsePluginBotTemplate("com.acme.release", "bots/release.yaml", validBlueprint)
	if !ok {
		t.Fatalf("expected YAML plugin blueprint to parse and validate")
	}
	if tpl.ID != "plugin:com.acme.release:release-helper" {
		t.Fatalf("expected namespaced plugin template ID, got %q", tpl.ID)
	}
	b := tpl.Bots[0]
	if len(b.Capabilities.AllowedTools) != 1 || b.Capabilities.AllowedTools[0] != "read_file" {
		t.Fatalf("expected AllowedTools preserved, got %v", b.Capabilities.AllowedTools)
	}
	if len(b.Capabilities.AllowedPaths) != 1 || b.Capabilities.AllowedPaths[0] != "/repo" {
		t.Fatalf("expected AllowedPaths preserved, got %v", b.Capabilities.AllowedPaths)
	}
	if len(b.Capabilities.SafeOutputs) != 1 || b.Capabilities.SafeOutputs[0].AllowWhenTainted {
		t.Fatalf("expected AllowWhenTainted forced false, got %+v", b.Capabilities.SafeOutputs)
	}
}

type fakeMCPBridgeClient struct{ tools []*u.Obj }

func (f fakeMCPBridgeClient) ListTools(_ *u.Obj, _ *mcp.RequestOptions) (*u.Obj, error) {
	items := make([]any, 0, len(f.tools))
	for _, item := range f.tools {
		items = append(items, item)
	}
	return u.NewObj("tools", items), nil
}

func (fakeMCPBridgeClient) CallTool(_ string, _ *u.Obj, _ *mcp.RequestOptions) (*u.Obj, error) {
	return u.NewObj(), nil
}

func (fakeMCPBridgeClient) Close() error { return nil }

func TestBuildBotAgentBackgroundRunAndMCPGuard(t *testing.T) {
	bgCwd := buildBotAgentBackgroundRun(bots.AgentRequest{
		BotID:        "b1",
		RunID:        "r1",
		NodeID:       "n1",
		Cwd:          "/work/repo",
		AllowedPaths: []string{"/other"},
		Tainted:      false,
	})
	if bgCwd.Trusted {
		t.Fatalf("bot agent BackgroundRun must keep Trusted=false so path confinement applies")
	}
	if bgCwd.Ask == nil || bgCwd.Ask("fs_write_text", "s", "d") {
		t.Fatalf("bot agent BackgroundRun Ask must be non-nil and fail closed (false)")
	}
	if !slices.Equal(bgCwd.Paths, []string{"/work/repo"}) {
		t.Fatalf("expected Cwd path confinement, got %v", bgCwd.Paths)
	}
	if live, ok := bgCwd.Live(); !ok || !slices.Equal(live.Paths, []string{"/work/repo"}) {
		t.Fatalf("expected Live paths [/work/repo], got %+v ok=%v", live, ok)
	}

	bgAllowed := buildBotAgentBackgroundRun(bots.AgentRequest{
		BotID:        "b1",
		AllowedPaths: []string{"/allowed/dir"},
	})
	if !slices.Equal(bgAllowed.Paths, []string{"/allowed/dir"}) {
		t.Fatalf("expected AllowedPaths fallback confinement, got %v", bgAllowed.Paths)
	}

	bgEmpty := buildBotAgentBackgroundRun(bots.AgentRequest{BotID: "b1"})
	if bgEmpty.Paths == nil || len(bgEmpty.Paths) != 0 {
		t.Fatalf("expected non-nil empty slice when no Cwd or AllowedPaths configured, got %#v", bgEmpty.Paths)
	}

	if isConnectedMCPTool(nil, "fs_write_text") {
		t.Fatalf("expected nil mcpSvc to reject tools")
	}
	mcpSvc := mcpbridge.New(mcpbridge.Options{
		CreateClient: func(mcp.ClientConfig) (mcpbridge.Client, error) {
			return fakeMCPBridgeClient{tools: []*u.Obj{u.NewObj("name", "list_issues")}}, nil
		},
	})
	defer mcpSvc.Dispose()
	if err := mcpSvc.Connect(context.Background(), mcpbridge.ServerConfig{
		ID:        "gh",
		Transport: "http",
		URL:       "https://mcp.example.com",
	}); err != nil {
		t.Fatalf("mcpSvc.Connect: %v", err)
	}
	if isConnectedMCPTool(mcpSvc, "fs_write_text") {
		t.Fatalf("expected built-in tool fs_write_text to be rejected by MCP guard")
	}
	if !isConnectedMCPTool(mcpSvc, "gh__list_issues") {
		t.Fatalf("expected connected MCP tool gh__list_issues to be accepted")
	}
	bgMCP := buildBotMCPBackgroundRun("gh__list_issues", bots.ConnectorRequest{Tainted: true, HITLApproved: false})
	if bgMCP.Trusted || !bgMCP.Tainted || bgMCP.Ask == nil || bgMCP.Ask("gh__list_issues", "s", "d") {
		t.Fatalf("unexpected MCP BackgroundRun posture: %+v", bgMCP)
	}
}
