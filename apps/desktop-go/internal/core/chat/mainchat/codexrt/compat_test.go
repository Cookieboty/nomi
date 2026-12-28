package codexrt

import (
	"os"
	"path/filepath"
	"slices"
	"testing"
	"time"
)

func TestAppendCodexWindowsCompatibilityArgsForOS(t *testing.T) {
	base := []string{"-c", "analytics.enabled=false"}

	for _, goos := range []string{"linux", "darwin"} {
		args, applied := appendCodexWindowsCompatibilityArgsForOS(goos, slices.Clone(base), nil)
		if !slices.Equal(args, base) || len(applied) != 0 {
			t.Fatalf("goos=%s: args=%q applied=%q, want %q / nil", goos, args, applied, base)
		}
	}

	args, applied := appendCodexWindowsCompatibilityArgsForOS("windows", slices.Clone(base), nil)
	wantArgs := []string{
		"-c", "analytics.enabled=false",
		"-c", "windows.sandbox_private_desktop=false",
		"-c", "features.unified_exec=false",
	}
	wantApplied := []string{"windows.sandbox_private_desktop", "features.unified_exec"}
	if !slices.Equal(args, wantArgs) || !slices.Equal(applied, wantApplied) {
		t.Fatalf("windows all: args=%q applied=%q, want %q / %q", args, applied, wantArgs, wantApplied)
	}

	args, applied = appendCodexWindowsCompatibilityArgsForOS("windows", slices.Clone(base), map[string]bool{
		"windows.sandbox_private_desktop": true,
	})
	wantArgs = []string{"-c", "analytics.enabled=false", "-c", "features.unified_exec=false"}
	wantApplied = []string{"features.unified_exec"}
	if !slices.Equal(args, wantArgs) || !slices.Equal(applied, wantApplied) {
		t.Fatalf("windows skip private desktop: args=%q applied=%q, want %q / %q", args, applied, wantArgs, wantApplied)
	}

	args, applied = appendCodexWindowsCompatibilityArgsForOS("windows", slices.Clone(base), map[string]bool{
		"windows.sandbox_private_desktop": true,
		"features.unified_exec":           true,
	})
	if !slices.Equal(args, base) || len(applied) != 0 {
		t.Fatalf("windows skip all: args=%q applied=%q, want %q / empty", args, applied, base)
	}
}

func TestRejectedOptionalCompatKeys(t *testing.T) {
	allApplied := []string{"windows.sandbox_private_desktop", "features.unified_exec"}
	cases := []struct {
		name    string
		stderr  string
		applied []string
		want    []string
	}{
		{
			name:    "codex_0_180_exact_error",
			stderr:  "Error: unknown configuration field `windows.sandbox_private_desktop` for -c/--config. Use a dedicated flag or set the key in config.toml.",
			applied: allApplied,
			want:    []string{"windows.sandbox_private_desktop"},
		},
		{
			name:    "ansi_wrapped_error",
			stderr:  "\x1b[31mError:\x1b[0m unknown configuration field `windows.sandbox_private_desktop` for -c/--config.",
			applied: allApplied,
			want:    []string{"windows.sandbox_private_desktop"},
		},
		{
			name:    "bare_feature_error",
			stderr:  "Error: unknown feature `unified_exec`",
			applied: []string{"features.unified_exec"},
			want:    []string{"features.unified_exec"},
		},
		{
			name:    "benign_ignoring_warning",
			stderr:  "Codex is ignoring 1 unrecognized configuration setting: windows.sandbox_private_desktop",
			applied: allApplied,
			want:    nil,
		},
		{
			name:    "required_config_key_not_matched",
			stderr:  "Error: unknown configuration field `sandbox_mode` for -c/--config.",
			applied: allApplied,
			want:    nil,
		},
		{
			name:    "partial_token_mismatch",
			stderr:  "Error: unknown configuration field `windows.sandbox_private_desktop_v2` for -c/--config.",
			applied: allApplied,
			want:    nil,
		},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			got := rejectedOptionalCompatKeys(tc.stderr, tc.applied)
			if !slices.Equal(got, tc.want) {
				t.Fatalf("got %q, want %q", got, tc.want)
			}
		})
	}
}

func TestCompatRejectionCacheInvalidatesOnBinaryChange(t *testing.T) {
	t.Cleanup(clearCompatRejectionCache)
	clearCompatRejectionCache()

	bin := filepath.Join(t.TempDir(), "fake-codex")
	if err := os.WriteFile(bin, []byte("v1"), 0o700); err != nil {
		t.Fatal(err)
	}
	id1, ok := binaryIdentityFor(bin)
	if !ok {
		t.Fatal("expected binaryIdentityFor ok for temp binary")
	}
	rememberRejectedCompatKeys(id1, true, []string{"windows.sandbox_private_desktop"})
	got := rejectedCompatKeys(id1, true)
	if !got["windows.sandbox_private_desktop"] {
		t.Fatalf("expected cached rejection, got %v", got)
	}

	if err := os.WriteFile(bin, []byte("v2-different-size"), 0o700); err != nil {
		t.Fatal(err)
	}
	future := time.Now().Add(2 * time.Second)
	_ = os.Chtimes(bin, future, future)

	id2, ok := binaryIdentityFor(bin)
	if !ok {
		t.Fatal("expected binaryIdentityFor ok after overwrite")
	}
	if id1 == id2 {
		t.Fatalf("expected binary identity to change after upgrade/downgrade: %+v", id2)
	}
	if got2 := rejectedCompatKeys(id2, true); len(got2) != 0 {
		t.Fatalf("expected cache miss for changed binary, got %v", got2)
	}
}
