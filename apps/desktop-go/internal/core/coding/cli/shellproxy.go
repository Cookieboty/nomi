package cli

import (
	"strings"
	"sync"
	"time"

	"github.com/Cookieboty/nomi-ai/apps/desktop-go/internal/jsutil"
)

// 终端里的代理：从 Finder / Dock 启动时，Nomi 拿不到 ~/.zshrc 里 export 的 https_proxy 等变量，
// agents（登录与对话）就会直连，OpenAI 等对不支持的地区回 403。读登录 shell 的 PATH 时顺带读这些
// 代理变量，只加进 agent 子进程的环境（WithCliPath），不改 Nomi 自己的进程环境，网关不受影响。
// 开关（默认打开）存在 userData/cli-network.json。

const (
	envStart = "__NOMI_ENV_START__"
	envEnd   = "__NOMI_ENV_END__"
)

// ShellProxyKeys：从登录 shell 带给 agent 的代理变量
var ShellProxyKeys = []string{
	"http_proxy", "https_proxy", "all_proxy", "no_proxy",
	"HTTP_PROXY", "HTTPS_PROXY", "ALL_PROXY", "NO_PROXY",
}

// ShellToolEnvKeys：从登录 shell 带给 agent 的非敏感工具连接句柄（GUI 启动时继承终端环境）
var ShellToolEnvKeys = []string{
	"BROWSER_USE_ACCESS_EXECUTOR_ID",
	"BROWSER_USE_ACCESS_PIPE_PATH",
	"BROWSER_USE_ACCESS_VERIFYING_IDENTITY",
}

// proxyTriggerKeys：子进程环境里已有其中任何一个（非空）时，认为用户已自己配置，不再注入
var proxyTriggerKeys = []string{
	"http_proxy", "https_proxy", "all_proxy", "HTTP_PROXY", "HTTPS_PROXY", "ALL_PROXY",
}

// 本机地址总是不走代理：agent 连 Nomi 网关（127.0.0.1）不能被送进代理
var loopbackNoProxy = []string{"localhost", "127.0.0.1", "::1"}

const systemProxyCacheTTL = 5 * time.Second

var (
	proxyMu           sync.Mutex
	shellProxy        map[string]string
	shellToolEnv      map[string]string
	systemProxyActive bool
	systemProxyReader = readOSSystemProxy
	systemProxyCache  map[string]string
	systemProxyAt     time.Time
	systemProxyTTL    = 5 * time.Second
	proxyChanged      func()
)

// SetSystemProxyReaderForTest injects a mock OS system proxy reader in tests (nil restores hermetic default).
func SetSystemProxyReaderForTest(fn func() map[string]string) {
	proxyMu.Lock()
	defer proxyMu.Unlock()
	if fn == nil {
		systemProxyReader = readOSSystemProxy
		systemProxyActive = false
	} else {
		systemProxyReader = fn
		systemProxyActive = true
	}
	systemProxyCache = nil
	systemProxyAt = time.Time{}
}

// ParseShellEnv：取登录 shell 输出里 envStart..envEnd 之间 `env` 的代理变量（没有 = 空 map）。
func ParseShellEnv(out string) map[string]string {
	res := map[string]string{}
	i := strings.LastIndex(out, envStart)
	if i < 0 {
		return res
	}
	rest := out[i+len(envStart):]
	if j := strings.Index(rest, envEnd); j >= 0 {
		rest = rest[:j]
	}
	want := map[string]bool{}
	for _, k := range ShellProxyKeys {
		want[k] = true
	}
	for _, line := range strings.Split(rest, "\n") {
		k, v, ok := strings.Cut(strings.TrimRight(line, "\r"), "=")
		if ok && want[k] && strings.TrimSpace(v) != "" {
			res[k] = strings.TrimSpace(v)
		}
	}
	return res
}

// ConfigureShellProxy：保留兼容签名；代理自动检测现已始终开启，不再读取旧版开关文件。
func ConfigureShellProxy(_ string, onChanged func()) {
	proxyMu.Lock()
	proxyChanged = onChanged
	proxyMu.Unlock()
}

// UseShellProxy：始终返回 true（已移除前端开关，自动继承系统或终端代理）。
func UseShellProxy() bool {
	return true
}

// SetUseShellProxy：保留兼容签名；代理自动检测现已始终开启。
func SetUseShellProxy(_ bool) error {
	proxyMu.Lock()
	cb := proxyChanged
	proxyMu.Unlock()
	if cb != nil {
		cb()
	}
	return nil
}

