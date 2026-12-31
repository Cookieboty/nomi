package bots

import (
	"slices"
	"strings"
)

// ProjectOpsEnabled reports whether project file and command tools are granted.
// Existing bots with nil ProjectOps preserve default project-ops access when a project scope exists.
func (c CapabilityGrant) ProjectOpsEnabled() bool {
	return c.ProjectOps == nil || *c.ProjectOps
}

// DelegationEnabled reports whether coding CLI and assistant session delegation tools are granted.
// Existing bots with nil Delegation preserve default delegation access on clean manual runs with project scope.
func (c CapabilityGrant) DelegationEnabled() bool {
	return c.Delegation == nil || *c.Delegation
}

// BuiltinBrowserToolNames lists Nomi's cross-platform built-in browser tools.
var BuiltinBrowserToolNames = []string{
	"browser_open",
	"browser_read",
	"browser_scroll",
	"browser_click",
	"browser_type",
	"browser_close",
}

// IsBrowserTool identifies built-in browser automation tools.
func IsBrowserTool(name string) bool {
	return slices.Contains(BuiltinBrowserToolNames, name)
}

// BrowserEnabled reports whether built-in browser tools are enabled by default on clean manual runs.
func (c CapabilityGrant) BrowserEnabled() bool {
	if c.Browser != nil {
		return *c.Browser
	}
	if slices.ContainsFunc(c.AllowedTools, IsBrowserTool) {
		return true
	}
	return c.ProjectOpsEnabled()
}

// BrowserToolGranted reports whether a specific browser_* tool is granted on a clean manual run.
// When AllowedTools explicitly lists a subset of browser_* tools (e.g. only browser_read),
// honor that exact subset unless Browser is explicitly set to true.
func (c CapabilityGrant) BrowserToolGranted(name string) bool {
	if !IsBrowserTool(name) {
		return false
	}
	if c.Browser != nil && !*c.Browser {
		return false
	}
	hasExplicitBrowserSubset := slices.ContainsFunc(c.AllowedTools, IsBrowserTool)
	if hasExplicitBrowserSubset {
		return slices.Contains(c.AllowedTools, name)
	}
	if c.Browser != nil {
		return *c.Browser
	}
	return c.ProjectOpsEnabled()
}

// IsDelegationTool identifies cross-session / coding CLI delegation tools.
func IsDelegationTool(name string) bool {
	if strings.HasPrefix(name, "swarm_") {
		return true
	}
	switch name {
	case "delegate_to_cli", "delegate_to_nomi", "delegate_status", "delegate_followup", "delegate_stop":
		return true
	}
	return false
}

// ComputerAxToolNames lists M3a headless accessibility-tree tools.
var ComputerAxToolNames = []string{
	"computer_status",
	"computer_list_apps",
	"computer_snapshot",
	"computer_click",
	"computer_type",
	"computer_set_value",
	"computer_press",
	"computer_scroll",
	"computer_wait",
}

// ComputerPointerToolNames lists M3b screenshot and coordinate pointer tools.
var ComputerPointerToolNames = []string{
	"computer_screenshot",
	"computer_locate",
	"computer_click_xy",
}

// IsComputerTool identifies desktop UI automation (M3) tools.
func IsComputerTool(name string) bool {
	return strings.HasPrefix(name, "computer_")
}

// IsComputerAxTool identifies M3a headless accessibility-tree tools.
func IsComputerAxTool(name string) bool {
	return slices.Contains(ComputerAxToolNames, name)
}

// IsComputerPointerTool identifies M3b screenshot and coordinate pointer tools.
func IsComputerPointerTool(name string) bool {
	return slices.Contains(ComputerPointerToolNames, name)
}

// IsComputerMutatingTool identifies Computer Use tools that mutate target app UI state.
func IsComputerMutatingTool(name string) bool {
	switch name {
	case "computer_click", "computer_type", "computer_set_value", "computer_press", "computer_scroll", "computer_click_xy":
		return true
	}
	return false
}

// ComputerAxEnabled reports whether M3a headless AX control is opted in.
func (c CapabilityGrant) ComputerAxEnabled() bool {
	return c.Computer != nil && c.Computer.AllowAx
}

