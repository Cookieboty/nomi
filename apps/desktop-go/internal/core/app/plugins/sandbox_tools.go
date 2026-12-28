package plugins

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"os"
	"regexp"
	"slices"
	"strings"
	"time"

	"github.com/tetratelabs/wazero"

	"github.com/Cookieboty/nomi-ai/apps/desktop-go/internal/ai/bundleigbase/tools"
	"github.com/Cookieboty/nomi-ai/apps/desktop-go/internal/ai/runtime/igtools"
	"github.com/Cookieboty/nomi-ai/apps/desktop-go/internal/core/foundation/pluginport"
	util "github.com/Cookieboty/nomi-ai/apps/desktop-go/internal/jsutil"
)

const (
	maxToolHTTPBodyBytes  = 256 << 10 // 256 KiB
	maxToolWasmFileBytes  = 16 << 20  // 16 MiB
	wasmToolMemoryPages   = 256       // 16 MiB (64 KiB * 256)
	defaultToolHTTPTimeMs = 15000
	maxToolHTTPTimeMs     = 60000
	wasmToolExecTimeout   = 10 * time.Second
)

var (
	toolTemplateRe = regexp.MustCompile(`\{\{(args|settings)\.([a-zA-Z0-9_.-]+)\}\}`)
	exactTmplRe    = regexp.MustCompile(`^\{\{(args|settings)\.([a-zA-Z0-9_.-]+)\}\}$`)
)

// declarativeHTTPToolSpec defines a network-guarded HTTP tool contributed by a plugin.
type declarativeHTTPToolSpec struct {
	Method    string            `json:"method"`
	URL       string            `json:"url"`
	Headers   map[string]string `json:"headers,omitempty"`
	Query     map[string]string `json:"query,omitempty"`
	Body      any               `json:"body,omitempty"`
	TimeoutMs int               `json:"timeoutMs,omitempty"`
}

// SanitizePluginToolName maps (pluginID, toolName) into a collision-free tool identifier
// matching [a-z0-9_] and capped at 64 characters.
func SanitizePluginToolName(pluginID, toolName string) string {
	clean := func(s string) string {
		return strings.Map(func(r rune) rune {
			switch {
			case r >= 'a' && r <= 'z', r >= '0' && r <= '9':
				return r
			case r >= 'A' && r <= 'Z':
				return r - 'A' + 'a'
			default:
				return '_'
			}
		}, strings.TrimSpace(s))
	}
	p := strings.Trim(clean(pluginID), "_")
	t := strings.Trim(clean(toolName), "_")
	if p == "" {
		p = "ext"
	}
	if t == "" {
		t = "tool"
	}
	name := "plugin_" + p + "__" + t
	if len(name) > 64 {
		name = name[:64]
	}
	return name
}

// BuildSandboxToolDefinitions compiles enabled plugin tool contributions into tools.Definition values.
func (s *Service) BuildSandboxToolDefinitions() []tools.Definition {
	return s.buildSandboxToolDefinitions(false)
}

func (s *Service) buildSandboxToolDefinitions(allowLoopback bool) []tools.Definition {
	if s == nil {
		return nil
	}
	assets := s.ActiveToolAssets()
	if len(assets) == 0 {
		return nil
	}
	out := make([]tools.Definition, 0, len(assets))
	seen := make(map[string]bool, len(assets))
	for _, a := range assets {
		name := SanitizePluginToolName(a.PluginID, a.Name)
		if seen[name] {
			continue
		}
		seen[name] = true
		asset := a
		var inputSchema *util.Obj
		if len(asset.InputSchema) > 0 {
			if b, err := json.Marshal(asset.InputSchema); err == nil {
				if parsed, perr := util.Parse(b); perr == nil {
					if obj, ok := parsed.(*util.Obj); ok {
						inputSchema = obj
					}
				}
			}
		}
		if inputSchema == nil {
			inputSchema = util.NewObj("type", "object", "additionalProperties", true)
		}
		desc := strings.TrimSpace(asset.Description)
		if desc != "" {
			desc = fmt.Sprintf("[%s] %s", asset.PluginID, desc)
		}
		out = append(out, tools.Definition{
			Name:        name,
			Description: desc,
			Input:       inputSchema,
			ReadOnly:    asset.ReadOnly,
			Dangerous:   !asset.ReadOnly,
			Execute: func(ctx context.Context, input any, _ tools.ExecContext) (any, error) {
				if req := strings.ToLower(strings.TrimSpace(igtools.RequesterOf(ctx))); req != "" && !s.IsSharedWithCli(asset.PluginID, req) {
					return nil, fmt.Errorf("plugin %q is disabled for CLI agent %q", asset.PluginID, req)
				}
				args := coerceToolArgs(input)
				switch asset.Runtime {
				case "declarative-http":
					return execDeclarativeHTTPTool(ctx, asset, args, allowLoopback)
				case "wasm":
					return execWasmTool(ctx, asset, args)
				default:
					return nil, fmt.Errorf("unsupported plugin tool runtime %q", asset.Runtime)
				}
			},
		})
	}
	return out
}

