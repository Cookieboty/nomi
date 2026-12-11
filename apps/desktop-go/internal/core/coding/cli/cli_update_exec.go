package cli

import (
	"os"
	"regexp"
	"strings"

	"github.com/Cookieboty/nomi-ai/apps/desktop-go/internal/core/provider/usage"
	util "github.com/Cookieboty/nomi-ai/apps/desktop-go/internal/jsutil"
)

var (
	winBinSuffixRe = regexp.MustCompile(`(?i)\.(?:cmd|bat|exe)$`)
	posixSafeArgRe = regexp.MustCompile(`^[A-Za-z0-9_@%+=:,./-]+$`)
)

// quoteShellArg quotes a single argument for cmd.exe (win32) or /bin/sh (POSIX).
func quoteShellArg(arg, platform string) string {
	if platform == "" {
		platform = usage.Platform()
	}
	if platform == "win32" {
		if arg == "" {
			return `""`
		}
		if !strings.ContainsAny(arg, " \t\"&|<>^()%!;") {
			return arg
		}
		return `"` + strings.ReplaceAll(arg, `"`, `\"`) + `"`
	}
	if arg == "" {
		return `''`
	}
	if posixSafeArgRe.MatchString(arg) {
		return arg
	}
	return `'` + strings.ReplaceAll(arg, `'`, `'\''`) + `'`
}

// execOptsFor builds spawn parameters for shell:true/false on the target platform.
func execOptsFor(file string, args []string, shell bool, platform string) (string, []string, bool) {
	if platform == "" {
		platform = usage.Platform()
	}
	if !shell {
		return file, args, false
	}
	quoted := make([]string, 0, len(args)+1)
	quoted = append(quoted, quoteShellArg(file, platform))
	for _, a := range args {
		quoted = append(quoted, quoteShellArg(a, platform))
	}
	command := strings.Join(quoted, " ")
	if platform == "win32" {
		comspec := os.Getenv("comspec")
		if comspec == "" {
			comspec = "cmd.exe"
		}
		return comspec, []string{"/d", "/s", "/c", `"` + command + `"`}, true
	}
	return "/bin/sh", []string{"-c", command}, false
}

// neutralCliCwd returns a neutral working directory so npm probes/updates never inherit workspace .npmrc files.
func neutralCliCwd() string {
	for _, dir := range []string{os.TempDir(), usage.Homedir()} {
		if dir == "" {
			continue
		}
		if st, err := os.Stat(dir); err == nil && st.IsDir() {
			return dir
		}
	}
	return ""
}

// cliCommandBase returns the lowercased command basename across POSIX/Windows separators with .cmd/.bat/.exe stripped.
func cliCommandBase(cmd string) string {
	s := strings.TrimSpace(cmd)
	if idx := strings.LastIndexAny(s, `/\`); idx >= 0 {
		s = s[idx+1:]
	}
	s = winBinSuffixRe.ReplaceAllString(s, "")
	return util.JSLower(s)
}

type envKV struct {
	key, val string
}

var cliUpdateEnvDefaults = []envKV{
	{"CI", "true"},
	{"npm_config_audit", "false"},
	{"npm_config_fund", "false"},
	{"npm_config_update_notifier", "false"},
	{"npm_config_progress", "false"},
	{"npm_config_foreground_scripts", "true"},
	{"npm_config_loglevel", "http"},
	{"npm_config_fetch_timeout", "60000"},
	{"npm_config_fetch_retry_mintimeout", "5000"},
	{"npm_config_fetch_retry_maxtimeout", "15000"},
	{"npm_config_fetch_retries", "2"},
}

// withCliUpdateEnv injects non-overriding non-interactive npm defaults for CLI installs/updates.
func withCliUpdateEnv(env *util.Obj) *util.Obj {
	var out *util.Obj
	if env == nil {
		out = usage.ProcessEnv()
	} else {
		out = env.Clone()
	}
	for _, kv := range cliUpdateEnvDefaults {
		if _, ok := envLookupCI(out, kv.key); !ok {
			out.Set(kv.key, kv.val)
		}
	}
	return out
}
