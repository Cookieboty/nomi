package harness

import (
	"encoding/json"
	"strings"
	"testing"

	"github.com/Cookieboty/nomi-ai/apps/desktop-go/internal/jsutil"
)

func TestComputerMcpInjection(t *testing.T) {
	var got []string
	o := &Orchestrator{d: Deps{Root: "/ud/harness", ComputerMcp: func(tabID, label string, readOnly bool) *McpLaunch {
		got = append(got, tabID+"|"+label+"|"+map[bool]string{true: "ro", false: "rw"}[readOnly])
		return &McpLaunch{Name: "nomi-computer", Command: `/Apps/Nomi "x".app/nomi`, Args: []string{"--computer-mcp", "/ud/harness/computer-mcp/a.json"},
			File: "/ud/harness/computer-mcp/a.json"}
	}}}
	tab := util.NewObj("id", "t1", "backend", "claude", "permissionMode", "plan")

	a := o.claudeComputerArgs(tab)
	if len(a) != 4 || a[0] != "--mcp-config" || a[2] != "--allowedTools" || a[3] != "mcp__nomi-computer" {
		t.Fatalf("claude args %v", a)
	}
	var cfg struct {
		McpServers map[string]struct {
			Type, Command string
			Args          []string
		}
	}
	if err := json.Unmarshal([]byte(a[1]), &cfg); err != nil || cfg.McpServers["nomi-computer"].Args[1] != "/ud/harness/computer-mcp/a.json" {
		t.Fatalf("claude mcp-config %s %v", a[1], err)
	}
	if got[0] != "t1|Claude Code|ro" {
		t.Fatalf("plan mode must ask for read-only: %v", got)
	}

	c := strings.Join(o.codexComputerArgs(tab), " ")
	for _, want := range []string{`mcp_servers.nomi-computer.command="/Apps/Nomi \"x\".app/nomi"`,
		`mcp_servers.nomi-computer.args=["--computer-mcp","/ud/harness/computer-mcp/a.json"]`, "tool_timeout_sec=600"} {
		if !strings.Contains(c, want) {
			t.Fatalf("codex args missing %s: %s", want, c)
		}
	}
	if s := o.acpComputerServers(tab); len(s) != 1 || util.Stringify(s[0]) == "" {
		t.Fatalf("acp servers %v", s)
	}
	// 沙箱只放行这个标签自己的 token 文件，不是整个目录
	if f := o.computerMcpFiles(tab); len(f) != 1 || f[0] != "/ud/harness/computer-mcp/a.json" {
		t.Fatal(f)
	}

	off := &Orchestrator{d: Deps{}}
	if off.claudeComputerArgs(tab) != nil || off.codexComputerArgs(tab) != nil || off.acpComputerServers(tab) != nil ||
		off.computerMcpFiles(tab) != nil {
		t.Fatal("no injection without ComputerMcp")
	}
}

func TestMultiMcpInjectionWithContextBridge(t *testing.T) {
	o := &Orchestrator{d: Deps{
		Root: "/ud/harness",
		ComputerMcp: func(tabID, label string, readOnly bool) *McpLaunch {
			return &McpLaunch{Name: "nomi-computer", Command: "/bin/nomi", Args: []string{"--computer-mcp", "/ud/harness/computer-mcp/a.json"},
				File: "/ud/harness/computer-mcp/a.json"}
		},
		ContextMcp: func(tabID, label string, readOnly bool) *McpLaunch {
			return &McpLaunch{Name: "nomi-context", Command: "/bin/nomi", Args: []string{"--context-mcp", "/ud/harness/context-mcp/a.json"},
				File: "/ud/harness/context-mcp/a.json"}
		},
	}}
	tab := util.NewObj("id", "t2", "backend", "claude", "permissionMode", "ask")

	ca := o.claudeComputerArgs(tab)
	if len(ca) != 6 || ca[0] != "--mcp-config" || ca[2] != "--allowedTools" || ca[3] != "mcp__nomi-computer" ||
		ca[4] != "--allowedTools" || ca[5] != "mcp__nomi-context" {
		t.Fatalf("claude multi args = %v", ca)
	}
	var cfg struct {
		McpServers map[string]struct {
			Type, Command string
			Args          []string
		}
	}
	if err := json.Unmarshal([]byte(ca[1]), &cfg); err != nil || len(cfg.McpServers) != 2 ||
		cfg.McpServers["nomi-context"].Args[0] != "--context-mcp" {
		t.Fatalf("claude multi mcp-config = %s err=%v", ca[1], err)
	}
	cx := strings.Join(o.codexComputerArgs(tab), " ")
	if !strings.Contains(cx, "mcp_servers.nomi-computer.command=") || !strings.Contains(cx, "mcp_servers.nomi-context.command=") {
		t.Fatalf("codex multi args = %s", cx)
	}
	if acp := o.acpComputerServers(tab); len(acp) != 2 {
		t.Fatalf("acp multi len = %d", len(acp))
	}
	if files := o.computerMcpFiles(tab); len(files) != 2 {
		t.Fatalf("sandbox files = %v", files)
	}

	ag := util.NewObj("id", "t3", "backend", "antigravity", "permissionMode", "ask")
	if got := o.acpComputerServers(ag); len(got) != 2 {
		t.Fatalf("antigravity must inject nomi-computer and nomi-context, got len=%d", len(got))
	}
}

