package clisession

import (
	"github.com/Cookieboty/nomi-ai/apps/desktop-go/internal/core/coding/cli"
	"github.com/Cookieboty/nomi-ai/apps/desktop-go/internal/core/provider/usage"
	util "github.com/Cookieboty/nomi-ai/apps/desktop-go/internal/jsutil"
)

// ChildEnvOptions configures child subprocess environment construction.
type ChildEnvOptions struct {
	StripKeys   []string
	LaunchStrip []string
	LaunchEnv   *util.Obj
	ExtraEnv    map[string]string
}

// BuildChildEnv returns the process environment augmented with CLI PATH entries,
// stripped of configured keys, and overlaid with launchEnv then extraEnv.
func BuildChildEnv(opts ChildEnvOptions) []string {
	drop := map[string]bool{}
	for _, k := range opts.StripKeys {
		drop[k] = true
	}
	for _, k := range opts.LaunchStrip {
		drop[k] = true
	}
	for k := range opts.ExtraEnv {
		drop[k] = true
	}
	if opts.LaunchEnv != nil {
		for _, k := range opts.LaunchEnv.Keys() {
			drop[k] = true
		}
	}
	base := cli.WithCliPath(usage.ProcessEnv())
	for k := range drop {
		base.Delete(k)
	}
	env := usage.EnvSlice(base)
	if opts.LaunchEnv != nil {
		for _, k := range opts.LaunchEnv.Keys() {
			if _, over := opts.ExtraEnv[k]; !over {
				env = append(env, k+"="+util.Str(opts.LaunchEnv.Get(k)))
			}
		}
	}
	for k, v := range opts.ExtraEnv {
		env = append(env, k+"="+v)
	}
	return env
}
