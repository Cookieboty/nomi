package projects

import (
	"os"
	"path/filepath"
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
