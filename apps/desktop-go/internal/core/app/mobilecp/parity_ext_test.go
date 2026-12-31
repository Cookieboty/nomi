package mobilecp

import (
	"testing"
)

func TestSanitizeRelPathAndAttachments(t *testing.T) {
	if _, err := sanitizeRelPath("../secret.txt"); err == nil {
		t.Fatal("expected traversal error")
	}
	if _, err := sanitizeRelPath("/etc/passwd"); err == nil {
		t.Fatal("expected absolute path error")
	}
	if _, err := sanitizeRelPath(`C:\Windows\System32`); err == nil {
		t.Fatal("expected drive path error")
	}
	got, err := sanitizeRelPath("./src/app/main.go")
	if err != nil || got != "src/app/main.go" {
		t.Fatalf("unexpected sanitizeRelPath result: %q, err=%v", got, err)
	}
	refs, err := parseSendFileRefs([]string{"src/a.ts", "./src/a.ts", "README.md"})
	if err != nil || len(refs) != 2 || refs[0] != "src/a.ts" || refs[1] != "README.md" {
		t.Fatalf("unexpected refs: %v err=%v", refs, err)
	}
	atts, err := parseSendAttachments([]SendTextAttachment{{Name: "../notes.md", Content: "hello"}})
	if err != nil || len(atts) != 1 || atts[0].Name != "notes.md" {
		t.Fatalf("unexpected attachments: %+v err=%v", atts, err)
	}
	if _, err := parseSendAttachments([]SendTextAttachment{{Name: "big.txt", Content: string(make([]byte, maxSendAttachmentByte+1))}}); err == nil {
		t.Fatal("expected oversized attachment error")
	}
}

func TestMethodPlanIncludesParityMethods(t *testing.T) {
	plan := methodPlan()
	for _, m := range []string{
		"sessions.rename",
		"sessions.pin",
		"sessions.archive",
		"sessions.delete",
		"sessions.resolveRecovery",
		"sessions.rewind",
		"workspace.files",
		"workspace.readFile",
		"gateway.balances",
		"host.metrics",
		"memory.list",
		"memory.upsertFact",
		"memory.remove",
		"memory.setEnabled",
		"kb.state",
		"kb.search",
		"kb.toggleSource",
		"kb.reindex",
		"bots.updateMeta",
		"bots.delete",
	} {
		entry, ok := plan[m].(map[string]any)
		if !ok || entry["status"] != StatusReady {
			t.Fatalf("method %s missing or not ready: %#v", m, plan[m])
		}
	}
}
