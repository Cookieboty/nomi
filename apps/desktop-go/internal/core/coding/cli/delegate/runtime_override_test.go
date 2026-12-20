package delegate

import (
	"context"
	"testing"
)

func TestRuntimeOverrideContextRoundTrip(t *testing.T) {
	if _, ok := runtimeOverrideFrom(context.Background()); ok {
		t.Fatalf("expected no override on plain context")
	}
	want := RuntimeOverride{
		Cli:             "claude",
		Source:          "thirdParty",
		AccountID:       "acc-1",
		Model:           "anthropic/claude-sonnet-4-6",
		ReasoningEffort: "high",
	}
	ctx := WithRuntimeOverride(context.Background(), want)
	got, ok := runtimeOverrideFrom(ctx)
	if !ok || got != want {
		t.Fatalf("unexpected override: ok=%v got=%+v want=%+v", ok, got, want)
	}
}
