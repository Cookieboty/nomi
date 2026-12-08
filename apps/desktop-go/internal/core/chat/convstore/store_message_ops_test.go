package convstore

import (
	"encoding/json"
	"strings"
	"testing"
)

func TestStoreUpsertAndRemoveMessageAndCompactionPrunesOldSteps(t *testing.T) {
	s := New(t.TempDir())
	meta := json.RawMessage(`{"id":"c1","name":"test"}`)
	if _, err := s.Put(meta, []json.RawMessage{
		json.RawMessage(`{"id":"u1","role":"user","content":"q1"}`),
		json.RawMessage(`{"id":"a1","role":"assistant","content":"ans1","steps":"[{\"step\":1}]"}`),
		json.RawMessage(`{"id":"u2","role":"user","content":"q2"}`),
	}, nil); err != nil {
		t.Fatal(err)
	}

	// 同 id + role 更新（例如写入 memory）
	if err := s.UpsertMessage(UpsertMessageInput{
		ID:      "c1",
		Message: json.RawMessage(`{"id":"u2","role":"user","content":"q2","memory":{"text":"mem","ids":["m1"]}}`),
	}); err != nil {
		t.Fatal(err)
	}

	// 在 u2 之前插入有效压缩消息：a1 的旧 steps 应被剥离，同时保留消息内容
	if err := s.UpsertMessage(UpsertMessageInput{
		ID:       "c1",
		BeforeID: "u2",
		Message:  json.RawMessage(`{"id":"compact-1","role":"assistant","origin":"compaction","content":"summary text"}`),
	}); err != nil {
		t.Fatal(err)
	}

	// 在 u2 之后插入新回复（保留它的 steps）
	if err := s.UpsertMessage(UpsertMessageInput{
		ID:      "c1",
		AfterID: "u2",
		Message: json.RawMessage(`{"id":"a2","role":"assistant","content":"ans2","steps":"[{\"step\":2}]"}`),
	}); err != nil {
		t.Fatal(err)
	}

	msgs, err := s.Messages("c1", 0)
	if err != nil {
		t.Fatal(err)
	}
	if len(msgs) != 5 {
		t.Fatalf("expected 5 messages, got %d", len(msgs))
	}
	ids := make([]string, len(msgs))
	for i, m := range msgs {
		h, _ := parseMsgHeader(m)
		ids[i] = h.ID
	}
	wantOrder := "u1,a1,compact-1,u2,a2"
	if got := strings.Join(ids, ","); got != wantOrder {
		t.Fatalf("order mismatch: got %q want %q", got, wantOrder)
	}
	if strings.Contains(string(msgs[1]), `"steps"`) {
		t.Fatalf("expected old a1 steps to be pruned, got %s", msgs[1])
	}
	if !strings.Contains(string(msgs[3]), `"memory"`) {
		t.Fatalf("expected u2 memory update to persist, got %s", msgs[3])
	}
	if !strings.Contains(string(msgs[4]), `"steps"`) {
		t.Fatalf("expected new a2 steps to remain, got %s", msgs[4])
	}

	// 删除 a1
	if err := s.RemoveMessage("c1", "a1", nil, nil); err != nil {
		t.Fatal(err)
	}
	msgs, err = s.Messages("c1", 0)
	if err != nil {
		t.Fatal(err)
	}
	if len(msgs) != 4 {
		t.Fatalf("expected 4 messages after remove, got %d", len(msgs))
	}
	st, err := s.State()
	if err != nil {
		t.Fatal(err)
	}
	if st.Counts["c1"] != 4 {
		t.Fatalf("expected count=4, got %d", st.Counts["c1"])
	}

	// Max 截断与 Append 压缩剥离
	if err := s.UpsertMessage(UpsertMessageInput{
		ID:      "c1",
		Message: json.RawMessage(`{"id":"u3","role":"user","content":"q3"}`),
		Max:     3,
	}); err != nil {
		t.Fatal(err)
	}
	msgs, err = s.Messages("c1", 0)
	if err != nil {
		t.Fatal(err)
	}
	if len(msgs) != 3 {
		t.Fatalf("expected 3 messages after Max trim, got %d", len(msgs))
	}

	if err := s.Append(AppendInput{
		ID:       "c1",
		Messages: []json.RawMessage{json.RawMessage(`{"id":"compact-2","role":"assistant","origin":"compaction","content":"summary 2"}`)},
	}); err != nil {
		t.Fatal(err)
	}
	msgs, err = s.Messages("c1", 0)
	if err != nil {
		t.Fatal(err)
	}
	for _, m := range msgs[:len(msgs)-1] {
		if strings.Contains(string(m), `"steps"`) {
			t.Fatalf("expected Append compaction to prune earlier steps, got %s", m)
		}
	}
}
