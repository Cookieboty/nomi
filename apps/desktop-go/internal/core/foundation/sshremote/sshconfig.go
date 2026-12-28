package sshremote

import (
	"bufio"
	"os"
	"path"
	"path/filepath"
	"strconv"
	"strings"
)

// ConfigHost represents a non-wildcard Host entry parsed from ~/.ssh/config.
type ConfigHost struct {
	Alias        string `json:"alias"`
	HostName     string `json:"hostName"`
	User         string `json:"user,omitempty"`
	Port         int    `json:"port,omitempty"`
	IdentityFile string `json:"identityFile,omitempty"`
}

// ResolvedHostConfig contains merged SSH options for an alias or host.
type ResolvedHostConfig struct {
	HostName      string
	User          string
	Port          int
	IdentityFiles []string
}

type configSection struct {
	patterns      []string
	hostName      string
	user          string
	port          int
	identityFiles []string
}

// ListConfigHosts returns concrete (non-wildcard) Host aliases from ~/.ssh/config.
func ListConfigHosts(homeDir string) []ConfigHost {
	sections := parseSSHConfigFile(homeDir, filepath.Join(homeDir, ".ssh", "config"), map[string]bool{}, 0)
	seen := map[string]bool{}
	out := []ConfigHost{}
	for _, sec := range sections {
		for _, pat := range sec.patterns {
			if pat == "" || strings.ContainsAny(pat, "*?!") {
				continue
			}
			key := strings.ToLower(pat)
			if seen[key] {
				continue
			}
			seen[key] = true
			res := resolveFromSections(sections, pat)
			hn := res.HostName
			if hn == "" {
				hn = pat
			}
			idFile := ""
			if len(res.IdentityFiles) > 0 {
				idFile = res.IdentityFiles[0]
			}
			out = append(out, ConfigHost{
				Alias:        pat,
				HostName:     hn,
				User:         res.User,
				Port:         res.Port,
				IdentityFile: idFile,
			})
		}
	}
	return out
}

// ResolveHostConfig merges all matching Host blocks (including wildcards) from ~/.ssh/config.
func ResolveHostConfig(homeDir, aliasOrHost string) ResolvedHostConfig {
	sections := parseSSHConfigFile(homeDir, filepath.Join(homeDir, ".ssh", "config"), map[string]bool{}, 0)
	return resolveFromSections(sections, aliasOrHost)
}

func resolveFromSections(sections []configSection, host string) ResolvedHostConfig {
	var res ResolvedHostConfig
	h := strings.TrimSpace(host)
	if h == "" {
		return res
	}
	for _, sec := range sections {
		if !sectionMatches(sec.patterns, h) {
			continue
		}
		if res.HostName == "" && sec.hostName != "" {
			res.HostName = sec.hostName
		}
		if res.User == "" && sec.user != "" {
			res.User = sec.user
		}
		if res.Port == 0 && sec.port > 0 {
			res.Port = sec.port
		}
		for _, f := range sec.identityFiles {
			if f != "" && !containsStr(res.IdentityFiles, f) {
				res.IdentityFiles = append(res.IdentityFiles, f)
			}
		}
	}
	return res
}

func containsStr(xs []string, target string) bool {
	for _, x := range xs {
		if x == target {
			return true
		}
	}
	return false
}

func sectionMatches(patterns []string, host string) bool {
	if len(patterns) == 0 {
		return true
	}
	matched := false
	lowerHost := strings.ToLower(host)
	for _, raw := range patterns {
		neg := strings.HasPrefix(raw, "!")
		pat := strings.ToLower(strings.TrimPrefix(raw, "!"))
		if pat == "" {
			continue
		}
		ok, err := path.Match(pat, lowerHost)
		if err != nil {
			continue
		}
		if ok {
			if neg {
				return false
			}
			matched = true
		}
	}
	return matched
}

func expandLocalTilde(homeDir, p string) string {
	p = strings.TrimSpace(strings.Trim(p, `"`))
	if p == "~" {
		return homeDir
	}
	if strings.HasPrefix(p, "~/") || strings.HasPrefix(p, `~\`) {
		return filepath.Join(homeDir, p[2:])
	}
	return p
}

func parseSSHConfigFile(homeDir, filePath string, visited map[string]bool, depth int) []configSection {
	if depth > 6 || filePath == "" {
		return nil
	}
	abs, err := filepath.Abs(filePath)
	if err != nil {
		abs = filePath
	}
	if visited[abs] {
		return nil
	}
	visited[abs] = true

	f, err := os.Open(abs)
	if err != nil {
		return nil
	}
	defer f.Close()

	sshDir := filepath.Join(homeDir, ".ssh")
	var sections []configSection
	cur := configSection{patterns: nil} // implicit match-all preamble before first Host
	hasCur := false

	flush := func() {
		if hasCur && (len(cur.patterns) > 0 || cur.hostName != "" || cur.user != "" || cur.port != 0 || len(cur.identityFiles) > 0) {
			sections = append(sections, cur)
		}
		cur = configSection{}
		hasCur = false
	}

	sc := bufio.NewScanner(f)
	for sc.Scan() {
		line := strings.TrimSpace(sc.Text())
		if line == "" || strings.HasPrefix(line, "#") {
			continue
		}
		key, val := splitConfigKV(line)
		if key == "" || val == "" {
			continue
		}
		switch strings.ToLower(key) {
		case "include":
			for _, tok := range strings.Fields(val) {
				pat := expandLocalTilde(homeDir, tok)
				if !filepath.IsAbs(pat) {
					pat = filepath.Join(sshDir, pat)
				}
				matches, _ := filepath.Glob(pat)
				for _, m := range matches {
					// Confine Include traversal inside ~/.ssh for safety.
					if rel, rerr := filepath.Rel(sshDir, m); rerr == nil && !strings.HasPrefix(rel, "..") && !filepath.IsAbs(rel) {
						flush()
						sections = append(sections, parseSSHConfigFile(homeDir, m, visited, depth+1)...)
					}
				}
			}
		case "host":
			flush()
			cur = configSection{patterns: strings.Fields(val)}
			hasCur = true
		case "match":
			// Skip Match blocks cleanly rather than attributing their directives to the previous Host.
			flush()
			cur = configSection{patterns: []string{"!*"}}
			hasCur = true
		case "hostname":
			cur.hostName = strings.Trim(val, `"`)
			hasCur = true
		case "user":
			cur.user = strings.Trim(val, `"`)
			hasCur = true
		case "port":
			if p, err := strconv.Atoi(strings.Trim(val, `"`)); err == nil && p > 0 && p <= 65535 {
				cur.port = p
				hasCur = true
			}
		case "identityfile":
			cur.identityFiles = append(cur.identityFiles, expandLocalTilde(homeDir, val))
			hasCur = true
		}
	}
	flush()
	return sections
}

func splitConfigKV(line string) (string, string) {
	if i := strings.IndexAny(line, " \t="); i > 0 {
		k := strings.TrimSpace(line[:i])
		v := strings.TrimSpace(line[i+1:])
		v = strings.TrimPrefix(v, "=")
		return k, strings.TrimSpace(v)
	}
	return "", ""
}
