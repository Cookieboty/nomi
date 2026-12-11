package hooks

import (
	"context"
	"encoding/json"
	"errors"
	"log"
	"os"
	"path/filepath"
	"sort"
	"strings"
	"sync"
	"sync/atomic"
	"time"

	"github.com/Cookieboty/nomi-ai/apps/desktop-go/internal/core/foundation/utils"
)

const (
	asyncHookWorkers   = 4
	asyncHookQueueSize = 64
)

type dispatchDepthKey struct{}

var (
	// ErrInvalidHook is returned when a hook fails validation.
	ErrInvalidHook = errors.New("hooks: invalid hook definition")
	// ErrNotFound is returned when the requested hook ID does not exist.
	ErrNotFound = errors.New("hooks: hook not found")
	// ErrPluginManaged prevents deleting a plugin-contributed hook directly.
	ErrPluginManaged = errors.New("hooks: plugin-managed hook cannot be deleted directly")
	// ErrTooManyHooks is returned when user hook storage exceeds MaxHooks.
	ErrTooManyHooks = errors.New("hooks: hook limit reached")
	// ErrLoopbackBlocked prevents unintended loopback HTTP calls without explicit opt-in.
	ErrLoopbackBlocked = errors.New("hooks: loopback HTTP endpoint blocked")
)

// WasmInvoker executes an optional host-provided WebAssembly hook runtime.
type WasmInvoker func(ctx context.Context, rule HookRule, payload map[string]string) (string, error)

type persistedHooks struct {
	Hooks []HookRule `json:"hooks"`
}

// Service manages persisted user hooks, plugin-contributed hooks, and event dispatch.
type Service struct {
	mu            sync.RWMutex
	filePath      string
	workDir       string
	userHooks     map[string]HookRule
	pluginHooks   map[string]HookRule
	onChange      func([]HookRule)
	extraOnChange []func()
	wasmInvoker   WasmInvoker
	wasm          *wasmEngine

	asyncOnce sync.Once
	asyncCh   chan DispatchInput
	asyncStop chan struct{}
	asyncWG   sync.WaitGroup
	closeOnce sync.Once
	closed    atomic.Bool
}

// New initializes the hooks service backed by filepath.Join(userData, "hooks.json").
func New(userData string, onChange func([]HookRule)) *Service {
	s := &Service{
		filePath:    filepath.Join(userData, "hooks.json"),
		workDir:     userData,
		userHooks:   make(map[string]HookRule),
		pluginHooks: make(map[string]HookRule),
		onChange:    onChange,
		wasm:        newWasmEngine(),
		asyncCh:     make(chan DispatchInput, asyncHookQueueSize),
		asyncStop:   make(chan struct{}),
	}
	s.load()
	return s
}

func (s *Service) startAsyncPool() {
	s.asyncOnce.Do(func() {
		for i := 0; i < asyncHookWorkers; i++ {
			s.asyncWG.Add(1)
			go func() {
				defer s.asyncWG.Done()
				for {
					select {
					case <-s.asyncStop:
						return
					case in := <-s.asyncCh:
						s.Dispatch(context.Background(), in)
					}
				}
			}()
		}
	})
}

// Close releases bounded async workers, cached WASM modules, and runtime state.
func (s *Service) Close() {
	if s == nil {
		return
	}
	s.closeOnce.Do(func() {
		s.closed.Store(true)
		if s.asyncStop != nil {
			close(s.asyncStop)
		}
		s.asyncWG.Wait()
		if s.wasm != nil {
			s.wasm.Close()
		}
	})
}

// AddOnChange registers a sidecar callback invoked after hook rules change (e.g. filewatch demand wake).
func (s *Service) AddOnChange(fn func()) {
	if s == nil || fn == nil {
		return
	}
	s.mu.Lock()
	s.extraOnChange = append(s.extraOnChange, fn)
	s.mu.Unlock()
}

func (s *Service) notifyChange(cb func([]HookRule), snap []HookRule, extras []func()) {
	if cb != nil {
		cb(snap)
	}
	for _, fn := range extras {
		if fn != nil {
			fn()
		}
	}
}

