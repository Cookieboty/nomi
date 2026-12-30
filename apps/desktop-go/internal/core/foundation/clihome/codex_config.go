package clihome

import (
	"os"
	"path/filepath"
	"strconv"
	"strings"

	"github.com/Cookieboty/nomi-ai/apps/desktop-go/internal/core/foundation/utils"
	"github.com/pelletier/go-toml/v2"
)

var strippedCodexTopKeys = map[string]bool{
	"model_provider":              true,
	"openai_base_url":             true,
	"chatgpt_base_url":            true,
	"forced_login_method":         true,
	"forced_chatgpt_workspace_id": true,
	"cli_auth_credentials_store":  true,
	"profile":                     true,
}

type tomlScanState struct {
	mlKind       byte // 0 | '"' (""") | '\'' (''')
	bracketDepth int
}

func (s *tomlScanState) advance(line string) {
	i := 0
	n := len(line)
	for i < n {
		if s.mlKind != 0 {
			i = advanceMultiline(line, i, s.mlKind)
			if i <= n && strings.HasPrefix(line[i:], string([]byte{s.mlKind, s.mlKind, s.mlKind})) {
				// 闭合三引号：TOML 允许在结尾处紧邻最多 2 个额外的同种引号作为内容
				j := i
				for j < n && line[j] == s.mlKind {
					j++
				}
				if j-i <= 5 {
					i = j
				} else {
					i += 3
				}
				s.mlKind = 0
				continue
			}
			// 到达行尾仍未闭合
			return
		}
		c := line[i]
		switch c {
		case '#':
			return
		case '"', '\'':
			if i+2 < n && line[i+1] == c && line[i+2] == c {
				s.mlKind = c
				i += 3
				continue
			}
			i = skipSingleLineString(line, i, c)
		case '[', '{':
			s.bracketDepth++
			i++
		case ']', '}':
			if s.bracketDepth > 0 {
				s.bracketDepth--
			}
			i++
		default:
			i++
		}
	}
}

func advanceMultiline(line string, i int, quote byte) int {
	n := len(line)
	for i < n {
		c := line[i]
		if quote == '"' && c == '\\' {
			if i+1 < n {
				i += 2
				continue
			}
			return n
		}
		if c == quote && i+2 < n && line[i+1] == quote && line[i+2] == quote {
			return i
		}
		i++
	}
	return n
}

func skipSingleLineString(line string, i int, quote byte) int {
	n := len(line)
	i++ // 跳过开引号
	for i < n {
		c := line[i]
		if quote == '"' && c == '\\' {
			i += 2
			continue
		}
		if c == quote {
			return i + 1
		}
		i++
	}
	return n
}

func isBareKeyChar(c byte) bool {
	return (c >= 'A' && c <= 'Z') ||
		(c >= 'a' && c <= 'z') ||
		(c >= '0' && c <= '9') ||
		c == '_' || c == '-'
}

func parseTOMLKeySeg(s string, i int) (seg string, next int, ok bool) {
	n := len(s)
	for i < n && (s[i] == ' ' || s[i] == '\t') {
		i++
	}
	if i >= n {
		return "", i, false
	}
	switch s[i] {
	case '"':
		i++
		var b strings.Builder
		for i < n {
			c := s[i]
			if c == '\\' {
				if i+1 >= n {
					return "", i, false
				}
				switch s[i+1] {
				case 'b':
					b.WriteByte('\b')
				case 't':
					b.WriteByte('\t')
				case 'n':
					b.WriteByte('\n')
				case 'f':
					b.WriteByte('\f')
				case 'r':
					b.WriteByte('\r')
				case '"':
					b.WriteByte('"')
				case '\\':
					b.WriteByte('\\')
				default:
					b.WriteByte(s[i+1])
				}
				i += 2
				continue
			}
			if c == '"' {
				return b.String(), i + 1, true
			}
			b.WriteByte(c)
			i++
		}
		return "", i, false
	case '\'':
		i++
		start := i
		for i < n && s[i] != '\'' {
			i++
		}
		if i >= n {
			return "", i, false
		}
		return s[start:i], i + 1, true
	default:
		start := i
		for i < n && isBareKeyChar(s[i]) {
			i++
		}
		if i == start {
			return "", i, false
		}
		return s[start:i], i, true
	}
}

