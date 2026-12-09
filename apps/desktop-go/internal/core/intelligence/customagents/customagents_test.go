package customagents

import (
	"errors"
	"strings"
	"testing"
)

func TestServiceLifecycleAndPersistence(t *testing.T) {
	dir := t.TempDir()
	var events int
	svc := New(dir, func([]CustomAgent) { events++ })

	if len(svc.Templates()) < 3 {
		t.Fatalf("expected built-in templates, got %d", len(svc.Templates()))
	}

	saved, err := svc.Save(CustomAgent{
		ID:           "Code-Reviewer",
		Name:         "Code Reviewer",
		Enabled:      true,
		SystemPrompt: "Review {{repo}} for bugs.",
		OutputStyle:  OutputStyleConcise,
		Variables:    []string{"repo", "repo"},
		Model:        ModelRoute{ProviderID: "openai", ModelID: "gpt-4o", Temperature: 5},
		Tools:        ToolScope{MCPServerIDs: []string{"git", "git"}, MemoryPolicy: "bogus"},
		Squad: []SquadMember{
			{AgentID: "architect", Role: "Design"},
			{AgentID: "code-reviewer", Role: "SelfCycle"},
		},
	})
	if err != nil {
		t.Fatalf("Save failed: %v", err)
	}
	if saved.ID != "code-reviewer" {
		t.Fatalf("expected lowercased id, got %q", saved.ID)
	}
	if saved.Model.Temperature != 2 {
		t.Fatalf("expected clamped temperature 2, got %v", saved.Model.Temperature)
	}
	if saved.Tools.MemoryPolicy != MemoryPolicyShared {
		t.Fatalf("expected default memory policy, got %q", saved.Tools.MemoryPolicy)
	}
	if len(saved.Squad) != 1 || saved.Squad[0].AgentID != "architect" {
		t.Fatalf("unexpected squad sanitization: %+v", saved.Squad)
	}
	if events != 1 {
		t.Fatalf("expected 1 change event, got %d", events)
	}

	// Reload from disk.
	reloaded := New(dir, nil)
	got, ok := reloaded.Get("code-reviewer")
	if !ok || got.Name != "Code Reviewer" {
		t.Fatalf("expected persisted agent after reload, got ok=%v agent=%+v", ok, got)
	}

	prompt, err := reloaded.RenderPrompt(RenderPromptInput{
		ID:        "code-reviewer",
		Variables: map[string]string{"repo": "nomi-ai"},
	})
	if err != nil {
		t.Fatalf("RenderPrompt failed: %v", err)
	}
	if !strings.Contains(prompt, "Review nomi-ai for bugs.") || !strings.Contains(prompt, "[Squad Delegates] architect (Design)") {
		t.Fatalf("unexpected rendered prompt: %q", prompt)
	}

	// Plugin-managed agent protection.
	reloaded.SetPluginAgents([]CustomAgent{
		{
			ID:           "plugin-helper",
			Name:         "Plugin Helper",
			Source:       "plugin:acme.helper",
			Enabled:      true,
			SystemPrompt: "Help.",
		},
	})
	if err := reloaded.Delete("plugin-helper"); !errors.Is(err, ErrPluginManaged) {
		t.Fatalf("expected ErrPluginManaged, got %v", err)
	}

	if err := reloaded.Delete("code-reviewer"); err != nil {
		t.Fatalf("Delete user agent failed: %v", err)
	}
	if _, ok := reloaded.Get("code-reviewer"); ok {
		t.Fatal("expected code-reviewer to be deleted")
	}
}
