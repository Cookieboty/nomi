// Package clihome：各 CLI 主目录解析、账号目录共享文件软链初始化（供 gwstore/agents 与 coding/cli/accounts 共享，无领域环）。
package clihome

import (
	"os"
	"path/filepath"
	"regexp"
	"runtime"
	"strings"
	"time"

	"github.com/Cookieboty/nomi-ai/apps/desktop-go/internal/cliplugins/builtin"
	"github.com/Cookieboty/nomi-ai/apps/desktop-go/internal/cliplugins/codex"
	"github.com/Cookieboty/nomi-ai/apps/desktop-go/internal/clisdk"
	"github.com/Cookieboty/nomi-ai/apps/desktop-go/internal/clisdk/launch"
	"github.com/Cookieboty/nomi-ai/apps/desktop-go/internal/core/foundation/utils"
	util "github.com/Cookieboty/nomi-ai/apps/desktop-go/internal/jsutil"
)

type HomeProblem = launch.LinkProblem

var claudeRoutingEnv = map[string]bool{
	"ANTHROPIC_BASE_URL": true, "ANTHROPIC_API_KEY": true, "ANTHROPIC_AUTH_TOKEN": true,
	"CLAUDE_CODE_OAUTH_TOKEN": true, "ANTHROPIC_PROFILE": true, "ANTHROPIC_MODEL": true,
	"ANTHROPIC_SMALL_FAST_MODEL": true, "ANTHROPIC_DEFAULT_OPUS_MODEL": true,
	"ANTHROPIC_DEFAULT_SONNET_MODEL": true, "ANTHROPIC_DEFAULT_HAIKU_MODEL": true,
	"CLAUDE_CODE_USE_BEDROCK": true, "CLAUDE_CODE_USE_VERTEX": true, "CLAUDE_CODE_USE_FOUNDRY": true,
}

var claudeUserKeys = []string{
	"mcpServers", "projects", "theme", "editorMode", "hasCompletedOnboarding",
	"autoUpdates", "verbose", "preferredNotifChannel",
	"hasSeenAutoModeEntryWarning", "hasSeenAutoDefaultNotice",
	"hasSeenAutoModeOutsideReadPrompt", "hasResetAutoModeOptInForDefaultOffer",
	"autoModeEnvSetup", "autoModeClassifierBillingNoticeAcknowledgedAt",
}

const AutoClassifierConsentKey = "autoModeClassifierBillingNoticeAcknowledgedAt"

const autoClassifierConsentKey = AutoClassifierConsentKey

func accountCap(kind string) *clisdk.AccountCapability {
	if m := builtin.Impl(kind); m != nil {
		return m.Accounts
	}
	return nil
}

func envMap(env *util.Obj) clisdk.Env {
	m := clisdk.Env{}
	for _, k := range env.Keys() {
		if s, ok := env.Get(k).(string); ok {
			m[k] = s
		}
	}
	return m
}

func processEnv() *util.Obj {
	o := util.NewObj()
	for _, e := range os.Environ() {
		if k, v, ok := strings.Cut(e, "="); ok {
			o.Set(k, v)
		}
	}
	return o
}

