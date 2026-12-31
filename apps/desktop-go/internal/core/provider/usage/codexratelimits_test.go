package usage

import (
	"fmt"
	"os"
	"path/filepath"
	"reflect"
	"strings"
	"testing"

	"github.com/Cookieboty/nomi-ai/apps/desktop-go/internal/jsutil"
	"github.com/Cookieboty/nomi-ai/apps/desktop-go/internal/nodeproc"
)

func TestRunLimitedStderrHelperProcess(t *testing.T) {
	if os.Getenv("NOMI_TEST_RUN_LIMITED") != "stderr-both" {
		return
	}
	fmt.Fprint(os.Stdout, "out-line")
	fmt.Fprint(os.Stderr, "err-line")
	os.Exit(0)
}

func TestRunLimitedCapturesStderrSeparately(t *testing.T) {
	exe, err := os.Executable()
	if err != nil {
		t.Fatal(err)
	}
	env := ProcessEnv()
	env.Set("NOMI_TEST_RUN_LIMITED", "stderr-both")
	res, err := RunLimited(exe, []string{"-test.run=^TestRunLimitedStderrHelperProcess$"}, RunOptions{
		Env:           env,
		TimeoutMs:     5000,
		MaxBytes:      StdoutLimit,
		CaptureStderr: true,
	})
	if err != nil {
		t.Fatalf("RunLimited failed: %v", err)
	}
	if res.Stdout != "out-line" {
		t.Fatalf("Stdout = %q, want out-line", res.Stdout)
	}
	if res.Stderr != "err-line" {
		t.Fatalf("Stderr = %q, want err-line", res.Stderr)
	}
}

func TestCodexRateLimitReaderUnwrapsWindowsCmdShimWithQuotedConfig(t *testing.T) {
	dir := t.TempDir()
	scriptPath := filepath.Join(dir, "node_modules", "@openai", "codex", "bin", "codex.js")
	if err := os.MkdirAll(filepath.Dir(scriptPath), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(scriptPath, []byte("// mock codex"), 0o644); err != nil {
		t.Fatal(err)
	}
	cmdPath := filepath.Join(dir, "codex.cmd")
	cmdBody := "@ECHO off\r\n\"node\" \"%~dp0\\node_modules\\@openai\\codex\\bin\\codex.js\" %*\r\n"
	if err := os.WriteFile(cmdPath, []byte(cmdBody), 0o644); err != nil {
		t.Fatal(err)
	}

	var seenFile string
	var seenArgs []string
	var seenVerbatim bool
	extra := []string{"-c", `cli_auth_credentials_store="file"`}
	reader := NewCodexRateLimitReader(CodexRPCDeps{
		Platform:   "win32",
		ResolveBin: func() (string, bool) { return cmdPath, true },
		Env:        func() *util.Obj { return util.NewObj() },
		ExtraArgs: func() []string { return extra },
		SpawnFn: func(file string, args []string, o nodeproc.Options) *nodeproc.Child {
			seenFile = file
			seenArgs = append([]string(nil), args...)
			seenVerbatim = o.Verbatim
			return nil
		},
	})
	_, _ = reader.fetch()
	if seenFile == "" || strings.EqualFold(filepath.Base(seenFile), "cmd.exe") {
		t.Fatalf("seenFile = %q, expected unwrapped node binary", seenFile)
	}
	if seenVerbatim {
		t.Fatal("unwrapped node script must not use cmd.exe Verbatim launch")
	}
	wantPrefix := append([]string{scriptPath}, extra...)
	if len(seenArgs) < len(wantPrefix) || !reflect.DeepEqual(seenArgs[:len(wantPrefix)], wantPrefix) {
		t.Fatalf("args = %v, want prefix %v", seenArgs, wantPrefix)
	}
	hasOpenAIProvider := false
	for i := 0; i+1 < len(seenArgs); i++ {
		if seenArgs[i] == "-c" && seenArgs[i+1] == `model_provider="openai"` {
			hasOpenAIProvider = true
			break
		}
	}
	if !hasOpenAIProvider {
		t.Fatalf("args = %v, want -c model_provider=\"openai\" for app-server quota probe", seenArgs)
	}
}