// NewToolConsumer registers sandboxed plugin tools into the main chat tool registry and
// invokes syncContext whenever active tool definitions change (so Coding CLIs stay in sync).
func (s *Service) NewToolConsumer(mainReg tools.Registry, syncContext func([]tools.Definition)) pluginport.ContributionConsumer {
	return pluginport.ContributionConsumerFunc{
		KindName: "tools",
		Fn: func(_ context.Context, _ []pluginport.InstalledPlugin, scope *pluginport.PluginScope) error {
			defs := s.BuildSandboxToolDefinitions()
			names := make([]string, 0, len(defs))
			for _, d := range defs {
				if mainReg != nil {
					mainReg.Register(d)
				}
				names = append(names, d.Name)
			}
			if syncContext != nil {
				syncContext(defs)
			}
			if scope != nil {
				scope.OnDispose(func() {
					if mainReg != nil {
						for _, n := range names {
							mainReg.Unregister(n)
						}
					}
					if syncContext != nil {
						syncContext(nil)
					}
				})
			}
			return nil
		},
	}
}

func coerceToolArgs(input any) map[string]any {
	if input == nil {
		return map[string]any{}
	}
	if m, ok := input.(map[string]any); ok {
		return m
	}
	raw, err := json.Marshal(input)
	if err != nil {
		return map[string]any{}
	}
	var out map[string]any
	if err := json.Unmarshal(raw, &out); err != nil || out == nil {
		return map[string]any{}
	}
	return out
}

func lookupNestedValue(root map[string]any, dotted string) (any, bool) {
	if root == nil || dotted == "" {
		return nil, false
	}
	parts := strings.Split(dotted, ".")
	var cur any = root
	for _, p := range parts {
		m, ok := cur.(map[string]any)
		if !ok {
			return nil, false
		}
		v, exists := m[p]
		if !exists {
			return nil, false
		}
		cur = v
	}
	return cur, true
}

func stringifyTemplateValue(v any) string {
	switch x := v.(type) {
	case nil:
		return ""
	case string:
		return x
	case json.Number:
		return x.String()
	default:
		b, err := json.Marshal(x)
		if err != nil {
			return fmt.Sprint(x)
		}
		return string(b)
	}
}

func interpolateString(tpl string, args, settings map[string]any, escape func(string) string) string {
	return toolTemplateRe.ReplaceAllStringFunc(tpl, func(match string) string {
		sub := toolTemplateRe.FindStringSubmatch(match)
		if len(sub) != 3 {
			return match
		}
		var src map[string]any
		if sub[1] == "args" {
			src = args
		} else {
			src = settings
		}
		val, ok := lookupNestedValue(src, sub[2])
		if !ok {
			return ""
		}
		str := stringifyTemplateValue(val)
		if escape != nil {
			return escape(str)
		}
		return str
	})
}

func renderTemplateAny(v any, args, settings map[string]any) any {
	switch x := v.(type) {
	case string:
		if sub := exactTmplRe.FindStringSubmatch(x); len(sub) == 3 {
			src := settings
			if sub[1] == "args" {
				src = args
			}
			if val, ok := lookupNestedValue(src, sub[2]); ok {
				return val
			}
			return ""
		}
		return interpolateString(x, args, settings, nil)
	case []any:
		out := make([]any, len(x))
		for i, item := range x {
			out[i] = renderTemplateAny(item, args, settings)
		}
		return out
	case map[string]any:
		out := make(map[string]any, len(x))
		for k, item := range x {
			out[k] = renderTemplateAny(item, args, settings)
		}
		return out
	default:
		return x
	}
}