// ComputerPointerEnabled reports whether M3b screenshot/pointer control is opted in.
func (c CapabilityGrant) ComputerPointerEnabled() bool {
	return c.Computer != nil && c.Computer.AllowPointer
}

// ComputerAllowedForRun enforces the M3 isolation admission rule:
//   - Scheduled, external, or tainted runs NEVER operate the real host desktop;
//     they require RequireIsolation == true AND isolationReady == true.
//   - Manual clean runs may operate the host desktop unless RequireIsolation == true,
//     in which case isolationReady must be true.
func (c CapabilityGrant) ComputerAllowedForRun(manualClean, isolationReady bool) bool {
	if c.Computer == nil || (!c.Computer.AllowAx && !c.Computer.AllowPointer) {
		return false
	}
	if !manualClean {
		return c.Computer.RequireIsolation && isolationReady
	}
	if c.Computer.RequireIsolation && !isolationReady {
		return false
	}
	return true
}

// AllowedComputerTools returns the effective computer_* tool allowlist for a run.
func (c CapabilityGrant) AllowedComputerTools(manualClean, isolationReady bool) []string {
	if !c.ComputerAllowedForRun(manualClean, isolationReady) {
		return nil
	}
	var out []string
	if c.Computer.AllowAx {
		out = append(out, ComputerAxToolNames...)
	} else if c.Computer.AllowPointer {
		// Pointer-only grants still need status and app listing for target checks.
		out = append(out, "computer_status", "computer_list_apps")
	}
	if c.Computer.AllowPointer {
		for _, name := range ComputerPointerToolNames {
			if !slices.Contains(out, name) {
				out = append(out, name)
			}
		}
	}
	return out
}

func cloneComputerPolicy(p *ComputerPolicy) *ComputerPolicy {
	if p == nil {
		return nil
	}
	cp := *p
	cp.AllowedApps = slices.Clone(p.AllowedApps)
	return &cp
}

// IsProjectWriteOrExecTool identifies mutating filesystem or command execution project tools.
func IsProjectWriteOrExecTool(name string) bool {
	switch name {
	case "fs_write_text", "fs_edit", "fs_mkdir", "fs_copy", "fs_move", "fs_trash", "workspace_run", "code_run", "undo_last":
		return true
	}
	return false
}

// IsProjectTool identifies workspace file, project discovery, and shell execution tools.
func IsProjectTool(name string) bool {
	if IsProjectWriteOrExecTool(name) {
		return true
	}
	switch name {
	case "fs_list", "fs_stat", "fs_read_text", "fs_search", "fs_summarize", "nomi_list_projects", "desktop_permissions":
		return true
	}
	return false
}

// IsAttachmentReadTool identifies the read-only filesystem/media tools that can
// access current conversation attachments through attachment:<id>.
func IsAttachmentReadTool(name string) bool {
	switch name {
	case "fs_list", "fs_stat", "fs_read_text", "fs_search", "fs_summarize", "view_image":
		return true
	}
	return false
}

// HasAttachmentReference reports whether user-visible text contains a
// persisted conversation attachment reference.
func HasAttachmentReference(text string) bool {
	return strings.Contains(text, "<attached-file") && strings.Contains(text, "attachment:")
}

// IsSafeAttachmentID mirrors convassets.validID so attachment permission checks
// reject path separators, traversal segments, and unexpected characters.
func IsSafeAttachmentID(id string) bool {
	if len(id) == 0 || len(id) > 200 {
		return false
	}
	for i := 0; i < len(id); i++ {
		c := id[i]
		if !((c >= 'a' && c <= 'z') || (c >= 'A' && c <= 'Z') || (c >= '0' && c <= '9') || c == '_' || c == '-') {
			return false
		}
	}
	return true
}

// SplitCapabilityTools separates personal grants from explicitly allowlisted non-personal tools.
func SplitCapabilityTools(allowed []string) (personal []string, nonPersonal []string) {
	for _, name := range allowed {
		name = strings.TrimSpace(name)
		if name == "" || IsComputerTool(name) {
			continue
		}
		if IsPersonalTool(name) {
			if !slices.Contains(personal, name) {
				personal = append(personal, name)
			}
			continue
		}
		if !slices.Contains(nonPersonal, name) {
			nonPersonal = append(nonPersonal, name)
		}
	}
	return personal, nonPersonal
}
