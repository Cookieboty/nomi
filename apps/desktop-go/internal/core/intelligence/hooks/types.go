// Package hooks implements the workbench lifecycle automation engine for prompt,
// LLM, tool, mascot, schedule, and file events across declarative, process, HTTP, and WASM runtimes.
package hooks

import (
	"errors"
	"net"
	"net/url"
	"regexp"
	"strings"
	"time"
)

var (
	// ErrBlocked is returned by runtime call sites when a before-* hook blocks the action.
	ErrBlocked = errors.New("hooks: blocked")
)

const (
	MaxHooks         = 200
	DefaultTimeoutMs = 3000
	MaxTimeoutMs     = 30000

	RuntimeDeclarative = "declarative"
	RuntimeProcess     = "process"
	RuntimeHTTP        = "http"
	RuntimeWasm        = "wasm"

	ActionPrepend = "prepend"
	ActionAppend  = "append"
	ActionReplace = "replace"
	ActionBlock   = "block"
	ActionLog     = "log"
)

// SupportedEvents enumerates every lifecycle hook point exposed by Nomi 2.6.
var SupportedEvents = []string{
	"prompt:beforeBuild",
	"prompt:afterBuild",
	"llm:beforeRequest",
	"llm:afterResponse",
	"tool:beforeCall",
	"tool:afterCall",
	"turn:finished",
	"mascot:moodChanged",
	"schedule:tick",
	"file:changed",
}

var validHookID = regexp.MustCompile(`^[a-z0-9][a-z0-9._-]{0,63}$`)

// HookRule defines a user- or plugin-managed lifecycle automation rule.
type HookRule struct {
	ID            string            `json:"id"`
	Name          string            `json:"name"`
	Source        string            `json:"source"` // "user" | "plugin:<id>"
	Enabled       bool              `json:"enabled"`
	Event         string            `json:"event"`
	Runtime       string            `json:"runtime"` // declarative | process | http | wasm
	Priority      int               `json:"priority"`
	TimeoutMs     int               `json:"timeoutMs"`
	Command       string            `json:"command,omitempty"`
	Args          []string          `json:"args,omitempty"`
	Endpoint      string            `json:"endpoint,omitempty"`
	Headers       map[string]string `json:"headers,omitempty"`
	AllowLoopback bool              `json:"allowLoopback"`
	WasmEntry     string            `json:"wasmEntry,omitempty"`
	Pattern       string            `json:"pattern,omitempty"`
	Action        string            `json:"action,omitempty"` // prepend | append | replace | block | log
	Value         string            `json:"value,omitempty"`
	UpdatedAt     int64             `json:"updatedAt"`
	// GrantedPermissions 是插件规则在内存中的有效权限（granted ∩ declared），不落盘。
	GrantedPermissions []string `json:"-"`
}

// DispatchInput carries an event name and mutable string payload into Dispatch.
type DispatchInput struct {
	Event   string            `json:"event"`
	Payload map[string]string `json:"payload,omitempty"`
}

// HookExecution captures a single rule execution result in a dispatch trace.
type HookExecution struct {
	HookID     string `json:"hookId"`
	HookName   string `json:"hookName"`
	Runtime    string `json:"runtime"`
	Status     string `json:"status"` // applied | skipped | blocked | error
	Output     string `json:"output,omitempty"`
	DurationMs int64  `json:"durationMs"`
	Error      string `json:"error,omitempty"`
}

// DispatchTrace is the full audit and transformed payload of Dispatch.
type DispatchTrace struct {
	Event       string            `json:"event"`
	Blocked     bool              `json:"blocked"`
	BlockReason string            `json:"blockReason,omitempty"`
	Payload     map[string]string `json:"payload"`
	Steps       []HookExecution   `json:"steps"`
}

// IsValidEvent returns true if event matches one of SupportedEvents.
func IsValidEvent(event string) bool {
	for _, ev := range SupportedEvents {
		if ev == event {
			return true
		}
	}
	return false
}

// IsValidRuntime returns true if runtime is supported.
func IsValidRuntime(runtime string) bool {
	switch runtime {
	case RuntimeDeclarative, RuntimeProcess, RuntimeHTTP, RuntimeWasm:
		return true
	default:
		return false
	}
}

// NormalizeID lowercases and checks hook ID format.
func NormalizeID(raw string) string {
	id := strings.ToLower(strings.TrimSpace(raw))
	if !validHookID.MatchString(id) {
		return ""
	}
	return id
}

// Sanitize validates and normalizes a HookRule.
func Sanitize(h *HookRule) bool {
	if h == nil {
		return false
	}
	id := NormalizeID(h.ID)
	if id == "" {
		return false
	}
	h.ID = id
	h.Name = strings.TrimSpace(h.Name)
	if h.Name == "" {
		h.Name = id
	}
	if h.Source == "" {
		h.Source = "user"
	}
	if !IsValidEvent(h.Event) || !IsValidRuntime(h.Runtime) {
		return false
	}
	if h.TimeoutMs <= 0 {
		h.TimeoutMs = DefaultTimeoutMs
	}
	if h.TimeoutMs > MaxTimeoutMs {
		h.TimeoutMs = MaxTimeoutMs
	}
	if h.Runtime == RuntimeDeclarative {
		switch h.Action {
		case ActionPrepend, ActionAppend, ActionReplace, ActionBlock, ActionLog:
		default:
			h.Action = ActionLog
		}
		if h.Pattern != "" {
			if _, err := regexp.Compile(h.Pattern); err != nil {
				return false
			}
		}
	}
	if h.Runtime == RuntimeHTTP && !isValidHTTPURL(h.Endpoint) {
		return false
	}
	if h.Runtime == RuntimeProcess && strings.TrimSpace(h.Command) == "" {
		return false
	}
	if h.UpdatedAt <= 0 {
		h.UpdatedAt = time.Now().UnixMilli()
	}
	return true
}

func isValidHTTPURL(raw string) bool {
	u, err := url.Parse(strings.TrimSpace(raw))
	if err != nil {
		return false
	}
	return (u.Scheme == "http" || u.Scheme == "https") && u.Hostname() != ""
}

func isLoopbackURL(raw string) bool {
	u, err := url.Parse(strings.TrimSpace(raw))
	if err != nil {
		return false
	}
	host := strings.ToLower(strings.TrimSpace(u.Hostname()))
	if host == "localhost" || host == "127.0.0.1" || host == "::1" || host == "0.0.0.0" {
		return true
	}
	ip := net.ParseIP(host)
	return ip != nil && (ip.IsLoopback() || ip.IsUnspecified())
}
