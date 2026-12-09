package convstore

import (
	"encoding/json"
	"errors"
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

	// 任意篡改托管文档正文字节，冷启动扫描必须隔离损坏会话而不拖垮其他正常会话，ReadManaged 仍拦截 ErrManagedCorrupt
	tamperPath := s.managedPath("doc-3")
	raw3, err := os.ReadFile(tamperPath)
	if err != nil {
		t.Fatal(err)
	}
	tampered := strings.Replace(string(raw3), `"doc-3"`, `"tampered"`, 1)
	if err := os.WriteFile(tamperPath, []byte(tampered), 0o600); err != nil {
		t.Fatal(err)
	}
	if _, err := New(dir).ReadManaged("doc-3"); !errors.Is(err, ErrManagedCorrupt) {
		t.Fatalf("expected ErrManagedCorrupt on tampered file ReadManaged, got %v", err)
	}
	isolatedSt, err := New(dir).State()
	if err != nil {
		t.Fatalf("expected State to isolate tampered doc-3 instead of failing globally, got %v", err)
	}
	if len(isolatedSt.CorruptManaged) != 1 || isolatedSt.CorruptManaged[0] != "doc-3" {
		t.Fatalf("expected doc-3 in CorruptManaged, got %+v", isolatedSt.CorruptManaged)
	}
	if isolatedSt.Counts["doc-1"] != len(projected) || isolatedSt.Counts["doc-2"] != 1 {
		t.Fatalf("healthy managed conversations lost when doc-3 tampered: %+v", isolatedSt.Counts)
	}
}

func TestPersistedSummaryCacheWarmColdStartAndCorruptionIsolation(t *testing.T) {
	requireManagedDurability(t)
	dir := t.TempDir()
	s := New(dir)

	mustPut(t, s, `{"id":"ok-1","name":"OK One"}`, msgs(`{"id":"u1","role":"user","content":"hello world"}`))
	mustPut(t, s, `{"id":"bad-1","name":"Bad One"}`, msgs(`{"id":"u2","role":"user","content":"will corrupt"}`))
	if _, err := s.AdoptManaged("ok-1"); err != nil {
		t.Fatal(err)
	}
	if _, err := s.AdoptManaged("bad-1"); err != nil {
		t.Fatal(err)
	}

	// 1. 首次 State() 生成持久化 .summary-cache.json
	st1, err := s.State()
	if err != nil {
		t.Fatal(err)
	}
	if st1.Counts["ok-1"] != 1 || st1.Previews["ok-1"] != "hello world" {
		t.Fatalf("unexpected initial state: %+v", st1)
	}
	if _, err := os.Stat(s.summaryCachePath()); err != nil {
		t.Fatalf("expected persisted summary cache file: %v", err)
	}

	// 2. 新建 Store（模拟冷启动重启）：先预加载 .summary-cache.json，ok-1 无需再次解析正文；
	// 注入云盘冲突文件名 "ok-1 (1).json" 以及已删除会话的残损托管文件，均不得影响 State()
	if err := os.WriteFile(s.managedPath("ok-1 (1)"), []byte("{broken conflict"), 0o600); err != nil {
		t.Fatal(err)
	}
	mustPut(t, s, `{"id":"del-1","name":"Del One"}`, msgs(`{"id":"u3","role":"user","content":"bye"}`))
	if _, err := s.AdoptManaged("del-1"); err != nil {
		t.Fatal(err)
	}
	if err := s.BeginDelete("del-1"); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(s.managedPath("del-1"), []byte("{corrupt deleted"), 0o600); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(s.managedPath("bad-1"), []byte("{broken json"), 0o600); err != nil {
		t.Fatal(err)
	}
	badPtr := "bad-1"
	if err := s.SetPointers(&badPtr, &badPtr); err != nil {
		t.Fatal(err)
	}

	cold := New(dir)
	st2, err := cold.State()
	if err != nil {
		t.Fatalf("cold State failed with conflict/deleted/corrupt artifacts: %v", err)
	}
	if st2.Current != "" || st2.LastNomi != "" {
		t.Fatalf("expected pointers to corrupt conversation cleared, got current=%q lastNomi=%q", st2.Current, st2.LastNomi)
	}
	if st2.Counts["ok-1"] != 1 || st2.Previews["ok-1"] != "hello world" {
		t.Fatalf("cold cache miss or wrong ok-1 state: %+v", st2)
	}
	if len(st2.CorruptManaged) != 1 || st2.CorruptManaged[0] != "bad-1" {
		t.Fatalf("expected only bad-1 isolated, got %+v", st2.CorruptManaged)
	}
	for _, raw := range st2.Conversations {
		var m map[string]any
		_ = json.Unmarshal(raw, &m)
		if m["id"] == "del-1" {
			t.Fatalf("deleted conversation resurrected: %s", raw)
		}
		if m["id"] == "bad-1" && m["corrupt"] != true {
			t.Fatalf("expected corrupt=true marker on bad-1 meta: %s", raw)
		}
	}
}

