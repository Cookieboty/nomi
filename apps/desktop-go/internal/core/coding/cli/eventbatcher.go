package cli

import (
	"strings"
	"sync"
	"time"

	"github.com/Cookieboty/nomi-ai/apps/desktop-go/internal/jsutil"
)

type deltaSlot struct {
	idx int
	buf strings.Builder
	ev  *util.Obj
}

// EventBatcher = EventBatcher<T>（事件为 *util.Obj，含 type / tabId）。并发安全，回调在锁外执行。
type EventBatcher struct {
	mu         sync.Mutex
	queue      []*util.Obj
	timer      *time.Timer
	sink       func(batch []*util.Obj)
	intervalMs int
	// deltas：按 (tabId, type) 索引当前批窗口内可合并的 text-delta / thinking 事件，
	// 多个 agent 交替流式吐字时也能把同一窗口内同 tab 的增量合并为一条。
	deltas map[string]*deltaSlot
}

// NewEventBatcher：intervalMs <= 0 用默认 16。
func NewEventBatcher(sink func([]*util.Obj), intervalMs int) *EventBatcher {
	if intervalMs <= 0 {
		intervalMs = 16
	}
	return &EventBatcher{sink: sink, intervalMs: intervalMs}
}

func deltaKey(ev *util.Obj, typ string) string {
	tabID, _ := ev.Get("tabId").(string)
	return tabID + "\x00" + typ
}

func (b *EventBatcher) Push(ev *util.Obj) {
	b.mu.Lock()
	defer b.mu.Unlock()
	text, textOK := ev.Get("text").(string)
	typ, typOK := ev.Get("type").(string)
	if typOK && textOK && (typ == "text-delta" || typ == "thinking") {
		key := deltaKey(ev, typ)
		if slot := b.deltas[key]; slot != nil {
			slot.buf.WriteString(text)
			goto timer
		}
		cloned := ev.Clone()
		slot := &deltaSlot{idx: len(b.queue), ev: cloned}
		slot.buf.WriteString(text)
		if b.deltas == nil {
			b.deltas = make(map[string]*deltaSlot, 4)
		}
		b.deltas[key] = slot
		b.queue = append(b.queue, cloned)
		goto timer
	}
	// 非可合并事件会打断流：先落盘已合并的 delta，避免 status/tool 等之后的
	// 后续 text-delta 被拼进打断前的那一段（同窗口多 agent 交替吐字仍按 key 合并）。
	b.settleTailLocked()
	b.queue = append(b.queue, ev)
timer:
	if b.timer == nil {
		b.timer = time.AfterFunc(time.Duration(b.intervalMs)*time.Millisecond, b.Flush)
	}
}

// settleTailLocked：把所有合并中的文字写回对应事件（需持 b.mu）。
func (b *EventBatcher) settleTailLocked() {
	if len(b.deltas) == 0 {
		return
	}
	for k, slot := range b.deltas {
		slot.ev.Set("text", slot.buf.String())
		delete(b.deltas, k)
	}
}

// Flush 立刻发出队列里的事件。
func (b *EventBatcher) Flush() {
	b.mu.Lock()
	if b.timer != nil {
		b.timer.Stop()
		b.timer = nil
	}
	b.settleTailLocked()
	if len(b.queue) == 0 {
		b.mu.Unlock()
		return
	}
	batch := b.queue
	b.queue = nil
	sink := b.sink
	b.mu.Unlock()
	if sink != nil {
		sink(batch)
	}
}

func (b *EventBatcher) Pending() int {
	b.mu.Lock()
	defer b.mu.Unlock()
	return len(b.queue)
}
func (b *EventBatcher) Dispose() { b.Flush() }
