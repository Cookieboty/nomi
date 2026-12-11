package cli

import (
	"os"
	"path/filepath"
	"strings"

	"github.com/Cookieboty/nomi-ai/apps/desktop-go/internal/core/provider/usage"
)

// probeReadVersionOut 在测试里可替换，用于探测 `agent` 二进制的产品身份输出。
var probeReadVersionOut = func(bin string) string {
	env := WithCliPath(nil)
	env.Set("NO_COLOR", "1")
	out, err := execText(bin, []string{"--version"}, env, 5000, usage.Platform() == "win32" && isCmdBat(bin))
	if err != nil {
		return ""
	}
	return out
}

func isCursorGenericAgentBin(kind, binPath string) bool {
	if kind != "cursor" || binPath == "" {
		return false
	}
	base := strings.ToLower(filepath.Base(binPath))
	for _, ext := range []string{".exe", ".cmd", ".bat"} {
		base = strings.TrimSuffix(base, ext)
	}
	return base == "agent"
}

func looksLikeGrokInstallPath(p string) bool {
	norm := strings.ToLower(filepath.ToSlash(filepath.Clean(p)))
	if strings.Contains(norm, "/.grok/") || strings.HasSuffix(norm, "/.grok/bin/agent") {
		return true
	}
	dir := filepath.Dir(p)
	for _, sib := range []string{"grok", "grok.exe", "grok.cmd"} {
		if usage.ExistsSync(filepath.Join(dir, sib)) {
			return true
		}
	}
	return false
}

// isGrokAgentCollision 判断 Cursor 探测时遇到的 `agent` 是否是新版 Grok Build CLI 附带的同名命令
// （只读路径 / 软链 / 同目录 grok 兄弟文件检查，绝不执行子进程）。
func isGrokAgentCollision(kind, binPath string) bool {
	if !isCursorGenericAgentBin(kind, binPath) {
		return false
	}
	if looksLikeGrokInstallPath(binPath) {
		return true
	}
	if resolved, err := filepath.EvalSymlinks(binPath); err == nil && resolved != "" && resolved != binPath {
		if looksLikeGrokInstallPath(resolved) {
			return true
		}
	}
	return false
}

// isGrokVersionOutput 判断 `--version` 输出是否属于 Grok Build CLI（避免把 `grok 1.0.77` 当成 Cursor Agent）。
func isGrokVersionOutput(out string) bool {
	low := strings.ToLower(strings.TrimSpace(out))
	return low == "grok" || strings.HasPrefix(low, "grok ") || strings.HasPrefix(low, "grok/")
}

func isValidProbeCandidate(kind, binPath string, verifyIdentity bool) bool {
	if isGrokAgentCollision(kind, binPath) {
		return false
	}
	if verifyIdentity && isCursorGenericAgentBin(kind, binPath) {
		if isGrokVersionOutput(probeReadVersionOut(binPath)) {
			return false
		}
	}
	return true
}

func probe(kind string, whichFn func(string) string) string {
	if e := pickedBin(os.Getenv(envBin[kind])); e != "" && !isGrokAgentCollision(kind, e) {
		return e
	}
	if m := MockCliBin(kind); m != "" {
		return m
	}
	if p := preferredBin(kind); p != "" && !isGrokAgentCollision(kind, p) {
		return p
	}
	platform := usage.Platform()
	for _, c := range candidates[kind] {
		var p string
		if whichFn != nil {
			p = whichFn(c)
		} else {
			p = FindOnPath(c, WithCliPath(nil), platform, func(cand string) bool {
				return isExecutableFor(cand, platform) && isValidProbeCandidate(kind, cand, true)
			})
		}
		if p != "" && isValidProbeCandidate(kind, p, true) {
			return p
		}
	}
	for _, dir := range CliSearchDirs("", platform, nil) {
		for _, c := range fallbackNames(kind) {
			p := filepath.Join(dir, c)
			if isProbeCandidate(p, platform) && isValidProbeCandidate(kind, p, true) {
				return p
			}
		}
	}
	return ""
}

// ResolveCliBin = resolveCliBin（"" = null）。
func ResolveCliBin(kind string) string { return probe(kind, nil) }
