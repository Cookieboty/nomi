package convstore

import "sync"

type listenerEntry struct {
	id uint64
	fn func(id string)
}

func removeListener(list []listenerEntry, id uint64) []listenerEntry {
	for i := range list {
		if list[i].id == id {
			return append(list[:i:i], list[i+1:]...)
		}
	}
	return list
}

// RuntimeListeners dispatches managed conversation runtime state and coalesced stream notifications.
type RuntimeListeners struct {
	mu       sync.Mutex
	nextID   uint64
	changed  []listenerEntry
	stream   []listenerEntry
	streamOn bool
}

func (l *RuntimeListeners) AddChanged(fn func(id string)) func() {
	if l == nil || fn == nil {
		return func() {}
	}
	l.mu.Lock()
	l.nextID++
	id := l.nextID
	l.changed = append(l.changed, listenerEntry{id: id, fn: fn})
	l.mu.Unlock()
	return func() {
		l.mu.Lock()
		l.changed = removeListener(l.changed, id)
		l.mu.Unlock()
	}
}

func (l *RuntimeListeners) AddStream(fn func(id string), setStreamNotify func(func(string))) func() {
	if l == nil || fn == nil {
		return func() {}
	}
	l.mu.Lock()
	l.nextID++
	id := l.nextID
	l.stream = append(l.stream, listenerEntry{id: id, fn: fn})
	enable := !l.streamOn && setStreamNotify != nil
	if enable {
		l.streamOn = true
	}
	l.mu.Unlock()
	if enable {
		setStreamNotify(l.NotifyStream)
	}
	return func() {
		l.mu.Lock()
		l.stream = removeListener(l.stream, id)
		disable := l.streamOn && len(l.stream) == 0 && setStreamNotify != nil
		if disable {
			l.streamOn = false
		}
		l.mu.Unlock()
		if disable {
			setStreamNotify(nil)
		}
	}
}

func (l *RuntimeListeners) NotifyChanged(id string) {
	if l == nil {
		return
	}
	l.mu.Lock()
	list := make([]func(string), len(l.changed))
	for i, e := range l.changed {
		list[i] = e.fn
	}
	l.mu.Unlock()
	for _, fn := range list {
		fn(id)
	}
}

func (l *RuntimeListeners) NotifyStream(id string) {
	if l == nil {
		return
	}
	l.mu.Lock()
	list := make([]func(string), len(l.stream))
	for i, e := range l.stream {
		list[i] = e.fn
	}
	l.mu.Unlock()
	for _, fn := range list {
		fn(id)
	}
}

type convListenerEntry struct {
	id uint64
	fn func([]string)
}

// ConversationListeners notifies in-process consumers when conversation store records change.
type ConversationListeners struct {
	mu      sync.Mutex
	nextID  uint64
	changed []convListenerEntry
}

func (l *ConversationListeners) AddChanged(fn func([]string)) func() {
	if l == nil || fn == nil {
		return func() {}
	}
	l.mu.Lock()
	l.nextID++
	id := l.nextID
	l.changed = append(l.changed, convListenerEntry{id: id, fn: fn})
	l.mu.Unlock()
	return func() {
		l.mu.Lock()
		for i := range l.changed {
			if l.changed[i].id == id {
				l.changed = append(l.changed[:i:i], l.changed[i+1:]...)
				break
			}
		}
		l.mu.Unlock()
	}
}

func (l *ConversationListeners) Notify(ids ...string) {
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
	list := make([]func([]string), len(l.changed))
	for i, e := range l.changed {
		list[i] = e.fn
	}
	l.mu.Unlock()
	for _, fn := range list {
		fn(clean)
	}
}