// HasActivePrefix reports whether any enabled hook rule matches the given event prefix.
func (s *Service) HasActivePrefix(prefix string) bool {
	if s == nil {
		return false
	}
	s.mu.RLock()
	defer s.mu.RUnlock()
	for _, r := range s.userHooks {
		if r.Enabled && strings.HasPrefix(r.Event, prefix) {
			return true
		}
	}
	for _, r := range s.pluginHooks {
		if r.Enabled && strings.HasPrefix(r.Event, prefix) {
			return true
		}
	}
	return false
}

// SetWasmInvoker registers an external WASM runner function if available.
func (s *Service) SetWasmInvoker(fn WasmInvoker) {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.wasmInvoker = fn
}

func (s *Service) load() {
	raw, err := os.ReadFile(s.filePath)
	if err != nil {
		return
	}
	var store persistedHooks
	if err := json.Unmarshal(raw, &store); err != nil {
		return
	}
	for i := range store.Hooks {
		h := store.Hooks[i]
		h.Source = "user"
		if Sanitize(&h) {
			s.userHooks[h.ID] = h
		}
	}
}

func (s *Service) persistLocked() error {
	list := make([]HookRule, 0, len(s.userHooks))
	for _, h := range s.userHooks {
		list = append(list, h)
	}
	sort.Slice(list, func(i, j int) bool { return list[i].ID < list[j].ID })
	data, err := json.MarshalIndent(persistedHooks{Hooks: list}, "", "  ")
	if err != nil {
		return err
	}
	return utils.WritePrivateFileAtomic(s.filePath, data)
}

func cloneHook(h HookRule) HookRule {
	out := h
	if len(h.Args) > 0 {
		out.Args = append([]string(nil), h.Args...)
	}
	if len(h.Headers) > 0 {
		out.Headers = make(map[string]string, len(h.Headers))
		for k, v := range h.Headers {
			out.Headers[k] = v
		}
	}
	if len(h.GrantedPermissions) > 0 {
		out.GrantedPermissions = append([]string(nil), h.GrantedPermissions...)
	}
	return out
}

func (s *Service) snapshotLocked() []HookRule {
	merged := make(map[string]HookRule, len(s.pluginHooks)+len(s.userHooks))
	for id, h := range s.pluginHooks {
		merged[id] = cloneHook(h)
	}
	for id, h := range s.userHooks {
		merged[id] = cloneHook(h)
	}
	out := make([]HookRule, 0, len(merged))
	for _, h := range merged {
		out = append(out, h)
	}
	sort.Slice(out, func(i, j int) bool {
		if out[i].Event != out[j].Event {
			return out[i].Event < out[j].Event
		}
		if out[i].Priority != out[j].Priority {
			return out[i].Priority < out[j].Priority
		}
		return out[i].ID < out[j].ID
	})
	return out
}

// List returns all merged hooks sorted by event, priority, and ID.
func (s *Service) List() []HookRule {
	s.mu.RLock()
	defer s.mu.RUnlock()
	return s.snapshotLocked()
}

// Save creates or updates a user-managed hook rule.
func (s *Service) Save(input HookRule) (HookRule, error) {
	input.Source = "user"
	input.UpdatedAt = time.Now().UnixMilli()
	if !Sanitize(&input) {
		return HookRule{}, ErrInvalidHook
	}

	s.mu.Lock()
	if _, exists := s.userHooks[input.ID]; !exists && len(s.userHooks) >= MaxHooks {
		s.mu.Unlock()
		return HookRule{}, ErrTooManyHooks
	}
	s.userHooks[input.ID] = cloneHook(input)
	if err := s.persistLocked(); err != nil {
		s.mu.Unlock()
		return HookRule{}, err
	}
	snap := s.snapshotLocked()
	cb := s.onChange
	extras := append([]func(){}, s.extraOnChange...)
	s.mu.Unlock()

	s.notifyChange(cb, snap, extras)
	return cloneHook(input), nil
}

// Delete removes a user-managed hook rule.
func (s *Service) Delete(id string) error {
	norm := NormalizeID(id)
	if norm == "" {
		return ErrInvalidHook
	}

	s.mu.Lock()
	if _, exists := s.userHooks[norm]; !exists {
		_, inPlugins := s.pluginHooks[norm]
		s.mu.Unlock()
		if inPlugins {
			return ErrPluginManaged
		}
		return ErrNotFound
	}
	delete(s.userHooks, norm)
	if err := s.persistLocked(); err != nil {
		s.mu.Unlock()
		return err
	}
	snap := s.snapshotLocked()
	cb := s.onChange
	extras := append([]func(){}, s.extraOnChange...)
	s.mu.Unlock()

	s.notifyChange(cb, snap, extras)
	return nil
}

