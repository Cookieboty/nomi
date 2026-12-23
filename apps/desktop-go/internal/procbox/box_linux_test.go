//go:build linux

package procbox

import (
	"errors"
	"os"
	"os/exec"
	"path/filepath"
	"syscall"
	"testing"
)

func TestCanWrapLinuxExec(t *testing.T) {
	dir := t.TempDir()

	writeFile := func(name string, data []byte, mode os.FileMode) string {
		t.Helper()
		p := filepath.Join(dir, name)
		if err := os.WriteFile(p, data, mode); err != nil {
			t.Fatal(err)
		}
		return p
	}

	elf := writeFile("elf", []byte{0x7f, 'E', 'L', 'F', 0, 0}, 0o755)
	shebang := writeFile("sh", []byte("#!/bin/sh\nexit 0\n"), 0o755)
	zeroed := writeFile("broken", make([]byte, 1024), 0o755)
	noExec := writeFile("noexec", []byte("#!/bin/sh\nexit 0\n"), 0o644)
	missing := filepath.Join(dir, "missing")

	cases := []struct {
		name string
		path string
		want bool
	}{
		{"elf", elf, true},
		{"shebang", shebang, true},
		{"zeroed", zeroed, false},
		{"no_exec", noExec, false},
		{"missing", missing, false},
	}
	for _, tc := range cases {
		cmd := exec.Command(tc.path)
		if got := canWrapLinuxExec(cmd); got != tc.want {
			t.Errorf("%s: canWrapLinuxExec(%s) = %v, want %v", tc.name, tc.path, got, tc.want)
		}
	}

	box := New(Config{Profile: ProfileCLI, JobMemoryBytes: 512 << 20})
	err := box.Start(exec.Command(zeroed))
	if !errors.Is(err, syscall.ENOEXEC) {
		t.Fatalf("Start(zeroed) err = %v, want ENOEXEC", err)
	}
}
