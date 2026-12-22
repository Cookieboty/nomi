package clisession

import (
	"errors"
	"strings"
	"testing"
	"unicode/utf8"

	util "github.com/Cookieboty/nomi-ai/apps/desktop-go/internal/jsutil"
)

func TestAppendCappedStderr(t *testing.T) {
	if got := AppendCappedStderr("ab", "cd", 0); got != "" {
		t.Fatalf("limit 0 should return empty, got %q", got)
	}
	if got := AppendCappedStderr("ab", "cd", 10); got != "abcd" {
		t.Fatalf("under limit mismatch: %q", got)
	}
	got := AppendCappedStderr("你好世界", "中文截断测试", 10)
	if !strings.HasPrefix(got, "[truncated]\n") {
		t.Fatalf("expected truncated prefix, got %q", got)
	}
	tail := strings.TrimPrefix(got, "[truncated]\n")
	if !utf8.ValidString(tail) {
		t.Fatalf("tail must remain valid utf-8: %q", tail)
	}
	if len(tail) > 10 {
		t.Fatalf("tail exceeds limit: %d > 10", len(tail))
	}
}

func TestBuildChildEnv(t *testing.T) {
	t.Setenv("NOMI_TEST_STRIP", "secret")
	t.Setenv("NOMI_TEST_OVERRIDE", "host")
	launchEnv := util.NewObj("NOMI_TEST_LAUNCH", "from-launch", "NOMI_TEST_OVERRIDE", "from-launch")
	env := BuildChildEnv(ChildEnvOptions{
		StripKeys:   []string{"NOMI_TEST_STRIP"},
		LaunchStrip: []string{"NOMI_TEST_LAUNCH_STRIP"},
		LaunchEnv:   launchEnv,
		ExtraEnv:    map[string]string{"NOMI_TEST_OVERRIDE": "from-extra"},
	})
	kv := map[string]string{}
	for _, e := range env {
		k, v, ok := strings.Cut(e, "=")
		if ok {
			kv[k] = v
		}
	}
	if _, ok := kv["NOMI_TEST_STRIP"]; ok {
		t.Fatal("expected NOMI_TEST_STRIP to be stripped")
	}
	if kv["NOMI_TEST_LAUNCH"] != "from-launch" {
		t.Fatalf("expected launch env value, got %q", kv["NOMI_TEST_LAUNCH"])
	}
	if kv["NOMI_TEST_OVERRIDE"] != "from-extra" {
		t.Fatalf("expected extra env to win over launch/host, got %q", kv["NOMI_TEST_OVERRIDE"])
	}
}

func TestBuildAcpArgs(t *testing.T) {
	if got := BuildAcpArgs("ext.custom", nil, nil); len(got) != 1 || got[0] != "acp" {
		t.Fatalf("ext default args mismatch: %v", got)
	}
	if got := BuildAcpArgs("ext.custom", nil, []string{"--acp", "--verbose"}); len(got) != 2 || got[0] != "--acp" {
		t.Fatalf("ext explicit args mismatch: %v", got)
	}
	if got := BuildAcpArgs("gemini", nil, []string{"--extra"}); len(got) == 0 || got[len(got)-1] != "--extra" {
		t.Fatalf("builtin extra args missing: %v", got)
	}
}

func TestIsAcpAuthRequiredError(t *testing.T) {
	if IsAcpAuthRequiredError(nil) {
		t.Fatal("nil error must be false")
	}
	for _, msg := range []string{"Authentication required", "ERR auth_required", "Please run kimi login"} {
		if !IsAcpAuthRequiredError(errors.New(msg)) {
			t.Fatalf("expected auth required for %q", msg)
		}
	}
	if IsAcpAuthRequiredError(errors.New("network timeout")) {
		t.Fatal("unrelated error must be false")
	}
}
