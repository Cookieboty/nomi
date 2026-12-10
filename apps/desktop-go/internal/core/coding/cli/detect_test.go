package cli

import (
	"os"
	"path/filepath"
	"testing"

	"github.com/Cookieboty/nomi-ai/apps/desktop-go/internal/jsutil"
)

func touchExec(t *testing.T, dir, name string) string {
	t.Helper()
	if err := os.MkdirAll(dir, 0o755); err != nil {
		t.Fatal(err)
	}
	p := filepath.Join(dir, name)
	if err := os.WriteFile(p, []byte("stub"), 0o755); err != nil {
		t.Fatal(err)
	}
	return p
}

func TestCursorAntiGrokCollisionDetection(t *testing.T) {
	ResetCliBinCache()
	t.Cleanup(ResetCliBinCache)

	tmp := t.TempDir()
	grokDir := filepath.Join(tmp, ".grok", "bin")
	grokBin := touchExec(t, grokDir, "grok.exe")
	grokAgentBin := touchExec(t, grokDir, "agent.exe")

	cursorDir := filepath.Join(tmp, "cursor-agent")
	cursorAgentBin := touchExec(t, cursorDir, "agent.exe")

	// Path-level collision: ~/.grok/bin/agent.exe (or sibling grok binary) must be rejected for cursor.
	if !isGrokAgentCollision("cursor", grokAgentBin) {
		t.Fatalf("expected grok agent path %q to be rejected for cursor", grokAgentBin)
	}
	// Sibling grok check even outside .grok directory.
	mirrorGrokDir := filepath.Join(tmp, "other-bin")
	touchExec(t, mirrorGrokDir, "grok")
	mirrorAgent := touchExec(t, mirrorGrokDir, "agent")
	if !isGrokAgentCollision("cursor", mirrorAgent) {
		t.Fatalf("expected agent alongside grok binary %q to be rejected for cursor", mirrorAgent)
	}
	if isGrokAgentCollision("cursor", cursorAgentBin) {
		t.Fatalf("did not expect real cursor agent path %q to be flagged", cursorAgentBin)
	}
	// Existing grok CLI detection must remain unaffected.
	if isGrokAgentCollision("grok", grokBin) {
		t.Fatalf("grok bin should never be rejected for kind=grok")
	}

	// PATH search skips ~/.grok/bin/agent.exe and resolves cursor's agent.exe further down PATH.
	t.Setenv("NOMI_CURSOR_BIN", "")
	t.Setenv("NOMI_USE_MOCK_CLI", "")
	pathEnv := grokDir + string(os.PathListSeparator) + cursorDir
	env := util.NewObj("PATH", pathEnv, "PATHEXT", ".EXE;.CMD;.BAT")
	if got := FindOnPath("agent", env, "win32", func(cand string) bool {
		return isExecutableFor(cand, "win32") && !isGrokAgentCollision("cursor", cand)
	}); got != cursorAgentBin {
		t.Fatalf("FindOnPath skipped grok collision = %q, want %q", got, cursorAgentBin)
	}

	// Version identity check rejects unknown-path `agent` whose `--version` identifies as grok.
	if !isGrokVersionOutput("grok 1.0.77 (50ca579fa996)") {
		t.Fatal("expected grok version output to be identified")
	}
	if isGrokVersionOutput("2026.03.15-cursor-1.0.0") {
		t.Fatal("did not expect cursor version output to match grok")
	}

	origRead := probeReadVersionOut
	t.Cleanup(func() { probeReadVersionOut = origRead })
	probeReadVersionOut = func(bin string) string {
		if filepath.Clean(bin) == filepath.Clean(cursorAgentBin) {
			return "grok 1.0.77 (50ca579fa996)"
		}
		return ""
	}
	if isValidProbeCandidate("cursor", cursorAgentBin, true) {
		t.Fatal("expected version probe returning grok 1.0.77 to reject cursor candidate")
	}
}

func TestCursorLocalLoginDetection(t *testing.T) {
	home := t.TempDir()
	t.Setenv("CURSOR_API_KEY", "")
	t.Setenv("CURSOR_CLI_HOME", "")

	if DetectLocalLogin("cursor", home) {
		t.Fatal("expected no local login in empty home")
	}

	cursorDir := filepath.Join(home, ".cursor")
	if err := os.MkdirAll(cursorDir, 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(cursorDir, "auth.json"), []byte(`{"token":"configured"}`), 0o600); err != nil {
		t.Fatal(err)
	}
	if !DetectLocalLogin("cursor", home) {
		t.Fatal("expected local login to be detected when ~/.cursor/auth.json is non-empty JSON")
	}

	if !hasCursorLocalLogin(home, map[string]string{"CURSOR_API_KEY": "cur_test_key"}) {
		t.Fatal("expected CURSOR_API_KEY env var to satisfy local login")
	}
}
