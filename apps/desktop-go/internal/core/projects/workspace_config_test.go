package projects

import (
	"errors"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strings"
	"testing"
)

func TestProjectColorPersistenceAndNoTabRestart(t *testing.T) {
	s, dir, _ := newStore(t)
	app := mk(t, dir, "app")
	v, err := s.CreateWithColor("MyApp", app, nil, "purple")
	if err != nil {
		t.Fatal(err)
	}
	if v.Color != "purple" {
		t.Fatalf("color = %q, want purple", v.Color)
	}

	tabRestarts := 0
	s.OnChange(func(string) { tabRestarts++ })
	nextColor := "teal"
	v, err = s.UpdateWithColor(v.ID, nil, nil, nil, false, &nextColor)
	if err != nil {
		t.Fatal(err)
	}
	if v.Color != "teal" || tabRestarts != 0 {
		t.Fatalf("update color: color=%q restarts=%d", v.Color, tabRestarts)
	}

	// 无效颜色忽略，"" 清除颜色
	invalid := "neon-pink"
	v, err = s.UpdateWithColor(v.ID, nil, nil, nil, false, &invalid)
	if err != nil || v.Color != "teal" {
		t.Fatalf("invalid color should be ignored, got %q err=%v", v.Color, err)
	}
	clear := ""
	v, err = s.UpdateWithColor(v.ID, nil, nil, nil, false, &clear)
	if err != nil || v.Color != "" {
		t.Fatalf("clear color failed, got %q err=%v", v.Color, err)
	}
}

func TestProjectRulesLifecycleAndPathSafety(t *testing.T) {
	s, dir, _ := newStore(t)
	app := mk(t, dir, "app")
	v, err := s.Create("app", app, nil)
	if err != nil {
		t.Fatal(err)
	}

	rules, err := s.ListRules(v.ID)
	if err != nil {
		t.Fatal(err)
	}
	if len(rules) != 3 || rules[0].Path != "AGENTS.md" || rules[0].Exists {
		t.Fatalf("initial rules = %+v", rules)
	}

	if err := s.WriteRule(v.ID, "AGENTS.md", "# Project Rules\nUse Go."); err != nil {
		t.Fatal(err)
	}
	got, err := s.ReadRule(v.ID, "AGENTS.md")
	if err != nil || !got.Exists || !strings.Contains(got.Content, "Use Go.") {
		t.Fatalf("ReadRule = %+v, err=%v", got, err)
	}

	// 非白名单 / 逃逸路径必须拒绝
	if err := s.WriteRule(v.ID, "../secret.txt", "bad"); err == nil {
		t.Fatal("expected error for non-allowlisted traversal path")
	}
	if _, err := s.ReadRule(v.ID, ".env"); err == nil {
		t.Fatal("expected error for .env")
	}

	if err := s.DeleteRule(v.ID, "AGENTS.md"); err != nil {
		t.Fatal(err)
	}
	got, err = s.ReadRule(v.ID, "AGENTS.md")
	if err != nil || got.Exists {
		t.Fatalf("expected AGENTS.md deleted, got %+v err=%v", got, err)
	}
}

func TestProjectSkillsLifecycleAndRename(t *testing.T) {
	s, dir, _ := newStore(t)
	app := mk(t, dir, "app")
	v, err := s.Create("app", app, nil)
	if err != nil {
		t.Fatal(err)
	}

	meta, err := s.SaveSkill(v.ID, ".agents/skills", SkillMeta{
		Name:        "deploy-check",
		Description: "Verify deployment readiness",
		Version:     "1.0.0",
	}, "Run smoke tests.", "")
	if err != nil {
		t.Fatal(err)
	}
	if meta.Name != "deploy-check" {
		t.Fatalf("saved meta = %+v", meta)
	}

	list, err := s.ListSkills(v.ID)
	if err != nil || len(list) != 1 || list[0].ScopeDir != ".agents/skills" || list[0].Name != "deploy-check" {
		t.Fatalf("ListSkills = %+v err=%v", list, err)
	}

	doc, err := s.ReadSkill(v.ID, ".agents/skills", "deploy-check")
	if err != nil || doc.Body != "Run smoke tests." || doc.Meta.Version != "1.0.0" {
		t.Fatalf("ReadSkill = %+v err=%v", doc, err)
	}

	// 改名保存
	if _, err := s.SaveSkill(v.ID, ".agents/skills", SkillMeta{
		Name:        "release-check",
		Description: "Verify release",
	}, "Updated body.", "deploy-check"); err != nil {
		t.Fatal(err)
	}
	if _, err := os.Stat(filepath.Join(app, ".agents", "skills", "deploy-check")); !os.IsNotExist(err) {
		t.Fatal("old skill dir should be renamed away")
	}

	// 禁止非法作用域 / 非法名字
	if _, err := s.SaveSkill(v.ID, ".ssh", SkillMeta{Name: "x", Description: "d"}, "b", ""); err == nil {
		t.Fatal("invalid scopeDir should fail")
	}
	if _, err := s.SaveSkill(v.ID, ".agents/skills", SkillMeta{Name: "../bad", Description: "d"}, "b", ""); err == nil {
		t.Fatal("invalid skill name should fail")
	}

	if err := s.DeleteSkill(v.ID, ".agents/skills", "release-check"); err != nil {
		t.Fatal(err)
	}
	list, err = s.ListSkills(v.ID)
	if err != nil || len(list) != 0 {
		t.Fatalf("expected 0 skills after delete, got %+v err=%v", list, err)
	}
}