func redactSecrets(msg string, settings map[string]any) string {
	var walk func(v any)
	walk = func(v any) {
		switch x := v.(type) {
		case string:
			if len(x) >= 6 {
				msg = strings.ReplaceAll(msg, x, "[REDACTED]")
			}
		case map[string]any:
			for _, item := range x {
				walk(item)
			}
		case []any:
			for _, item := range x {
				walk(item)
			}
		}
	}
	walk(settings)
	return msg
}

func execDeclarativeHTTPTool(ctx context.Context, asset pluginport.PluginToolAsset, args map[string]any, allowLoopback bool) (any, error) {
	var spec declarativeHTTPToolSpec
	if err := json.Unmarshal([]byte(asset.RawJSON), &spec); err != nil {
		return nil, fmt.Errorf("invalid declarative-http tool spec: %w", err)
	}
	method := strings.ToUpper(strings.TrimSpace(spec.Method))
	if method == "" {
		method = http.MethodGet
	}
	switch method {
	case http.MethodGet, http.MethodPost, http.MethodPut, http.MethodPatch, http.MethodDelete:
	default:
		return nil, fmt.Errorf("unsupported HTTP method %q", method)
	}

	rawURL := interpolateString(strings.TrimSpace(spec.URL), args, asset.Settings, url.PathEscape)
	parsedURL, err := url.Parse(rawURL)
	if err != nil || parsedURL.Hostname() == "" {
		return nil, errors.New("invalid declarative-http tool URL")
	}
	host := strings.ToLower(parsedURL.Hostname())
	schemeOK := parsedURL.Scheme == "https" || (allowLoopback && parsedURL.Scheme == "http" && isLoopbackHost(host))
	if !schemeOK {
		return nil, errors.New("declarative-http tool requires https:// URL")
	}
	requiredPerm := "network:hosts:" + host
	if !slices.Contains(asset.GrantedPermissions, requiredPerm) {
		return nil, fmt.Errorf("plugin %q lacks required permission %q", asset.PluginID, requiredPerm)
	}
	if len(spec.Query) > 0 {
		q := parsedURL.Query()
		for k, v := range spec.Query {
			q.Set(k, interpolateString(v, args, asset.Settings, nil))
		}
		parsedURL.RawQuery = q.Encode()
	}

	var bodyReader io.Reader
	hasJSONBody := false
	if spec.Body != nil && method != http.MethodGet && method != http.MethodDelete {
		rendered := renderTemplateAny(spec.Body, args, asset.Settings)
		b, err := json.Marshal(rendered)
		if err != nil {
			return nil, fmt.Errorf("marshal request body: %w", err)
		}
		bodyReader = bytes.NewReader(b)
		hasJSONBody = true
	}

	timeoutMs := spec.TimeoutMs
	if timeoutMs <= 0 {
		timeoutMs = defaultToolHTTPTimeMs
	} else if timeoutMs > maxToolHTTPTimeMs {
		timeoutMs = maxToolHTTPTimeMs
	}
	reqCtx, cancel := context.WithTimeout(ctx, time.Duration(timeoutMs)*time.Millisecond)
	defer cancel()

	req, err := http.NewRequestWithContext(reqCtx, method, parsedURL.String(), bodyReader)
	if err != nil {
		return nil, errors.New(redactSecrets(SanitizeMarketplaceError(err), asset.Settings))
	}
	if hasJSONBody {
		req.Header.Set("Content-Type", "application/json")
	}
	for k, v := range spec.Headers {
		req.Header.Set(k, interpolateString(v, args, asset.Settings, nil))
	}

	client := newMarketplaceHTTPClient(allowLoopback, time.Duration(timeoutMs)*time.Millisecond)
	defer client.CloseIdleConnections()
	resp, err := client.Do(req)
	if err != nil {
		return nil, errors.New(redactSecrets(SanitizeMarketplaceError(err), asset.Settings))
	}
	defer func() { _ = resp.Body.Close() }()

	respBody, err := io.ReadAll(io.LimitReader(resp.Body, maxToolHTTPBodyBytes+1))
	if err != nil {
		return nil, errors.New(redactSecrets(SanitizeMarketplaceError(err), asset.Settings))
	}
	if len(respBody) > maxToolHTTPBodyBytes {
		respBody = respBody[:maxToolHTTPBodyBytes]
	}
	if resp.StatusCode < 200 || resp.StatusCode >= 300 {
		return nil, fmt.Errorf("HTTP %d: %s", resp.StatusCode, redactSecrets(string(respBody), asset.Settings))
	}
	var parsed any
	if err := json.Unmarshal(respBody, &parsed); err == nil {
		return parsed, nil
	}
	return map[string]any{
		"status": resp.StatusCode,
		"body":   redactSecrets(string(respBody), asset.Settings),
	}, nil
}

