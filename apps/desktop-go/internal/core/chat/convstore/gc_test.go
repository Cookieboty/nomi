package convstore

import (
	"encoding/json"
	"os"
	"path/filepath"
	"strconv"
	"testing"
	"time"
)

func listedIDs(st State) map[string]bool {
	out := map[string]bool{}
	for _, raw := range st.Conversations {
		out[metaID(raw)] = true
	}
	return out
}

func ms(v int64) string { return strconv.FormatInt(v, 10) }

func ptr(s string) *string { return &s }

// 空壳（0 条、没有 CLI 标签、不是当前会话、建了超过宽限期）才收；其余一律留着。
func TestGCReapsOnlyStaleEmptyShells(t *testing.T) {
	ud := t.TempDir()
	s := New(ud)
	now := time.Now()
	old := now.Add(-48 * time.Hour).UnixMilli()
	fresh := now.Add(-time.Minute).UnixMilli()

	mustPut(t, s, `{"id":"old-empty","name":"新对话","createdAt":`+ms(old)+`}`, nil)
	mustPut(t, s, `{"id":"fresh-empty","name":"新对话","createdAt":`+ms(fresh)+`}`, nil)
	mustPut(t, s, `{"id":"old-cli","name":"CLI 壳","createdAt":`+ms(old)+`,"tabId":"tab-1"}`, nil)
	mustPut(t, s, `{"id":"old-managed","name":"托管快照","createdAt":`+ms(old)+`}`, nil)
	writeFile(t, filepath.Join(ud, Dir, "managed-v2", "old-managed.json"), `{"Version":1}`)
	mustPut(t, s, `{"id":"chatted","name":"聊过","createdAt":`+ms(old)+`}`, msgs(`{"id":"m1","role":"user","content":"hi"}`))
	mustPut(t, s, `{"id":"current","name":"新对话","createdAt":`+ms(old)+`}`, nil)
	if err := s.SetPointers(ptr("current"), nil); err != nil {
		t.Fatal(err)
	}

	got, err := s.GC(now)
	if err != nil {
		t.Fatal(err)
	}
	if len(got.EmptyShells) != 1 || got.EmptyShells[0] != "old-empty" {
		t.Fatalf("reaped %v, want [old-empty]", got.EmptyShells)
	}
	// 重启后看结果：只有 old-empty 没了，消息文件也一起收走
	after := New(ud)
	have := listedIDs(stateOf(t, after))
	for _, id := range []string{"fresh-empty", "old-cli", "old-managed", "chatted", "current"} {
		if !have[id] {
			t.Fatalf("%s was reaped from the list", id)
		}
	}
	if have["old-empty"] {
		t.Fatal("old-empty still listed")
	}
	if _, err := os.Stat(filepath.Join(ud, Dir, messagesDir, "old-empty.jsonl")); !os.IsNotExist(err) {
		t.Fatalf("empty shell messages file kept: %v", err)
	}
	if c := contents(t, after, "chatted"); len(c) != 1 {
		t.Fatalf("chatted content lost: %v", c)
	}
}

// 当前 / 最近会话、以及没有创建时间的行，空着也不收：那可能正是用户准备开口的那一个。
func TestGCKeepsPointersAndUndatedRows(t *testing.T) {
	ud := t.TempDir()
	s := New(ud)
	old := time.Now().Add(-72 * time.Hour).UnixMilli()
	mustPut(t, s, `{"id":"recent","name":"N","createdAt":`+ms(old)+`}`, nil)
	mustPut(t, s, `{"id":"undated","name":"U"}`, nil)
	if err := s.SetPointers(nil, ptr("recent")); err != nil {
		t.Fatal(err)
	}
	got, err := s.GC(time.Now())
	if err != nil {
		t.Fatal(err)
	}
	if len(got.EmptyShells) != 0 {
		t.Fatalf("reaped %v", got.EmptyShells)
	}
	if have := listedIDs(stateOf(t, New(ud))); !have["recent"] || !have["undated"] {
		t.Fatalf("state %v", have)
	}
}

// previews 只收"彻底没有归属"的；有消息文件的历史孤儿不动（它只是不在列表里，内容留着）。
func TestGCCleansOrphanPreviewsButKeepsOrphanMessageFiles(t *testing.T) {
	ud := t.TempDir()
	dir := filepath.Join(ud, Dir)
	if err := os.MkdirAll(filepath.Join(dir, messagesDir), 0o700); err != nil {
		t.Fatal(err)
	}
	writeFile(t, filepath.Join(dir, indexFile), `{"version":1,"conversations":[{"meta":{"id":"alive","name":"A"},"count":1}]}`)
	writeFile(t, filepath.Join(dir, previewsFile), `{"alive":"问了一句","ghost":"早就没有这个会话了","orphan":"很久以前"}`)
	writeFile(t, filepath.Join(dir, messagesDir, "alive.jsonl"), `{"id":"m","role":"user","content":"x"}`+"\n")
	// 历史孤儿：有消息文件、preview 还在，但没有索引行也没有围栏
	orphan := filepath.Join(dir, messagesDir, "orphan.jsonl")
	writeFile(t, orphan, `{"id":"o","role":"user","content":"很久以前"}`+"\n")

	got, err := New(ud).GC(time.Now())
	if err != nil {
		t.Fatal(err)
	}
	if len(got.OrphanPreviews) != 1 || got.OrphanPreviews[0] != "ghost" {
		t.Fatalf("orphan previews %v, want [ghost]", got.OrphanPreviews)
	}
	raw, err := os.ReadFile(filepath.Join(dir, previewsFile))
	if err != nil {
		t.Fatal(err)
	}
	var keep map[string]string
	if err := json.Unmarshal(raw, &keep); err != nil {
		t.Fatal(err)
	}
	if _, ok := keep["alive"]; !ok {
		t.Fatal("live preview removed")
	}
	if _, ok := keep["orphan"]; !ok {
		t.Fatal("orphan preview removed: 历史孤儿不该被这次清理动到")
	}
	if _, ok := keep["ghost"]; ok {
		t.Fatal("ghost preview kept")
	}
	if _, err := os.Stat(orphan); err != nil {
		t.Fatalf("orphan message file removed: %v", err)
	}
}

