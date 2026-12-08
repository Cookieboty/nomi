package bootstrap

import (
	"strings"
	"testing"

	"github.com/Cookieboty/nomi-ai/apps/desktop-go/internal/ai/bundleigbase/llm"
	"github.com/Cookieboty/nomi-ai/apps/desktop-go/internal/core/coding/swarm"
)

func TestApplySwarmCoordinatorHintToMessagesInjectsOnce(t *testing.T) {
	prev := swarmSvcRef.Load()
	svc := swarm.New(swarm.Deps{Root: t.TempDir()})
	swarmSvcRef.Store(svc)
	t.Cleanup(func() { swarmSvcRef.Store(prev) })

	if _, err := svc.Start(swarm.StartInput{
		ConversationID: "conv_swarm_bg",
		Title:          "后台蜂群",
		Goal:           "修复并回归测试",
	}); err != nil {
		t.Fatal(err)
	}

	msgs := []llm.ChatMessage{
		{Role: "system", Content: "base task system"},
		{Role: "user", Content: "继续执行"},
	}
	out := applySwarmCoordinatorHintToMessages(msgs, "conv_swarm_bg")
	if len(out) != 2 {
		t.Fatalf("len(out) = %d, want 2", len(out))
	}
	if !strings.Contains(out[0].Content, "base task system") || !strings.Contains(out[0].Content, swarmCoordMarker) {
		t.Fatalf("expected coordinator hint appended to system message, got %q", out[0].Content)
	}
	if !strings.Contains(out[0].Content, "修复并回归测试") {
		t.Fatalf("expected swarm goal in hint, got %q", out[0].Content)
	}
	// Original slice must not be mutated
	if strings.Contains(msgs[0].Content, swarmCoordMarker) {
		t.Fatal("input messages slice mutated in place")
	}

	// Idempotent: second call must not duplicate the block
	again := applySwarmCoordinatorHintToMessages(out, "conv_swarm_bg")
	if strings.Count(again[0].Content, swarmCoordMarker) != 1 {
		t.Fatalf("coordinator hint duplicated: %q", again[0].Content)
	}
}