func parseTOMLDottedKey(s string, i int) (segs []string, next int, ok bool) {
	n := len(s)
	for {
		seg, nx, ok := parseTOMLKeySeg(s, i)
		if !ok {
			return nil, i, false
		}
		segs = append(segs, seg)
		i = nx
		for i < n && (s[i] == ' ' || s[i] == '\t') {
			i++
		}
		if i < n && s[i] == '.' {
			i++
			continue
		}
		return segs, i, true
	}
}

func parseTableHeaderRoot(line string) (root string, ok bool) {
	s := strings.TrimLeft(line, " \t")
	if len(s) == 0 || s[0] != '[' {
		return "", false
	}
	isArray := strings.HasPrefix(s, "[[")
	start := 1
	closeTok := "]"
	if isArray {
		start = 2
		closeTok = "]]"
	}
	segs, next, ok := parseTOMLDottedKey(s, start)
	if !ok || len(segs) == 0 {
		return "", false
	}
	if !strings.HasPrefix(s[next:], closeTok) {
		return "", false
	}
	rest := strings.TrimLeft(s[next+len(closeTok):], " \t")
	if rest != "" && rest[0] != '#' {
		return "", false
	}
	return segs[0], true
}

func parseAssignKey(line string) (firstSeg, fullKey, rhs string, ok bool) {
	s := strings.TrimLeft(line, " \t")
	if len(s) == 0 || s[0] == '#' || s[0] == '[' {
		return "", "", "", false
	}
	segs, next, ok := parseTOMLDottedKey(s, 0)
	if !ok || len(segs) == 0 {
		return "", "", "", false
	}
	if next >= len(s) || s[next] != '=' {
		return "", "", "", false
	}
	return segs[0], strings.Join(segs, "."), s[next+1:], true
}

func parseInlineStringValue(rhs string) (string, bool) {
	s := strings.TrimLeft(rhs, " \t")
	if len(s) == 0 {
		return "", false
	}
	if s[0] == '"' {
		if strings.HasPrefix(s, `"""`) {
			return "", false
		}
		end := skipSingleLineString(s, 0, '"')
		if end <= 1 || s[end-1] != '"' {
			return "", false
		}
		rest := strings.TrimLeft(s[end:], " \t")
		if rest != "" && rest[0] != '#' {
			return "", false
		}
		if u, err := strconv.Unquote(s[:end]); err == nil {
			return u, true
		}
		return s[1 : end-1], true
	}
	if s[0] == '\'' {
		if strings.HasPrefix(s, `'''`) {
			return "", false
		}
		end := skipSingleLineString(s, 0, '\'')
		if end <= 1 || s[end-1] != '\'' {
			return "", false
		}
		rest := strings.TrimLeft(s[end:], " \t")
		if rest != "" && rest[0] != '#' {
			return "", false
		}
		return s[1 : end-1], true
	}
	return "", false
}

func hasCustomCodexProvider(raw string) bool {
	var doc map[string]any
	if err := toml.Unmarshal([]byte(raw), &doc); err == nil {
		if mp, ok := doc["model_provider"].(string); ok {
			trimmed := strings.TrimSpace(mp)
			return trimmed != "" && trimmed != "openai"
		}
		return false
	}
	// TOML 损坏时降级逐行扫描顶层赋值
	norm := strings.ReplaceAll(strings.ReplaceAll(raw, "\r\n", "\n"), "\r", "\n")
	var st tomlScanState
	for _, line := range strings.Split(norm, "\n") {
		if st.mlKind == 0 && st.bracketDepth == 0 {
			if _, ok := parseTableHeaderRoot(line); ok {
				break
			}
			if _, fullKey, rhs, ok := parseAssignKey(line); ok && fullKey == "model_provider" {
				if val, ok := parseInlineStringValue(rhs); ok {
					trimmed := strings.TrimSpace(val)
					return trimmed != "" && trimmed != "openai"
				}
				return false
			}
		}
		st.advance(line)
	}
	return false
}

