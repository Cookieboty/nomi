package cli

import (
	"context"
	"os/exec"
	"regexp"
	"strings"
	"time"

	"github.com/Cookieboty/nomi-ai/apps/desktop-go/internal/core/provider/usage"
	util "github.com/Cookieboty/nomi-ai/apps/desktop-go/internal/jsutil"
	"github.com/Cookieboty/nomi-ai/apps/desktop-go/internal/nodeproc"
)

const defaultNodeVersionTimeoutMs = 8000

var (
	nodeVerRe         = regexp.MustCompile(`v?(\d+\.\d+\.\d+)`)
	nodeVersionRunner = runDirectNodeVersion
)

func envDeleteCI(env *util.Obj, name string) {
	if env == nil {
		return
	}
	target := util.JSLower(name)
	for _, k := range env.Keys() {
		if util.JSLower(k) == target {
			env.Delete(k)
		}
	}
}

func runDirectNodeVersion(bin string, env *util.Obj, timeoutMs int) (string, error) {
	if timeoutMs <= 0 {
		timeoutMs = defaultNodeVersionTimeoutMs
	}
	probeEnv := env
	if probeEnv == nil {
		probeEnv = WithCliPath(nil)
	} else {
		probeEnv = probeEnv.Clone()
	}
	probeEnv.Set("NO_COLOR", "1")
	envDeleteCI(probeEnv, "NODE_OPTIONS")

	ctx, cancel := context.WithTimeout(context.Background(), time.Duration(timeoutMs)*time.Millisecond)
	defer cancel()

	// Run read-only `node --version` directly without procbox so Windows hosts inside a parent
	// Job Object, Administrator accounts with LUA_TOKEN denials, or AV hooks blocking
	// CREATE_SUSPENDED/ResumeThread never falsely report Node.js as missing.
	cmd := exec.CommandContext(ctx, bin, "--version")
	cmd.Dir = neutralCliCwd()
	cmd.Env = nodeproc.LibuvEnv(usage.EnvSlice(probeEnv))
	hideWindow(cmd)
	out, err := cmd.CombinedOutput()
	return nodeproc.DecodeChunk(out), err
}

func parseNodeVersionOutput(raw string) string {
	cleaned := strings.ReplaceAll(raw, "\x00", "")
	if m := nodeVerRe.FindStringSubmatch(cleaned); m != nil {
		return m[1]
	}
	return ""
}

func envWithWindowsRegistryPath(base *util.Obj) *util.Obj {
	if base == nil {
		base = WithCliPath(nil)
	}
	regDirs := windowsRegistryPathDirs()
	if len(regDirs) == 0 {
		return base
	}
	key := pathKey(base)
	cur := splitPathEntries(envStr(base, key), "win32")
	all := append([]string{}, cur...)
	for _, d := range regDirs {
		in := false
		for _, c := range all {
			if strings.EqualFold(c, d) {
				in = true
				break
			}
		}
		if !in && usage.ExistsSync(d) {
			all = append(all, d)
		}
	}
	out := base.Clone()
	out.Set(key, strings.Join(all, ";"))
	return out
}

func nodeCandidatesOnPath(env *util.Obj, platform string) []string {
	if platform == "" {
		platform = usage.Platform()
	}
	if env == nil {
		env = WithCliPath(nil)
	}
	var out []string
	seen := map[string]bool{}
	add := func(cand string) {
		cand = strings.TrimSpace(cand)
		if cand == "" {
			return
		}
		key := cand
		if platform == "win32" {
			key = strings.ToLower(cand)
		}
		if seen[key] {
			return
		}
		seen[key] = true
		out = append(out, cand)
	}

	add(ResolveNodeBin())
	names := []string{"node"}
	if platform == "win32" {
		names = []string{"node.exe", "node"}
	}
	for _, name := range names {
		for _, cand := range findAllOnPath(name, env, platform, nil) {
			add(cand)
		}
	}
	if len(out) == 0 && platform == "win32" {
		regEnv := envWithWindowsRegistryPath(env)
		for _, name := range names {
			for _, cand := range findAllOnPath(name, regEnv, platform, nil) {
				add(cand)
			}
		}
	}
	if platform == "win32" {
		add("node.exe")
	} else {
		add("node")
	}
	return out
}

// ReadPathNodeVersion = readPathNodeVersion（"" = null）。
func ReadPathNodeVersion() string {
	platform := usage.Platform()
	env := WithCliPath(nil)
	for _, cand := range nodeCandidatesOnPath(env, platform) {
		out, _ := nodeVersionRunner(cand, env, defaultNodeVersionTimeoutMs)
		if v := parseNodeVersionOutput(out); v != "" {
			return v
		}
	}
	return ""
}

// ForgetNodeBinCache clears the cached Node.js binary path so the next probe re-scans PATH.
func ForgetNodeBinCache() {
	detMu.Lock()
	nodeBinCache = nil
	detMu.Unlock()
}
