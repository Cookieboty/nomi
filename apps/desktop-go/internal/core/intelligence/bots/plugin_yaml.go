package bots

import (
	"encoding/json"
	"strconv"
	"strings"
)

type yamlLine struct {
	indent int
	text   string
}

// decodeYAMLToJSON converts a clean indentation-based YAML subset (maps, lists,
// scalars, comments) into JSON bytes without requiring an external dependency.
func decodeYAMLToJSON(raw string) ([]byte, bool) {
	rawLines := strings.Split(strings.ReplaceAll(raw, "\r\n", "\n"), "\n")
	lines := make([]yamlLine, 0, len(rawLines))
	for _, l := range rawLines {
		stripped := stripYAMLComment(l)
		if strings.TrimSpace(stripped) == "" || strings.TrimSpace(stripped) == "---" {
			continue
		}
		indent := 0
		for indent < len(stripped) && stripped[indent] == ' ' {
			indent++
		}
		lines = append(lines, yamlLine{indent: indent, text: strings.TrimSpace(stripped)})
	}
	if len(lines) == 0 {
		return nil, false
	}
	val, _ := parseYAMLBlock(lines, 0, lines[0].indent)
	if val == nil {
		return nil, false
	}
	b, err := json.Marshal(val)
	if err != nil {
		return nil, false
	}
	return b, true
}

func stripYAMLComment(line string) string {
	var inSingle, inDouble bool
	for i := 0; i < len(line); i++ {
		c := line[i]
		if c == '\'' && !inDouble {
			inSingle = !inSingle
		} else if c == '"' && !inSingle {
			inDouble = !inDouble
		} else if c == '#' && !inSingle && !inDouble {
			if i == 0 || line[i-1] == ' ' || line[i-1] == '\t' {
				return line[:i]
			}
		}
	}
	return line
}

func parseYAMLBlock(lines []yamlLine, idx, baseIndent int) (any, int) {
	if idx >= len(lines) {
		return nil, idx
	}
	if strings.HasPrefix(lines[idx].text, "- ") || lines[idx].text == "-" {
		out := make([]any, 0)
		for idx < len(lines) && lines[idx].indent == baseIndent && (strings.HasPrefix(lines[idx].text, "- ") || lines[idx].text == "-") {
			rest := strings.TrimSpace(strings.TrimPrefix(lines[idx].text, "-"))
			idx++
			if rest == "" {
				if idx < len(lines) && lines[idx].indent > baseIndent {
					var child any
					child, idx = parseYAMLBlock(lines, idx, lines[idx].indent)
					out = append(out, child)
				} else {
					out = append(out, nil)
				}
				continue
			}
			if k, v, ok := splitYAMLKeyVal(rest); ok {
				item := map[string]any{}
				if v == "" && idx < len(lines) && lines[idx].indent > baseIndent {
					var child any
					child, idx = parseYAMLBlock(lines, idx, lines[idx].indent)
					item[k] = child
				} else {
					item[k] = parseYAMLScalar(v)
				}
				if idx < len(lines) && lines[idx].indent > baseIndent && !strings.HasPrefix(lines[idx].text, "- ") {
					subIndent := lines[idx].indent
					var extra any
					extra, idx = parseYAMLBlock(lines, idx, subIndent)
					if em, ok := extra.(map[string]any); ok {
						for ek, ev := range em {
							item[ek] = ev
						}
					}
				}
				out = append(out, item)
			} else {
				out = append(out, parseYAMLScalar(rest))
			}
		}
		return out, idx
	}

	m := make(map[string]any)
	for idx < len(lines) && lines[idx].indent == baseIndent {
		if strings.HasPrefix(lines[idx].text, "- ") || lines[idx].text == "-" {
			break
		}
		k, v, ok := splitYAMLKeyVal(lines[idx].text)
		if !ok {
			idx++
			continue
		}
		idx++
		if v == "" {
			if idx < len(lines) && (lines[idx].indent > baseIndent ||
				(lines[idx].indent == baseIndent && (strings.HasPrefix(lines[idx].text, "- ") || lines[idx].text == "-"))) {
				var child any
				child, idx = parseYAMLBlock(lines, idx, lines[idx].indent)
				m[k] = child
			} else {
				m[k] = nil
			}
		} else {
			m[k] = parseYAMLScalar(v)
		}
	}
	return m, idx
}

func splitYAMLKeyVal(s string) (string, string, bool) {
	var inSingle, inDouble bool
	for i := 0; i < len(s); i++ {
		c := s[i]
		if c == '\'' && !inDouble {
			inSingle = !inSingle
		} else if c == '"' && !inSingle {
			inDouble = !inDouble
		} else if c == ':' && !inSingle && !inDouble {
			if i+1 == len(s) || s[i+1] == ' ' {
				k := strings.TrimSpace(unquoteYAML(s[:i]))
				v := ""
				if i+1 < len(s) {
					v = strings.TrimSpace(s[i+1:])
				}
				return k, v, k != ""
			}
		}
	}
	return "", "", false
}

func unquoteYAML(s string) string {
	s = strings.TrimSpace(s)
	if len(s) >= 2 && ((s[0] == '"' && s[len(s)-1] == '"') || (s[0] == '\'' && s[len(s)-1] == '\'')) {
		return s[1 : len(s)-1]
	}
	return s
}

func parseYAMLScalar(v string) any {
	v = strings.TrimSpace(v)
	if (strings.HasPrefix(v, "{") && strings.HasSuffix(v, "}")) || (strings.HasPrefix(v, "[") && strings.HasSuffix(v, "]")) {
		var parsed any
		if json.Unmarshal([]byte(v), &parsed) == nil {
			return parsed
		}
		if strings.HasPrefix(v, "[") && strings.HasSuffix(v, "]") {
			inner := strings.TrimSpace(v[1 : len(v)-1])
			if inner == "" {
				return []any{}
			}
			parts := strings.Split(inner, ",")
			out := make([]any, 0, len(parts))
			for _, p := range parts {
				out = append(out, parseYAMLScalar(p))
			}
			return out
		}
	}
	if len(v) >= 2 && ((v[0] == '"' && v[len(v)-1] == '"') || (v[0] == '\'' && v[len(v)-1] == '\'')) {
		return v[1 : len(v)-1]
	}
	switch v {
	case "true", "True":
		return true
	case "false", "False":
		return false
	case "null", "Null", "~":
		return nil
	}
	if iv, err := strconv.ParseInt(v, 10, 64); err == nil {
		return iv
	}
	if fv, err := strconv.ParseFloat(v, 64); err == nil {
		return fv
	}
	return v
}
