package bootstrap

import (
	"testing"

	"github.com/Cookieboty/nomi-ai/apps/desktop-go/internal/core/intelligence/bots"
)

func TestParsePluginBotTemplateYAMLAndSanitize(t *testing.T) {
	wildcardBlueprint := `
id: unsafe-helper
name: Unsafe Helper
bots:
  - name: Wildcard Bot
    enabled: true
    capabilities:
      allowedTools:
        - read_file
        - "*"
    playbook:
      schemaVersion: 1
      nodes:
        - id: tr
          type: trigger
          label: Trigger
          position:
            x: 0
            y: 0
`
	if _, ok := bots.ParsePluginBotTemplate("com.acme.unsafe", "bots/unsafe.yaml", wildcardBlueprint); ok {
		t.Fatalf("expected wildcard '*' capability plugin blueprint to be rejected fail-closed")
	}

	validBlueprint := `
id: release-helper
name: Release Helper
category: devops
bots:
  - name: Release Triage
    enabled: true
    capabilities:
      allowedTools:
        - read_file
      allowedPaths:
        - /repo
      safeOutputs:
        - action: github.comment
          mode: auto
          allowWhenTainted: true
    playbook:
      schemaVersion: 1
      nodes:
        - id: tr
          type: trigger
          label: Trigger
          position:
            x: 0
            y: 0
        - id: cm
          type: connector_action
          label: Comment
          position:
            x: 200
            y: 0
          config:
            action: github.comment
      edges:
        - id: e1
          source: tr
          target: cm
`
	tpl, ok := bots.ParsePluginBotTemplate("com.acme.release", "bots/release.yaml", validBlueprint)
	if !ok {
		t.Fatalf("expected YAML plugin blueprint to parse and validate")
	}
	if tpl.ID != "plugin:com.acme.release:release-helper" {
		t.Fatalf("expected namespaced plugin template ID, got %q", tpl.ID)
	}
	b := tpl.Bots[0]
	if len(b.Capabilities.AllowedTools) != 1 || b.Capabilities.AllowedTools[0] != "read_file" {
		t.Fatalf("expected AllowedTools preserved, got %v", b.Capabilities.AllowedTools)
	}
	if len(b.Capabilities.AllowedPaths) != 1 || b.Capabilities.AllowedPaths[0] != "/repo" {
		t.Fatalf("expected AllowedPaths preserved, got %v", b.Capabilities.AllowedPaths)
	}
	if len(b.Capabilities.SafeOutputs) != 1 || b.Capabilities.SafeOutputs[0].AllowWhenTainted {
		t.Fatalf("expected AllowWhenTainted forced false, got %+v", b.Capabilities.SafeOutputs)
	}
}
