package plugins

import (
	"context"
	"errors"
	"strings"
	"sync"
	"sync/atomic"
	"time"

	"github.com/Cookieboty/nomi-ai/apps/desktop-go/internal/core/foundation/pluginport"
)

const (
	BridgeAPIVersion        = "1.0"
	defaultRateLimitMax     = 120
	defaultRateLimitWindow  = 10 * time.Second
	maxBridgeMountIDLen     = 128
)

type BridgeRequest struct {
	PluginID string         `json:"pluginId"`
	MountID  string         `json:"mountId"`
	Method   string         `json:"method"`
	Params   map[string]any `json:"params,omitempty"`
}

type BridgeResponse struct {
	OK           bool   `json:"ok"`
	Result       any    `json:"result,omitempty"`
	ErrorCode    string `json:"errorCode,omitempty"`
	ErrorMessage string `json:"errorMessage,omitempty"`
}

type BridgeCallContext = pluginport.BridgeCallContext
type BridgeHandler = pluginport.BridgeHandler
type BridgeMethodSpec = pluginport.BridgeMethodSpec

// BridgeRouter validates Safe Mode, active plugin state, mount ID, declared permissions,
// and per-plugin rate limits before dispatching UI plugin RPCs to kernel handlers.
type BridgeRouter struct {
	svc                    *Service
	mu                     sync.RWMutex
	methods                map[string]BridgeMethodSpec
	mountMu                sync.RWMutex
	mounts                 map[string]BridgeMount
	requireRegisteredMount atomic.Bool
	rlMu                   sync.Mutex
	rlWindow               time.Duration
	rlMax                  int
	rlHistory              map[string][]int64
	now                    func() time.Time
}

func NewBridgeRouter(svc *Service) *BridgeRouter {
	r := &BridgeRouter{
		svc:       svc,
		methods:   make(map[string]BridgeMethodSpec),
		rlWindow:  defaultRateLimitWindow,
		rlMax:     defaultRateLimitMax,
		rlHistory: make(map[string][]int64),
		now:       time.Now,
	}
	r.registerBuiltinMethods()
	return r
}

func (r *BridgeRouter) SetRateLimit(maxCalls int, window time.Duration) {
	r.rlMu.Lock()
	r.rlMax = maxCalls
	r.rlWindow = window
	r.rlHistory = make(map[string][]int64)
	r.rlMu.Unlock()
}

func (r *BridgeRouter) Register(spec BridgeMethodSpec) {
	if r == nil || strings.TrimSpace(spec.Method) == "" || spec.Handler == nil {
		return
	}
	r.mu.Lock()
	r.methods[spec.Method] = spec
	r.mu.Unlock()
}

func (r *BridgeRouter) Unregister(method string) {
	if r == nil {
		return
	}
	r.mu.Lock()
	delete(r.methods, method)
	r.mu.Unlock()
}

func (r *BridgeRouter) Dispatch(ctx context.Context, req BridgeRequest) BridgeResponse {
	if r == nil || r.svc == nil {
		return BridgeResponse{OK: false, ErrorCode: "UNAVAILABLE", ErrorMessage: "bridge router unavailable"}
	}
	method := strings.TrimSpace(req.Method)
	mountID := strings.TrimSpace(req.MountID)
	pluginID := strings.TrimSpace(req.PluginID)

	if pluginID == "" || !IsValidID(pluginID) {
		return BridgeResponse{OK: false, ErrorCode: "BAD_INPUT", ErrorMessage: "invalid pluginId"}
	}
	if mountID == "" || len(mountID) > maxBridgeMountIDLen {
		return BridgeResponse{OK: false, ErrorCode: "BAD_INPUT", ErrorMessage: "invalid mountId"}
	}
	if method == "" {
		return BridgeResponse{OK: false, ErrorCode: "BAD_INPUT", ErrorMessage: "method required"}
	}

	r.mu.RLock()
	spec, ok := r.methods[method]
	r.mu.RUnlock()
	if !ok {
		return BridgeResponse{OK: false, ErrorCode: "METHOD_NOT_FOUND", ErrorMessage: "unknown bridge method: " + method}
	}

	if r.svc.IsSafeMode() && !spec.AllowWhenSafeMode {
		return BridgeResponse{OK: false, ErrorCode: "SAFE_MODE_ACTIVE", ErrorMessage: "bridge disabled while Safe Mode is active"}
	}

	p, found := r.svc.Get(pluginID)
	if !found {
		return BridgeResponse{OK: false, ErrorCode: "NOT_FOUND", ErrorMessage: "plugin not installed: " + pluginID}
	}
	if !p.Enabled || p.Error != "" {
		return BridgeResponse{OK: false, ErrorCode: "PLUGIN_INACTIVE", ErrorMessage: "plugin is disabled or has load errors"}
	}

	if spec.RequiredPermission != "" && !HasGrantedPermission(p, spec.RequiredPermission) {
		return BridgeResponse{
			OK:           false,
			ErrorCode:    "PERMISSION_DENIED",
			ErrorMessage: "missing granted permission: " + spec.RequiredPermission,
		}
	}

	if !r.allowRate(pluginID) {
		return BridgeResponse{OK: false, ErrorCode: "RATE_LIMITED", ErrorMessage: "bridge call rate limit exceeded"}
	}

	mount, okMount, mountErrMsg := r.resolveMount(mountID, pluginID, p.RuntimeRevision)
	if !okMount {
		return BridgeResponse{OK: false, ErrorCode: "UNAUTHORIZED", ErrorMessage: mountErrMsg}
	}

	if ctx == nil {
		ctx = context.Background()
	}
	res, err := spec.Handler(ctx, BridgeCallContext{Plugin: p, MountID: mountID, Mount: mount}, req.Params)
	if err != nil {
		return BridgeResponse{
			OK:           false,
			ErrorCode:    classifyBridgeErr(err),
			ErrorMessage: err.Error(),
		}
	}
	return BridgeResponse{OK: true, Result: res}
}

