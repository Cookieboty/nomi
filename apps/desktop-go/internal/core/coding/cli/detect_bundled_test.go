package cli

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/Cookieboty/nomi-ai/apps/desktop-go/internal/core/provider/usage"
	"github.com/Cookieboty/nomi-ai/apps/desktop-go/internal/jsutil"
)

func touchWithMtime(t *testing.T, dir, name string, mtime time.Time) string {
	t.Helper()
	p := touchExec(t, dir, name)
	if err := os.Chtimes(p, mtime, mtime); err != nil {
		t.Fatal(err)
	}
	return p
}

func TestExtraCliCandidatesWindowsCodexDesktop(t *testing.T) {
	home := t.TempDir()
	local := filepath.Join(home, "AppData", "Local")
	env := util.NewObj("USERPROFILE", home, "LOCALAPPDATA", local)

	root := filepath.Join(local, "OpenAI", "Codex", "bin")
	base := time.Now().Add(-time.Hour)
	oldDir := filepath.Join(root, "oldhash")
	newDir := filepath.Join(root, "newhash")
	oldBin := touchWithMtime(t, oldDir, "codex.exe", base)
	newBin := touchWithMtime(t, newDir, "codex.exe", base.Add(10*time.Minute))

	got := extraCliCandidates("codex", "win32", env)
	if len(got) == 0 {
		t.Fatal("expected Codex Desktop candidates")
	}
	index := func(p string) int {
		for i, c := range got {
			if filepath.Clean(c) == filepath.Clean(p) {
				return i
			}
		}
		return -1
	}
	iOld, iNew := index(oldBin), index(newBin)
	if iOld < 0 || iNew < 0 {
		t.Fatalf("candidates %v missing %q or %q", got, oldBin, newBin)
	}
	if iNew > iOld {
		t.Fatalf("newest Codex Desktop bin should come first, got %v", got)
	}
	if got[0] != filepath.Join(root, "codex.exe") {
		t.Fatalf("first candidate = %q, want flat %q", got[0], filepath.Join(root, "codex.exe"))
	}
	if extra := extraCliCandidates("codex", "linux", env); len(extra) != 0 {
		t.Fatalf("non-Windows candidates = %v, want none", extra)
	}
}

func TestExtraCliCandidatesWindowsReClaudeClaude(t *testing.T) {
	home := t.TempDir()
	local := filepath.Join(home, "AppData", "Local")
	env := util.NewObj("USERPROFILE", home, "LOCALAPPDATA", local)

	base := time.Now().Add(-time.Hour)
	accounts := filepath.Join(home, ".rec", "claude", "accounts", "org-1", "app", "claude-code")
	oldBin := touchWithMtime(t, filepath.Join(accounts, "2.1.330", "aaa"), "claude.exe", base)
	newBin := touchWithMtime(t, filepath.Join(accounts, "2.1.345", "bbb"), "claude.exe", base.Add(10*time.Minute))
	cliBin := touchExec(t, filepath.Join(home, ".rec", "claude-cli"), "claude.exe")

	got := extraCliCandidates("claude", "win32", env)
	if len(got) != 3 {
		t.Fatalf("candidates = %v, want 3", got)
	}
	if got[0] != newBin || got[1] != oldBin || got[2] != cliBin {
		t.Fatalf("candidates order = %v, want [%q %q %q]", got, newBin, oldBin, cliBin)
	}

	// 账号目录不存在时仍能回退到 claude-cli。
	emptyHome := t.TempDir()
	env2 := util.NewObj("USERPROFILE", emptyHome, "LOCALAPPDATA", filepath.Join(emptyHome, "AppData", "Local"))
	cliOnly := touchExec(t, filepath.Join(emptyHome, ".rec", "claude-cli"), "claude.exe")
	got2 := extraCliCandidates("claude", "win32", env2)
	if len(got2) != 1 || got2[0] != cliOnly {
		t.Fatalf("fallback candidates = %v, want [%q]", got2, cliOnly)
	}
}

// 在 Windows 上验证完整 probe 能命中桌面端 / ReClaude 自带的 CLI（不走 PATH、不走常规搜索目录）。
func TestProbeFindsBundledCliWithoutPath(t *testing.T) {
	if usage.Platform() != "win32" {
		t.Skip("Windows-only path layout")
	}
	ResetCliBinCache()
	t.Cleanup(ResetCliBinCache)

	home := t.TempDir()
	local := filepath.Join(home, "AppData", "Local")
	roaming := filepath.Join(home, "AppData", "Roaming")
	emptyPath := t.TempDir()
	t.Setenv("PATH", emptyPath)
	t.Setenv("USERPROFILE", home)
	t.Setenv("LOCALAPPDATA", local)
	t.Setenv("APPDATA", roaming)
	t.Setenv("HOME", home)
	// CliSearchDirs 还会从这些环境变量派生额外的安装目录；清掉它们，
	// 避免开发机上真实的 pnpm / npm 目录提前命中。
	for _, k := range []string{"NPM_CONFIG_PREFIX", "PNPM_HOME", "VOLTA_HOME", "NVM_BIN", "NVM_DIR"} {
		t.Setenv(k, "")
	}
	for _, k := range []string{"codex", "claude"} {
		t.Setenv(envBinName(k), "")
	}
	t.Setenv("NOMI_USE_MOCK_CLI", "")

	codexBin := touchExec(t, filepath.Join(local, "OpenAI", "Codex", "bin", "hashA"), "codex.exe")
	if got := probe("codex", nil); !strings.EqualFold(got, codexBin) {
		t.Fatalf("probe(codex) = %q, want %q", got, codexBin)
	}

	claudeBin := touchExec(t, filepath.Join(home, ".rec", "claude", "accounts", "org-1", "app", "claude-code", "2.1.345", "h1"), "claude.exe")
	if got := probe("claude", nil); !strings.EqualFold(got, claudeBin) {
		t.Fatalf("probe(claude) = %q, want %q", got, claudeBin)
	}
}
