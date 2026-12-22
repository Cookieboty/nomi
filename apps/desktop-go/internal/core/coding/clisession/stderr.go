package clisession

import (
	"strings"
	"unicode/utf8"
)

// AppendCappedStderr appends chunk to cur while keeping the tail bounded to
// limit bytes (aligned to UTF-8 rune boundaries) and prefixing truncated output.
func AppendCappedStderr(cur, chunk string, limit int) string {
	const prefix = "[truncated]\n"
	if limit <= 0 {
		return ""
	}
	if len(cur)+len(chunk) <= limit {
		return cur + chunk
	}
	combined := cur + chunk
	if strings.HasPrefix(combined, prefix) {
		combined = combined[len(prefix):]
	}
	if len(combined) <= limit {
		return combined
	}
	start := len(combined) - limit
	for start < len(combined) && !utf8.RuneStart(combined[start]) {
		start++
	}
	return prefix + combined[start:]
}
