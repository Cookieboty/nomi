package cli

import (
	"errors"
	"os"
	"path/filepath"
	"regexp"
	"slices"
	"strings"
	"testing"

	"github.com/Cookieboty/nomi-ai/apps/desktop-go/internal/core/provider/usage"
	util "github.com/Cookieboty/nomi-ai/apps/desktop-go/internal/jsutil"
)

func TestParseNodeVersionOutput(t *testing.T) {
	cases := []struct {
		name string
		raw  string
		want string
	}{
		{name: "standard win32 output", raw: "v24.24.0\r\n", want: "24.24.0"},
		{name: "leading warning line", raw: "warning: experimental flag\nv22.14.0\n", want: "22.14.0"},
		{name: "utf16le nul interleaved", raw: "v\x002\x004\x00.\x002\x004\x00.\x000\x00\r\x00\n\x00", want: "24.24.0"},
		{name: "invalid output", raw: "not node", want: ""},
		{name: "empty output", raw: "", want: ""},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			if got := parseNodeVersionOutput(tc.raw); got != tc.want {
				t.Fatalf("parseNodeVersionOutput(%q) = %q, want %q", tc.raw, got, tc.want)
			}
		})
	}
}

func TestReadPathNodeVersionUsesResolvedBinAndFallbacks(t *testing.T) {
	ResetCliBinCache()
	t.Cleanup(ResetCliBinCache)

	tmp := t.TempDir()
	firstDir := filepath.Join(tmp, "first")
	secondDir := filepath.Join(tmp, "second")
	nodeName := "node"
	if usage.Platform() == "win32" {
		nodeName = "node.exe"
	}
	firstBin := touchExec(t, firstDir, nodeName)
	secondBin := touchExec(t, secondDir, nodeName)

	t.Setenv("PATH", firstDir+string(os.PathListSeparator)+secondDir)
	t.Setenv("NODE_OPTIONS", "--bad-flag")

	origRunner := nodeVersionRunner
	t.Cleanup(func() { nodeVersionRunner = origRunner })

	var calls []string
	nodeVersionRunner = func(bin string, _ *util.Obj, _ int) (string, error) {
		calls = append(calls, bin)
		if filepath.Clean(bin) == filepath.Clean(firstBin) {
			return "", errors.New("broken shim")
		}
		if filepath.Clean(bin) == filepath.Clean(secondBin) {
			return "v24.24.0\r\n", nil
		}
		return "", errors.New("unexpected candidate")
	}

	got := ReadPathNodeVersion()
	if got != "24.24.0" {
		t.Fatalf("ReadPathNodeVersion() = %q, want %q (calls=%v)", got, "24.24.0", calls)
	}
	if len(calls) < 2 {
		t.Fatalf("expected fallback to second candidate, got calls=%v", calls)
	}
	if filepath.Clean(calls[0]) != filepath.Clean(firstBin) {
		t.Fatalf("first candidate = %q, want resolved bin %q", calls[0], firstBin)
	}
	if filepath.Clean(calls[1]) != filepath.Clean(secondBin) {
		t.Fatalf("second candidate = %q, want %q", calls[1], secondBin)
	}

	// Verify envDeleteCI strips NODE_OPTIONS case-insensitively.
	probeEnv := util.NewObj("Path", "C:\\bin", "Node_Options", "--inspect", "KEEP", "1")
	envDeleteCI(probeEnv, "NODE_OPTIONS")
	if _, ok := envLookupCI(probeEnv, "NODE_OPTIONS"); ok {
		t.Fatalf("expected NODE_OPTIONS to be removed, got keys=%v", probeEnv.Keys())
	}
	if v, ok := envLookupCI(probeEnv, "KEEP"); !ok || v != "1" {
		t.Fatalf("expected unrelated env var KEEP=1 preserved, got %q (ok=%v)", v, ok)
	}
}

func TestFindOnPathHandlesQuotedWin32PathEntries(t *testing.T) {
	tmp := t.TempDir()
	nodeDir := filepath.Join(tmp, "Program Files", "nodejs")
	nodeBin := touchExec(t, nodeDir, "node.exe")

	env := util.NewObj(
		"PATH", `"`+nodeDir+`" ; C:\does-not-exist`,
		"PATHEXT", ".EXE;.CMD;.BAT",
	)
	got := FindOnPath("node.exe", env, "win32", func(cand string) bool {
		return isExecutableFor(cand, "win32")
	})
	if !strings.EqualFold(filepath.Clean(got), filepath.Clean(nodeBin)) {
		t.Fatalf("FindOnPath quoted PATH = %q, want %q", got, nodeBin)
	}
}

func TestCliSearchDirsIncludesWindowsStandardNodeDirs(t *testing.T) {
	env := util.NewObj(
		"USERPROFILE", `C:\Users\tester`,
		"APPDATA", `C:\Users\tester\AppData\Roaming`,
		"LOCALAPPDATA", `C:\Users\tester\AppData\Local`,
		"ProgramFiles", `C:\Program Files`,
		"ProgramFiles(x86)", `C:\Program Files (x86)`,
		"NVM_SYMLINK", `C:\nvm4w\nodejs`,
	)
	dirs := CliSearchDirs(`C:\Users\tester`, "win32", env)
	want := []string{
		filepath.Join(`C:\Program Files`, "nodejs"),
		filepath.Join(`C:\Program Files (x86)`, "nodejs"),
		`C:\nvm4w\nodejs`,
		filepath.Join(`C:\Users\tester`, "scoop", "shims"),
		filepath.Join(`C:\Users\tester\AppData\Roaming`, "fnm", "aliases", "default"),
	}
	for _, w := range want {
		if !slices.Contains(dirs, w) {
			t.Fatalf("CliSearchDirs win32 missing %q in %v", w, dirs)
		}
	}
}

func TestReadPathNodeVersionLiveLocalNode(t *testing.T) {
	ResetCliBinCache()
	t.Cleanup(ResetCliBinCache)

	bin := ResolveNodeBin()
	if bin == "" {
		t.Skip("no local node binary on PATH")
	}
	got := ReadPathNodeVersion()
	if !regexp.MustCompile(`^\d+\.\d+\.\d+$`).MatchString(got) {
		t.Fatalf("ReadPathNodeVersion() for local node %q returned %q, want semver", bin, got)
	}
}
