package hostadapter

import (
	"context"
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/Cookieboty/nomi-ai/apps/desktop-go/internal/core/app/mobilecp"
	"github.com/Cookieboty/nomi-ai/apps/desktop-go/internal/core/chat/convstore"
	"github.com/Cookieboty/nomi-ai/apps/desktop-go/internal/core/intelligence/memory"
	"github.com/Cookieboty/nomi-ai/apps/desktop-go/internal/core/projects"
)

func TestWorkspaceFilesAndReadGuards(t *testing.T) {
	dir := t.TempDir()
	projDir := filepath.Join(dir, "proj")
	if err := os.MkdirAll(filepath.Join(projDir, "src"), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(projDir, "src", "main.go"), []byte("package main\nfunc main() {}\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(projDir, "bin.dat"), []byte{0x01, 0x00, 0x02, 0x03}, 0o644); err != nil {
		t.Fatal(err)
	}
	projs := projects.New(projects.Deps{
		File: filepath.Join(dir, "projects.json"),
		Check: func(d string) (string, string) {
			r, _ := filepath.EvalSymlinks(d)
			return r, ""
		},
	})
	p, err := projs.Create("demo", projDir, nil)
	if err != nil {
		t.Fatal(err)
	}

	src := newMobilecpSessionSource(nil, nil, nil)
	src.SetWorkspace(projs, nil)
	src.SetIntelligence(memory.New(memory.Deps{Root: filepath.Join(dir, "mem")}), nil, dir)

	ctx := context.Background()
	listed, err := src.ListWorkspaceFiles(ctx, mobilecp.WorkspaceFilesReq{ProjectID: p.ID})
	if err != nil || len(listed.Entries) != 2 {
		t.Fatalf("unexpected list: %+v err=%v", listed, err)
	}
	hits, err := src.ListWorkspaceFiles(ctx, mobilecp.WorkspaceFilesReq{ProjectID: p.ID, Query: "main.go"})
	if err != nil || len(hits.Entries) != 1 || hits.Entries[0].RelPath != "src/main.go" {
		t.Fatalf("unexpected search hits: %+v err=%v", hits, err)
	}
	fc, err := src.ReadWorkspaceFile(ctx, mobilecp.WorkspaceReadFileReq{ProjectID: p.ID, RelPath: "src/main.go"})
	if err != nil || fc.Language != "go" || !strings.Contains(fc.Content, "package main") {
		t.Fatalf("unexpected readFile: %+v err=%v", fc, err)
	}
	bin, err := src.ReadWorkspaceFile(ctx, mobilecp.WorkspaceReadFileReq{ProjectID: p.ID, RelPath: "bin.dat"})
	if err != nil || !bin.IsBinary || bin.Content != "" {
		t.Fatalf("expected binary detection: %+v err=%v", bin, err)
	}

	// Host metrics & memory CRUD
	hm, err := src.HostMetrics(ctx)
	if err != nil || hm.NumCPU <= 0 || hm.OS == "" {
		t.Fatalf("unexpected host metrics: %+v err=%v", hm, err)
	}
	fact, err := src.MemoryUpsertFact(ctx, "", "preference", "likes dark mode")
	if err != nil || fact.ID == "" {
		t.Fatalf("upsert fact failed: %+v err=%v", fact, err)
	}
	memList, err := src.MemoryList(ctx, "dark")
	if err != nil || len(memList.Facts) != 1 {
		t.Fatalf("memory list failed: %+v err=%v", memList, err)
	}
	if ok, err := src.MemoryRemove(ctx, "fact", fact.ID); err != nil || !ok {
		t.Fatalf("memory remove failed: ok=%v err=%v", ok, err)
	}
}

func TestUnmanagedSessionLifecycleAndRewind(t *testing.T) {
	dir := t.TempDir()
	store := convstore.New(filepath.Join(dir, "convs"))
	id, err := store.Put(
		json.RawMessage(`{"id":"c1","name":"Initial","backend":"nomi","updatedAt":100}`),
		[]json.RawMessage{
			json.RawMessage(`{"id":"m1","role":"user","content":"first","timestamp":10}`),
			json.RawMessage(`{"id":"m2","role":"assistant","content":"reply1","timestamp":20}`),
			json.RawMessage(`{"id":"m3","role":"user","content":"second","timestamp":30}`),
			json.RawMessage(`{"id":"m4","role":"assistant","content":"reply2","timestamp":40}`),
		},
		nil,
	)
	if err != nil {
		t.Fatal(err)
	}
	src := newMobilecpSessionSource(store, nil, nil)
	ctx := context.Background()
	sid := "c:" + id

	sum, err := src.RenameSession(ctx, sid, "Renamed")
	if err != nil || sum.Title != "Renamed" {
		t.Fatalf("rename failed: %+v err=%v", sum, err)
	}
	sum, err = src.PinSession(ctx, sid, true)
	if err != nil || !sum.Pinned {
		t.Fatalf("pin failed: %+v err=%v", sum, err)
	}
	sum, err = src.ArchiveSession(ctx, sid, true)
	if err != nil || !sum.Archived {
		t.Fatalf("archive failed: %+v err=%v", sum, err)
	}
	listNoArch, _ := src.ListWithOptions(ctx, false)
	if len(listNoArch) != 0 {
		t.Fatalf("archived conversation leaked into default list: %+v", listNoArch)
	}
	listArch, _ := src.ListWithOptions(ctx, true)
	if len(listArch) != 1 || !listArch[0].Archived {
		t.Fatalf("expected archived conversation when includeArchived=true: %+v", listArch)
	}
	// Rewind to assistant reply2 should rewind to preceding user message m3 and drop m3/m4
	rw, err := src.RewindSession(ctx, mobilecp.RewindSessionReq{SessionID: sid, MessageID: "m4"})
	if err != nil || rw.RewoundToID != "m3" {
		t.Fatalf("rewind failed: %+v err=%v", rw, err)
	}
	msgs, err := store.Messages(id, 0)
	if err != nil || len(msgs) != 2 {
		t.Fatalf("expected 2 remaining messages after rewind, got %d err=%v", len(msgs), err)
	}
	if err := src.DeleteSession(ctx, sid); err != nil {
		t.Fatalf("delete failed: %v", err)
	}
	st, err := store.State()
	if err != nil || len(st.Conversations) != 0 {
		t.Fatalf("expected 0 conversations after delete, got %d err=%v", len(st.Conversations), err)
	}
}