func TestProjectSkillCreateRejectsDuplicateWithoutOverwrite(t *testing.T) {
	s, dir, _ := newStore(t)
	app := mk(t, dir, "app")
	v, err := s.Create("app", app, nil)
	if err != nil {
		t.Fatal(err)
	}

	if _, err := s.SaveSkill(v.ID, ".agents/skills", SkillMeta{
		Name:        "dup-skill",
		Description: "first desc",
	}, "first body", ""); err != nil {
		t.Fatal(err)
	}

	if _, err := s.SaveSkill(v.ID, ".agents/skills", SkillMeta{
		Name:        "dup-skill",
		Description: "second desc",
	}, "second body", ""); !errors.Is(err, ErrSkillExists) {
		t.Fatalf("duplicate create err = %v, want ErrSkillExists", err)
	}

	doc, err := s.ReadSkill(v.ID, ".agents/skills", "dup-skill")
	if err != nil {
		t.Fatal(err)
	}
	if doc.Meta.Description != "first desc" || doc.Body != "first body" {
		t.Fatalf("existing skill was overwritten: %+v", doc)
	}
}

func TestProjectSkillRenameValidationAndRollback(t *testing.T) {
	s, dir, _ := newStore(t)
	app := mk(t, dir, "app")
	v, err := s.Create("app", app, nil)
	if err != nil {
		t.Fatal(err)
	}

	if _, err := s.SaveSkill(v.ID, ".agents/skills", SkillMeta{
		Name:        "alpha-skill",
		Description: "alpha desc",
	}, "alpha body", ""); err != nil {
		t.Fatal(err)
	}
	if _, err := s.SaveSkill(v.ID, ".agents/skills", SkillMeta{
		Name:        "beta-skill",
		Description: "beta desc",
	}, "beta body", ""); err != nil {
		t.Fatal(err)
	}

	// 正文刚好 512 KiB 时加上 frontmatter 会超过上限：必须在重命名前报错且不得改名磁盘目录。
	exactLimitBody := strings.Repeat("a", maxConfigBytes)
	if _, err := s.SaveSkill(v.ID, ".agents/skills", SkillMeta{
		Name:        "renamed-too-large",
		Description: "desc",
	}, exactLimitBody, "alpha-skill"); !errors.Is(err, ErrConfigTooLarge) {
		t.Fatalf("oversize rendered rename err = %v, want ErrConfigTooLarge", err)
	}
	oldPath := filepath.Join(app, ".agents", "skills", "alpha-skill")
	newPath := filepath.Join(app, ".agents", "skills", "renamed-too-large")
	if _, err := os.Stat(oldPath); err != nil {
		t.Fatalf("old skill dir missing after ErrConfigTooLarge: %v", err)
	}
	if _, err := os.Stat(newPath); !os.IsNotExist(err) {
		t.Fatalf("new skill dir should not exist after ErrConfigTooLarge, err=%v", err)
	}

	// 改名为已存在技能名时拒绝并保留原目录
	if _, err := s.SaveSkill(v.ID, ".agents/skills", SkillMeta{
		Name:        "beta-skill",
		Description: "collide",
	}, "collide", "alpha-skill"); !errors.Is(err, ErrSkillExists) {
		t.Fatalf("rename collision err = %v, want ErrSkillExists", err)
	}
	if _, err := os.Stat(oldPath); err != nil {
		t.Fatalf("old skill dir missing after rename collision: %v", err)
	}

	// 若新写入阶段遇到异常（如 SKILL.md 是目录），改名必须回滚或预先阻断
	badSkill := filepath.Join(app, ".agents", "skills", "dir-md")
	if err := os.MkdirAll(filepath.Join(badSkill, "SKILL.md"), 0o755); err != nil {
		t.Fatal(err)
	}
	if _, err := s.SaveSkill(v.ID, ".agents/skills", SkillMeta{
		Name:        "dir-md-renamed",
		Description: "desc",
	}, "body", "dir-md"); !errors.Is(err, ErrPathEscape) {
		t.Fatalf("rename with directory SKILL.md err = %v, want ErrPathEscape", err)
	}
	if _, err := os.Stat(badSkill); err != nil {
		t.Fatalf("source dir missing after failed rename: %v", err)
	}
	if _, err := os.Stat(filepath.Join(app, ".agents", "skills", "dir-md-renamed")); !os.IsNotExist(err) {
		t.Fatalf("renamed dir should not exist after failure, err=%v", err)
	}
}

