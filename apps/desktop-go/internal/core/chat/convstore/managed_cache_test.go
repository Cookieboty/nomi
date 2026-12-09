package convstore

import (
	"encoding/json"
	"fmt"
	"os"
	"strings"
	"testing"

	cr "github.com/Cookieboty/nomi-ai/apps/desktop-go/internal/core/chat/conversationruntime"
)

func TestConversationMetaAndOverlayManagedCache(t *testing.T) {
	requireManagedDurability(t)
	dir := t.TempDir()
	s := New(dir)

	// 1. 普通会话元信息查询
	mustPut(t, s, `{"id":"api-1","name":"Normal API","projectId":"p1"}`, msgs(`{"id":"m1","role":"user","content":"hi"}`))
	raw, ok, err := s.ConversationMeta("api-1")
	if err != nil || !ok {
		t.Fatalf("ConversationMeta(api-1) = ok:%v err:%v", ok, err)
	}
	var metaObj map[string]any
	if err := json.Unmarshal(raw, &metaObj); err != nil || metaObj["projectId"] != "p1" {
		t.Fatalf("unexpected api meta: %s err=%v", raw, err)
	}

	// 不存在的会话
	if _, ok, err := s.ConversationMeta("missing"); err != nil || ok {
		t.Fatalf("expected missing=false, got ok=%v err=%v", ok, err)
	}

	// 2. 托管会话元信息查询及缓存命中
	mustPut(t, s, `{"id":"mg-1","name":"Managed One","projectId":"p2"}`, msgs(`{"id":"u1","role":"user","content":"first prompt"}`))
	if _, err := s.AdoptManaged("mg-1"); err != nil {
		t.Fatal(err)
	}

	st1, err := s.State()
	if err != nil {
		t.Fatal(err)
	}
	if st1.Counts["mg-1"] != 1 || st1.Previews["mg-1"] != "first prompt" {
		t.Fatalf("unexpected initial managed state: counts=%v previews=%v", st1.Counts, st1.Previews)
	}
	if len(s.managedCache) != 1 {
		t.Fatalf("expected managedCache size 1, got %d", len(s.managedCache))
	}

	// 再次读取 State 应命中缓存且结果一致
	st2, err := s.State()
	if err != nil {
		t.Fatal(err)
	}
	if st2.Counts["mg-1"] != 1 || st2.Previews["mg-1"] != "first prompt" {
		t.Fatalf("cached State mismatch: %+v", st2)
	}

	// 3. Commit / UpdateMeta 后缓存失效并反映新值
	lease, err := s.OpenManaged("mg-1")
	if err != nil {
		t.Fatal(err)
	}
	defer lease.Close()
	session, err := lease.Session()
	if err != nil {
		t.Fatal(err)
	}
	if err := session.Select(diskTarget(&diskFakeRuntime{})); err != nil {
		t.Fatal(err)
	}
	if err := lease.UpdateMeta(func(m map[string]any) bool {
		m["name"] = "Renamed Managed"
		return true
	}); err != nil {
		t.Fatal(err)
	}
	rawManaged, ok, err := s.ConversationMeta("mg-1")
	if err != nil || !ok {
		t.Fatalf("ConversationMeta(mg-1) failed: ok=%v err=%v", ok, err)
	}
	var mgMeta map[string]any
	if err := json.Unmarshal(rawManaged, &mgMeta); err != nil || mgMeta["name"] != "Renamed Managed" || mgMeta["runtimeBackend"] != "fake" {
		t.Fatalf("expected updated meta & runtimeBackend=fake, got %s err=%v", rawManaged, err)
	}

	// 4. 外部原子写入新文档后指纹变化，缓存自动刷新
	sOther := New(dir)
	d, err := sOther.ReadManaged("mg-1")
	if err != nil {
		t.Fatal(err)
	}
	d.Deleted = true
	d.Sequence++
	d.Checksum = documentSum(d)
	b, _ := json.Marshal(d)
	if err := atomicManaged(sOther.managedPath("mg-1"), b, defaultManagedIO()); err != nil {
		t.Fatal(err)
	}
	if _, ok, err := s.ConversationMeta("mg-1"); err != nil || ok {
		t.Fatalf("expected deleted managed conversation hidden, got ok=%v err=%v", ok, err)
	}
	if _, err := os.Stat(s.managedPath("mg-1")); err != nil {
		t.Fatal(err)
	}
}

