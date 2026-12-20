package cli

import (
	"os"
	"path/filepath"
	"testing"
)

func touchBin(t *testing.T, path string) string {
	t.Helper()
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(path, []byte("bin"), 0o644); err != nil {
		t.Fatal(err)
	}
	return path
}

func TestUnwrapWindowsCodexBin(t *testing.T) {
	t.Run("nested npm layout amd64", func(t *testing.T) {
		root := t.TempDir()
		shim := touchBin(t, filepath.Join(root, "codex.cmd"))
		want := touchBin(t, filepath.Join(root, "node_modules", "@openai", "codex", "node_modules", "@openai", "codex-win32-x64", "vendor", "x86_64-pc-windows-msvc", "bin", "codex.exe"))
		if got := UnwrapWindowsCodexBin(shim, "amd64"); got != want {
			t.Fatalf("got %q, want %q", got, want)
		}
	})

	t.Run("hoisted npm layout arm64", func(t *testing.T) {
		root := t.TempDir()
		shim := touchBin(t, filepath.Join(root, "codex.bat"))
		want := touchBin(t, filepath.Join(root, "node_modules", "@openai", "codex-win32-arm64", "vendor", "aarch64-pc-windows-msvc", "bin", "codex.exe"))
		if got := UnwrapWindowsCodexBin(shim, "arm64"); got != want {
			t.Fatalf("got %q, want %q", got, want)
		}
	})

	t.Run("fallback when native binary missing", func(t *testing.T) {
		root := t.TempDir()
		shim := touchBin(t, filepath.Join(root, "codex.cmd"))
		if got := UnwrapWindowsCodexBin(shim, "amd64"); got != shim {
			t.Fatalf("got %q, want fallback shim %q", got, shim)
		}
	})

	t.Run("passthrough non-shim paths and unknown arch", func(t *testing.T) {
		for _, p := range []string{`C:\bin\codex.exe`, "/usr/local/bin/codex", ""} {
			if got := UnwrapWindowsCodexBin(p, "amd64"); got != p {
				t.Fatalf("got %q, want passthrough %q", got, p)
			}
		}
		shim := `C:\npm\codex.cmd`
		if got := UnwrapWindowsCodexBin(shim, "386"); got != shim {
			t.Fatalf("got %q, want passthrough %q", got, shim)
		}
	})
}