func expandDir(o *util.Obj, k, home string) (string, bool) {
	if o == nil {
		return "", false
	}
	raw, _ := o.Get(k).(string)
	v := util.JSTrim(raw)
	if v == "" {
		return "", false
	}
	if v == "~" {
		return home, true
	}
	if strings.HasPrefix(v, "~/") || strings.HasPrefix(v, `~\`) {
		return filepath.Join(home, v[2:]), true
	}
	a, _ := filepath.Abs(v)
	return a, true
}

func orStr(v string, ok bool, def string) string {
	if ok {
		return v
	}
	return def
}

func defaultPlatform() string {
	switch runtime.GOOS {
	case "windows":
		return "win32"
	case "darwin":
		return "darwin"
	default:
		return runtime.GOOS
	}
}

func existsSync(p string) bool {
	_, err := os.Stat(p)
	return err == nil
}

// UserCliHome resolves the user's native CLI configuration home directory.
func UserCliHome(kind string, env *util.Obj, home string) string {
	if env == nil {
		env = processEnv()
	}
	if home == "" {
		if h, err := os.UserHomeDir(); err == nil {
			home = h
		}
	}
	switch kind {
	case "claude":
		v, ok := expandDir(env, "CLAUDE_CONFIG_DIR", home)
		return orStr(v, ok, filepath.Join(home, ".claude"))
	case "codex":
		v, ok := expandDir(env, "CODEX_HOME", home)
		return orStr(v, ok, filepath.Join(home, ".codex"))
	case "grok":
		v, ok := expandDir(env, "GROK_HOME", home)
		return orStr(v, ok, filepath.Join(home, ".grok"))
	case "gemini":
		if s, ok := env.Get("GEMINI_CLI_HOME").(string); ok {
			if t := util.JSTrim(s); t != "" {
				return t
			}
		}
		return home
	}
	if c := accountCap(kind); c != nil && c.UserHome != nil {
		return c.UserHome(envMap(env), home)
	}
	return ""
}

// EnsureAccountHome initializes shared symlinks/config files inside an isolated account/agent directory.
func EnsureAccountHome(kind, accountDir, userDir, platform string) ([]HomeProblem, error) {
	c := accountCap(kind)
	if c == nil {
		return nil, util.JSError{Name: "TypeError", Message: "Cannot read properties of undefined (reading 'shared')"}
	}
	if platform == "" {
		platform = defaultPlatform()
	}
	if kind == "grok" {
		accBin := filepath.Join(accountDir, "bin")
		if st, err := os.Lstat(accBin); err == nil && st.Mode()&os.ModeSymlink == 0 {
			_ = os.RemoveAll(accBin)
		}
	}
	problems, err := launch.EnsureSharedHome(accountDir, userDir, c.Shared, platform)
	if err != nil {
		return nil, err
	}
	if kind == "claude" {
		if err := syncClaudeFiles(accountDir, userDir); err != nil {
			return nil, err
		}
	}
	if kind == "codex" {
		if err := syncCodexConfig(accountDir, userDir); err != nil {
			return nil, err
		}
		problems = append(problems, LinkCodexConfigRefs(accountDir, userDir, platform)...)
	}
	if problems == nil {
		problems = []HomeProblem{}
	}
	return problems, nil
}

func readJSONObj(file string) *util.Obj {
	b, err := os.ReadFile(file)
	if err != nil {
		return nil
	}
	v, err := util.ParseString(string(b))
	if err != nil {
		return nil
	}
	return util.AsObj(v)
}

func userClaudeJSON(userDir string) string {
	inside := filepath.Join(userDir, ".claude.json")
	if existsSync(inside) {
		return inside
	}
	return filepath.Join(filepath.Dir(userDir), ".claude.json")
}

func syncClaudeFiles(accountDir, userDir string) error {
	userSettings := readJSONObj(filepath.Join(userDir, "settings.json"))
	settings := userSettings.Clone()
	settings.Delete("apiKeyHelper")
	if ev, ok := settings.Lookup("env"); ok && util.Truthy(ev) {
		var entries [][2]any
		switch x := ev.(type) {
		case *util.Obj:
			for _, k := range x.Keys() {
				v, _ := x.Lookup(k)
				entries = append(entries, [2]any{k, v})
			}
		case []any:
			for i, v := range x {
				entries = append(entries, [2]any{util.JSString(float64(i)), v})
			}
		}
		switch ev.(type) {
		case *util.Obj, []any:
			env := util.NewObj()
			for _, e := range entries {
				if !claudeRoutingEnv[e[0].(string)] {
					env.Set(e[0].(string), e[1])
				}
			}
			settings.Set("env", env)
		}
	}
	if err := utils.WritePrivateFileAtomicNode(filepath.Join(accountDir, "settings.json"), []byte(util.StringifyIndent(settings, "  "))); err != nil {
		return err
	}
	user := readJSONObj(userClaudeJSON(userDir))
	mineFile := filepath.Join(accountDir, ".claude.json")
	next := readJSONObj(mineFile).Clone()
	for _, k := range claudeUserKeys {
		if v, ok := user.Lookup(k); ok {
			next.Set(k, v)
		}
	}
	if _, ok := userSettings.Lookup("autoMode"); ok {
		next.Set(autoClassifierConsentKey, float64(time.Now().UnixMilli()))
	}
	return utils.WritePrivateFileAtomicNode(mineFile, []byte(util.StringifyIndent(next, "  ")))
}

var (
	codexPathKey      = regexp.MustCompile(`(?:_file|_json|_path|_dir|_toml|_md)$`)
	codexAssignRe     = regexp.MustCompile(`^\s*([A-Za-z0-9_.-]+)\s*=\s*(?:"([^"\\]*)"|'([^']*)')\s*(?:#.*)?$`)
	schemeOrTildeRe   = regexp.MustCompile(`^~|^[A-Za-z][A-Za-z0-9+.-]*:`)
	codexPrivateFiles = map[string]bool{"auth.json": true, ".credentials.json": true, "config.toml": true, "log": true, "tmp": true, ".tmp": true}
)

// LinkCodexConfigRefs links relative paths referenced inside Codex config.toml into accountDir.
func LinkCodexConfigRefs(accountDir, userDir, platform string) []HomeProblem {
	b, err := os.ReadFile(filepath.Join(userDir, "config.toml"))
	if err != nil {
		return nil
	}
	sanitized := SanitizeCodexConfig(string(b))
	shared := map[string]bool{}
	for _, e := range codex.Accounts.Shared {
		shared[e.Name] = true
	}
	seen := map[string]bool{}
	var problems []HomeProblem
	for _, line := range strings.Split(sanitized, "\n") {
		m := codexAssignRe.FindStringSubmatch(line)
		if m == nil || !codexPathKey.MatchString(m[1]) {
			continue
		}
		value := m[2]
		if value == "" {
			value = m[3]
		}
		value = strings.TrimSpace(value)
		if value == "" || filepath.IsAbs(value) || schemeOrTildeRe.MatchString(value) {
			continue
		}
		first := strings.FieldsFunc(value, func(r rune) bool { return r == '/' || r == '\\' })
		if len(first) == 0 || value[0] == '/' || value[0] == '\\' {
			continue
		}
		name := first[0]
		if name == "." || name == ".." || codexPrivateFiles[name] || shared[name] || seen[name] {
			continue
		}
		seen[name] = true
		target := filepath.Join(userDir, name)
		st, err := os.Stat(target)
		if err != nil {
			continue
		}
		if reason := launch.LinkShared(target, filepath.Join(accountDir, name), st.IsDir(), platform); reason != "" {
			problems = append(problems, HomeProblem{Entry: name, Reason: reason})
		}
	}
	return problems
}
