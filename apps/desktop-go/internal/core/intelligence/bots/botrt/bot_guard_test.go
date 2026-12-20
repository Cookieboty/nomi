package botrt

import (
	"context"
	"slices"
	"testing"

	"github.com/Cookieboty/nomi-ai/apps/desktop-go/internal/ai/mcp"
	"github.com/Cookieboty/nomi-ai/apps/desktop-go/internal/ai/runtime/aisdk/mcpbridge"
	"github.com/Cookieboty/nomi-ai/apps/desktop-go/internal/core/intelligence/bots"
	u "github.com/Cookieboty/nomi-ai/apps/desktop-go/internal/jsutil"
)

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
