package bots

import (
	"encoding/json"
	"fmt"
	"math"
	"regexp"
	"strconv"
	"strings"
)

var tplVarRE = regexp.MustCompile(`\{\{\s*([A-Za-z0-9_.\-]+)\s*\}\}`)

// normalizeJSONValue converts typed Go structs or typed slices into generic JSON maps/slices
// so ResolvePath and parallel_map behave identically during live runs and crash recovery.
func normalizeJSONValue(v any) any {
	if v == nil {
		return nil
	}
	switch v.(type) {
	case bool, string, int, int64, float64, float32:
		return v
	case map[string]any, []any:
		return v
	}
	b, err := json.Marshal(v)
	if err != nil {
		return v
	}
	var out any
	if err := json.Unmarshal(b, &out); err != nil {
		return v
	}
	return out
}

func cloneJSONValue(v any) any {
	switch x := v.(type) {
	case map[string]any:
		out := make(map[string]any, len(x))
		for k, val := range x {
			out[k] = cloneJSONValue(val)
		}
		return out
	case []any:
		out := make([]any, len(x))
		for i, val := range x {
			out[i] = cloneJSONValue(val)
		}
		return out
	default:
		return v
	}
}

// ResolvePath resolves dot-separated paths (e.g. "trigger.payload.title", "steps.n1.output.score")
// against the execution environment map.
func ResolvePath(path string, env map[string]any) (any, bool) {
	path = strings.TrimSpace(path)
	if path == "" || env == nil {
		return nil, false
	}
	parts := strings.Split(path, ".")
	var cur any = env
	for _, part := range parts {
		switch node := cur.(type) {
		case map[string]any:
			next, ok := node[part]
			if !ok {
				return nil, false
			}
			cur = next
		case []any:
			idx, err := strconv.Atoi(part)
			if err != nil || idx < 0 || idx >= len(node) {
				return nil, false
			}
			cur = node[idx]
		default:
			return nil, false
		}
	}
	return cur, true
}

// EvalTemplate replaces "{{ path }}" placeholders in tpl using env.
func EvalTemplate(tpl string, env map[string]any) string {
	return tplVarRE.ReplaceAllStringFunc(tpl, func(match string) string {
		sub := tplVarRE.FindStringSubmatch(match)
		if len(sub) < 2 {
			return match
		}
		v, ok := ResolvePath(sub[1], env)
		if !ok || v == nil {
			return ""
		}
		return fmt.Sprint(v)
	})
}

// RenderAny recursively interpolates string templates in maps and slices.
// Exact single-placeholder strings like "{{ trigger.payload.items }}" preserve their underlying structured value.
func RenderAny(v any, env map[string]any) any {
	switch x := v.(type) {
	case string:
		trimmed := strings.TrimSpace(x)
		if strings.HasPrefix(trimmed, "{{") && strings.HasSuffix(trimmed, "}}") && strings.Count(trimmed, "{{") == 1 {
			inner := strings.TrimSpace(strings.TrimSuffix(strings.TrimPrefix(trimmed, "{{"), "}}"))
			if resolved, ok := ResolvePath(inner, env); ok {
				return cloneJSONValue(resolved)
			}
		}
		return EvalTemplate(x, env)
	case map[string]any:
		out := make(map[string]any, len(x))
		for k, val := range x {
			out[k] = RenderAny(val, env)
		}
		return out
	case []any:
		out := make([]any, len(x))
		for i, val := range x {
			out[i] = RenderAny(val, env)
		}
		return out
	default:
		return v
	}
}