func execWasmTool(ctx context.Context, asset pluginport.PluginToolAsset, args map[string]any) (any, error) {
	st, err := os.Stat(asset.AbsPath)
	if err != nil || st.IsDir() {
		return nil, errors.New("wasm tool module not found")
	}
	if st.Size() > maxToolWasmFileBytes {
		return nil, errors.New("wasm tool module exceeds 16 MiB limit")
	}
	raw, err := os.ReadFile(asset.AbsPath)
	if err != nil {
		return nil, err
	}
	execCtx, cancel := context.WithTimeout(ctx, wasmToolExecTimeout)
	defer cancel()

	cfg := wazero.NewRuntimeConfigInterpreter().
		WithMemoryLimitPages(wasmToolMemoryPages).
		WithCloseOnContextDone(true)
	rt := wazero.NewRuntimeWithConfig(execCtx, cfg)
	defer func() { _ = rt.Close(context.Background()) }()

	// Pure compute sandbox: zero WASI filesystem or host network imports.
	modCfg := wazero.NewModuleConfig().WithName("plugin-tool")
	mod, err := rt.InstantiateWithConfig(execCtx, raw, modCfg)
	if err != nil {
		return nil, fmt.Errorf("instantiate wasm tool: %w", err)
	}
	defer func() { _ = mod.Close(context.Background()) }()

	mem := mod.ExportedMemory("memory")
	if mem == nil {
		return nil, errors.New("wasm tool missing exported memory")
	}
	callFn := mod.ExportedFunction("tool_call")
	if callFn == nil {
		return nil, errors.New("wasm tool missing exported tool_call function")
	}

	inBytes, err := json.Marshal(args)
	if err != nil {
		return nil, err
	}
	var inPtr uint32
	if allocFn := mod.ExportedFunction("alloc"); allocFn != nil {
		res, err := allocFn.Call(execCtx, uint64(len(inBytes)))
		if err != nil || len(res) == 0 {
			return nil, fmt.Errorf("wasm alloc failed: %w", err)
		}
		inPtr = uint32(res[0])
	} else if allocFn := mod.ExportedFunction("malloc"); allocFn != nil {
		res, err := allocFn.Call(execCtx, uint64(len(inBytes)))
		if err != nil || len(res) == 0 {
			return nil, fmt.Errorf("wasm malloc failed: %w", err)
		}
		inPtr = uint32(res[0])
	}
	if !mem.Write(inPtr, inBytes) {
		return nil, errors.New("wasm tool input out of memory bounds")
	}

	res, err := callFn.Call(execCtx, uint64(inPtr), uint64(len(inBytes)))
	if err != nil || len(res) == 0 {
		return nil, fmt.Errorf("wasm tool_call failed: %w", err)
	}
	packed := res[0]
	outPtr := uint32(packed >> 32)
	outLen := uint32(packed)
	if outLen > maxToolHTTPBodyBytes {
		return nil, errors.New("wasm tool output exceeds 256 KiB limit")
	}
	outBytes, ok := mem.Read(outPtr, outLen)
	if !ok {
		return nil, errors.New("wasm tool output out of memory bounds")
	}
	var parsed any
	if err := json.Unmarshal(outBytes, &parsed); err == nil {
		return parsed, nil
	}
	return map[string]any{"output": string(outBytes)}, nil
}
