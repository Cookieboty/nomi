package clisession

import (
	"strings"

	"github.com/Cookieboty/nomi-ai/apps/desktop-go/internal/cliplugins/builtin"
	"github.com/Cookieboty/nomi-ai/apps/desktop-go/internal/core/coding/cli"
)

// RepairDshPatchIfNeeded repairs an empty cordis.patch.yml for the dsh backend.
func RepairDshPatchIfNeeded(backendID, homeDir string) bool {
	if backendID != "dsh" || homeDir == "" {
		return false
	}
	return cli.RepairDshPatchFile(cli.DshPatchPath(homeDir))
}

// BuildAcpArgs builds CLI arguments for external ("ext.*") or builtin ACP backends.
func BuildAcpArgs(backendID string, extraDirs, extraArgs []string) []string {
	if strings.HasPrefix(backendID, "ext.") {
		args := append([]string{}, extraArgs...)
		if len(args) == 0 {
			return []string{"acp"}
		}
		return args
	}
	args := append([]string{}, builtin.AcpArgs(backendID)...)
	args = append(args, cli.AcpExtraArgs(backendID, extraDirs)...)
	if len(extraArgs) > 0 {
		args = append(args, extraArgs...)
	}
	return args
}