// EvalCondition evaluates safe boolean expressions:
//   - "true" / "false"
//   - "exists(path)"
//   - "<path> == <literal>", "!= <literal>", "contains <literal>", "> <num>", "< <num>", ">= <num>", "<= <num>"
//   - compound "&&", "||", and leading "!"
func EvalCondition(expr string, env map[string]any) (bool, error) {
	expr = stripOuterParens(strings.TrimSpace(expr))
	if expr == "" || expr == "true" {
		return true, nil
	}
	if expr == "false" {
		return false, nil
	}

	if parts := splitTopLevel(expr, "||"); len(parts) > 1 {
		for _, p := range parts {
			ok, err := EvalCondition(p, env)
			if err != nil {
				return false, err
			}
			if ok {
				return true, nil
			}
		}
		return false, nil
	}
	if parts := splitTopLevel(expr, "&&"); len(parts) > 1 {
		for _, p := range parts {
			ok, err := EvalCondition(p, env)
			if err != nil {
				return false, err
			}
			if !ok {
				return false, nil
			}
		}
		return true, nil
	}

	if strings.HasPrefix(expr, "!") {
		ok, err := EvalCondition(strings.TrimSpace(expr[1:]), env)
		return !ok, err
	}

	if strings.HasPrefix(expr, "exists(") && strings.HasSuffix(expr, ")") {
		inner := strings.TrimSpace(strings.TrimSuffix(strings.TrimPrefix(expr, "exists("), ")"))
		v, ok := ResolvePath(inner, env)
		return ok && v != nil && fmt.Sprint(v) != "", nil
	}

	for _, op := range []string{"==", "!=", ">=", "<=", " contains ", ">", "<"} {
		if lhs, rhs, found := splitBinaryOp(expr, op); found {
			lval, ok := ResolvePath(lhs, env)
			rval := parseLiteral(rhs, env)
			return compareValues(op, lval, ok, rval)
		}
	}

	// Bare truthy path.
	v, ok := ResolvePath(expr, env)
	if !ok || v == nil {
		return false, nil
	}
	switch t := v.(type) {
	case bool:
		return t, nil
	case string:
		return t != "" && t != "false" && t != "0", nil
	case int:
		return t != 0, nil
	case int64:
		return t != 0, nil
	case float64:
		return t != 0, nil
	default:
		return true, nil
	}
}

func stripOuterParens(s string) string {
	for len(s) >= 2 && s[0] == '(' && s[len(s)-1] == ')' {
		depth := 0
		var quote rune
		escaped := false
		wrapsWhole := true
		for i := 0; i < len(s); i++ {
			c := rune(s[i])
			if escaped {
				escaped = false
				continue
			}
			if quote != 0 && c == '\\' {
				escaped = true
				continue
			}
			if c == '\'' || c == '"' {
				if quote == 0 {
					quote = c
				} else if quote == c {
					quote = 0
				}
				continue
			}
			if quote != 0 {
				continue
			}
			if c == '(' {
				depth++
			} else if c == ')' {
				depth--
				if depth == 0 && i < len(s)-1 {
					wrapsWhole = false
					break
				}
			}
		}
		if !wrapsWhole || depth != 0 {
			break
		}
		s = strings.TrimSpace(s[1 : len(s)-1])
	}
	return s
}

func splitTopLevel(s, sep string) []string {
	var out []string
	var quote rune
	escaped := false
	depth := 0
	start := 0
	for i := 0; i < len(s); i++ {
		r := rune(s[i])
		if escaped {
			escaped = false
			continue
		}
		if quote != 0 && r == '\\' {
			escaped = true
			continue
		}
		if r == '\'' || r == '"' {
			if quote == 0 {
				quote = r
			} else if quote == r {
				quote = 0
			}
			continue
		}
		if quote != 0 {
			continue
		}
		if r == '(' {
			depth++
		} else if r == ')' && depth > 0 {
			depth--
		}
		if depth == 0 && strings.HasPrefix(s[i:], sep) {
			out = append(out, s[start:i])
			i += len(sep) - 1
			start = i + 1
		}
	}
	if start == 0 {
		return []string{s}
	}
	out = append(out, s[start:])
	return out
}

