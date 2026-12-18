package desktop

import (
	"context"
	"slices"
	"testing"
)

func TestCallProvenanceInvariants(t *testing.T) {
	ctx := WithRootProvenance(context.Background(), CallProvenance{
		RootKind:          ProvenanceBotManual,
		BotID:             "bot-1",
		BotName:           "Release Bot",
		RunID:             "run-1",
		NodeID:            "n_reply",
		Depth:             0,
		Tainted:           false,
		AllowedProjectIDs: []string{"p1", "p2"},
		PauseParent:       func() func() { return func() {} },
	})
	p, ok := ProvenanceFrom(ctx)
	if !ok || p.Depth != 0 || p.Tainted || !p.AllowsProject("p1") || !p.AllowsProject("p2") || p.AllowsProject("p3") {
		t.Fatalf("unexpected root provenance: ok=%v %+v", ok, p)
	}

	// Attempt to forge a reset to depth=0 via WithRootProvenance must fail and monotonically increase depth.
	forged := WithRootProvenance(ctx, CallProvenance{
		RootKind:          ProvenanceUserChat,
		Depth:             0,
		AllowedProjectIDs: []string{"p1", "p3"},
	})
	fp, ok := ProvenanceFrom(forged)
	if !ok || fp.Depth != 1 || !slices.Equal(fp.AllowedProjectIDs, []string{"p1"}) || fp.AllowsProject("p3") {
		t.Fatalf("forged provenance violated invariants: %+v", fp)
	}

	// DeriveChildProvenance increments depth, propagates taint one-way, narrows project allowlist, and strips parent hooks.
	child := DeriveChildProvenance(ctx, []string{"p2"}, true)
	cp, ok := ProvenanceFrom(child)
	if !ok || cp.Depth != 1 || !cp.Tainted || !slices.Equal(cp.AllowedProjectIDs, []string{"p2"}) || cp.AllowsProject("p1") || cp.PauseParent != nil {
		t.Fatalf("child provenance mismatch: %+v", cp)
	}

	// Mutating returned slice cannot mutate stored token.
	cp.AllowedProjectIDs[0] = "evil"
	cp2, _ := ProvenanceFrom(child)
	if !slices.Equal(cp2.AllowedProjectIDs, []string{"p2"}) {
		t.Fatalf("AllowedProjectIDs slice was aliased: %+v", cp2.AllowedProjectIDs)
	}
}
