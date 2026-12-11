package convstore

import (
	"os"
	"path/filepath"
	"testing"
)

// 永久删除之后，旧快照 / 另一个 Store 实例把索引行写回来（真实场景：视图的写队列
// 拿内存里的旧索引整份写盘），重开存储时必须按围栏把行再去掉，会话不能复活。
func TestHealDropsFencedRowResurrectedByStaleWriter(t *testing.T) {
	ud := t.TempDir()
	s := New(ud)
	mustPut(t, s, `{"id":"a"}`, msgs(`{"id":"m1"}`))
	mustPut(t, s, `{"id":"keep"}`, msgs(`{"id":"m2"}`))
	if err := s.BeginDelete("a"); err != nil {
		t.Fatal(err)
	}
	if err := s.PurgeDeleted("a"); err != nil {
		t.Fatal(err)
	}
	if err := s.FinishDelete("a"); err != nil {
		t.Fatal(err)
	}
	// 围栏留下了，索引里已经没有 a
	if st := stateOf(t, New(ud)); len(st.Conversations) != 1 {
		t.Fatalf("after delete: %s", st.Conversations)
	}

	// 模拟旧写入者把 a 又写回索引（带着它的预览和当前指针）
	idx := filepath.Join(ud, Dir, indexFile)
	if err := os.WriteFile(idx, []byte(
		`{"version":1,"current":"a","lastNomi":"a","conversations":[{"meta":{"id":"a","backend":"nomi"},"count":1},{"meta":{"id":"keep","backend":"nomi"},"count":1}]}`,
	), 0o600); err != nil {
		t.Fatal(err)
	}
	_ = os.WriteFile(filepath.Join(ud, Dir, previewsFile), []byte(`{"a":"resurrected"}`), 0o600)

	r := New(ud)
	st := stateOf(t, r)
	if len(st.Conversations) != 1 {
		t.Fatalf("fenced row resurrected: %s", st.Conversations)
	}
	if _, ok := st.Counts["a"]; ok {
		t.Fatalf("fenced row still counted: %+v", st.Counts)
	}
	if _, ok := st.Previews["a"]; ok {
		t.Fatalf("fenced row preview kept: %+v", st.Previews)
	}
	if st.Current != "" || st.LastNomi != "" {
		t.Fatalf("pointers still aim at a deleted conversation: %+v", st)
	}
	// 校正结果落盘：再来一次也看不到
	if again := stateOf(t, New(ud)); len(again.Conversations) != 1 {
		t.Fatalf("heal not persisted: %s", again.Conversations)
	}
	// 围栏仍然在（不能因为校正就把围栏清了）
	if _, err := os.Stat(filepath.Join(ud, Dir, deletedDir, "a.json")); err != nil {
		t.Fatalf("fence removed: %v", err)
	}
}

// 没有围栏时不动索引：只删了索引行（历史残留）的会话不会被顺手收养回来。
func TestHealKeepsOrphanMessageFileInvisible(t *testing.T) {
	ud := t.TempDir()
	s := New(ud)
	mustPut(t, s, `{"id":"a"}`, msgs(`{"id":"m1"}`))
	// 直接造一个只在磁盘上的消息文件（没有索引行、没有围栏）
	if err := os.WriteFile(
		filepath.Join(ud, Dir, messagesDir, "ghost.jsonl"),
		[]byte(`{"id":"m","content":"hi"}`+"\n"), 0o600,
	); err != nil {
		t.Fatal(err)
	}
	if st := stateOf(t, New(ud)); len(st.Conversations) != 1 {
		t.Fatalf("orphan adopted: %s", st.Conversations)
	}
}

// Heal 在启动时把索引按围栏校正一遍，且在没有围栏时是空操作。
func TestHealIsNoopWithoutFences(t *testing.T) {
	ud := t.TempDir()
	s := New(ud)
	mustPut(t, s, `{"id":"a"}`, msgs(`{"id":"m1"}`))
	before, err := os.ReadFile(filepath.Join(ud, Dir, indexFile))
	if err != nil {
		t.Fatal(err)
	}
	if err := New(ud).Heal(); err != nil {
		t.Fatal(err)
	}
	after, err := os.ReadFile(filepath.Join(ud, Dir, indexFile))
	if err != nil {
		t.Fatal(err)
	}
	if string(before) != string(after) {
		t.Fatalf("index rewritten without reason:\n%s\n---\n%s", before, after)
	}
}