func splitBinaryOp(s, op string) (lhs, rhs string, found bool) {
	var quote rune
	escaped := false
	depth := 0
	for i := 0; i < len(s); i++ {
		r := rune(s[i])
		if escaped {
			escaped = false
			continue
		}
		if quote != 0 && r == '\\' {
			escaped = true
			continue
		}
		if r == '\'' || r == '"' {
			if quote == 0 {
				quote = r
			} else if quote == r {
				quote = 0
			}
			continue
		}
		if quote != 0 {
			continue
		}
		if r == '(' {
			depth++
		} else if r == ')' && depth > 0 {
			depth--
		}
		if depth == 0 && strings.HasPrefix(s[i:], op) {
			return strings.TrimSpace(s[:i]), strings.TrimSpace(s[i+len(op):]), true
		}
	}
	return "", "", false
}

func parseLiteral(raw string, env map[string]any) any {
	raw = strings.TrimSpace(raw)
	if len(raw) >= 2 && ((raw[0] == '"' && raw[len(raw)-1] == '"') || (raw[0] == '\'' && raw[len(raw)-1] == '\'')) {
		return raw[1 : len(raw)-1]
	}
	if raw == "true" {
		return true
	}
	if raw == "false" {
		return false
	}
	if raw == "null" {
		return nil
	}
	if f, err := strconv.ParseFloat(raw, 64); err == nil && !math.IsNaN(f) && !math.IsInf(f, 0) {
		return f
	}
	if v, ok := ResolvePath(raw, env); ok {
		return v
	}
	if strings.Contains(raw, ".") {
		return nil
	}
	return raw
}

func isNumericVal(v any) bool {
	switch v.(type) {
	case int, int64, float64, float32:
		return true
	default:
		return false
	}
}

func toFloat64(v any) (float64, bool) {
	switch x := v.(type) {
	case int:
		return float64(x), true
	case int64:
		return float64(x), true
	case float64:
		return x, true
	case float32:
		return float64(x), true
	case string:
		f, err := strconv.ParseFloat(strings.TrimSpace(x), 64)
		if err != nil || math.IsNaN(f) || math.IsInf(f, 0) {
			return 0, false
		}
		return f, true
	default:
		return 0, false
	}
}

func compareValues(op string, lhs any, lhsOK bool, rhs any) (bool, error) {
	switch op {
	case "==":
		if !lhsOK || lhs == nil {
			return rhs == nil, nil
		}
		if rhs == nil {
			return false, nil
		}
		// Avoid coercing two pure strings as numbers ("007" != "7", "NaN" == "NaN").
		if isNumericVal(lhs) || isNumericVal(rhs) {
			if lf, ok1 := toFloat64(lhs); ok1 {
				if rf, ok2 := toFloat64(rhs); ok2 {
					return lf == rf, nil
				}
			}
		}
		return fmt.Sprint(lhs) == fmt.Sprint(rhs), nil
	case "!=":
		eq, err := compareValues("==", lhs, lhsOK, rhs)
		return !eq, err
	case " contains ":
		if !lhsOK || lhs == nil {
			return false, nil
		}
		if arr, ok := lhs.([]any); ok {
			target := fmt.Sprint(rhs)
			for _, item := range arr {
				if fmt.Sprint(item) == target {
					return true, nil
				}
			}
			return false, nil
		}
		return strings.Contains(strings.ToLower(fmt.Sprint(lhs)), strings.ToLower(fmt.Sprint(rhs))), nil
	case ">", "<", ">=", "<=":
		if !lhsOK {
			return false, nil
		}
		lf, ok1 := toFloat64(lhs)
		rf, ok2 := toFloat64(rhs)
		if !ok1 || !ok2 {
			return false, nil
		}
		switch op {
		case ">":
			return lf > rf, nil
		case "<":
			return lf < rf, nil
		case ">=":
			return lf >= rf, nil
		case "<=":
			return lf <= rf, nil
		}
	}
	return false, fmt.Errorf("unsupported operator %q", op)
}
