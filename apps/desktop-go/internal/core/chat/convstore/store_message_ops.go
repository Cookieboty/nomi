package convstore

import (
	"bytes"
	"encoding/json"
	"strings"

	"github.com/Cookieboty/nomi-ai/apps/desktop-go/internal/core/foundation/utils"
)

// UpsertMessageInput 见 conversations.upsertMessage
type UpsertMessageInput struct {
	ID       string
	Message  json.RawMessage
	AfterID  string
	BeforeID string
	Meta     json.RawMessage
	Preview  *string
	Max      int
}

type msgHeader struct {
	ID      string `json:"id"`
	Role    string `json:"role"`
	Origin  string `json:"origin"`
	Content string `json:"content"`
}

func parseMsgHeader(raw json.RawMessage) (msgHeader, bool) {
	var h msgHeader
	if json.Unmarshal(raw, &h) != nil {
		return msgHeader{}, false
	}
	return h, true
}

func isValidCompactionMsg(raw json.RawMessage) bool {
	h, ok := parseMsgHeader(raw)
	return ok && h.Origin == "compaction" && strings.TrimSpace(h.Content) != ""
}

// StripMessageSteps 剥离单条消息 JSON 中的 steps 字段（用于释放已被压缩覆盖的历史载荷）。
func StripMessageSteps(raw json.RawMessage) json.RawMessage {
	if !bytes.Contains(raw, []byte(`"steps"`)) {
		return raw
	}
	var obj map[string]json.RawMessage
	if json.Unmarshal(raw, &obj) != nil {
		return raw
	}
	if _, has := obj["steps"]; !has {
		return raw
	}
	delete(obj, "steps")
	b, err := json.Marshal(obj)
	if err != nil {
		return raw
	}
	return b
}

// StripStepsBeforeLastCompaction 找到最后一条有效压缩消息，剥离其之前所有消息的 steps。
func StripStepsBeforeLastCompaction(msgs []json.RawMessage) ([]json.RawMessage, bool) {
	compIdx := -1
	for i := len(msgs) - 1; i >= 0; i-- {
		if isValidCompactionMsg(msgs[i]) {
			compIdx = i
			break
		}
	}
	if compIdx <= 0 {
		return msgs, false
	}
	return stripStepsBeforeIndex(msgs, compIdx)
}

func stripStepsBeforeIndex(msgs []json.RawMessage, limit int) ([]json.RawMessage, bool) {
	if limit <= 0 {
		return msgs, false
	}
	if limit > len(msgs) {
		limit = len(msgs)
	}
	changed := false
	var out []json.RawMessage
	for i := 0; i < limit; i++ {
		stripped := StripMessageSteps(msgs[i])
		if len(stripped) != len(msgs[i]) || !bytes.Equal(stripped, msgs[i]) {
			if out == nil {
				out = make([]json.RawMessage, len(msgs))
				copy(out, msgs)
			}
			out[i] = stripped
			changed = true
		}
	}
	if !changed {
		return msgs, false
	}
	return out, true
}

func findMessageIndex(msgs []json.RawMessage, targetID string) int {
	if targetID == "" {
		return -1
	}
	for i := len(msgs) - 1; i >= 0; i-- {
		if h, ok := parseMsgHeader(msgs[i]); ok && h.ID == targetID {
			return i
		}
	}
	return -1
}

// UpsertMessage 单条写入或原地更新消息（支持 beforeId / afterId 锚点插入与压缩后旧 steps 清理）。
func (s *Store) UpsertMessage(in UpsertMessageInput) error {
	if !ValidID(in.ID) {
		return ErrBadID
	}
	msg, err := compactObject(in.Message)
	if err != nil {
		return err
	}
	var meta json.RawMessage
	if len(in.Meta) > 0 {
		if meta, _, err = normMeta(in.Meta, in.ID); err != nil {
			return err
		}
	}
	done, lockErr := s.lockStore()
	if lockErr != nil {
		return lockErr
	}
	defer done()
	if err := s.legacyWritable(in.ID); err != nil {
		return err
	}
	if err := s.load(); err != nil {
		return err
	}
	idx, ok := s.pos[in.ID]
	if !ok {
		return ErrNotFound
	}
	path := s.msgPath(in.ID)
	msgs, err := readLines(path)
	if err != nil {
		return err
	}
	hdr, _ := parseMsgHeader(msg)
	filtered := make([]json.RawMessage, 0, len(msgs)+1)
	for _, m := range msgs {
		if hdr.ID != "" {
			if mh, ok := parseMsgHeader(m); ok && mh.ID == hdr.ID && mh.Role == hdr.Role {
				continue
			}
		}
		filtered = append(filtered, m)
	}
	insertAt := len(filtered)
	if in.BeforeID != "" {
		if pos := findMessageIndex(filtered, in.BeforeID); pos >= 0 {
			insertAt = pos
		}
	} else if in.AfterID != "" {
		if pos := findMessageIndex(filtered, in.AfterID); pos >= 0 {
			insertAt = pos + 1
		}
	}
	next := make([]json.RawMessage, 0, len(filtered)+1)
	next = append(next, filtered[:insertAt]...)
	next = append(next, msg)
	next = append(next, filtered[insertAt:]...)
	if isValidCompactionMsg(msg) && insertAt > 0 {
		next, _ = stripStepsBeforeIndex(next, insertAt)
	}
	if in.Max > 0 && len(next) > in.Max {
		next = next[len(next)-in.Max:]
	}
	data, err := encodeLines(next)
	if err != nil {
		return err
	}
	if err := utils.WritePrivateFileAtomic(path, data); err != nil {
		return err
	}
	e := &s.doc.Conversations[idx]
	e.Count = len(next)
	if meta != nil {
		e.Meta = meta
	}
	if s.setPreview(in.ID, in.Preview) {
		if err := s.writePreviews(); err != nil {
			return err
		}
	}
	return s.writeIndex()
}

// RemoveMessage 按 messageId 删除单条消息并更新计数与索引。
func (s *Store) RemoveMessage(id, messageID string, meta json.RawMessage, preview *string) error {
	if !ValidID(id) {
		return ErrBadID
	}
	var err error
	if len(meta) > 0 {
		if meta, _, err = normMeta(meta, id); err != nil {
			return err
		}
	}
	done, lockErr := s.lockStore()
	if lockErr != nil {
		return lockErr
	}
	defer done()
	if err := s.legacyWritable(id); err != nil {
		return err
	}
	if err := s.load(); err != nil {
		return err
	}
	idx, ok := s.pos[id]
	if !ok {
		return ErrNotFound
	}
	path := s.msgPath(id)
	msgs, err := readLines(path)
	if err != nil {
		return err
	}
	next := make([]json.RawMessage, 0, len(msgs))
	removed := false
	for _, m := range msgs {
		if mh, ok := parseMsgHeader(m); ok && mh.ID == messageID {
			removed = true
			continue
		}
		next = append(next, m)
	}
	if removed {
		data, err := encodeLines(next)
		if err != nil {
			return err
		}
		if err := utils.WritePrivateFileAtomic(path, data); err != nil {
			return err
		}
		s.doc.Conversations[idx].Count = len(next)
	}
	if meta != nil {
		s.doc.Conversations[idx].Meta = meta
	}
	previewChanged := s.setPreview(id, preview)
	if previewChanged {
		if err := s.writePreviews(); err != nil {
			return err
		}
	}
	if removed || meta != nil || previewChanged {
		return s.writeIndex()
	}
	return nil
}