// 会话已经彻底不在了的 per-会话锁文件才删；索引里的、还有 managed 快照 / 消息文件 / detached
// 记录的不动。永久删除过的会话只留围栏、不再有任何数据，锁文件也是死的，一并收掉。
func TestGCCleansStaleSessionLocks(t *testing.T) {
	ud := t.TempDir()
	s := New(ud)
	mustPut(t, s, `{"id":"alive","name":"A","createdAt":1}`, msgs(`{"id":"m","role":"user","content":"x"}`))
	lockDir := filepath.Join(ud, Dir, "managed-v2")
	if err := os.MkdirAll(lockDir, 0o700); err != nil {
		t.Fatal(err)
	}
	for _, id := range []string{"alive", "dead", "fenced", "snapshot", "detached"} {
		writeFile(t, filepath.Join(lockDir, id+".lock"), "")
	}
	// snapshot 还有 managed 快照，detached 还有一条 detached 记录（正文在那）——都算还活着
	writeFile(t, filepath.Join(lockDir, "snapshot.json"), `{"Version":1}`)
	writeFile(t, filepath.Join(ud, Dir, "detached", "detached.json"), `{"backend":"claude","tabId":"t1"}`)
	// 永久删除过的会话：只剩围栏，锁文件该一起收掉
	if err := s.BeginDelete("fenced"); err != nil {
		t.Fatal(err)
	}

	got, err := s.GC(time.Now())
	if err != nil {
		t.Fatal(err)
	}
	if len(got.StaleLocks) != 2 || got.StaleLocks[0] != "dead" || got.StaleLocks[1] != "fenced" {
		t.Fatalf("stale locks %v, want [dead fenced]", got.StaleLocks)
	}
	for _, id := range []string{"alive", "snapshot", "detached"} {
		if _, err := os.Stat(filepath.Join(lockDir, id+".lock")); err != nil {
			t.Fatalf("%s lock removed: %v", id, err)
		}
	}
	for _, id := range []string{"dead", "fenced"} {
		if _, err := os.Stat(filepath.Join(lockDir, id+".lock")); !os.IsNotExist(err) {
			t.Fatalf("%s lock kept: %v", id, err)
		}
	}
}

// 新会话闭环：只要没被永久删除，重启后一定还在，磁盘上也不留"有内容却没有索引行"的文件。
func TestNewConversationStaysAcrossRestartsAndWrites(t *testing.T) {
	ud := t.TempDir()
	s := New(ud)
	id, err := s.Put(raw(`{"id":"c_new","name":"新对话","createdAt":`+ms(time.Now().UnixMilli())+`}`), nil, nil)
	if err != nil {
		t.Fatal(err)
	}
	if err := s.Append(AppendInput{ID: id, Messages: msgs(`{"id":"m1","role":"user","content":"第一句"}`)}); err != nil {
		t.Fatal(err)
	}
	if err := s.Replace(id, msgs(`{"id":"m1","role":"user","content":"第一句改过"}`), nil, nil); err != nil {
		t.Fatal(err)
	}
	// 空壳清理、围栏校正、重启都不该把它弄丢
	if _, err := New(ud).GC(time.Now()); err != nil {
		t.Fatal(err)
	}
	if err := New(ud).Heal(); err != nil {
		t.Fatal(err)
	}
	after := New(ud)
	if c := contents(t, after, id); len(c) != 1 {
		t.Fatalf("content lost after restart: %v", c)
	}
	if !listedIDs(stateOf(t, after))[id] {
		t.Fatal("row lost after restart")
	}
	assertClosedLoop(t, ud)
}

// assertClosedLoop：磁盘上每个有内容的 messages/*.jsonl，要么在索引里，要么有一条永久删除围栏
// （围栏说明删除还没跑完）。出现第三种情况说明有写入路径丢了索引行却没删文件。
func assertClosedLoop(t *testing.T, ud string) {
	t.Helper()
	dir := filepath.Join(ud, Dir)
	s := New(ud)
	listed := listedIDs(stateOf(t, s))
	fences, ok := s.deletionFences()
	if !ok {
		t.Fatal("fences unreadable")
	}
	ents, err := os.ReadDir(filepath.Join(dir, messagesDir))
	if err != nil && !os.IsNotExist(err) {
		t.Fatal(err)
	}
	for _, de := range ents {
		name := de.Name()
		if !hasJSONLSuffix(name) {
			continue
		}
		id := name[:len(name)-len(".jsonl")]
		if listed[id] || fences[id] {
			continue
		}
		if fi, err := de.Info(); err != nil || fi.Size() == 0 {
			continue
		}
		t.Fatalf("%s has messages on disk but no index row and no fence", id)
	}
}

func hasJSONLSuffix(name string) bool {
	const suffix = ".jsonl"
	return len(name) > len(suffix) && name[len(name)-len(suffix):] == suffix
}

func writeFile(t *testing.T, path, body string) {
	t.Helper()
	if dir := filepath.Dir(path); dir != "" {
		if err := os.MkdirAll(dir, 0o700); err != nil {
			t.Fatal(err)
		}
	}
	if err := os.WriteFile(path, []byte(body), 0o600); err != nil {
		t.Fatal(err)
	}
}
