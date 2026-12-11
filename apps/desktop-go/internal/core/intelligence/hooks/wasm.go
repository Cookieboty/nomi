package hooks

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"strings"
	"sync"
	"sync/atomic"

	"github.com/tetratelabs/wazero"
	"github.com/tetratelabs/wazero/api"
)

// WASM ABI (sandboxed, no host filesystem/network imports):
//
//   - Module must export memory and function `hook(in_ptr i32, in_len i32) -> i64`
//   - Optional export `alloc(size i32) -> i32` used by the host to place the input JSON
//     into guest memory. When alloc is missing, the host writes at offset 64.
//   - The i64 result packs (out_ptr << 32) | out_len (little-endian pointer/length).
//   - Input JSON: {"event":"<name>","payload":{...string map...}}
//   - Output: plain text (treated as payload text replacement) or JSON object
//     {"text":"...","blocked":true,"reason":"..."}.
const (
	wasmHookExport      = "hook"
	wasmAllocExport     = "alloc"
	wasmDefaultBase     = 64
	wasmMaxIOBytes      = 64 * 1024
	wasmMemoryLimitPage = 256 // 256 * 64KiB = 16 MiB
)

type wasmCacheKey struct {
	path    string
	mtimeNs int64
	size    int64
	sha256  string
}

type wasmEngine struct {
	mu     sync.Mutex
	rt     wazero.Runtime
	cache  map[wasmCacheKey]wazero.CompiledModule
	seq    atomic.Uint64
	closed bool
}

func newWasmEngine() *wasmEngine {
	return &wasmEngine{
		cache: make(map[wasmCacheKey]wazero.CompiledModule),
	}
}

func (e *wasmEngine) runtimeLocked() wazero.Runtime {
	if e.rt == nil {
		// Interpreter keeps the sandbox portable; CloseOnContextDone enforces timeouts,
		// and MemoryLimitPages caps guest linear memory at 16 MiB.
		cfg := wazero.NewRuntimeConfigInterpreter().
			WithCloseOnContextDone(true).
			WithMemoryLimitPages(wasmMemoryLimitPage)
		e.rt = wazero.NewRuntimeWithConfig(context.Background(), cfg)
	}
	return e.rt
}

func (e *wasmEngine) compileCached(ctx context.Context, path string, mtimeNs, size int64, raw []byte) (wazero.Runtime, wazero.CompiledModule, error) {
	sum := sha256.Sum256(raw)
	key := wasmCacheKey{
		path:    path,
		mtimeNs: mtimeNs,
		size:    size,
		sha256:  hex.EncodeToString(sum[:]),
	}

	e.mu.Lock()
	defer e.mu.Unlock()
	if e.closed {
		return nil, nil, errors.New("wasm engine closed")
	}
	rt := e.runtimeLocked()
	if mod, ok := e.cache[key]; ok {
		return rt, mod, nil
	}
	compiled, err := rt.CompileModule(ctx, raw)
	if err != nil {
		return nil, nil, fmt.Errorf("compile wasm: %w", err)
	}
	// Evict stale entries for the same file path if the binary changed on disk.
	for oldKey, oldMod := range e.cache {
		if oldKey.path == path && oldKey != key {
			_ = oldMod.Close(context.Background())
			delete(e.cache, oldKey)
		}
	}
	e.cache[key] = compiled
	return rt, compiled, nil
}

func (e *wasmEngine) Close() {
	if e == nil {
		return
	}
	e.mu.Lock()
	if e.closed {
		e.mu.Unlock()
		return
	}
	e.closed = true
	cache := e.cache
	e.cache = nil
	rt := e.rt
	e.rt = nil
	e.mu.Unlock()

	ctx := context.Background()
	for _, mod := range cache {
		_ = mod.Close(ctx)
	}
	if rt != nil {
		_ = rt.Close(ctx)
	}
}

type wasmHookResult struct {
	Text    string `json:"text"`
	Blocked bool   `json:"blocked"`
	Reason  string `json:"reason"`
}

