package cli

import (
	"slices"
	"testing"

	"github.com/Cookieboty/nomi-ai/apps/desktop-go/internal/cliplugins/builtin"
)

func TestAutoModeUsesEachCliEffectiveAndNativeMode(t *testing.T) {
	tests := []struct {
		backend   string
		effective string
		native    string
	}{
		{backend: "claude", effective: "auto", native: "auto"},
		{backend: "grok", effective: "auto", native: "auto"},
		{backend: "gemini", effective: "acceptEdits", native: "autoEdit"},
		{backend: "dsh", effective: "acceptEdits"},
		{backend: "kimi", effective: "auto", native: "yolo"},
		{backend: "minimax", effective: "plan", native: "plan"},
		{backend: "antigravity", effective: "auto", native: "auto"},
		{backend: "cursor", effective: "auto", native: "agent"},
	}

	for _, tc := range tests {
		t.Run(tc.backend, func(t *testing.T) {
			got, degraded := EffectiveMode(tc.backend, "auto")
			if got != tc.effective {
				t.Fatalf("EffectiveMode(%q, auto) = %q, want %q", tc.backend, got, tc.effective)
			}
			if degraded != (tc.effective != "auto") {
				t.Fatalf("EffectiveMode(%q, auto) degraded = %v, want %v", tc.backend, degraded, tc.effective != "auto")
			}

			switch tc.backend {
			case "dsh":
				launch := PermissionLaunchFor(tc.backend, got, nil)
				if gotEnv := launch.Env.Get("DSH_PERMISSION_MODE"); gotEnv != "workspace-write" {
					t.Fatalf("dsh auto env = %q, want workspace-write", gotEnv)
				}
			default:
				native, ok := ModeIDFor(tc.backend, got)
				if !ok {
					t.Fatalf("%s has no native mode mapping", tc.backend)
				}
				if native != tc.native {
					t.Fatalf("%s auto native mode = %q, want %q", tc.backend, native, tc.native)
				}
			}
		})
	}
}

func TestCodexAutoModeUsesAutoReviewPolicy(t *testing.T) {
	launch := PermissionLaunchFor("codex", "auto", nil)
	want := []string{
		`-c`, `sandbox_mode="workspace-write"`,
		`-c`, `sandbox_workspace_write.network_access=true`,
		`-c`, `approval_policy="on-request"`,
		`-c`, `approvals_reviewer="auto_review"`,
	}
	if !slices.Equal(launch.Args, want) {
		t.Fatalf("codex auto launch args = %#v, want %#v", launch.Args, want)
	}
}

func TestAllBuiltinPermissionPluginsExposeAutoMapping(t *testing.T) {
	for _, backend := range builtin.Ordered {
		if backend == "dsh" || backend == "codex" {
			continue
		}
		p := builtin.Impl(backend).Permissions
		if p == nil {
			t.Fatalf("%s has no permission capability", backend)
		}
		mode, _ := EffectiveMode(backend, "auto")
		if p.ModeID(mode) == "" {
			t.Fatalf("%s effective auto mode %q has no native mapping", backend, mode)
		}
	}
}
