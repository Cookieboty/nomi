package clisdk

import (
	"regexp"
	"strings"
)

func mustRe(s string) *regexp.Regexp { return regexp.MustCompile(s) }

var jsUnicodeEscapeRe = regexp.MustCompile(`\\u([0-9a-fA-F]{4})`)

// JSRegExp wraps Go's stdlib RE2 regexp for manifest / plugin patterns.
type JSRegExp struct{ re *regexp.Regexp }

// NewJSRegExp compiles src with JS flags (supports i/m/s; g/y/u do not affect first-match Test/Exec).
func NewJSRegExp(src, flags string) (*JSRegExp, error) {
	src = jsUnicodeEscapeRe.ReplaceAllString(src, `\x{$1}`)
	prefix := ""
	if strings.Contains(flags, "i") {
		prefix += "i"
	}
	if strings.Contains(flags, "m") {
		prefix += "m"
	}
	if strings.Contains(flags, "s") {
		prefix += "s"
	}
	if prefix != "" {
		src = "(?" + prefix + ")" + src
	}
	re, err := regexp.Compile(src)
	if err != nil {
		return nil, err
	}
	return &JSRegExp{re}, nil
}

// Test = re.test(s).
func (r *JSRegExp) Test(s string) bool {
	return r.re.MatchString(s)
}

// Exec = re.exec(s): nil = null; returns capture groups (unmatched = nil).
func (r *JSRegExp) Exec(s string) []*string {
	idx := r.re.FindStringSubmatchIndex(s)
	if idx == nil {
		return nil
	}
	out := make([]*string, len(idx)/2)
	for i := 0; i < len(out); i++ {
		start, end := idx[2*i], idx[2*i+1]
		if start >= 0 && end >= start {
			v := s[start:end]
			out[i] = &v
		}
	}
	return out
}
