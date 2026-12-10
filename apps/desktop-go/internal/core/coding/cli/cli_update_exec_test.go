package cli

import (
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"testing"

	util "github.com/Cookieboty/nomi-ai/apps/desktop-go/internal/jsutil"
)

func TestExecOptsQuotesPathsWithSpaces(t *testing.T) {
	f, a, verbatim := execOptsFor(
		`C:\Program Files\nodejs\npm.cmd`,
		[]string{"view", "@minimax-ai/code", "version", "--json"},
		true,
		"win32",
	)
	if !verbatim {
		t.Fatal("expected Verbatim=true on win32 shell=true")
	}
	if !strings.HasSuffix(strings.ToLower(f), "cmd.exe") {
		t.Fatalf("expected cmd.exe, got %q", f)
	}
	wantWin := `""C:\Program Files\nodejs\npm.cmd" view @minimax-ai/code version --json"`
	if len(a) != 4 || a[0] != "/d" || a[1] != "/s" || a[2] != "/c" || a[3] != wantWin {
		t.Fatalf("win32 execOpts args = %#v, want last arg %q", a, wantWin)
	}

	_, prefixArgs, _ := execOptsFor(
		`C:\Program Files\nodejs\npm.cmd`,
		[]string{"install", "-g", "@minimax-ai/code@latest", "--prefix", `C:\Users\John Doe\.local`},
		true,
		"win32",
	)
	wantPrefix := `""C:\Program Files\nodejs\npm.cmd" install -g @minimax-ai/code@latest --prefix "C:\Users\John Doe\.local""`
	if len(prefixArgs) != 4 || prefixArgs[3] != wantPrefix {
		t.Fatalf("win32 prefix execOpts args = %#v, want %q", prefixArgs, wantPrefix)
	}

	pf, pa, pv := execOptsFor(
		"/opt/my node/bin/npm",
		[]string{"install", "-g", "@minimax-ai/code@latest", "--prefix", "/Users/Jane Doe/.local"},
		true,
		"darwin",
	)
	if pv || pf != "/bin/sh" {
		t.Fatalf("darwin execOpts = (%q, %v), want (/bin/sh, false)", pf, pv)
	}
	wantPosix := `'/opt/my node/bin/npm' install -g @minimax-ai/code@latest --prefix '/Users/Jane Doe/.local'`
	if len(pa) != 2 || pa[0] != "-c" || pa[1] != wantPosix {
		t.Fatalf("darwin execOpts args = %#v, want %q", pa, wantPosix)
	}
}

