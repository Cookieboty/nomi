package zodv4

import (
	"math"
	"strings"

	u "github.com/Cookieboty/nomi-ai/apps/desktop-go/internal/jsutil"
)

// MaxSafeInt is Number.MAX_SAFE_INTEGER used by Zod v4 integer checks.
const MaxSafeInt = 9007199254740991

// ParsedTypeName maps a Go value representing a JSON/JS value (with caller-supplied
// isUndef predicate for distinct undef sentinel types) to Zod v4's received type name.
func ParsedTypeName(v any, isUndef func(any) bool) string {
	if isUndef != nil && isUndef(v) {
		return "undefined"
	}
	switch x := v.(type) {
	case nil:
		return "null"
	case bool:
		return "boolean"
	case float64:
		if math.IsNaN(x) {
			return "NaN"
		}
		return "number"
	case string:
		return "string"
	case []any:
		return "array"
	}
	return "object"
}

// InvalidTypeMessage formats Zod v4's en locale invalid_type message.
func InvalidTypeMessage(expected, received string) string {
	return "Invalid input: expected " + expected + ", received " + received
}

// SizingUnit returns Zod v4's unit noun for collection/string size issues.
func SizingUnit(origin string) string {
	switch origin {
	case "string":
		return "characters"
	case "array":
		return "items"
	}
	return ""
}

// SizeMessage formats Zod v4's en locale too_big / too_small message.
func SizeMessage(origin string, big bool, n float64, exact bool) string {
	adj, word := ">=", "Too small"
	if big {
		adj, word = "<=", "Too big"
	}
	if exact {
		adj = "exactly "
	}
	ns := u.FormatNumber(n)
	if unit := SizingUnit(origin); unit != "" {
		return word + ": expected " + origin + " to have " + adj + ns + " " + unit
	}
	return word + ": expected " + origin + " to be " + adj + ns
}

// StringifyPrimitive formats a JSON primitive for Zod v4 invalid_value messages.
func StringifyPrimitive(v any) string {
	switch x := v.(type) {
	case string:
		return `"` + x + `"`
	case float64:
		return u.FormatNumber(x)
	case bool:
		if x {
			return "true"
		}
		return "false"
	}
	return "null"
}

// InvalidValueMessage formats Zod v4's en locale invalid_value message.
func InvalidValueMessage(values []any) string {
	if len(values) == 1 {
		return "Invalid input: expected " + StringifyPrimitive(values[0])
	}
	parts := make([]string, len(values))
	for i, v := range values {
		parts[i] = StringifyPrimitive(v)
	}
	return "Invalid option: expected one of " + strings.Join(parts, "|")
}
