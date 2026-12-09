package extensions

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestParseSkillMdMultilineAndValidation(t *testing.T) {
	cases := []struct {
		name     string
		text     string
		wantName string
		wantDesc string
		wantBody string
		wantErr  bool
	}{
		{
			name: "single line and quoted",
			text: "---\nname: my-skill\ndescription: \"Use when: testing\"\nversion: '1.2'\n---\n\n# Body\nHello\n",
			wantName: "my-skill",
			wantDesc: "Use when: testing",
			wantBody: "# Body\nHello",
		},
		{
			name: "folded block scalar >",
			text: "---\nname: weather\ndescription: >\n  Query weather forecast\n  for any city.\n---\n\nCall weather API.\n",
			wantName: "weather",
			wantDesc: "Query weather forecast for any city.",
			wantBody: "Call weather API.",
		},
		{
			name: "literal block scalar |-",
			text: "---\nname: report\ndescription: |-\n  Line one.\n  Line two.\n---\n\nBody text\n",
			wantName: "report",
			wantDesc: "Line one. Line two.",
			wantBody: "Body text",
		},
		{
			name: "indented continuation without block indicator",
			text: "---\nname: cont\ndescription:\n  First sentence.\n  Second sentence.\n---\n\nInstructions\n",
			wantName: "cont",
			wantDesc: "First sentence. Second sentence.",
			wantBody: "Instructions",
		},
		{
			name:    "missing frontmatter",
			text:    "# No frontmatter",
			wantErr: true,
		},
		{
			name:    "invalid name",
			text:    "---\nname: BadName\ndescription: valid\n---\nbody",
			wantErr: true,
		},
		{
			name:    "missing description",
			text:    "---\nname: valid-name\ndescription: |\n---\nbody",
			wantErr: true,
		},
	}

	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			meta, body, err := ParseSkillMd(tc.text)
			if tc.wantErr {
				if err == nil {
					t.Fatalf("expected error, got meta=%+v", meta)
				}
				return
			}
			if err != nil {
				t.Fatalf("unexpected error: %v", err)
			}
			if meta.Name != tc.wantName || meta.Description != tc.wantDesc || body != tc.wantBody {
				t.Fatalf("got meta=%+v body=%q, want name=%q desc=%q body=%q", meta, body, tc.wantName, tc.wantDesc, tc.wantBody)
			}
		})
	}
}

func TestSymlinkedSkillDirectoryLoadingAndInternalSymlinkSafety(t *testing.T) {
	root := t.TempDir()
	skillsRoot := filepath.Join(root, "skills")
	externalDir := filepath.Join(root, "external-skills", "wx-skill")
	if err := os.MkdirAll(externalDir, 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(externalDir, "SKILL.md"), []byte("---\nname: wx-skill\ndescription: >\n  Weather toolkit\n  for forecasts.\n---\n\nUse wx_kit.\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(externalDir, "guide.md"), []byte("Guide content"), 0o644); err != nil {
		t.Fatal(err)
	}
	secretFile := filepath.Join(root, "secret.txt")
	if err := os.WriteFile(secretFile, []byte("top-secret"), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := os.Symlink(secretFile, filepath.Join(externalDir, "leak.txt")); err != nil {
		t.Fatal(err)
	}

	if err := os.MkdirAll(skillsRoot, 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.Symlink(externalDir, filepath.Join(skillsRoot, "wx-skill")); err != nil {
		t.Fatal(err)
	}
	if err := os.Symlink(filepath.Join(root, "does-not-exist"), filepath.Join(skillsRoot, "broken-link")); err != nil {
		t.Fatal(err)
	}

	svc := New(Deps{Root: filepath.Join(root, "ext"), SkillsRoot: skillsRoot})
	t.Cleanup(svc.Dispose)

	list := svc.ListSkills()
	var found *SkillInfo
	for i := range list {
		if list[i].Name == "broken-link" {
			t.Fatalf("broken symlink should be ignored, got %+v", list[i])
		}
		if list[i].Name == "wx-skill" {
			found = &list[i]
		}
	}
	if found == nil || !found.Enabled || found.Error != "" {
		t.Fatalf("expected symlinked skill wx-skill to be loaded, got %+v", list)
	}
	if found.Description != "Weather toolkit for forecasts." {
		t.Fatalf("unexpected description: %q", found.Description)
	}
	if ctx := svc.SkillsContext(); !strings.Contains(ctx, "wx-skill：Weather toolkit for forecasts.") {
		t.Fatalf("SkillsContext missing symlinked skill: %q", ctx)
	}

	loaded, err := svc.SkillLoad("wx-skill")
	if err != nil {
		t.Fatalf("SkillLoad failed: %v", err)
	}
	if loaded["instructions"] != "Use wx_kit." {
		t.Fatalf("unexpected instructions: %+v", loaded)
	}

	readOK, err := svc.SkillReadFile("wx-skill", "guide.md")
	if err != nil || readOK["content"] != "Guide content" {
		t.Fatalf("SkillReadFile failed: out=%+v err=%v", readOK, err)
	}

	if _, err := svc.SkillReadFile("wx-skill", "leak.txt"); err == nil {
		t.Fatal("expected internal symlink file inside skill folder to be rejected")
	}
}
