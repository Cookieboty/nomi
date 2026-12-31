package accounts

import (
	"bufio"
	"fmt"
	"os"
	"path/filepath"
	"reflect"
	"strings"
	"testing"

	"github.com/Cookieboty/nomi-ai/apps/desktop-go/internal/jsutil"
	"github.com/Cookieboty/nomi-ai/apps/desktop-go/internal/nodeproc"
)

func TestReadCodexAccountHelperProcess(t *testing.T) {
	if os.Getenv("NOMI_TEST_CODEX_APP_SERVER") != "1" {
		return
	}
	sc := bufio.NewScanner(os.Stdin)
	for sc.Scan() {
		line := strings.TrimSpace(sc.Text())
		if line == "" {
			continue
		}
		v, err := util.ParseString(line)
		if err != nil {
			continue
		}
		o, ok := v.(*util.Obj)
		if !ok || o == nil {
			continue
		}
		id := o.Get("id")
		switch o.Get("method") {
		case "initialize":
			fmt.Println(util.Stringify(util.NewObj("id", id, "result", util.NewObj("userAgent", "test"))))
		case "account/read":
			fmt.Println(util.Stringify(util.NewObj("id", id, "result", util.NewObj(
				"account", util.NewObj("type", "chatgpt", "email", "dev@example.com", "planType", "pro", "name", "Dev User"),
			))))
		case "account/rateLimits/read":
			fmt.Println(util.Stringify(util.NewObj("id", id, "result", util.NewObj("accountId", "acct-123"))))
		}
	}
	os.Exit(0)
}

func TestReadCodexAccountUnwrapsWindowsCmdShimWithQuotedConfig(t *testing.T) {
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
	exe, err := os.Executable()
	if err != nil {
		t.Fatal(err)
	}

	var seenFile string
	var seenArgs []string
	var seenVerbatim bool
	extra := OfficialAccountArgs("codex", &dir)
	info := ReadCodexAccount(util.NewObj("PATH", dir), extra, true, CodexAccountDeps{
		Platform:   "win32",
		ResolveBin: func() (string, error) { return cmdPath, nil },
		SpawnFn: func(file string, args []string, o nodeproc.Options) *nodeproc.Child {
			seenFile = file
			seenArgs = append([]string(nil), args...)
			seenVerbatim = o.Verbatim
			env := append(append([]string(nil), o.Env...), "NOMI_TEST_CODEX_APP_SERVER=1")
			return nodeproc.Spawn(exe, []string{"-test.run=^TestReadCodexAccountHelperProcess$"}, nodeproc.Options{
				Cwd:          o.Cwd,
				Env:          env,
				RawCallbacks: o.RawCallbacks,
				Setup:        o.Setup,
			})
		},
	})
	if info == nil || !info.LoggedIn {
		t.Fatalf("ReadCodexAccount = %+v, want logged-in account", info)
	}
	if info.Email != "dev@example.com" || info.Name != "Dev User" || info.Plan != "pro" || info.AccountID != "acct-123" {
		t.Fatalf("unexpected CodexAccountInfo: %+v", info)
	}
	if seenVerbatim {
		t.Fatal("unwrapped node script must not use cmd.exe Verbatim launch")
	}
	if strings.EqualFold(filepath.Base(seenFile), "cmd.exe") {
		t.Fatalf("file = %q, must unwrap .cmd shim instead of running cmd.exe", seenFile)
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
		t.Fatalf("args = %v, want -c model_provider=\"openai\" for app-server probe", seenArgs)
	}
}

func TestMapCodexAccountRequiresOpenaiAuthFalseReturnsNil(t *testing.T) {
	if got := MapCodexAccount(util.NewObj("account", nil, "requiresOpenaiAuth", false)); got != nil {
		t.Fatalf("MapCodexAccount({account:null, requiresOpenaiAuth:false}) = %+v, want nil", got)
	}
	if got := MapCodexAccount(util.NewObj("account", nil, "requiresOpenaiAuth", true)); got == nil || got.LoggedIn {
		t.Fatalf("MapCodexAccount({account:null, requiresOpenaiAuth:true}) = %+v, want LoggedIn=false", got)
	}
	if got := MapCodexAccount(util.NewObj("account", nil)); got == nil || got.LoggedIn {
		t.Fatalf("MapCodexAccount({account:null}) = %+v, want LoggedIn=false", got)
	}
}

func TestReadIdentityCodexFallbackWhenRequiresOpenaiAuthFalse(t *testing.T) {
	acctDir := t.TempDir()
	calledStatus := false
	got := ReadIdentity("codex", &acctDir, IdentityDeps{
		Env: util.NewObj(),
		CodexAccount: func(*util.Obj, []string, bool) (*CodexAccountInfo, error) {
			return MapCodexAccount(util.NewObj("account", nil, "requiresOpenaiAuth", false)), nil
		},
		Run: func(kind string, args []string, env *util.Obj) *RunStatusResult {
			calledStatus = true
			return &RunStatusResult{Stderr: "Logged in using ChatGPT\n"}
		},
	})
	if !calledStatus {
		t.Fatal("expected fallback to codex login status when requiresOpenaiAuth is false")
	}
	if got.Get("loggedIn") != true {
		t.Fatalf("loggedIn = %v, want true", got.Get("loggedIn"))
	}
}

func TestReadIdentityCodexFallbackUsesAccountArgsAndStderr(t *testing.T) {
	acctDir := t.TempDir()
	var gotArgs []string
	got := ReadIdentity("codex", &acctDir, IdentityDeps{
		Env: util.NewObj(),
		CodexAccount: func(*util.Obj, []string, bool) (*CodexAccountInfo, error) {
			return nil, nil
		},
		Run: func(kind string, args []string, env *util.Obj) *RunStatusResult {
			gotArgs = append([]string(nil), args...)
			return &RunStatusResult{
				Stdout: "",
				Stderr: "WARNING: helper dir\nLogged in using ChatGPT\n",
			}
		},
	})
	wantArgs := []string{"-c", `cli_auth_credentials_store="file"`, "login", "status"}
	if !reflect.DeepEqual(gotArgs, wantArgs) {
		t.Fatalf("codex status args = %v, want %v", gotArgs, wantArgs)
	}
	if got.Get("loggedIn") != true {
		t.Fatalf("loggedIn = %v, want true when Logged in is on stderr", got.Get("loggedIn"))
	}

	var defaultArgs []string
	notLoggedIn := ReadIdentity("codex", nil, IdentityDeps{
		Env: util.NewObj(),
		CodexAccount: func(*util.Obj, []string, bool) (*CodexAccountInfo, error) {
			return nil, nil
		},
		Run: func(kind string, args []string, env *util.Obj) *RunStatusResult {
			defaultArgs = append([]string(nil), args...)
			return &RunStatusResult{Stderr: "Not logged in\n"}
		},
	})
	if !reflect.DeepEqual(defaultArgs, []string{"login", "status"}) {
		t.Fatalf("default codex status args = %v, want [login status]", defaultArgs)
	}
	if notLoggedIn.Get("loggedIn") != false {
		t.Fatalf("loggedIn = %v, want false for Not logged in", notLoggedIn.Get("loggedIn"))
	}
}
