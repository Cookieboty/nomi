package harness

// agent 的桌面操作（Computer Use）MCP：Nomi 以 stdio MCP 服务器的形式注入（core/computer/mcpserve），
// agent 启动 `<Nomi 可执行文件> --computer-mcp <token 文件>`。token 文件在 <Root>/computer-mcp 里，
// 系统沙箱只放行读这个标签自己的那一个文件（sandbox.go）：别的标签（如计划模式只读的）读不到它的 token。
// 没装 agent-desktop、或用户关了「允许 agent 使用」时不注入。

import (
	"encoding/json"
	"strings"

	"github.com/Cookieboty/nomi-ai/apps/desktop-go/internal/cliplugins/builtin"
	"github.com/Cookieboty/nomi-ai/apps/desktop-go/internal/jsutil"
)

// ComputerMcpDir：<Root> 下放 token 文件的目录名
const ComputerMcpDir = "computer-mcp"

// ContextMcpDir：<Root> 下放上下文 MCP（记忆 / 知识库）token 文件的目录名
const ContextMcpDir = "context-mcp"

// SwarmMcpDir：<Root> 下放蜂群 MCP token 文件的目录名
const SwarmMcpDir = "swarm-mcp"

// McpLaunch：一个 MCP 服务器（Codex 可直接走 loopback HTTP URL + BearerToken；其他 CLI 仍走 stdio bridge）
type McpLaunch struct {
	Name        string
	Command     string
	Args        []string
	File        string
	URL         string
	BearerToken string
}

func tabMcpLabel(tab *util.Obj) string {
	backend := str(tab, "backend")
	label := builtin.DisplayName(backend)
	if label == "" {
		label = backend
	}
	return label
}

// computerMcp：这个标签要注入的桌面操作 MCP（nil = 不注入）。计划模式只给读界面的工具
func (o *Orchestrator) computerMcp(tab *util.Obj) *McpLaunch {
	if o.d.ComputerMcp == nil && o.d.ComputerMcpWithPolicy == nil {
		return nil
	}
	id := str(tab, "id")
	o.mu.Lock()
	policy := o.computerMcpPolicies[id]
	o.mu.Unlock()
	if o.d.ComputerMcpWithPolicy != nil {
		return o.d.ComputerMcpWithPolicy(id, tabMcpLabel(tab), str(tab, "permissionMode") == "plan", policy)
	}
	return o.d.ComputerMcp(id, tabMcpLabel(tab), str(tab, "permissionMode") == "plan")
}

// contextMcp：这个标签要注入的记忆/知识库 MCP（nil = 不注入）；交互专属后端不注入
func (o *Orchestrator) contextMcp(tab *util.Obj) *McpLaunch {
	if o.d.ContextMcp == nil || builtin.InteractiveOnly(str(tab, "backend")) {
		return nil
	}
	return o.d.ContextMcp(str(tab, "id"), tabMcpLabel(tab), str(tab, "permissionMode") == "plan")
}

// swarmMcp：蜂群成员标签注入的共享消息板 MCP（普通标签回调返回 nil）
func (o *Orchestrator) swarmMcp(tab *util.Obj) *McpLaunch {
	if o.d.SwarmMcp == nil || builtin.InteractiveOnly(str(tab, "backend")) {
		return nil
	}
	return o.d.SwarmMcp(str(tab, "id"), tabMcpLabel(tab), str(tab, "permissionMode") == "plan")
}

// mcpLaunches：收集当前标签需要注入的所有 stdio MCP 服务器
func (o *Orchestrator) mcpLaunches(tab *util.Obj) []*McpLaunch {
	var out []*McpLaunch
	if m := o.computerMcp(tab); m != nil {
		out = append(out, m)
	}
	if m := o.contextMcp(tab); m != nil {
		out = append(out, m)
	}
	if m := o.swarmMcp(tab); m != nil {
		out = append(out, m)
	}
	out = append(out, o.pluginMcps(tab)...)
	return out
}

// computerMcpFiles：这个标签的沙箱要放行读取的 token 文件（没有注入时为空）
func (o *Orchestrator) computerMcpFiles(tab *util.Obj) []string {
	var files []string
	for _, m := range o.mcpLaunches(tab) {
		if m.File != "" {
			files = append(files, m.File)
		}
	}
	return files
}