func TestManagedSummaryMatchesProjectionAndCommitsUpdateCacheInPlace(t *testing.T) {
	requireManagedDurability(t)
	dir := t.TempDir()
	s := New(dir)

	longText := strings.Repeat("好", 350)
	bigOutput := strings.Repeat("Z", 128*1024)
	docs := []string{"doc-1", "doc-2", "doc-3"}
	for _, id := range docs {
		mustPut(t, s, fmt.Sprintf(`{"id":%q,"name":%q}`, id, id), msgs(fmt.Sprintf(`{"id":"u1","role":"user","content":%q}`, longText)))
		if _, err := s.AdoptManaged(id); err != nil {
			t.Fatal(err)
		}
	}

	// 给 doc-1 写入 Tombstone 修订、超大工具输出 Trace 与 PhaseCanceled 尾投影
	d1, err := s.ReadManaged("doc-1")
	if err != nil {
		t.Fatal(err)
	}
	d1.Sequence++
	d1.State.Generation++
	orig := d1.State.History[0]
	nextOrder := orig.Order + 1
	d1.State.History = append(d1.State.History,
		cr.Entry{ID: orig.ID, Revision: orig.Revision + 1, Order: orig.Order, TurnID: orig.TurnID, Role: orig.Role, Text: longText + "v2"},
		cr.Entry{ID: "a1", Revision: 1, Order: nextOrder, TurnID: orig.TurnID, Role: "assistant", Origin: "claude", Text: "ok", Trace: []cr.TraceEntry{{ID: "tr1", Kind: "tool", Tool: "Bash", Status: "completed", Detail: bigOutput, Output: bigOutput, At: 1}}},
		cr.Entry{ID: "tomb", Revision: 1, Order: nextOrder + 1, TurnID: "t2", Role: "user", Text: "hidden", Tombstone: true},
		cr.Entry{ID: "u-canceled", Revision: 1, Order: nextOrder + 2, TurnID: "t3", Role: "user", Text: "tail"},
	)
	d1.State.Completed = map[string]int{orig.ID: orig.Revision + 1}
	d1.State.Active = &cr.AttemptState{
		Token:   cr.AttemptToken{ConversationID: "doc-1", AttemptID: "att-canceled", Generation: d1.State.Generation},
		Request: cr.Request{MessageID: "u-canceled", TurnID: "t3", Text: "tail"},
		ReplyID: "reply_canceled",
		Phase:   cr.PhaseCanceled,
	}
	d1.Checksum = documentSum(d1)
	b1, err := json.Marshal(d1)
	if err != nil {
		t.Fatal(err)
	}
	if err := atomicManaged(s.managedPath("doc-1"), b1, defaultManagedIO()); err != nil {
		t.Fatal(err)
	}

	// 验证 summarizeManagedHistory 与全量 projectManaged 一致
	projected, err := projectManaged(d1, 0)
	if err != nil {
		t.Fatal(err)
	}
	count, preview, hasPreview, err := summarizeManagedHistory(d1)
	if err != nil {
		t.Fatal(err)
	}
	if count != len(projected) || !hasPreview || len([]rune(preview)) != 300 {
		t.Fatalf("summary mismatch: count=%d (want %d) hasPreview=%v runeLen=%d", count, len(projected), hasPreview, len([]rune(preview)))
	}
	if preview != string([]rune(longText + "v2")[:300]) {
		t.Fatalf("unexpected preview: %q", preview)
	}

	// 冷启动新 Store 并行扫描 3 份托管文档
	cold := New(dir)
	st, err := cold.State()
	if err != nil {
		t.Fatal(err)
	}
	if st.Counts["doc-1"] != len(projected) || st.Previews["doc-1"] != preview {
		t.Fatalf("cold State mismatch: counts=%v preview=%q", st.Counts["doc-1"], st.Previews["doc-1"])
	}
	if len(cold.managedCache) != 3 {
		t.Fatalf("expected 3 cached summaries after parallel scan, got %d", len(cold.managedCache))
	}

	// ManagedLease.Commit 后写入路径必须删掉 managedCache：同 size+mtime 覆盖写时指纹可能不变，
	// 若把摘要留在 cache 里，State() 会藏住外部篡改的托管权威损坏。
	lease, err := cold.OpenManaged("doc-2")
	if err != nil {
		t.Fatal(err)
	}
	defer lease.Close()
	sess, err := lease.Session()
	if err != nil {
		t.Fatal(err)
	}
	if err := sess.Select(diskTarget(&diskFakeRuntime{})); err != nil {
		t.Fatal(err)
	}
	if _, ok := cold.managedCache[cold.managedPath("doc-2")]; ok {
		t.Fatal("expected Commit to invalidate managedCache entry")
	}

	// 任意篡改托管文档正文字节，冷启动并行扫描必须发现（不能因为 cache 或旧内容把它当成新的权威）：
	// 这一条从托管投影里摘出去（不算 managed），内容退回旧行式文件；其它会话不受影响。
	tamperPath := s.managedPath("doc-3")
	raw3, err := os.ReadFile(tamperPath)
	if err != nil {
		t.Fatal(err)
	}
	tampered := strings.Replace(string(raw3), `"doc-3"`, `"tampered"`, 1)
	if err := os.WriteFile(tamperPath, []byte(tampered), 0o600); err != nil {
		t.Fatal(err)
	}
	tamperedState, err := New(dir).State()
	if err != nil {
		t.Fatalf("a tampered conversation must not fail the whole index, got %v", err)
	}
	for _, id := range tamperedState.Managed {
		if id == "doc-3" {
			t.Fatalf("tampered file still counted as managed (detection was hidden): %v", tamperedState.Managed)
		}
	}
	for _, meta := range tamperedState.Conversations {
		if strings.Contains(string(meta), "tampered") {
			t.Fatal("tampered bytes leaked into the index metadata")
		}
	}
}