func TestCodexDirectHTTPMcpLaunch(t *testing.T) {
	secret := "secret-bearer-xyz"
	o := &Orchestrator{d: Deps{
		Root: "/ud/harness",
		ContextMcp: func(tabID, label string, readOnly bool) *McpLaunch {
			return &McpLaunch{
				Name:        "nomi-context",
				Command:     "/bin/nomi",
				Args:        []string{"--context-mcp", "/ud/harness/context-mcp/a.json"},
				File:        "/ud/harness/context-mcp/a.json",
				URL:         "http://127.0.0.1:43210/mcp",
				BearerToken: secret,
			}
		},
	}}
	tab := util.NewObj("id", "t-codex", "backend", "codex", "permissionMode", "ask")
	args, env := o.codexComputerArgsAndEnv(tab)
	joined := strings.Join(args, " ")
	if strings.Contains(joined, secret) {
		t.Fatalf("bearer token leaked into codex argv: %s", joined)
	}
	if !strings.Contains(joined, `mcp_servers.nomi-context.url="http://127.0.0.1:43210/mcp"`) ||
		!strings.Contains(joined, `mcp_servers.nomi-context.bearer_token_env_var="NOMI_MCP_TOKEN_NOMI_CONTEXT"`) {
		t.Fatalf("unexpected codex HTTP MCP args: %s", joined)
	}
	if env == nil || env.Get("NOMI_MCP_TOKEN_NOMI_CONTEXT") != secret {
		t.Fatalf("expected bearer token in child env, got %+v", env)
	}
}

func TestSwarmMcpInjectionAndSandboxAllow(t *testing.T) {
	o := &Orchestrator{d: Deps{
		Root: "/ud/harness",
		SwarmMcp: func(tabID, label string, readOnly bool) *McpLaunch {
			if tabID != "swarm-tab" {
				return nil
			}
			return &McpLaunch{
				Name:    "nomi-swarm",
				Command: "/bin/nomi",
				Args:    []string{"--swarm-mcp", "/ud/harness/swarm-mcp/s1.json"},
				File:    "/ud/harness/swarm-mcp/s1.json",
			}
		},
	}}
	normal := util.NewObj("id", "normal-tab", "backend", "claude", "permissionMode", "ask")
	if got := o.computerMcpFiles(normal); len(got) != 0 {
		t.Fatalf("normal tab must not get swarm mcp file: %v", got)
	}
	swarmTab := util.NewObj("id", "swarm-tab", "backend", "claude", "permissionMode", "bypass")
	if files := o.computerMcpFiles(swarmTab); len(files) != 1 || files[0] != "/ud/harness/swarm-mcp/s1.json" {
		t.Fatalf("swarm tab sandbox files = %v", files)
	}
	if args := o.claudeComputerArgs(swarmTab); len(args) != 4 || args[3] != "mcp__nomi-swarm" {
		t.Fatalf("claude swarm args = %v", args)
	}
}

func TestComputerMcpPolicyPassedToLaunch(t *testing.T) {
	policy := &ComputerMcpPolicy{Enabled: true}
	var got *ComputerMcpPolicy
	o := &Orchestrator{
		d: Deps{
			ComputerMcpWithPolicy: func(tabID, label string, readOnly bool, p *ComputerMcpPolicy) *McpLaunch {
				got = p
				return &McpLaunch{Name: "nomi-computer", Command: "/bin/nomi", Args: []string{"--computer-mcp", "/tmp/token"}, File: "/tmp/token"}
			},
		},
		computerMcpPolicies: map[string]*ComputerMcpPolicy{"bot-tab": policy},
	}
	tab := util.NewObj("id", "bot-tab", "backend", "codex", "permissionMode", "ask")
	if len(o.computerMcpFiles(tab)) != 1 || got != policy {
		t.Fatalf("policy was not passed to the MCP launcher: got=%p want=%p", got, policy)
	}
}
