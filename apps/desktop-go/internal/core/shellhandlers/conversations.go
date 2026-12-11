package shellhandlers

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"log"
	"sync"
	"time"

	"github.com/Cookieboty/nomi-ai/apps/desktop-go/internal/contract"
	"github.com/Cookieboty/nomi-ai/apps/desktop-go/internal/contract/gen"
	"github.com/Cookieboty/nomi-ai/apps/desktop-go/internal/core/chat/convstore"
	"github.com/Cookieboty/nomi-ai/apps/desktop-go/internal/core/chat/mainchat"
)

// OnConversationDeleted：会话删掉时收起还挂着的提问、中止这一轮（main 里接上）
var OnConversationResourcesDeleted func(string) error

var OnConversationDeleted func(id string)

// ConversationWrites 记会话写入的进行情况：退出前（宿主的 OnShutdown）用 WaitIdle 等对话窗口排着的
// 写入写完。视图的写队列一次发一个、前一个回来后立刻发下一个，所以「没有进行中的、且安静了 quiet」
// 就说明队列空了。
type ConversationWrites struct {
	mu       sync.Mutex
	inflight int
	last     time.Time
}

func (w *ConversationWrites) begin() {
	w.mu.Lock()
	w.inflight++
	w.last = time.Now()
	w.mu.Unlock()
}

func (w *ConversationWrites) end() {
	w.mu.Lock()
	w.inflight--
	w.last = time.Now()
	w.mu.Unlock()
}

func (w *ConversationWrites) idle(quiet time.Duration) bool {
	w.mu.Lock()
	defer w.mu.Unlock()
	return w.inflight == 0 && (w.last.IsZero() || time.Since(w.last) >= quiet)
}

// WaitIdle 等到没有进行中的会话写入、且最近 quiet 内没有新的写入，最多等 max；返回是否等到了。
// 最近没写过的话立刻返回（退出不变慢）。
func (w *ConversationWrites) WaitIdle(max, quiet time.Duration) bool {
	if w == nil {
		return true
	}
	deadline := time.Now().Add(max)
	for !w.idle(quiet) {
		if !time.Now().Before(deadline) {
			return false
		}
		time.Sleep(10 * time.Millisecond)
	}
	return true
}

func toRawMessages(msgs []any) ([]json.RawMessage, error) {
	if msgs == nil {
		return nil, nil
	}
	out := make([]json.RawMessage, len(msgs))
	for i, m := range msgs {
		b, err := json.Marshal(m)
		if err != nil {
			return nil, err
		}
		out[i] = b
	}
	return out, nil
}

func strVal(p *string) string {
	if p == nil {
		return ""
	}
	return *p
}

// InstallConversations 挂 conversations.*（对话窗口的会话存储，userData/conversations/）。
// 每次写完推 conversations.changed（带调用方传的 source），别的窗口据此重新取索引。
// 返回写入的进行情况（退出前等写完）。
func InstallConversations(r *contract.Router, s *convstore.Store, runtimes ...*mainchat.Registry) *ConversationWrites {
	return InstallConversationsWith(r, s, nil, runtimes...)
}

// ConversationListeners：会话存储写入后的监听器（供手机控制面等同进程消费者实时增量推送）。
type ConversationListeners struct {
	mu      sync.Mutex
	nextID  uint64
	changed []struct {
		id uint64
		fn func([]string)
	}
}

// AddChanged：注册会话变更回调（返回取消函数）。
func (l *ConversationListeners) AddChanged(fn func([]string)) func() {
	if l == nil || fn == nil {
		return func() {}
	}
	l.mu.Lock()
	l.nextID++
	id := l.nextID
	l.changed = append(l.changed, struct {
		id uint64
		fn func([]string)
	}{id: id, fn: fn})
	l.mu.Unlock()
	return func() {
		l.mu.Lock()
		for i, item := range l.changed {
			if item.id == id {
				l.changed = append(l.changed[:i], l.changed[i+1:]...)
				break
			}
		}
		l.mu.Unlock()
	}
}

func (l *ConversationListeners) notify(ids ...string) {
	if l == nil || len(ids) == 0 {
		return
	}
	clean := make([]string, 0, len(ids))
	for _, id := range ids {
		if id != "" {
			clean = append(clean, id)
		}
	}
	if len(clean) == 0 {
		return
	}
	l.mu.Lock()
	fns := make([]func([]string), len(l.changed))
	for i, item := range l.changed {
		fns[i] = item.fn
	}
	l.mu.Unlock()
	for _, fn := range fns {
		fn(clean)
	}
}