func TestStateSingleflightAndNonBlockingScan(t *testing.T) {
	requireManagedDurability(t)
	dir := t.TempDir()
	s := New(dir)
	mustPut(t, s, `{"id":"c1","name":"C1"}`, msgs(`{"id":"u1","role":"user","content":"hi"}`))
	if _, err := s.AdoptManaged("c1"); err != nil {
		t.Fatal(err)
	}
	// 清空缓存迫使冷扫描
	_ = os.Remove(s.summaryCachePath())
	cold := New(dir)

	const callers = 8
	errs := make(chan error, callers)
	for i := 0; i < callers; i++ {
		go func() {
			st, err := cold.State()
			if err != nil {
				errs <- err
				return
			}
			if st.Counts["c1"] != 1 {
				errs <- fmt.Errorf("unexpected count: %+v", st.Counts)
				return
			}
			errs <- nil
		}()
	}
	for i := 0; i < callers; i++ {
		if err := <-errs; err != nil {
			t.Fatal(err)
		}
	}
}

func TestDamagedManagedLoggedOncePerFingerprint(t *testing.T) {
	requireManagedDurability(t)
	dir := t.TempDir()
	s := New(dir)
	mustPut(t, s, `{"id":"c1","name":"C1"}`, msgs(`{"id":"u1","role":"user","content":"hi"}`))
	if _, err := s.AdoptManaged("c1"); err != nil {
		t.Fatal(err)
	}
	path := s.managedPath("c1")
	validBytes, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}

	// 1. 同一指纹坏文件多次调用 State()，仅记录一次指纹
	if err := os.WriteFile(path, []byte("{broken"), 0o600); err != nil {
		t.Fatal(err)
	}
	fp1, ok := statFingerprint(path)
	if !ok {
		t.Fatal("statFingerprint failed")
	}
	key1 := damagedFingerprintKey(fp1, true, nil)
	for i := 0; i < 3; i++ {
		st, err := s.State()
		if err != nil {
			t.Fatalf("State failed on broken file: %v", err)
		}
		if len(st.CorruptManaged) != 1 || st.CorruptManaged[0] != "c1" {
			t.Fatalf("expected c1 in CorruptManaged, got %+v", st.CorruptManaged)
		}
	}
	if len(s.damagedLogged) != 1 || s.damagedLogged[path] != key1 {
		t.Fatalf("expected damagedLogged[%q]=%q, got %+v", path, key1, s.damagedLogged)
	}

	// 2. 坏文件指纹变化时更新记录，便于观测持续损坏
	if err := os.WriteFile(path, []byte("{broken-different-size"), 0o600); err != nil {
		t.Fatal(err)
	}
	fp2, ok := statFingerprint(path)
	if !ok {
		t.Fatal("statFingerprint failed after rewrite")
	}
	key2 := damagedFingerprintKey(fp2, true, nil)
	if key2 == key1 {
		t.Fatalf("expected fingerprint to change after size change: %s", key2)
	}
	if _, err := s.State(); err != nil {
		t.Fatalf("State failed on rewritten broken file: %v", err)
	}
	if s.damagedLogged[path] != key2 {
		t.Fatalf("expected updated damagedLogged key %q, got %q", key2, s.damagedLogged[path])
	}

	// 3. 文件恢复合法后清理 damagedLogged 记录
	if err := os.WriteFile(path, validBytes, 0o600); err != nil {
		t.Fatal(err)
	}
	st, err := s.State()
	if err != nil {
		t.Fatalf("State failed after restore: %v", err)
	}
	if len(st.CorruptManaged) != 0 {
		t.Fatalf("expected no CorruptManaged after restore, got %+v", st.CorruptManaged)
	}
	if _, exists := s.damagedLogged[path]; exists {
		t.Fatalf("expected damagedLogged entry cleared after restore, got %+v", s.damagedLogged)
	}
}