// SetShellProxy：登录 shell 读到的代理变量（测试也用它注入）。
func SetShellProxy(m map[string]string) {
	proxyMu.Lock()
	defer proxyMu.Unlock()
	shellProxy = m
	systemProxyActive = false
	systemProxyCache = nil
	systemProxyAt = time.Time{}
}

// ParseShellToolEnv：取登录 shell 输出里 envStart..envEnd 之间的工具连接环境变量。
func ParseShellToolEnv(out string) map[string]string {
	res := map[string]string{}
	i := strings.LastIndex(out, envStart)
	if i < 0 {
		return res
	}
	rest := out[i+len(envStart):]
	if j := strings.Index(rest, envEnd); j >= 0 {
		rest = rest[:j]
	}
	want := map[string]bool{}
	for _, k := range ShellToolEnvKeys {
		want[k] = true
	}
	for _, line := range strings.Split(rest, "\n") {
		k, v, ok := strings.Cut(strings.TrimRight(line, "\r"), "=")
		if ok && want[k] && strings.TrimSpace(v) != "" {
			res[k] = strings.TrimSpace(v)
		}
	}
	return res
}

// SetShellToolEnv：登录 shell 读到的工具连接环境变量（测试也用它注入/清理）。
func SetShellToolEnv(m map[string]string) {
	proxyMu.Lock()
	defer proxyMu.Unlock()
	shellToolEnv = cloneProxyMap(m)
}

// WithShellToolEnv：子进程环境里未设置的非敏感工具连接变量，从登录 shell 补充（绝不覆盖已有值）。
func WithShellToolEnv(env *util.Obj) *util.Obj {
	if env == nil {
		return env
	}
	proxyMu.Lock()
	m := cloneProxyMap(shellToolEnv)
	proxyMu.Unlock()
	if len(m) == 0 {
		return env
	}
	for _, k := range ShellToolEnvKeys {
		if strings.TrimSpace(envStr(env, k)) != "" {
			continue
		}
		if v := strings.TrimSpace(m[k]); v != "" {
			env.Set(k, v)
		}
	}
	return env
}

// EnableSystemProxyFallback：当登录 shell 未提供代理（例如 Windows GUI 启动或 macOS 未在 shell 中 export）时，
// 允许按短 TTL 回退读取操作系统代理设置。
func EnableSystemProxyFallback() {
	proxyMu.Lock()
	defer proxyMu.Unlock()
	systemProxyActive = true
	systemProxyCache = nil
	systemProxyAt = time.Time{}
}

func hasProxyURL(m map[string]string) bool {
	for _, k := range proxyTriggerKeys {
		if strings.TrimSpace(m[k]) != "" {
			return true
		}
	}
	return false
}

func cloneProxyMap(m map[string]string) map[string]string {
	if len(m) == 0 {
		return nil
	}
	out := make(map[string]string, len(m))
	for k, v := range m {
		out[k] = v
	}
	return out
}

func buildInjectedProxyMap(m map[string]string) map[string]string {
	out := map[string]string{}
	for _, k := range ShellProxyKeys {
		if k == "no_proxy" || k == "NO_PROXY" {
			continue
		}
		if v := strings.TrimSpace(m[k]); v != "" {
			out[k] = v
		}
	}
	if len(out) == 0 {
		return nil
	}
	// Mirror case pairs so tools reading either lowercase or uppercase env vars receive the proxy.
	for _, pair := range [][2]string{
		{"http_proxy", "HTTP_PROXY"},
		{"https_proxy", "HTTPS_PROXY"},
		{"all_proxy", "ALL_PROXY"},
	} {
		lo, hi := pair[0], pair[1]
		switch {
		case out[lo] != "" && out[hi] == "":
			out[hi] = out[lo]
		case out[hi] != "" && out[lo] == "":
			out[lo] = out[hi]
		}
	}
	if out["http_proxy"] != "" && out["https_proxy"] == "" {
		out["https_proxy"] = out["http_proxy"]
		out["HTTPS_PROXY"] = out["http_proxy"]
	}
	if out["http_proxy"] == "" && out["https_proxy"] == "" {
		mirrorAllProxyToHTTP(out)
	}
	return out
}

func setShellProxyNoURLOnly(m map[string]string) {
	proxyMu.Lock()
	defer proxyMu.Unlock()
	shellProxy = cloneProxyMap(m)
}

