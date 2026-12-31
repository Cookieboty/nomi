package host

import (
	"strings"

	"github.com/Cookieboty/nomi-ai/apps/desktop-go/internal/cliplugins/builtin"
	cr "github.com/Cookieboty/nomi-ai/apps/desktop-go/internal/core/chat/conversationruntime"
)

func backendLabel(backend string) string {
	label := builtin.DisplayName(backend)
	if label == "" {
		label = builtin.FullName(backend)
	}
	if label == "" {
		label = backend
	}
	return label
}

func managedMcpsFor(deps Deps, convID, backend, effPerm string) ([]*McpServerSpec, string, func()) {
	if builtin.InteractiveOnly(backend) || builtin.Transport(backend) == "exec" {
		return nil, "", nil
	}
	readOnly := effPerm == "deny" || effPerm == "plan"
	var out []*McpServerSpec
	seen := map[string]bool{}
	var release func()
	add := func(spec *McpServerSpec) {
		if spec == nil || spec.Name == "" || seen[spec.Name] {
			return
		}
		seen[spec.Name] = true
		out = append(out, spec)
		release = chainRelease(release, spec.OnRelease)
	}
	if deps.ContextMcp != nil {
		add(deps.ContextMcp(convID, backend, backendLabel(backend), readOnly))
	}
	var extraNames []string
	if deps.ExtraMcps != nil {
		for _, spec := range deps.ExtraMcps(convID, backend, backendLabel(backend), readOnly) {
			if spec != nil && spec.Name != "" && !seen[spec.Name] {
				extraNames = append(extraNames, spec.Name)
			}
			add(spec)
		}
	}
	sig := ""
	if len(extraNames) > 0 {
		sig = "\x00mcp:" + strings.Join(extraNames, ",")
	}
	return out, sig, release
}

func applyExtraBridges(b *cr.CapabilityBridges, deps Deps) {
	if b != nil && deps.ComputerBridgeStatus != nil && deps.ComputerBridgeStatus() {
		b.Computer = cr.BridgeState{
			Status: "bridged",
			Detail: "Nomi computer-use MCP bridge (nomi-computer) attached",
		}
	}
}