// SanitizeCodexConfig strips third-party provider routing, login restrictions,
// and credential-store overrides from a Codex config.toml for official account isolation.
func SanitizeCodexConfig(raw string) string {
	norm := strings.ReplaceAll(strings.ReplaceAll(raw, "\r\n", "\n"), "\r", "\n")
	hasCustom := hasCustomCodexProvider(norm)

	lines := strings.Split(norm, "\n")
	kept := make([]string, 0, len(lines))

	var st tomlScanState
	sectionRoot := ""
	skipSection := false
	skipAssign := false

	for _, line := range lines {
		if skipAssign {
			st.advance(line)
			if st.mlKind == 0 && st.bracketDepth == 0 {
				skipAssign = false
			}
			continue
		}
		if st.mlKind == 0 && st.bracketDepth == 0 {
			if root, ok := parseTableHeaderRoot(line); ok {
				sectionRoot = root
				skipSection = root == "model_providers"
				st.advance(line)
				if skipSection {
					continue
				}
				kept = append(kept, line)
				continue
			}
			if skipSection {
				st.advance(line)
				continue
			}
			if sectionRoot == "" {
				if firstSeg, fullKey, rhs, ok := parseAssignKey(line); ok {
					shouldSkip := firstSeg == "model_providers" ||
						strippedCodexTopKeys[fullKey] ||
						(hasCustom && (fullKey == "model" || fullKey == "model_catalog_json"))
					if shouldSkip {
						st.advance(rhs)
						if st.mlKind != 0 || st.bracketDepth > 0 {
							skipAssign = true
						}
						continue
					}
				}
			}
		} else if skipSection {
			st.advance(line)
			continue
		}
		st.advance(line)
		kept = append(kept, line)
	}

	// 清理首尾空行并折叠过滤产生的连续多余空行
	cleaned := make([]string, 0, len(kept))
	prevBlank := true
	for _, line := range kept {
		isBlank := strings.TrimSpace(line) == ""
		if isBlank && prevBlank {
			continue
		}
		cleaned = append(cleaned, line)
		prevBlank = isBlank
	}
	for len(cleaned) > 0 && strings.TrimSpace(cleaned[len(cleaned)-1]) == "" {
		cleaned = cleaned[:len(cleaned)-1]
	}
	if len(cleaned) == 0 {
		return ""
	}
	return strings.Join(cleaned, "\n") + "\n"
}

func syncCodexConfig(accountDir, userDir string) error {
	if accSt, err := os.Stat(accountDir); err == nil {
		if userSt, err2 := os.Stat(userDir); err2 == nil && os.SameFile(accSt, userSt) {
			return nil
		}
	}
	src := filepath.Join(userDir, "config.toml")
	dest := filepath.Join(accountDir, "config.toml")

	raw, err := os.ReadFile(src)
	if err != nil {
		if os.IsNotExist(err) {
			if st, lerr := os.Lstat(dest); lerr == nil && st.Mode()&os.ModeSymlink != 0 {
				_ = os.Remove(dest)
			}
		}
		return nil
	}

	sanitized := SanitizeCodexConfig(string(raw))

	destSt, lerr := os.Lstat(dest)
	srcSt, serr := os.Stat(src)
	if lerr == nil {
		isSymlink := destSt.Mode()&os.ModeSymlink != 0
		isSame := serr == nil && os.SameFile(destSt, srcSt)
		if isSymlink || isSame {
			_ = os.Remove(dest)
		} else if destSt.Mode().IsRegular() {
			if cur, rerr := os.ReadFile(dest); rerr == nil && string(cur) == sanitized {
				return nil
			}
		}
	}

	return utils.WritePrivateFileAtomicNode(dest, []byte(sanitized))
}