func TestProjectSkillAndRuleRejectSymlinkTargets(t *testing.T) {
	s, dir, _ := newStore(t)
	app := mk(t, dir, "app")
	v, err := s.Create("app", app, nil)
	if err != nil {
		t.Fatal(err)
	}

	keepDir := filepath.Join(app, "keep")
	if err := os.MkdirAll(keepDir, 0o755); err != nil {
		t.Fatal(err)
	}
	secretFile := filepath.Join(keepDir, "secret.txt")
	if err := os.WriteFile(secretFile, []byte("precious"), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(keepDir, "SKILL.md"), []byte("---\nname: linked-skill\ndescription: keep\n---\n\nhi\n"), 0o644); err != nil {
		t.Fatal(err)
	}

	skillsRoot := filepath.Join(app, ".agents", "skills")
	if err := os.MkdirAll(skillsRoot, 0o755); err != nil {
		t.Fatal(err)
	}
	linkedSkill := filepath.Join(skillsRoot, "linked-skill")

	symlinkErr := os.Symlink(keepDir, linkedSkill)
	dirLinked := symlinkErr == nil
	if symlinkErr != nil && runtime.GOOS == "windows" {
		if jErr := exec.Command("cmd", "/c", "mklink", "/J", linkedSkill, keepDir).Run(); jErr == nil {
			dirLinked = true
		}
	}
	if !dirLinked {
		t.Skipf("cannot create directory symlink or junction in this environment: %v", symlinkErr)
	}

	if err := s.DeleteSkill(v.ID, ".agents/skills", "linked-skill"); !errors.Is(err, ErrPathEscape) {
		t.Fatalf("DeleteSkill on linked dir err = %v, want ErrPathEscape", err)
	}
	if raw, err := os.ReadFile(secretFile); err != nil || string(raw) != "precious" {
		t.Fatalf("protected target directory was damaged: raw=%q err=%v", raw, err)
	}

	if _, err := s.SaveSkill(v.ID, ".agents/skills", SkillMeta{
		Name:        "linked-skill",
		Description: "hijack",
	}, "hijack", "linked-skill"); !errors.Is(err, ErrPathEscape) {
		t.Fatalf("SaveSkill in-place on linked dir err = %v, want ErrPathEscape", err)
	}
	if _, err := s.SaveSkill(v.ID, ".agents/skills", SkillMeta{
		Name:        "moved-linked",
		Description: "hijack",
	}, "hijack", "linked-skill"); !errors.Is(err, ErrPathEscape) {
		t.Fatalf("SaveSkill rename on linked dir err = %v, want ErrPathEscape", err)
	}

	// 若当前环境允许创建文件软链，顺带验证 WriteRule / DeleteRule 同样拒绝软链目标。
	ruleLink := filepath.Join(app, "AGENTS.md")
	if fErr := os.Symlink(secretFile, ruleLink); fErr == nil {
		if err := s.WriteRule(v.ID, "AGENTS.md", "overwrite"); !errors.Is(err, ErrPathEscape) {
			t.Fatalf("WriteRule on symlink err = %v, want ErrPathEscape", err)
		}
		if err := s.DeleteRule(v.ID, "AGENTS.md"); !errors.Is(err, ErrPathEscape) {
			t.Fatalf("DeleteRule on symlink err = %v, want ErrPathEscape", err)
		}
		if raw, err := os.ReadFile(secretFile); err != nil || string(raw) != "precious" {
			t.Fatalf("symlinked rule target was damaged: raw=%q err=%v", raw, err)
		}
	}
}