func runWasmModule(ctx context.Context, eng *wasmEngine, rule HookRule, payload map[string]string) (string, error) {
	path := strings.TrimSpace(rule.WasmEntry)
	if path == "" {
		return "", errors.New("missing wasmEntry")
	}
	st, err := os.Stat(path)
	if err != nil {
		return "", err
	}
	raw, err := os.ReadFile(path)
	if err != nil {
		return "", err
	}
	if len(raw) < 4 || string(raw[:4]) != "\x00asm" {
		return "", errors.New("invalid wasm module magic header")
	}

	var rt wazero.Runtime
	var compiled wazero.CompiledModule
	var seq uint64
	if eng != nil {
		rt, compiled, err = eng.compileCached(ctx, path, st.ModTime().UnixNano(), st.Size(), raw)
		if err != nil {
			return "", err
		}
		seq = eng.seq.Add(1)
	} else {
		cfg := wazero.NewRuntimeConfigInterpreter().
			WithCloseOnContextDone(true).
			WithMemoryLimitPages(wasmMemoryLimitPage)
		rt = wazero.NewRuntimeWithConfig(context.Background(), cfg)
		defer func() { _ = rt.Close(context.Background()) }()
		compiled, err = rt.CompileModule(ctx, raw)
		if err != nil {
			return "", fmt.Errorf("compile wasm: %w", err)
		}
		defer func() { _ = compiled.Close(context.Background()) }()
		seq = 1
	}

	modCfg := wazero.NewModuleConfig().WithName(fmt.Sprintf("hook-%s-%d", rule.ID, seq))
	mod, err := rt.InstantiateModule(ctx, compiled, modCfg)
	if err != nil {
		return "", fmt.Errorf("instantiate wasm: %w", err)
	}
	defer func() { _ = mod.Close(context.Background()) }()

	mem := mod.ExportedMemory("memory")
	if mem == nil {
		return "", errors.New("wasm module missing exported memory")
	}
	hookFn := mod.ExportedFunction(wasmHookExport)
	if hookFn == nil {
		return "", errors.New("wasm module missing exported function hook")
	}

	body, _ := json.Marshal(map[string]any{
		"event":   rule.Event,
		"payload": payload,
	})
	if len(body) > wasmMaxIOBytes {
		return "", errors.New("wasm input exceeds size limit")
	}

	inPtr, err := wasmAlloc(ctx, mod, mem, uint32(len(body)))
	if err != nil {
		return "", err
	}
	if !mem.Write(inPtr, body) {
		return "", errors.New("failed to write wasm input")
	}

	results, err := hookFn.Call(ctx, uint64(inPtr), uint64(len(body)))
	if err != nil {
		return "", fmt.Errorf("wasm hook: %w", err)
	}
	if len(results) == 0 {
		return "", errors.New("wasm hook returned no result")
	}
	packed := results[0]
	outPtr := uint32(packed >> 32)
	outLen := uint32(packed)
	if outLen == 0 {
		return "", nil
	}
	if outLen > wasmMaxIOBytes {
		return "", errors.New("wasm output exceeds size limit")
	}
	out, ok := mem.Read(outPtr, outLen)
	if !ok {
		return "", errors.New("failed to read wasm output")
	}
	text := string(out)

	// Apply JSON mutations when the guest returns a structured result.
	var parsed wasmHookResult
	if json.Unmarshal(out, &parsed) == nil && (parsed.Text != "" || parsed.Blocked || parsed.Reason != "") {
		if parsed.Blocked {
			reason := parsed.Reason
			if reason == "" {
				reason = "blocked by wasm hook " + rule.ID
			}
			return reason, errWasmBlocked
		}
		if parsed.Text != "" {
			payload["text"] = parsed.Text
			return parsed.Text, nil
		}
	}
	if text != "" {
		payload["text"] = text
	}
	return text, nil
}

var errWasmBlocked = errors.New("wasm blocked")

func wasmAlloc(ctx context.Context, mod api.Module, mem api.Memory, size uint32) (uint32, error) {
	if alloc := mod.ExportedFunction(wasmAllocExport); alloc != nil {
		res, err := alloc.Call(ctx, uint64(size))
		if err != nil {
			return 0, fmt.Errorf("wasm alloc: %w", err)
		}
		if len(res) == 0 {
			return 0, errors.New("wasm alloc returned no pointer")
		}
		return uint32(res[0]), nil
	}
	base := uint32(wasmDefaultBase)
	need := base + size
	if pages := mem.Size(); need > pages {
		// Grow enough pages (64KiB) for the input.
		delta := (need - pages + 65535) / 65536
		if _, ok := mem.Grow(delta); !ok {
			return 0, errors.New("wasm memory grow failed")
		}
	}
	return base, nil
}
