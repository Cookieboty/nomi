package diagnostics

import (
	"os"
	"path/filepath"
	"testing"
)

func newSvc(t *testing.T, dir string, levels *[]bool) *Service {
	t.Helper()
	f := false
	return New(Deps{UserData: dir, Dev: &f, SetLevel: func(d bool) { *levels = append(*levels, d) }})
}

// 没有 diagnostics.json：诊断默认关闭（除非设置 NOMI_DIAG=1），保持 INFO；用户主动打开后才转 DEBUG
func TestDefaultOffUntilExplicitOrEnv(t *testing.T) {
	t.Setenv("NODE_ENV", "")
	t.Setenv("NOMI_DIAG", "")
	t.Setenv("NOMI_DIAG_BODY", "")
	dir := t.TempDir()
	var levels []bool
	s := newSvc(t, dir, &levels)
	if s.Enabled() || s.BodyTrace() {
		t.Fatal("expected diagnostics off by default without NOMI_DIAG=1")
	}
	if levels[len(levels)-1] {
		t.Fatal("default-off must not switch the logger to DEBUG")
	}
	t.Setenv("NOMI_DIAG", "1")
	sEnv := newSvc(t, dir, &levels)
	if !sEnv.Enabled() || !sEnv.BodyTrace() {
		t.Fatal("expected diagnostics on when NOMI_DIAG=1")
	}
	if levels[len(levels)-1] {
		t.Fatal("NOMI_DIAG=1 without explicit file must not switch logger to DEBUG")
	}
	s.Set(true) // 用户主动打开 = 写入文件并转 DEBUG
	if !levels[len(levels)-1] {
		t.Fatal("explicit opt-in should enable DEBUG")
	}
	if _, err := os.Stat(filepath.Join(dir, "diagnostics.json")); err != nil {
		t.Fatal("explicit opt-in should be persisted")
	}
	levels = nil
	s2 := newSvc(t, dir, &levels)
	if !levels[len(levels)-1] {
		t.Fatal("persisted opt-in should keep DEBUG after restart")
	}
	s2.Set(false)
	if s2.Enabled() || levels[len(levels)-1] {
		t.Fatal("turning off should disable diagnostics and DEBUG")
	}
}
