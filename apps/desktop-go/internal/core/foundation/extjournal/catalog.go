package extjournal

import (
	"slices"
	"strings"
)

// Grant：授权里引用连接的方式（同任务授权的 ConnectionGrant）
type Grant struct {
	ConnectionID string   `json:"connectionId"`
	Capabilities []string `json:"capabilities"`
	Resources    []string `json:"resources"`
}

// CapabilitySpec：effect = none | local | external；Level 最低授权等级；Provider = github | mcp
type CapabilitySpec struct {
	Effect   string
	Level    int
	Provider string
}

var Capabilities = map[string]CapabilitySpec{
	"github.read":      {Effect: "none", Level: 1, Provider: "github"},
	"github.comment":   {Effect: "external", Level: 4, Provider: "github"},
	"github.pr.create": {Effect: "external", Level: 4, Provider: "github"},
	"mcp.read":         {Effect: "none", Level: 1, Provider: "mcp"},
	"mcp.call":         {Effect: "external", Level: 4, Provider: "mcp"},
}

// NeverCapabilities：永不授予（每次都由人决定）
var NeverCapabilities = []string{"github.merge", "github.release", "github.delete"}

const McpConnectionPrefix = "mcp:"

func McpConnectionID(serverID string) string { return McpConnectionPrefix + serverID }

// McpServerOf：`mcp:<服务器>` → 服务器 id；不是 MCP 连接返回 ""
func McpServerOf(connectionID string) string {
	if s, ok := strings.CutPrefix(connectionID, McpConnectionPrefix); ok {
		return s
	}
	return ""
}

// SplitMcpTool：注册表里的 MCP 工具名 `<服务器 id>__<工具名>`；不是时 ok=false
func SplitMcpTool(name string) (serverID, tool string, ok bool) {
	i := strings.Index(name, "__")
	if i <= 0 || i+2 >= len(name) {
		return "", "", false
	}
	return name[:i], name[i+2:], true
}

func IsExternalCapability(c string) bool { return Capabilities[c].Effect == "external" }

// McpGranted：后台任务能不能调这个 MCP 工具：授权里有这个服务器、这个工具，以及对应的能力。
// 返回 read | call | ""（不能调）
func McpGranted(grants []Grant, serverID, tool string, readOnly bool) string {
	var g *Grant
	for i := range grants {
		if grants[i].ConnectionID == McpConnectionID(serverID) {
			g = &grants[i]
			break
		}
	}
	if g == nil || !slices.Contains(g.Resources, tool) {
		return ""
	}
	if readOnly && (slices.Contains(g.Capabilities, "mcp.read") || slices.Contains(g.Capabilities, "mcp.call")) {
		return "read"
	}
	if slices.Contains(g.Capabilities, "mcp.call") {
		return "call"
	}
	return ""
}
