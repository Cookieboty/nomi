package cli

import (
	"path/filepath"
	"strings"
)

// UnwrapWindowsCodexBin resolves npm's Windows codex.cmd / codex.bat shim directly to the native
// codex.exe binary, avoiding the redundant cmd.exe + node.exe wrapper processes per session.
// Non-shim paths and unresolvable layouts are returned unchanged.
func UnwrapWindowsCodexBin(binPath, goarch string) string {
	if binPath == "" {
		return binPath
	}
	base := strings.ToLower(filepath.Base(binPath))
	if base != "codex.cmd" && base != "codex.bat" {
		return binPath
	}
	var arch, triple string
	switch goarch {
	case "amd64":
		arch, triple = "x64", "x86_64-pc-windows-msvc"
	case "arm64":
		arch, triple = "arm64", "aarch64-pc-windows-msvc"
	default:
		return binPath
	}
	dir := filepath.Dir(binPath)
	pkg := "codex-win32-" + arch
	candidates := []string{
		filepath.Join(dir, "node_modules", "@openai", "codex", "node_modules", "@openai", pkg, "vendor", triple, "bin", "codex.exe"),
		filepath.Join(dir, "node_modules", "@openai", pkg, "vendor", triple, "bin", "codex.exe"),
		filepath.Join(dir, "node_modules", "@openai", "codex", "vendor", triple, "bin", "codex.exe"),
	}
	for _, cand := range candidates {
		if isRegularFile(cand) {
			return cand
		}
	}
	return binPath
}