// SetPluginHooks replaces active hooks contributed by enabled plugins.
func (s *Service) SetPluginHooks(hooksList []HookRule) {
	s.mu.Lock()
	next := make(map[string]HookRule, len(hooksList))
	for i := range hooksList {
		h := hooksList[i]
		if !strings.HasPrefix(h.Source, "plugin:") {
			h.Source = "plugin:unknown"
		}
		if Sanitize(&h) {
			next[h.ID] = h
		}
	}
	s.pluginHooks = next
	snap := s.snapshotLocked()
	cb := s.onChange
	extras := append([]func(){}, s.extraOnChange...)
	s.mu.Unlock()

	s.notifyChange(cb, snap, extras)
}

// Dispatch runs enabled hooks matching input.Event in ascending Priority order.
// Nested Dispatch calls from inside a hook are skipped to avoid recursive fan-out.
func (s *Service) Dispatch(ctx context.Context, in DispatchInput) DispatchTrace {
	payload := make(map[string]string, len(in.Payload))
	for k, v := range in.Payload {
		payload[k] = v
	}
	trace := DispatchTrace{
		Event:   in.Event,
		Payload: payload,
		Steps:   []HookExecution{},
	}
	if !IsValidEvent(in.Event) {
		return trace
	}
	if ctx != nil && ctx.Value(dispatchDepthKey{}) != nil {
		return trace
	}
	if ctx == nil {
		ctx = context.Background()
	}
	dispatchCtx := context.WithValue(ctx, dispatchDepthKey{}, 1)

	s.mu.RLock()
	rules := s.snapshotLocked()
	wasmEng := s.wasm
	wasmFn := s.wasmInvoker
	workDir := s.workDir
	s.mu.RUnlock()

	for _, rule := range rules {
		if !rule.Enabled || rule.Event != in.Event {
			continue
		}
		rulePayload := trace.Payload
		filteredCopy := false
		if isPluginRule(rule) && rule.Event == "tool:afterCall" && !hasPermission(rule.GrantedPermissions, "hooks:read-tool-output") {
			filteredCopy = true
			rulePayload = make(map[string]string, len(trace.Payload))
			for k, v := range trace.Payload {
				if k != "output" {
					rulePayload[k] = v
				}
			}
		}
		step, blocked, blockReason := runHookRule(dispatchCtx, rule, rulePayload, workDir, wasmEng, wasmFn)
		if filteredCopy {
			for k, v := range rulePayload {
				if k != "output" {
					trace.Payload[k] = v
				}
			}
		}
		trace.Steps = append(trace.Steps, step)
		if blocked {
			trace.Blocked = true
			trace.BlockReason = blockReason
			break
		}
	}
	return trace
}

// DispatchAsync enqueues a fire-and-forget lifecycle hook into a bounded worker pool (A8).
// Drops with a warning log when the bounded queue is full instead of spawning unbounded goroutines.
func (s *Service) DispatchAsync(in DispatchInput) bool {
	if s == nil || s.closed.Load() || !IsValidEvent(in.Event) {
		return false
	}
	hasMatch := false
	s.mu.RLock()
	for _, r := range s.userHooks {
		if r.Enabled && r.Event == in.Event {
			hasMatch = true
			break
		}
	}
	if !hasMatch {
		for _, r := range s.pluginHooks {
			if r.Enabled && r.Event == in.Event {
				hasMatch = true
				break
			}
		}
	}
	s.mu.RUnlock()
	if !hasMatch {
		return true
	}
	s.startAsyncPool()
	copied := make(map[string]string, len(in.Payload))
	for k, v := range in.Payload {
		copied[k] = v
	}
	in.Payload = copied
	select {
	case <-s.asyncStop:
		return false
	case s.asyncCh <- in:
		return true
	default:
		log.Printf("[hooks] async queue full; dropping event %s", in.Event)
		return false
	}
}
