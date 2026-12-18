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

// IsDelegationTool identifies cross-session / coding CLI delegation tools.
func IsDelegationTool(name string) bool {
	switch name {
	case "delegate_to_cli", "delegate_to_nomi", "delegate_status", "delegate_followup", "delegate_stop":
		return true
	}
	return false
}

// IsComputerTool identifies desktop UI automation (M3) tools.
func IsComputerTool(name string) bool {
	return strings.HasPrefix(name, "computer_")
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
