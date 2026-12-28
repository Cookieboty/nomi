package codexrt

import (
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"sync"

	"github.com/Cookieboty/nomi-ai/apps/desktop-go/internal/core/coding/cli"
)

type compatOverride struct {
	key  string
	expr string
}

// windowsCompatOverrides lists optional Windows-only Codex CLI overrides that
// work around detached app-server host issues on older CLIs while allowing
// safe pre-input fallback if a newer CLI rejects one of them.
var windowsCompatOverrides = []compatOverride{
	{key: "windows.sandbox_private_desktop", expr: "windows.sandbox_private_desktop=false"},
	{key: "features.unified_exec", expr: "features.unified_exec=false"},
}

// appendCodexWindowsCompatibilityArgsForOS appends non-skipped optional Windows
// compatibility overrides and returns both the updated args and the applied keys.
func appendCodexWindowsCompatibilityArgsForOS(goos string, args []string, skipped map[string]bool) ([]string, []string) {
	if goos != "windows" {
		return args, nil
	}
	var applied []string
	for _, ov := range windowsCompatOverrides {
		if skipped[ov.key] {
			continue
		}
		args = append(args, "-c", ov.expr)
		applied = append(applied, ov.key)
	}
	return args, applied
}

// appendCodexWindowsCompatibilityArgs applies the Windows compatibility setting used when
// Codex is hosted by Nomi as a detached app-server child. The default elevated
// backend creates a shared private desktop for each exec_command. On some
// Windows desktop/session configurations that call fails with ERROR_ACCESS_DENIED
// (CreateDesktopW ... 5). This keeps Codex's file and permission sandbox while disabling only
// the private-desktop layer that is incompatible with some host sessions.
// The second setting falls back from the resumable command process manager in
// Codex versions where the private-desktop setting is unavailable. Nomi consumes
// completed command items and does not depend on Codex write_stdin sessions.
func appendCodexWindowsCompatibilityArgs(args []string) []string {
	out, _ := appendCodexWindowsCompatibilityArgsForOS(runtime.GOOS, args, nil)
	return out
}

type binaryIdentity struct {
	path      string
	size      int64
	mtimeNano int64
}

func binaryIdentityFor(executable string) (binaryIdentity, bool) {
	if strings.TrimSpace(executable) == "" {
		return binaryIdentity{}, false
	}
	exe := cli.UnwrapWindowsCodexBin(executable, runtime.GOARCH)
	if resolved, err := filepath.EvalSymlinks(exe); err == nil {
		exe = resolved
	}
	st, err := os.Stat(exe)
	if err != nil {
		return binaryIdentity{}, false
	}
	return binaryIdentity{
		path:      exe,
		size:      st.Size(),
		mtimeNano: st.ModTime().UnixNano(),
	}, true
}

const maxCompatCacheEntries = 64

var (
	compatRejectionsMu sync.RWMutex
	compatRejections   = map[binaryIdentity]map[string]bool{}
)

func rejectedCompatKeys(id binaryIdentity, ok bool) map[string]bool {
	out := map[string]bool{}
	if !ok {
		return out
	}
	compatRejectionsMu.RLock()
	cached := compatRejections[id]
	for k, v := range cached {
		if v {
			out[k] = true
		}
	}
	compatRejectionsMu.RUnlock()
	return out
}

func rememberRejectedCompatKeys(id binaryIdentity, ok bool, keys []string) {
	if !ok || len(keys) == 0 {
		return
	}
	compatRejectionsMu.Lock()
	defer compatRejectionsMu.Unlock()
	entry, exists := compatRejections[id]
	if !exists {
		if len(compatRejections) > maxCompatCacheEntries {
			compatRejections = map[binaryIdentity]map[string]bool{}
		}
		entry = map[string]bool{}
		compatRejections[id] = entry
	}
	for _, k := range keys {
		entry[k] = true
	}
}

func clearCompatRejectionCache() {
	compatRejectionsMu.Lock()
	compatRejections = map[binaryIdentity]map[string]bool{}
	compatRejectionsMu.Unlock()
}

var compatRejectionCues = []string{
	"unknown",
	"unrecognized",
	"unsupported",
	"invalid",
	"removed",
	"deprecated",
	"unexpected",
	"not allowed",
	"no such",
}

// rejectedOptionalCompatKeys inspects CLI startup stderr and returns the subset
// of appliedKeys explicitly rejected as unknown/unsupported/invalid/removed config keys.
func rejectedOptionalCompatKeys(stderr string, appliedKeys []string) []string {
	if len(appliedKeys) == 0 || strings.TrimSpace(stderr) == "" {
		return nil
	}
	cleaned := ansiCSIRE.ReplaceAllString(stderr, "")
	matched := make(map[string]bool, len(appliedKeys))
	for _, rawLine := range strings.Split(cleaned, "\n") {
		line := strings.TrimSpace(rawLine)
		if line == "" {
			continue
		}
		lower := strings.ToLower(line)
		if strings.Contains(lower, "codex is ignoring ") {
			continue
		}
		hasCue := false
		for _, cue := range compatRejectionCues {
			if strings.Contains(lower, cue) {
				hasCue = true
				break
			}
		}
		if !hasCue {
			continue
		}
		for _, key := range appliedKeys {
			if matched[key] {
				continue
			}
			lowerKey := strings.ToLower(key)
			if containsConfigToken(lower, lowerKey) {
				matched[key] = true
				continue
			}
			if strings.HasPrefix(key, "features.") {
				bare := strings.ToLower(strings.TrimPrefix(key, "features."))
				if bare != "" && containsConfigToken(lower, bare) {
					matched[key] = true
				}
			}
		}
	}
	if len(matched) == 0 {
		return nil
	}
	out := make([]string, 0, len(matched))
	for _, key := range appliedKeys {
		if matched[key] {
			out = append(out, key)
		}
	}
	return out
}

func containsConfigToken(line, token string) bool {
	if token == "" {
		return false
	}
	offset := 0
	for {
		idx := strings.Index(line[offset:], token)
		if idx < 0 {
			return false
		}
		start := offset + idx
		end := start + len(token)
		leftOK := start == 0 || !isConfigTokenChar(line[start-1])
		rightOK := end == len(line) || !isConfigTokenChar(line[end])
		if leftOK && rightOK {
			return true
		}
		offset = start + 1
	}
}

func isConfigTokenChar(b byte) bool {
	return (b >= 'a' && b <= 'z') || (b >= '0' && b <= '9') || b == '_' || b == '.' || b == '-'
}