func effectiveShellProxy() map[string]string {
	proxyMu.Lock()
	if hasProxyURL(shellProxy) {
		m := cloneProxyMap(shellProxy)
		proxyMu.Unlock()
		return m
	}
	if !systemProxyActive || systemProxyReader == nil {
		proxyMu.Unlock()
		return nil
	}
	shellNoProxy := orDefault(strings.TrimSpace(shellProxy["no_proxy"]), strings.TrimSpace(shellProxy["NO_PROXY"]))
	if !systemProxyAt.IsZero() && time.Since(systemProxyAt) < systemProxyTTL {
		m := cloneProxyMap(systemProxyCache)
		proxyMu.Unlock()
		if len(m) > 0 && shellNoProxy != "" {
			m["no_proxy"] = mergeNoProxy(orDefault(m["no_proxy"], m["NO_PROXY"]) + "," + shellNoProxy)
			m["NO_PROXY"] = m["no_proxy"]
		}
		return m
	}
	reader := systemProxyReader
	proxyMu.Unlock()

	fresh := reader()

	proxyMu.Lock()
	if hasProxyURL(shellProxy) {
		m := cloneProxyMap(shellProxy)
		proxyMu.Unlock()
		return m
	}
	if systemProxyActive {
		systemProxyCache = cloneProxyMap(fresh)
		systemProxyAt = time.Now()
	}
	shellNoProxy = orDefault(strings.TrimSpace(shellProxy["no_proxy"]), strings.TrimSpace(shellProxy["NO_PROXY"]))
	proxyMu.Unlock()
	out := cloneProxyMap(fresh)
	if len(out) > 0 && shellNoProxy != "" {
		out["no_proxy"] = mergeNoProxy(orDefault(out["no_proxy"], out["NO_PROXY"]) + "," + shellNoProxy)
		out["NO_PROXY"] = out["no_proxy"]
	}
	return out
}

// DetectedShellProxy：终端或系统里检测到的代理地址（https 优先；没有 = ""），给界面显示。
func DetectedShellProxy() string {
	m := effectiveShellProxy()
	for _, k := range []string{"https_proxy", "HTTPS_PROXY", "all_proxy", "ALL_PROXY", "http_proxy", "HTTP_PROXY"} {
		if v := m[k]; v != "" {
			return redactProxy(v)
		}
	}
	return ""
}

// redactProxy：去掉代理地址里的用户名密码
func redactProxy(v string) string {
	scheme, rest, ok := strings.Cut(v, "://")
	if !ok {
		scheme, rest = "", v
	}
	if at := strings.LastIndex(rest, "@"); at >= 0 {
		rest = rest[at+1:]
	}
	if scheme == "" {
		return rest
	}
	return scheme + "://" + rest
}

// WithShellProxy：子进程环境里还没有代理时，加上终端或系统代理变量，并保证本机地址不走代理。
// 原地修改 env 并返回它。
func WithShellProxy(env *util.Obj) *util.Obj {
	if env == nil {
		return env
	}
	m := effectiveShellProxy()
	if len(m) == 0 {
		return env
	}
	for _, k := range proxyTriggerKeys {
		if strings.TrimSpace(envStr(env, k)) != "" {
			return env
		}
	}
	added := buildInjectedProxyMap(m)
	if len(added) == 0 {
		return env
	}
	for k, v := range added {
		env.Set(k, v)
	}
	noProxy := strings.TrimSpace(envStr(env, "no_proxy"))
	if noProxy == "" {
		noProxy = strings.TrimSpace(envStr(env, "NO_PROXY"))
	}
	if noProxy == "" {
		noProxy = orDefault(m["no_proxy"], m["NO_PROXY"])
	}
	merged := mergeNoProxy(noProxy)
	env.Set("no_proxy", merged)
	env.Set("NO_PROXY", merged)
	return env
}

// EffectiveCliProxyEnv returns the proxy environment map resolved from the login shell or OS system proxy,
// or nil if no proxy is configured.
func EffectiveCliProxyEnv() map[string]string {
	m := effectiveShellProxy()
	if !hasProxyURL(m) {
		return nil
	}
	out := buildInjectedProxyMap(m)
	if len(out) == 0 {
		return nil
	}
	merged := mergeNoProxy(orDefault(m["no_proxy"], m["NO_PROXY"]))
	out["no_proxy"] = merged
	out["NO_PROXY"] = merged
	return out
}

func mergeNoProxy(cur string) string {
	parts := []string{}
	seen := map[string]bool{}
	for _, p := range strings.FieldsFunc(cur, func(r rune) bool { return r == ',' || r == ' ' || r == '\t' }) {
		if !seen[strings.ToLower(p)] {
			seen[strings.ToLower(p)] = true
			parts = append(parts, p)
		}
	}
	for _, h := range loopbackNoProxy {
		if !seen[h] {
			seen[h] = true
			parts = append(parts, h)
		}
	}
	return strings.Join(parts, ",")
}