// claudeComputerArgs：--mcp-config 加上全部服务器，并预先放行各自工具（确认在 Nomi 里做，不让 Claude Code 再问一遍）
func (o *Orchestrator) claudeComputerArgs(tab *util.Obj) []string {
	ms := o.mcpLaunches(tab)
	if len(ms) == 0 {
		return nil
	}
	servers := make(map[string]any, len(ms))
	for _, m := range ms {
		servers[m.Name] = map[string]any{"type": "stdio", "command": m.Command, "args": m.Args}
	}
	cfg, _ := json.Marshal(map[string]any{"mcpServers": servers})
	args := make([]string, 0, 2+2*len(ms))
	args = append(args, "--mcp-config", string(cfg))
	for _, m := range ms {
		args = append(args, "--allowedTools", "mcp__"+m.Name)
	}
	return args
}

func mcpTokenEnvVar(name string) string {
	var sb strings.Builder
	sb.WriteString("NOMI_MCP_TOKEN_")
	for _, r := range name {
		switch {
		case r >= 'a' && r <= 'z':
			sb.WriteRune(r - 'a' + 'A')
		case (r >= 'A' && r <= 'Z') || (r >= '0' && r <= '9'):
			sb.WriteRune(r)
		default:
			sb.WriteByte('_')
		}
	}
	return sb.String()
}

// codexComputerArgs：-c mcp_servers.<名字>.*（TOML 值用 JSON 字面量：字符串与数组的写法两边一致）。
// 用户确认最长等 120 秒，工具超时放宽到 600 秒
func (o *Orchestrator) codexComputerArgs(tab *util.Obj) []string {
	args, _ := o.codexComputerArgsAndEnv(tab)
	return args
}

// codexComputerArgsAndEnv：优先用 Streamable HTTP（url + bearer_token_env_var），避免给 Codex 额外克隆 Nomi.exe 桥接进程；
// 无 URL 时回退到原有 stdio command/args。token 只放环境变量，绝不进 argv。
func (o *Orchestrator) codexComputerArgsAndEnv(tab *util.Obj) ([]string, *util.Obj) {
	ms := o.mcpLaunches(tab)
	if len(ms) == 0 {
		return nil, nil
	}
	out := make([]string, 0, 8*len(ms))
	var env *util.Obj
	for _, m := range ms {
		k := "mcp_servers." + m.Name + "."
		if m.URL != "" && m.BearerToken != "" {
			envKey := mcpTokenEnvVar(m.Name)
			urlVal, _ := json.Marshal(m.URL)
			envVal, _ := json.Marshal(envKey)
			out = append(out,
				"-c", k+"url="+string(urlVal),
				"-c", k+"bearer_token_env_var="+string(envVal),
				"-c", k+"startup_timeout_sec=20",
				"-c", k+"tool_timeout_sec=600",
			)
			if env == nil {
				env = util.NewObj()
			}
			env.Set(envKey, m.BearerToken)
			continue
		}
		cmd, _ := json.Marshal(m.Command)
		args, _ := json.Marshal(m.Args)
		out = append(out,
			"-c", k+"command="+string(cmd),
			"-c", k+"args="+string(args),
			"-c", k+"startup_timeout_sec=20",
			"-c", k+"tool_timeout_sec=600",
		)
	}
	return out, env
}

// acpComputerServers：ACP session/new 的 mcpServers（stdio：name / command / args / env）
func (o *Orchestrator) acpComputerServers(tab *util.Obj) []any {
	ms := o.mcpLaunches(tab)
	if len(ms) == 0 {
		return nil
	}
	out := make([]any, 0, len(ms))
	for _, m := range ms {
		args := make([]any, len(m.Args))
		for i, a := range m.Args {
			args[i] = a
		}
		out = append(out, util.NewObj("name", m.Name, "command", m.Command, "args", args, "env", []any{}))
	}
	return out
}

// PermissionModeOf：标签此刻的权限模式（没有这个标签时 ""）。
func (o *Orchestrator) PermissionModeOf(id string) string {
	o.mu.Lock()
	defer o.mu.Unlock()
	t := o.tabLocked(id)
	if t == nil {
		return ""
	}
	return str(t, "permissionMode")
}