// InstallConversationsWith 挂 conversations.* 并在写入成功后通知 listeners（若有）。
func InstallConversationsWith(r *contract.Router, s *convstore.Store, listeners *ConversationListeners, runtimes ...*mainchat.Registry) *ConversationWrites {
	w := &ConversationWrites{}
	emit := func(source string, index bool, ids ...string) {
		if ids == nil {
			ids = []string{}
		}
		r.EmitTo("conversations.changed", map[string]any{"source": source, "ids": ids, "index": index}, "chat")
		listeners.notify(ids...)
	}
	fail := func(err error) error {
		switch {
		case errors.Is(err, convstore.ErrManaged):
			return &contract.Error{Code: "CONVERSATION_MANAGED", Message: err.Error()}
		case errors.Is(err, convstore.ErrNotFound):
			return &contract.Error{Code: "CONVERSATION_NOT_FOUND", Message: err.Error()}
		case errors.Is(err, convstore.ErrBadID), errors.Is(err, convstore.ErrBadMessage):
			return &contract.Error{Code: "BAD_INPUT", Message: err.Error()}
		}
		return err
	}

	contract.CallTyped(r, gen.ProcConversationsState, func(context.Context, contract.Caller, gen.ConversationsStateInputT) (gen.ConversationsStateOutputT, error) {
		st, err := s.State()
		if err != nil {
			log.Printf("[conversations] state failed: %v", err)
			return gen.ConversationsStateOutputT{}, fail(err)
		}
		if len(st.CorruptManaged) > 0 {
			log.Printf("[conversations] isolated %d corrupt managed conversation(s): %v", len(st.CorruptManaged), st.CorruptManaged)
		}
		out, err := contract.Transcode[gen.ConversationsStateOutputT](st)
		if err != nil {
			return gen.ConversationsStateOutputT{}, err
		}
		out.Conversations = contract.NonNilSlice(out.Conversations)
		if out.Previews == nil {
			out.Previews = map[string]string{}
		}
		if out.Counts == nil {
			out.Counts = map[string]int64{}
		}
		return out, nil
	})
	contract.CallTyped(r, gen.ProcConversationsMessages, func(_ context.Context, _ contract.Caller, in gen.ConversationsMessagesInputT) (gen.ConversationsMessagesOutputT, error) {
		limit := 0
		if in.Limit != nil {
			limit = int(*in.Limit)
		}
		beforeID := ""
		if in.BeforeId != nil {
			beforeID = *in.BeforeId
		}
		beforeSeq := 0
		if in.BeforeSeq != nil {
			beforeSeq = int(*in.BeforeSeq)
		}
		view := "full"
		if in.View != nil && *in.View != "" {
			view = *in.View
		}
		maxBytes := 0
		if in.MaxBytes != nil {
			maxBytes = int(*in.MaxBytes)
		}
		// 有 limit / 向上游标时走 MessagesWindow（尾部窗口或 before 之前的一页）；否则整份 Messages。
		var msgs []json.RawMessage
		var startSeq, total int
		var more bool
		var err error
		if limit > 0 || beforeID != "" || beforeSeq > 0 {
			msgs, startSeq, more, total, err = s.MessagesWindow(in.Id, beforeSeq, beforeID, limit)
		} else {
			msgs, err = s.Messages(in.Id, 0)
			total = len(msgs)
			startSeq = 1
			if total == 0 {
				startSeq = 0
			}
		}
		if err != nil {
			log.Printf("[conversations] messages(%s) failed: %v", in.Id, err)
			return gen.ConversationsMessagesOutputT{}, fail(err)
		}
		msgs = slimMessagesForView(msgs, view)
		var truncated bool
		var dropped int
		msgs, dropped, truncated = fitMessageBytes(msgs, maxBytes)
		if truncated {
			more = true
			if startSeq > 0 {
				startSeq += dropped
			}
		}
		n := messageBytes(msgs)
		payload := map[string]any{"messages": msgs, "bytes": n}
		if total > 0 || len(msgs) == 0 {
			payload["total"] = total
		}
		if startSeq > 0 {
			payload["startSeq"] = startSeq
		}
		if more || truncated {
			payload["more"] = true
		}
		if truncated {
			payload["truncated"] = true
		}
		out, err := contract.Transcode[gen.ConversationsMessagesOutputT](payload)
		if err != nil {
			return gen.ConversationsMessagesOutputT{}, err
		}
		out.Messages = contract.NonNilSlice(out.Messages)
		return out, nil
	})
	contract.CallTyped(r, gen.ProcConversationsAppend, func(_ context.Context, _ contract.Caller, in gen.ConversationsAppendInputT) (gen.ConversationsAppendOutputT, error) {
		w.begin()
		defer w.end()
		msgs, err := toRawMessages(in.Messages)
		if err != nil {
			return nil, badInput(err)
		}
		var meta json.RawMessage
		if in.Meta != nil {
			if meta, err = json.Marshal(in.Meta); err != nil {
				return nil, badInput(err)
			}
		}
		maxN := 0
		if in.Max != nil {
			maxN = int(*in.Max)
		}
		if err := s.Append(convstore.AppendInput{ID: in.Id, Messages: msgs, Meta: meta, Preview: in.Preview, Max: maxN}); err != nil {
			return nil, fail(err)
		}
		emit(strVal(in.Source), len(meta) > 0, in.Id)
		return nil, nil
	})
	contract.CallTyped(r, gen.ProcConversationsReplace, func(_ context.Context, _ contract.Caller, in gen.ConversationsReplaceInputT) (gen.ConversationsReplaceOutputT, error) {
		w.begin()
		defer w.end()
		msgs, err := toRawMessages(in.Messages)
		if err != nil {
			return nil, badInput(err)
		}
		if msgs == nil {
			msgs = []json.RawMessage{}
		}
		var meta json.RawMessage
		if in.Meta != nil {
			if meta, err = json.Marshal(in.Meta); err != nil {
				return nil, badInput(err)
			}
		}
		if err := s.Replace(in.Id, msgs, meta, in.Preview); err != nil {
			return nil, fail(err)
		}
		emit(strVal(in.Source), len(meta) > 0, in.Id)
		return nil, nil
	})
	contract.CallTyped(r, gen.ProcConversationsUpsertMessage, func(_ context.Context, _ contract.Caller, in gen.ConversationsUpsertMessageInputT) (gen.ConversationsUpsertMessageOutputT, error) {
		w.begin()
		defer w.end()
		msg, err := json.Marshal(in.Message)
		if err != nil {
			return nil, badInput(err)
		}
		var meta json.RawMessage
		if in.Meta != nil {
			if meta, err = json.Marshal(in.Meta); err != nil {
				return nil, badInput(err)
			}
		}
		maxN := 0
		if in.Max != nil {
			maxN = int(*in.Max)
		}
		if err := s.UpsertMessage(convstore.UpsertMessageInput{
			ID:       in.Id,
			Message:  msg,
			AfterID:  strVal(in.AfterId),
			BeforeID: strVal(in.BeforeId),
			Meta:     meta,
			Preview:  in.Preview,
			Max:      maxN,
		}); err != nil {
			return nil, fail(err)
		}
		emit(strVal(in.Source), len(meta) > 0, in.Id)
		return nil, nil
	})
	contract.CallTyped(r, gen.ProcConversationsRemoveMessage, func(_ context.Context, _ contract.Caller, in gen.ConversationsRemoveMessageInputT) (gen.ConversationsRemoveMessageOutputT, error) {
		w.begin()
		defer w.end()
		var meta json.RawMessage
		if in.Meta != nil {
			var err error
			if meta, err = json.Marshal(in.Meta); err != nil {
				return nil, badInput(err)
			}
		}
		if err := s.RemoveMessage(in.Id, in.MessageId, meta, in.Preview); err != nil {
			return nil, fail(err)
		}
		emit(strVal(in.Source), len(meta) > 0, in.Id)
		return nil, nil
	})
	contract.CallTyped(r, gen.ProcConversationsPut, func(_ context.Context, _ contract.Caller, in gen.ConversationsPutInputT) (gen.ConversationsPutOutputT, error) {
		w.begin()
		defer w.end()
		meta, err := json.Marshal(in.Meta)
		if err != nil {
			return nil, badInput(err)
		}
		msgs, err := toRawMessages(in.Messages)
		if err != nil {
			return nil, badInput(err)
		}
		if err := s.RestoreNativeAttachments(meta); err != nil {
			return nil, fail(err)
		}
		id, err := s.Put(meta, msgs, in.Preview)
		if err != nil {
			return nil, fail(err)
		}
		emit(strVal(in.Source), true, id)
		return nil, nil
	})
	contract.CallTyped(r, gen.ProcConversationsDelete, func(_ context.Context, _ contract.Caller, in gen.ConversationsDeleteInputT) (gen.ConversationsDeleteOutputT, error) {
		w.begin()
		defer w.end()
		if err := s.ReconcileLegacyImages(); err != nil {
			log.Printf("[conversations] delete %s: legacy image reconcile failed: %v", in.Id, err)
			return nil, fail(err)
		}
		if err := s.BeginDelete(in.Id); err != nil {
			log.Printf("[conversations] delete %s: fence failed: %v", in.Id, err)
			return nil, fail(err)
		}
		log.Printf("[conversations] delete %s: fence written", in.Id)
		emit(strVal(in.Source), true, in.Id)
		if OnConversationDeleted != nil {
			OnConversationDeleted(in.Id)
		}
		// The asset fence also rejects late uploads and generated-image callbacks.
		result, err := s.Assets().Delete(in.Id)
		if recordErr := s.RecordAssetCleanup(in.Id, result); recordErr != nil {
			log.Printf("[conversations] delete %s: asset cleanup record failed: %v", in.Id, recordErr)
			return nil, fail(recordErr)
		}
		if err != nil {
			log.Printf("[conversations] delete %s: assets failed: %v", in.Id, err)
			return nil, fail(err)
		}
		if len(runtimes) > 0 {
			err := runtimes[0].Delete(in.Id)
			if err != nil && !errors.Is(err, convstore.ErrNotFound) && !errors.Is(err, convstore.ErrDeleted) && !errors.Is(err, convstore.ErrManagedCorrupt) {
				return nil, runtimeFail(err)
			}
		}
		if err := s.PurgeDeleted(in.Id); err != nil {
			log.Printf("[conversations] delete %s: purge failed: %v", in.Id, err)
			return nil, fail(err)
		}
		if OnConversationResourcesDeleted != nil {
			if err := OnConversationResourcesDeleted(in.Id); err != nil {
				log.Printf("[conversations] delete %s: resources failed: %v", in.Id, err)
				return nil, fail(err)
			}
		}
		if err := s.FinishDelete(in.Id); err != nil {
			log.Printf("[conversations] delete %s: finish failed: %v", in.Id, err)
			return nil, fail(err)
		}
		log.Printf("[conversations] delete %s: purged and finished", in.Id)
		emit(strVal(in.Source), true, in.Id)
		return nil, nil
	})
	contract.CallTypedWithRaw(r, gen.ProcConversationsSetPointers, func(_ context.Context, _ contract.Caller, in gen.ConversationsSetPointersInputT, raw json.RawMessage) (gen.ConversationsSetPointersOutputT, error) {
		w.begin()
		defer w.end()
		var rawFields struct {
			Current  json.RawMessage `json:"current"`
			LastNomi json.RawMessage `json:"lastNomi"`
		}
		if trimmed := bytes.TrimSpace(raw); len(trimmed) > 0 && !bytes.Equal(trimmed, []byte("null")) {
			if err := json.Unmarshal(trimmed, &rawFields); err != nil {
				return nil, badInput(err)
			}
		}
		cur, err := pointer(rawFields.Current)
		if err != nil {
			return nil, badInput(err)
		}
		last, err := pointer(rawFields.LastNomi)
		if err != nil {
			return nil, badInput(err)
		}
		if err := s.SetPointers(cur, last); err != nil {
			return nil, fail(err)
		}
		emit(strVal(in.Source), true)
		return nil, nil
	})
	contract.CallTyped(r, gen.ProcConversationsImport, func(_ context.Context, _ contract.Caller, in gen.ConversationsImportInputT) (gen.ConversationsImportOutputT, error) {
		w.begin()
		defer w.end()
		meta, err := json.Marshal(in.Meta)
		if err != nil {
			return gen.ConversationsImportOutputT{}, badInput(err)
		}
		msgs, err := toRawMessages(in.Messages)
		if err != nil {
			return gen.ConversationsImportOutputT{}, badInput(err)
		}
		ok, err := s.Import(convstore.ImportInput{Meta: meta, Messages: msgs, Preview: in.Preview, First: in.First, Final: in.Final})
		if err != nil {
			return gen.ConversationsImportOutputT{}, fail(err)
		}
		return gen.ConversationsImportOutputT{Imported: ok}, nil
	})
	contract.CallTyped(r, gen.ProcConversationsMarkMigrated, func(_ context.Context, _ contract.Caller, in gen.ConversationsMarkMigratedInputT) (gen.ConversationsMarkMigratedOutputT, error) {
		w.begin()
		defer w.end()
		if err := s.MarkMigrated(int(in.Count)); err != nil {
			return nil, err
		}
		emit("", true)
		return nil, nil
	})
	return w
}

// pointer：字段没传 = 不变（nil），null = 清空（""），字符串 = 设成它
func pointer(raw json.RawMessage) (convstore.Pointer, error) {
	if len(raw) == 0 {
		return nil, nil
	}
	if string(raw) == "null" {
		empty := ""
		return &empty, nil
	}
	var v string
	if err := json.Unmarshal(raw, &v); err != nil {
		return nil, err
	}
	return &v, nil
}
