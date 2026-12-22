// Package types：主进程用到的 packages/types 纯函数（speechText.ts）。
package types

import (
	"regexp"
	"strings"
	"unicode"

	"github.com/Cookieboty/nomi-ai/apps/desktop-go/internal/jsutil"
)

// JS 的 `\s` 与非 dotAll 的 `.`（RE2 的 \s / . 与 V8 不同，显式展开）
const (
	jsS   = `[\t\n\v\f\r \x{00a0}\x{1680}\x{2000}-\x{200a}\x{2028}\x{2029}\x{202f}\x{205f}\x{3000}\x{feff}]`
	jsNS  = `[^\t\n\v\f\r \x{00a0}\x{1680}\x{2000}-\x{200a}\x{2028}\x{2029}\x{202f}\x{205f}\x{3000}\x{feff}]`
	jsDot = `[^\n\r\x{2028}\x{2029}]`
)

var unicodeEscapeRe = regexp.MustCompile(`\\u([0-9a-fA-F]{4})`)

func jsre(src, flags string) *regexp.Regexp {
	src = unicodeEscapeRe.ReplaceAllString(src, `\x{$1}`)
	src = strings.NewReplacer(`[\s\S]`, `[\s\S]`, `\s`, jsS, `\S`, jsNS).Replace(src)
	src = replaceDot(src)
	prefix := ""
	if strings.Contains(flags, "i") {
		prefix += "i"
	}
	if strings.Contains(flags, "m") {
		prefix += "m"
	}
	if prefix != "" {
		src = "(?" + prefix + ")" + src
	}
	return regexp.MustCompile(src)
}

// replaceDot：类外未转义的 `.` → jsDot
func replaceDot(src string) string {
	var b strings.Builder
	inClass := false
	for i := 0; i < len(src); i++ {
		c := src[i]
		switch {
		case c == '\\' && i+1 < len(src):
			b.WriteByte(c)
			i++
			b.WriteByte(src[i])
			continue
		case c == '[':
			inClass = true
		case c == ']':
			inClass = false
		case c == '.' && !inClass:
			b.WriteString(jsDot)
			continue
		}
		b.WriteByte(c)
	}
	return b.String()
}

type rule struct {
	re  *regexp.Regexp
	rep string
}

var (
	emphSingleRe = jsre(`(^|[^\w*])[*_]([^*_\n]+)[*_]([^\w*]|$)`, "g")
	cleanRules   = []rule{
		{jsre(`<think>[\s\S]*?(</think>|$)`, "gi"), " "},
		{jsre(`<thinking>[\s\S]*?(</thinking>|$)`, "gi"), " "},
		{jsre(`<reasoning>[\s\S]*?(</reasoning>|$)`, "gi"), " "},
		{jsre("```[\\s\\S]*?(```|$)", "g"), " "},
		{jsre(`~~~[\s\S]*?(~~~|$)`, "g"), " "},
		{jsre("`[^`\\n]*`", "g"), " "},
		{jsre(`<[^>\n]+>`, "g"), " "},
		{jsre(`!\[[^\]]*\]\([^)]*\)`, "g"), " "},
		{jsre(`\[([^\]]+)\]\([^)]*\)`, "g"), "$1"},
		{jsre(`\bhttps?://\S+`, "gi"), " "},
		{jsre(`^\s{0,3}#{1,6}\s+`, "gm"), ""},
		{jsre(`^\s{0,3}>\s?`, "gm"), ""},
		{jsre(`^\s*([-*+]|\d+[.)])\s+`, "gm"), ""},
		{jsre(`^.*\|.*\|.*$`, "gm"), " "},
		{jsre(`^\s*\|?\s*:?-{3,}:?\s*(\|\s*:?-{3,}:?\s*)*\|?\s*$`, "gm"), " "},
		{jsre(`^\s*([-*_]\s*){3,}$`, "gm"), " "},
		{jsre(`\|`, "g"), " "},
		{jsre(`\*\*(.+?)\*\*`, "g"), "$1"},
		{jsre(`__(.+?)__`, "g"), "$1"},
		{jsre(`~~(.+?)~~`, "g"), "$1"},
	}
	cleanTailRules = []rule{
		{jsre(`[*_#~`+"`"+`]+`, "g"), " "},
		{jsre(`[ \t\x{00a0}]+`, "g"), " "},
		{jsre(`\s*\n\s*`, "g"), "\n"},
	}
)

// replaceEmphSingle replaces (^|[^\w*])[*_]([^*_\n]+)[*_](?=[^\w*]|$) without consuming trailing lookahead.
func replaceEmphSingle(s string) string {
	for {
		loc := emphSingleRe.FindStringSubmatchIndex(s)
		if loc == nil {
			return s
		}
		// Keep trailing group [loc[6]:loc[7]] unconsumed in subsequent passes (matches zero-width lookahead).
		prefix := s[loc[2]:loc[3]]
		inner := s[loc[4]:loc[5]]
		suffix := s[loc[6]:loc[7]]
		next := s[:loc[0]] + prefix + inner + suffix + s[loc[1]:]
		if next == s {
			return s
		}
		s = next
	}
}

// CleanTextForSpeech = cleanTextForSpeech(input)
func CleanTextForSpeech(input string) string {
	if input == "" {
		return ""
	}
	s := input
	for _, r := range cleanRules {
		s = r.re.ReplaceAllString(s, r.rep)
	}
	s = replaceEmphSingle(s)
	for _, r := range cleanTailRules {
		s = r.re.ReplaceAllString(s, r.rep)
	}
	return util.JSTrim(s)
}

// SliceUTF16 = s.slice(0, n)（按 UTF-16 码元）
func SliceUTF16(s string, _ int, n int) string { return util.UTF16Slice0(s, n) }

// HasLetterOrNumber = /[\p{L}\p{N}]/u.test(s)
func HasLetterOrNumber(s string) bool {
	return strings.IndexFunc(s, func(r rune) bool { return unicode.IsLetter(r) || unicode.IsNumber(r) }) >= 0
}

// JSRegexp：按 V8 语义编译 JS 正则（`\s` / `\S` / `.` / `\uXXXX` 展开；flags 支持 i / m）
func JSRegexp(src, flags string) *regexp.Regexp { return jsre(src, flags) }
