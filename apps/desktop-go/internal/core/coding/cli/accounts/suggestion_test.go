package accounts

import (
	"context"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"testing"

	"github.com/Cookieboty/nomi-ai/apps/desktop-go/internal/core/coding/cli"
	"github.com/Cookieboty/nomi-ai/apps/desktop-go/internal/jsutil"
)

func TestSuggestionDoesNotResumeOrChangeAccount(t *testing.T) {
	if runtime.GOOS == "windows" {
		t.Skip("requires a POSIX shell stub")
	}
	for _, kind := range []string{"codex", "claude"} {
		t.Run(kind, func(t *testing.T) {
			root := t.TempDir()
			home := t.TempDir()
			dir := filepath.Join(root, "homes", kind, "selected")
			other := filepath.Join(root, "homes", kind, "other")
			store := `{"version":2,"accounts":[{"id":"selected","kind":"` + kind + `","dir":` + util.Stringify(dir) + `,"loggedIn":true},{"id":"other","kind":"` + kind + `","dir":` + util.Stringify(other) + `,"loggedIn":true}],"defaults":{"` + kind + `":"other"}}`
			if err := os.WriteFile(filepath.Join(root, storeFile), []byte(store), 0600); err != nil {
				t.Fatal(err)
			}
			s, err := NewAccountService(ServiceDeps{Root: root, Home: home, Env: util.NewObj("HOME", home), Platform: "linux"})
			if err != nil {
				t.Fatal(err)
			}
			t.Setenv("OPENAI_API_KEY", "test-key")
			t.Setenv("ANTHROPIC_AUTH_TOKEN", "test-key")
			t.Setenv("TEST_EXPECTED_HOME", dir)
			file := filepath.Join(root, kind)
			script := `#!/bin/sh
set -eu
test -z "$(printenv OPENAI_API_KEY || true)"
test -z "$(printenv ANTHROPIC_AUTH_TOKEN || true)"
test "$` + HomeEnv(kind) + `" = "$TEST_EXPECTED_HOME"
case "$PWD" in */nomi-suggest-*) ;; *) exit 5;; esac
case "$*" in *transcript-test*|*resume*) exit 7;; esac
cat | grep -q 'transcript-test'
case "$*" in
  *--ephemeral*--sandbox*read-only*--json*) echo '{"type":"item.completed","item":{"type":"agent_message","text":"Check the fix"}}'
  echo '{"type":"turn.completed"}' ;;
  *--tools*--strict-mcp-config*--no-session-persistence*) echo '{"result":"Check the fix","is_error":false}' ;;
  *) exit 6;;
esac
`
			if err := os.WriteFile(file, []byte(script), 0700); err != nil {
				t.Fatal(err)
			}
			cli.PreferCliBin(kind, file)
			t.Cleanup(func() { cli.PreferCliBin(kind, "") })
			if got := s.SuggestPrompt(context.Background(), SuggestPromptInput{Kind: kind, Source: "official", AccountID: ptr("selected"), User: "transcript-test", Assistant: "Done"}); got != "Check the fix" {
				t.Fatalf("got %q", got)
			}
			if env := s.suggestionEnv(kind, "official", ptr("missing")); env != nil {
				t.Fatal("missing account fell back to default")
			}
			if got := s.SuggestPrompt(context.Background(), SuggestPromptInput{Kind: kind, Source: "thirdParty", User: "transcript-test", Assistant: "Done"}); got != "" {
				t.Fatal("accepted gateway source")
			}
		})
	}
}

func TestSuggestionGatewayMasksAndCleans(t *testing.T) {
	var gotSys, gotUser string
	s, err := NewAccountService(ServiceDeps{
		Root:     t.TempDir(),
		Home:     t.TempDir(),
		Platform: "linux",
		CompleteGateway: func(_ context.Context, _, _ *string, system, userJSON string) (string, error) {
			gotSys, gotUser = system, userJSON
			return "“Run the tests”", nil
		},
	})
	if err != nil {
		t.Fatal(err)
	}
	got := s.SuggestPrompt(context.Background(), SuggestPromptInput{
		Kind:      "api",
		Source:    "gateway",
		User:      "Check sk-abcdefghijklmnopqrstuvwxyz123456",
		Assistant: "Done",
	})
	if got != "Run the tests" {
		t.Fatalf("got %q, want Run the tests", got)
	}
	if gotSys == "" || strings.Contains(gotUser, "sk-abcdefghijklmnopqrstuvwxyz123456") {
		t.Fatalf("expected masked transcript, got %q", gotUser)
	}
}

func TestSuggestionRequiresFinalSuccess(t *testing.T) {
	if suggestionArgs("other") != nil || suggestionResult("claude", `{"result":"oops","is_error":true}`) != "" ||
		suggestionResult("codex", `{"type":"item.completed","item":{"type":"agent_message","text":"partial"}}`) != "" ||
		CleanSuggestion("NONE", "hi", "done") != "" ||
		CleanSuggestion("git push", "hi", "done") != "" ||
		CleanSuggestion("我同意发布", "hi", "done") != "" {
		t.Fatal("accepted invalid result")
	}
	if strings.Contains(strings.Join(suggestionArgs("codex"), " "), "resume") {
		t.Fatal("must not resume")
	}
}
