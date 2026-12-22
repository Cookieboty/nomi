package accounts

import (
	"os"
	"path/filepath"

	"github.com/Cookieboty/nomi-ai/apps/desktop-go/internal/cliplugins/builtin"
	"github.com/Cookieboty/nomi-ai/apps/desktop-go/internal/clisdk"
	"github.com/Cookieboty/nomi-ai/apps/desktop-go/internal/clisdk/launch"
	"github.com/Cookieboty/nomi-ai/apps/desktop-go/internal/core/companion/charcontract"
	"github.com/Cookieboty/nomi-ai/apps/desktop-go/internal/core/foundation/clihome"
	"github.com/Cookieboty/nomi-ai/apps/desktop-go/internal/core/foundation/utils"
	util "github.com/Cookieboty/nomi-ai/apps/desktop-go/internal/jsutil"
)

const autoClassifierConsentKey = clihome.AutoClassifierConsentKey

func accountCap(kind string) *clisdk.AccountCapability {
	if m := builtin.Impl(kind); m != nil {
		return m.Accounts
	}
	return nil
}

func capOf(kind string, field string) *clisdk.AccountCapability {
	c := accountCap(kind)
	if c == nil {
		panic(typeErr("Cannot read properties of undefined (reading '" + field + "')"))
	}
	return c
}

// HomeEnv = HOME_ENV[kind] ("" for unknown kinds = undefined).
func HomeEnv(kind string) string {
	if c := accountCap(kind); c != nil {
		return c.HomeEnv
	}
	return ""
}

// OfficialStrip = OFFICIAL_STRIP[kind].
func OfficialStrip(kind string) []string { return capOf(kind, "filter").Strip }

// LoginArgs = loginArgs(kind).
func LoginArgs(kind string) []string { return capOf(kind, "loginArgs").LoginArgs }

// LogoutArgs = logoutArgs(kind) (nil = null).
func LogoutArgs(kind string) []string { return capOf(kind, "logoutArgs").LogoutArgs }

// UserCliHome delegates to core/foundation/clihome.
func UserCliHome(kind string, env *util.Obj, home string) string {
	return clihome.UserCliHome(kind, env, home)
}

// CanonicalDir = canonicalDir.
func CanonicalDir(p string) string { return launch.CanonicalDir(p) }

// HomeProblem = LinkProblem.
type HomeProblem = clihome.HomeProblem

// EnsureAccountHome delegates to core/foundation/clihome.
func EnsureAccountHome(kind, accountDir, userDir, platform string) ([]HomeProblem, error) {
	return clihome.EnsureAccountHome(kind, accountDir, userDir, platform)
}

// LinkCodexConfigRefs delegates to core/foundation/clihome.
func LinkCodexConfigRefs(accountDir, userDir, platform string) []HomeProblem {
	return clihome.LinkCodexConfigRefs(accountDir, userDir, platform)
}

func parseJSON(src string) (any, error) {
	v, err := util.ParseString(src)
	if err == nil {
		return v, nil
	}
	if _, e := charcontract.ParseJSON(src); e != nil {
		return nil, jsonSyntax(e.Error())
	}
	return nil, jsonSyntax(err.Error())
}

func jsonSyntax(msg string) error { return jsThrow("SyntaxError", msg) }

func readJSONObj(file string) *util.Obj {
	b, err := os.ReadFile(file)
	if err != nil {
		return nil
	}
	v, err := parseJSON(string(b))
	if err != nil {
		return nil
	}
	return rec(v)
}

func writePrivate(file, data string) error {
	return utils.WritePrivateFileAtomicNode(file, []byte(data))
}

func sanitizeID(id string) string {
	out := make([]byte, 0, len(id))
	for _, r := range id {
		switch {
		case r == '-' || r == '_' || (r >= '0' && r <= '9') || (r >= 'a' && r <= 'z') || (r >= 'A' && r <= 'Z'):
			out = append(out, byte(r))
		case r >= 0x10000:
			out = append(out, '_', '_')
		default:
			out = append(out, '_')
		}
	}
	return string(out)
}

// AccountDirFor = accountDirFor.
func AccountDirFor(root, kind, id string) string {
	return CanonicalDir(filepath.Join(root, "homes", kind, sanitizeID(id)))
}

// OfficialAccountEnv = officialAccountEnv (accountDir nil = null).
func OfficialAccountEnv(kind string, env *util.Obj, accountDir *string) *util.Obj {
	out := env.Clone()
	for _, k := range OfficialStrip(kind) {
		out.Delete(k)
	}
	he := HomeEnv(kind)
	if accountDir != nil && *accountDir != "" {
		out.Set(he, *accountDir)
		if kind == "claude" {
			out.Set("CLAUDE_CODE_DISABLE_AGENT_VIEW", "1")
		}
	} else if v := env.Get(he); truthy(v) {
		out.Set(he, v)
	}
	return out
}

// OfficialAccountArgs = officialAccountArgs.
func OfficialAccountArgs(kind string, accountDir *string) []string {
	if accountDir == nil || *accountDir == "" {
		return []string{}
	}
	return append([]string{}, capOf(kind, "accountArgs").AccountArgs...)
}
