package convstore

import (
	"encoding/json"
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

// 一条会话的托管单元坏了，别的会话照常列出 —— 2.5.20 在 mac 上出现过「32 条会话里一条坏 →
// 整个会话列表加载失败 → 对话窗口只剩错误面板」。
func TestStateSkipsDamagedManagedUnitAndKeepsTheRest(t *testing.T) {
	dir := t.TempDir()
	s := New(dir)
	mustPut(t, s, `{"id":"c1","name":"one"}`, msgs(`{"id":"a1","role":"user","content":"first"}`))
	mustPut(t, s, `{"id":"c2","name":"two"}`, msgs(`{"id":"b1","role":"user","content":"second"}`))
	mustPut(t, s, `{"id":"c3","name":"three"}`, msgs(`{"id":"d1","role":"user","content":"third"}`))
	for _, id := range []string{"c1", "c2", "c3"} {
		if _, err := s.AdoptManaged(id); err != nil {
			t.Fatalf("adopt %s: %v", id, err)
		}
	}
	// c2 的托管单元坏了：长度一样但内容被改（checksum 不符）
	bad := s.managedPath("c2")
	if err := os.WriteFile(bad, []byte(`{"Version":2,"broken":`), 0600); err != nil {
		t.Fatal(err)
	}

	st := stateOf(t, s)
	listed := map[string]bool{}
	for _, meta := range st.Conversations {
		listed[metaID(meta)] = true
	}
	for _, id := range []string{"c1", "c2", "c3"} {
		if !listed[id] {
			t.Fatalf("%s disappeared from the index (listed: %v)", id, listed)
		}
	}
	managed := map[string]bool{}
	for _, id := range st.Managed {
		managed[id] = true
	}
	if !managed["c1"] || !managed["c3"] {
		t.Fatalf("healthy conversations lost their managed authority: %v", st.Managed)
	}
	if managed["c2"] {
		t.Fatal("damaged conversation still counted as managed")
	}
	// 好的会话内容照旧
	got, err := s.Messages("c1", 0)
	if err != nil || len(got) != 1 {
		t.Fatalf("healthy conversation unreadable: %v (%d messages)", err, len(got))
	}
	// 坏的会话退回旧行式文件只读展示
	got, err = s.Messages("c2", 0)
	if err != nil {
		t.Fatalf("damaged conversation should read from the legacy file: %v", err)
	}
	if len(got) != 1 || !strings.Contains(string(got[0]), "second") {
		t.Fatalf("expected the legacy message of c2, got %s", got)
	}
}

// 向上翻页（MessagesWindow）走同一条回退：游标与总数按旧文件算，界面不会因为一条坏会话整片空白。
func TestMessagesWindowFallsBackToLegacyWhenManagedIsCorrupt(t *testing.T) {
	dir := t.TempDir()
	s := New(dir)
	var lines []string
	for _, c := range []string{"m1", "m2", "m3", "m4"} {
		lines = append(lines, `{"id":"`+c+`","role":"user","content":"`+c+`"}`)
	}
	mustPut(t, s, `{"id":"c","name":"hist"}`, msgs(lines...))
	if _, err := s.AdoptManaged("c"); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(s.managedPath("c"), []byte("{not json"), 0600); err != nil {
		t.Fatal(err)
	}
	got, startSeq, more, total, err := s.MessagesWindow("c", 0, "", 2)
	if err != nil {
		t.Fatalf("window should fall back to the legacy file: %v", err)
	}
	if len(got) != 2 {
		t.Fatalf("expected the last 2 messages, got %d", len(got))
	}
	if !more {
		t.Fatal("expected more: true for the older messages")
	}
	if total < 2 {
		t.Fatalf("total should cover the legacy messages, got %d", total)
	}
	if startSeq < 0 {
		t.Fatalf("unexpected startSeq %d", startSeq)
	}
}

// 旧消息文件也没了：保持原来的报错（ErrManagedCorrupt），不要假装会话是空的。
func TestMessagesCorruptWithoutLegacyStillReportsCorruption(t *testing.T) {
	dir := t.TempDir()
	s := New(dir)
	mustPut(t, s, `{"id":"c","name":"only managed"}`, msgs(`{"id":"a","role":"user","content":"hi"}`))
	if _, err := s.AdoptManaged("c"); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(s.managedPath("c"), []byte("{not json"), 0600); err != nil {
		t.Fatal(err)
	}
	// 模拟旧源文件被手工清掉
	if err := os.Remove(s.msgPath("c")); err != nil {
		t.Fatal(err)
	}
	if _, err := s.Messages("c", 0); !errors.Is(err, ErrManagedCorrupt) {
		t.Fatalf("want ErrManagedCorrupt without a legacy source, got %v", err)
	}
	// 索引仍然可用（只是这一条的内容读不出来）
	stateOf(t, s)
}

// 坏文件只记一次日志：State() 会被反复调用（切窗口、刷新），不能把 app.log 刷满。
func TestDamagedManagedIsLoggedOncePerFingerprint(t *testing.T) {
	dir := t.TempDir()
	s := New(dir)
	mustPut(t, s, `{"id":"c","name":"x"}`, msgs(`{"id":"a","role":"user","content":"hi"}`))
	if _, err := s.AdoptManaged("c"); err != nil {
		t.Fatal(err)
	}
	path := s.managedPath("c")
	if err := os.WriteFile(path, []byte("{broken"), 0600); err != nil {
		t.Fatal(err)
	}
	for i := 0; i < 3; i++ {
		stateOf(t, s)
	}
	if len(s.damagedLogged) != 1 {
		t.Fatalf("expected exactly one damaged record, got %v", s.damagedLogged)
	}
	// 文件变了（换了新内容）→ 允许再记一次，便于发现同一份文件反复坏
	fp, ok := statFingerprint(path)
	if !ok {
		t.Fatal("fingerprint")
	}
	s.noteDamagedManaged(path, fp, ErrManagedCorrupt)
	if len(s.damagedLogged) != 1 {
		t.Fatalf("same fingerprint logged twice: %v", s.damagedLogged)
	}
}

// 给界面看的话：必须说清「数据还在」和「怎么恢复」，不能把内部英文直接抛出去。
func TestDamagedHintIsActionable(t *testing.T) {
	msg := DamagedHint(ErrManagedCorrupt)
	if !strings.Contains(msg, "消息本身还在") || !strings.Contains(msg, "managed-v2") {
		t.Fatalf("hint should explain what to do: %s", msg)
	}
	if !strings.Contains(msg, ErrManagedCorrupt.Error()) {
		t.Fatalf("hint should keep the reason for support: %s", msg)
	}
	if strings.TrimSpace(DamagedHint(nil)) == "" {
		t.Fatal("hint without an error should still say something")
	}
}

// 坏索引文件不能把整个目录的会话都变成不可见（rebuildFromMessages 的既有保证，这里再钉一次）
func TestIndexRebuildKeepsUnreadableManagedVisible(t *testing.T) {
	dir := t.TempDir()
	s := New(dir)
	mustPut(t, s, `{"id":"c","name":"x"}`, msgs(`{"id":"a","role":"user","content":"hi"}`))
	if _, err := s.AdoptManaged("c"); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(dir, Dir, "index.json"), []byte("{broken"), 0600); err != nil {
		t.Fatal(err)
	}
	st := stateOf(t, New(dir))
	found := false
	for _, meta := range st.Conversations {
		var obj struct {
			ID string `json:"id"`
		}
		if json.Unmarshal(meta, &obj) == nil && obj.ID == "c" {
			found = true
		}
	}
	if !found {
		t.Fatal("conversation lost after rebuilding the index")
	}
}
