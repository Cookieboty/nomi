package extagents

import (
	"context"
	"errors"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
)

func TestDriverCRUDLoopbackGuardAndEnvScrub(t *testing.T) {
	t.Setenv("OPENAI_API_KEY", "sk-secret-must-not-leak")
	t.Setenv("NORMAL_PUBLIC_VAR", "keep-me")

	dir := t.TempDir()
	svc := New(dir, nil)

	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Header.Get("X-Plugin-Test") != "yes" {
			w.WriteHeader(http.StatusUnauthorized)
			return
		}
		w.WriteHeader(http.StatusOK)
	}))
	defer srv.Close()

	// HTTP driver with AllowLoopback=false must be blocked on probe.
	blocked, err := svc.Save(ExternalAgentDriver{
		ID:            "local-blocked",
		Name:          "Local Blocked",
		Enabled:       true,
		Protocol:      ProtocolHTTPOpenAI,
		Endpoint:      srv.URL,
		AllowLoopback: false,
	})
	if err != nil {
		t.Fatalf("Save failed: %v", err)
	}
	probeBlocked := svc.Probe(context.Background(), blocked.ID)
	if probeBlocked.Available || !strings.Contains(probeBlocked.Error, ErrLoopbackBlocked.Error()) {
		t.Fatalf("expected loopback block, got %+v", probeBlocked)
	}

	// HTTP driver with AllowLoopback=true succeeds.
	allowed, err := svc.Save(ExternalAgentDriver{
		ID:            "local-allowed",
		Name:          "Local Allowed",
		Enabled:       true,
		Protocol:      ProtocolHTTPOpenAI,
		Endpoint:      srv.URL,
		Headers:       map[string]string{"X-Plugin-Test": "yes"},
		AllowLoopback: true,
	})
	if err != nil {
		t.Fatalf("Save allowed failed: %v", err)
	}
	probeOK := svc.Probe(context.Background(), allowed.ID)
	if !probeOK.Available || probeOK.HTTPStatus != http.StatusOK {
		t.Fatalf("expected available loopback endpoint, got %+v", probeOK)
	}

	// CLI launch spec safely injects arguments and scrubs secret env vars.
	cliDriver, err := svc.Save(ExternalAgentDriver{
		ID:       "echo-cli",
		Name:     "Echo CLI",
		Enabled:  true,
		Protocol: ProtocolExec,
		Command:  "go",
		Args:     []string{"run", "--prompt", "{{prompt}}", "--cwd", "{{cwd}}"},
		Env:      map[string]string{"CUSTOM_DRIVER_MODE": "sandbox"},
	})
	if err != nil {
		t.Fatalf("Save CLI driver failed: %v", err)
	}
	spec, err := svc.BuildLaunchSpec(cliDriver.ID, "hello $(whoami)", `d:\repo`)
	if err != nil {
		t.Fatalf("BuildLaunchSpec failed: %v", err)
	}
	if len(spec.Args) != 5 || spec.Args[2] != "hello $(whoami)" || spec.Args[4] != `d:\repo` {
		t.Fatalf("unexpected expanded args: %+v", spec.Args)
	}
	envJoined := strings.Join(spec.Env, "\n")
	if strings.Contains(envJoined, "OPENAI_API_KEY") {
		t.Fatal("secret env var leaked into LaunchSpec.Env")
	}
	if !strings.Contains(envJoined, "CUSTOM_DRIVER_MODE=sandbox") {
		t.Fatal("driver env override missing from LaunchSpec.Env")
	}

	// Plugin-managed driver cannot be deleted directly.
	svc.SetPluginDrivers([]ExternalAgentDriver{
		{
			ID:       "plugin-acp",
			Name:     "Plugin ACP",
			Source:   "plugin:acme.acp",
			Enabled:  true,
			Protocol: ProtocolACP,
			Command:  "acme-acp",
		},
	})
	if err := svc.Delete("plugin-acp"); !errors.Is(err, ErrPluginManaged) {
		t.Fatalf("expected ErrPluginManaged, got %v", err)
	}

	// Reload from disk.
	reloaded := New(dir, nil)
	if _, ok := reloaded.Get("local-allowed"); !ok {
		t.Fatal("expected persisted local-allowed driver after reload")
	}
}
