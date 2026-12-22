// Package clisession centralizes shared CLI session path discovery and one-shot
// stream-json execution so managed runtimes and external adapters share one core.
package clisession

import (
	"fmt"
	"os"
	"path/filepath"
	"runtime"
	"strings"

	"github.com/Cookieboty/nomi-ai/apps/desktop-go/internal/cliplugins/builtin"
	"github.com/Cookieboty/nomi-ai/apps/desktop-go/internal/core/coding/cli"
)

// ResolveAcpPaths performs metadata-only executable and config directory discovery
// for any built-in or dynamic declarative ACP CLI backend.
func ResolveAcpPaths(backendID string) (executable string, configDir string, err error) {
	if !builtin.UsesAcp(backendID) {
		return "", "", fmt.Errorf("%q is not a builtin ACP CLI", backendID)
	}
	home, homeErr := os.UserHomeDir()
	executable = cli.DiscoverBuiltinExecutable(backendID, func() string {
		if homeErr != nil || home == "" {
			return ""
		}
		var dirs []string
		if runtime.GOOS == "windows" {
			localAppData := strings.TrimSpace(os.Getenv("LOCALAPPDATA"))
			if localAppData == "" {
				localAppData = filepath.Join(home, "AppData", "Local")
			}
			dirs = []string{
				filepath.Join(localAppData, "agy", "bin"),
				filepath.Join(localAppData, "cursor-agent"),
				filepath.Join(home, ".cursor", "bin"),
				filepath.Join(home, ".local", "bin"),
			}
		} else {
			dirs = []string{
				filepath.Join(home, ".cursor", "bin"),
				filepath.Join(home, ".local", "bin"),
			}
		}
		return cli.FindBinInDirs(backendID, dirs)
	})
	if executable == "" {
		return "", "", fmt.Errorf("%s executable not found on PATH", builtin.FullName(backendID))
	}
	if homeErr != nil {
		return "", "", homeErr
	}
	cfgDir := ""
	if envVar := builtin.HomeEnv(backendID); envVar != "" {
		cfgDir = os.Getenv(envVar)
	}
	if cfgDir == "" {
		homeDirs := builtin.HomeDirs(backendID)
		if len(homeDirs) > 0 && homeDirs[0] != "" {
			cfgDir = filepath.Join(home, homeDirs[0])
		} else {
			cfgDir = filepath.Join(home, "."+backendID)
		}
	}
	return executable, cfgDir, nil
}