func (r *BridgeRouter) allowRate(pluginID string) bool {
	r.rlMu.Lock()
	defer r.rlMu.Unlock()
	if r.rlMax <= 0 || r.rlWindow <= 0 {
		return true
	}
	nowMs := r.now().UnixMilli()
	cutoff := nowMs - r.rlWindow.Milliseconds()
	hist := r.rlHistory[pluginID]
	kept := hist[:0]
	for _, ts := range hist {
		if ts >= cutoff {
			kept = append(kept, ts)
		}
	}
	if len(kept) >= r.rlMax {
		r.rlHistory[pluginID] = kept
		return false
	}
	r.rlHistory[pluginID] = append(kept, nowMs)
	return true
}

func classifyBridgeErr(err error) string {
	var coded interface{ BridgeCode() string }
	if errors.As(err, &coded) {
		if c := strings.TrimSpace(coded.BridgeCode()); c != "" {
			return c
		}
	}
	switch {
	case errors.Is(err, ErrInvalid), errors.Is(err, ErrInvalidKVKey):
		return "BAD_INPUT"
	case errors.Is(err, ErrKVQuotaExceeded):
		return "QUOTA_EXCEEDED"
	case errors.Is(err, ErrNotFound):
		return "NOT_FOUND"
	default:
		return "INTERNAL_ERROR"
	}
}

func (r *BridgeRouter) registerBuiltinMethods() {
	r.Register(BridgeMethodSpec{
		Method: "host.ping",
		Handler: func(_ context.Context, call BridgeCallContext, _ map[string]any) (any, error) {
			return map[string]any{
				"ok":               true,
				"pluginId":         call.Plugin.ID,
				"mountId":          call.MountID,
				"bridgeApiVersion": BridgeAPIVersion,
				"tier":             call.Plugin.Tier,
				"serverTimeMs":     r.now().UnixMilli(),
			}, nil
		},
	})

	r.Register(BridgeMethodSpec{
		Method: "host.pluginInfo",
		Handler: func(_ context.Context, call BridgeCallContext, _ map[string]any) (any, error) {
			return map[string]any{
				"id":          call.Plugin.ID,
				"version":     call.Plugin.Manifest.Version,
				"tier":        call.Plugin.Tier,
				"permissions": EffectivePermissions(call.Plugin),
				"settings":    call.Plugin.Settings,
			}, nil
		},
	})

	r.Register(BridgeMethodSpec{
		Method:             "kv.get",
		RequiredPermission: "bridge:kv",
		Handler: func(_ context.Context, call BridgeCallContext, params map[string]any) (any, error) {
			scope, _ := params["scope"].(string)
			key, _ := params["key"].(string)
			val, found, err := r.svc.KV().Get(call.Plugin.ID, scope, key)
			if err != nil {
				return nil, err
			}
			return map[string]any{"found": found, "value": val}, nil
		},
	})

	r.Register(BridgeMethodSpec{
		Method:             "kv.set",
		RequiredPermission: "bridge:kv",
		Handler: func(_ context.Context, call BridgeCallContext, params map[string]any) (any, error) {
			scope, _ := params["scope"].(string)
			key, _ := params["key"].(string)
			if err := r.svc.KV().Set(call.Plugin.ID, scope, key, params["value"]); err != nil {
				return nil, err
			}
			return map[string]any{"ok": true}, nil
		},
	})

	r.Register(BridgeMethodSpec{
		Method:             "kv.delete",
		RequiredPermission: "bridge:kv",
		Handler: func(_ context.Context, call BridgeCallContext, params map[string]any) (any, error) {
			scope, _ := params["scope"].(string)
			key, _ := params["key"].(string)
			if err := r.svc.KV().Delete(call.Plugin.ID, scope, key); err != nil {
				return nil, err
			}
			return map[string]any{"ok": true}, nil
		},
	})

	r.Register(BridgeMethodSpec{
		Method:             "kv.list",
		RequiredPermission: "bridge:kv",
		Handler: func(_ context.Context, call BridgeCallContext, params map[string]any) (any, error) {
			scope, _ := params["scope"].(string)
			keys, err := r.svc.KV().List(call.Plugin.ID, scope)
			if err != nil {
				return nil, err
			}
			return map[string]any{"keys": keys}, nil
		},
	})

	r.Register(BridgeMethodSpec{
		Method:             "kv.clear",
		RequiredPermission: "bridge:kv",
		Handler: func(_ context.Context, call BridgeCallContext, params map[string]any) (any, error) {
			scope, _ := params["scope"].(string)
			var keepKeys []string
			if raw, ok := params["keepKeys"].([]any); ok {
				for _, item := range raw {
					if s, okS := item.(string); okS && strings.TrimSpace(s) != "" {
						keepKeys = append(keepKeys, strings.TrimSpace(s))
					}
				}
			}
			if err := r.svc.KV().ClearScope(call.Plugin.ID, scope, keepKeys); err != nil {
				return nil, err
			}
			return map[string]any{"ok": true}, nil
		},
	})
}
