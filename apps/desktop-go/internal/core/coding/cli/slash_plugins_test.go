package cli

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestPluginSlashDiscoveryAndExpand(t *testing.T) {
	dir := t.TempDir()
	skillDir := filepath.Join(dir, "skills", "review")
	if err := os.MkdirAll(skillDir, 0o755); err != nil {
		t.Fatal(err)
	}
	skillFile := filepath.Join(skillDir, "SKILL.md")
	if err := os.WriteFile(skillFile, []byte("---\ndescription: Review diff carefully\n---\nInspect $ARGUMENTS closely.\n"), 0o644); err != nil {
		t.Fatal(err)
	}

	SetPluginSlashProvider(func(backend string) []PluginSlashEntry {
		if backend == "codex" {
			return nil
		}
		return []PluginSlashEntry{
			{
				PluginID:    "acme.kit",
				Kind:        "skill",
				Name:        "review",
				Description: "Review diff carefully",
				File:        skillFile,
				Dir:         skillDir,
			},
			{
				PluginID:    "acme.kit",
				Kind:        "command",
				Name:        "ship",
				Description: "Ship feature",
				InlineBody:  "Ship branch: $ARGUMENTS",
			},
			{
				PluginID:    "acme.kit",
				Kind:        "agent",
				Name:        "sec-reviewer",
				Description: "Security auditor role",
				InlineBody:  "You audit security.",
			},
		}
	})
	t.Cleanup(func() { SetPluginSlashProvider(nil) })

	// Even a backend without public layout returns supported=true when plugin entries exist.
	res := DiscoverSlash("gemini", dir, dir)
	if supported, _ := res.Get("supported").(bool); !supported {
		t.Fatal("expected supported=true when plugin slash entries exist")
	}
	entries, _ := res.Get("entries").([]any)
	if len(entries) != 3 {
		t.Fatalf("expected 3 plugin slash entries, got %d", len(entries))
	}

	expanded := ExpandSlash("gemini", dir, "plugin:command:acme.kit:ship", "feat/login", dir)
	if expanded == nil {
		t.Fatal("expected inline plugin command to expand")
	}
	text, _ := expanded.Get("text").(string)
	if !strings.Contains(text, "Ship branch: feat/login") {
		t.Fatalf("unexpected expanded text: %q", text)
	}

	expandedSkill := ExpandSlash("gemini", dir, "plugin:skill:acme.kit:review", "main..HEAD", dir)
	if expandedSkill == nil {
		t.Fatal("expected plugin skill to expand")
	}
	stext, _ := expandedSkill.Get("text").(string)
	if !strings.Contains(stext, "Inspect main..HEAD closely.") {
		t.Fatalf("unexpected expanded skill text: %q", stext)
	}

	// Disabled backend receives zero plugin entries.
	codexRes := DiscoverSlash("codex", dir, dir)
	codexEntries, _ := codexRes.Get("entries").([]any)
	for _, item := range codexEntries {
		if m, ok := item.(interface{ Get(string) any }); ok && m.Get("scope") == "plugin" {
			t.Fatalf("unexpected plugin entry leaked to codex: %v", item)
		}
	}
}