func TestFetchNpmLatestExecutesWin32CmdInPathWithSpaces(t *testing.T) {
	if runtime.GOOS != "windows" {
		t.Skip("executes real .cmd via cmd.exe on Windows")
	}
	dir := filepath.Join(t.TempDir(), "Program Files", "nodejs")
	if err := os.MkdirAll(dir, 0o755); err != nil {
		t.Fatal(err)
	}
	fakeNpm := filepath.Join(dir, "npm.cmd")
	if err := os.WriteFile(fakeNpm, []byte("@echo off\r\necho \"0.8.8\"\r\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	t.Setenv("NOMI_NPM_BIN", fakeNpm)
	got := FetchNpmLatest("@minimax-ai/code", 8000)
	if got != "0.8.8" {
		t.Fatalf("FetchNpmLatest = %q, want 0.8.8", got)
	}
}

func TestIsAllowedUpdateArgvWindowsExeAndBat(t *testing.T) {
	allowed := [][]string{
		{`C:\Users\Administrator\.local\bin\claude.exe`, "update"},
		{`C:\Users\Administrator\.grok\bin\grok.exe`, "update"},
		{`C:\Users\Administrator\AppData\Local\agy\bin\agy.exe`, "update"},
		{`C:\Users\Administrator\AppData\Local\cursor-agent\cursor-agent.exe`, "update"},
		{`C:\Users\Administrator\AppData\Local\cursor-agent\agent.exe`, "update"},
		{`C:\Program Files\codex\codex.EXE`, "update"},
		{`C:\Users\Administrator\AppData\Roaming\npm\codex.cmd`, "update"},
		{`C:\Program Files\nodejs\npm.cmd`, "install", "-g", "@minimax-ai/code@latest"},
		{`C:\Program Files\nodejs\npm.cmd`, "install", "-g", "@minimax-ai/code@latest", "--prefix", UserPrefix()},
	}
	for _, argv := range allowed {
		if !IsAllowedUpdateArgv(argv) {
			t.Fatalf("expected IsAllowedUpdateArgv(%#v) = true", argv)
		}
	}

	rejected := [][]string{
		{`C:\tmp\evilclaude.exe`, "update"},
		{`C:\Users\Administrator\.grok\bin\grok.exe`, "install"},
		{`C:\Users\Administrator\.local\bin\claude.exe`, "update", "--force"},
		{`C:\Program Files\nodejs\npm.cmd`, "install", "-g", "evil-pkg@latest"},
	}
	for _, argv := range rejected {
		if IsAllowedUpdateArgv(argv) {
			t.Fatalf("expected IsAllowedUpdateArgv(%#v) = false", argv)
		}
	}
}

func TestGuessInstallMethodWindowsNpmShim(t *testing.T) {
	roamingShim := `C:\Users\Administrator\AppData\Roaming\npm\codex.cmd`
	if got := GuessInstallMethod(roamingShim); got != "npm" {
		t.Fatalf("GuessInstallMethod(%q) = %q, want npm", roamingShim, got)
	}

	customPrefix := t.TempDir()
	if err := os.MkdirAll(filepath.Join(customPrefix, "node_modules"), 0o755); err != nil {
		t.Fatal(err)
	}
	customShim := filepath.Join(customPrefix, "mcode.cmd")
	if err := os.WriteFile(customShim, []byte("@echo off\r\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	if got := GuessInstallMethod(customShim); got != "npm" {
		t.Fatalf("GuessInstallMethod(custom shim) = %q, want npm", got)
	}
}

func TestScriptInstallDirPerKindWindows(t *testing.T) {
	localAppData := filepath.Join(`C:\Users`, "alice", "AppData", "Local")
	t.Setenv("LOCALAPPDATA", localAppData)

	if got := scriptInstallDir("cursor", "win32"); got != localAppData+`\cursor-agent` {
		t.Fatalf("scriptInstallDir(cursor, win32) = %q, want %q", got, localAppData+`\cursor-agent`)
	}
	if got := scriptInstallDir("antigravity", "win32"); got != localAppData+`\agy\bin` {
		t.Fatalf("scriptInstallDir(antigravity, win32) = %q, want %q", got, localAppData+`\agy\bin`)
	}
}

func TestWithCliUpdateEnvDefaultsAndRespectsOverrides(t *testing.T) {
	base := util.NewObj(
		"PATH", "/usr/bin",
		"NPM_CONFIG_FETCH_TIMEOUT", "120000",
		"npm_config_audit", "true",
	)
	out := withCliUpdateEnv(base)
	for _, kv := range []struct{ k, want string }{
		{"CI", "true"},
		{"npm_config_fund", "false"},
		{"npm_config_update_notifier", "false"},
		{"npm_config_progress", "false"},
		{"npm_config_foreground_scripts", "true"},
		{"npm_config_loglevel", "http"},
		{"npm_config_fetch_retry_mintimeout", "5000"},
		{"npm_config_fetch_retry_maxtimeout", "15000"},
		{"npm_config_fetch_retries", "2"},
	} {
		if got, ok := envLookupCI(out, kv.k); !ok || got != kv.want {
			t.Fatalf("%s = (%q, %v), want %q", kv.k, got, ok, kv.want)
		}
	}
	if got, _ := envLookupCI(out, "npm_config_fetch_timeout"); got != "120000" {
		t.Fatalf("npm_config_fetch_timeout overrode user setting: %q", got)
	}
	if got, _ := envLookupCI(out, "npm_config_audit"); got != "true" {
		t.Fatalf("npm_config_audit overrode user setting: %q", got)
	}
}
