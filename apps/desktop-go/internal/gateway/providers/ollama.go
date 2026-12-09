package providers

import (
	"strings"

	gnet "github.com/Cookieboty/nomi-ai/apps/desktop-go/internal/gateway/net"
	u "github.com/Cookieboty/nomi-ai/apps/desktop-go/internal/jsutil"
)

func formatEnumValue(v any) string {
	switch x := v.(type) {
	case string:
		return x
	case float64:
		return u.FormatNumber(x)
	case float32:
		return u.FormatNumber(float64(x))
	case bool:
		if x {
			return "true"
		}
		return "false"
	case nil:
		return "null"
	default:
		if s := u.Stringify(x); s != "" {
			return s
		}
		return u.JSString(x)
	}
}

func hasNonStringEnum(arr []any) bool {
	for _, x := range arr {
		if _, ok := x.(string); !ok {
			return true
		}
	}
	return false
}

// cleanOllamaSchema strips non-string enum arrays (unsupported by Ollama <0.6)
// and appends the allowed values to the sibling description so models keep the constraint.
func cleanOllamaSchema(schema any) any {
	if arr, ok := schema.([]any); ok {
		out := make([]any, len(arr))
		for i, x := range arr {
			out[i] = cleanOllamaSchema(x)
		}
		return out
	}
	o, ok := schema.(*u.Obj)
	if !ok || o == nil {
		return schema
	}
	out := u.NewObj()
	for _, k := range o.Keys() {
		v := o.Get(k)
		if vo, isO := v.(*u.Obj); schemaMaps[k] && isO && vo != nil {
			m := u.NewObj()
			for _, n := range vo.Keys() {
				m.Set(n, cleanOllamaSchema(vo.Get(n)))
			}
			out.Set(k, m)
		} else if schemaKeys[k] {
			out.Set(k, cleanOllamaSchema(v))
		} else {
			out.Set(k, v)
		}
	}
	if enumArr, ok := out.Get("enum").([]any); ok && len(enumArr) > 0 && hasNonStringEnum(enumArr) {
		vals := make([]string, len(enumArr))
		for i, x := range enumArr {
			vals[i] = formatEnumValue(x)
		}
		note := "Allowed values: " + strings.Join(vals, ", ")
		if desc, ok := out.Get("description").(string); ok && strings.TrimSpace(desc) != "" {
			out.Set("description", strings.TrimSpace(desc)+" ("+note+")")
		} else {
			out.Set("description", note)
		}
		out.Delete("enum")
	}
	return out
}

func isLocalOllamaURL(raw string) bool {
	pu, err := gnet.ParseURL(raw)
	if err != nil || pu == nil {
		return false
	}
	host := strings.ToLower(pu.Hostname())
	port := pu.Port()
	return port == "11434" && (host == "localhost" || host == "127.0.0.1" || host == "::1")
}

func ollamaRequest(wire string, o *u.Obj, ctx *Context) {
	if o == nil || !o.Has("tools") {
		return
	}
	before := u.Stringify(o.Get("tools"))
	MapToolSchemas(o, wire, cleanOllamaSchema)
	if u.Stringify(o.Get("tools")) != before && ctx != nil && ctx.Notes != nil {
		*ctx.Notes = append(*ctx.Notes, "工具 schema 中的非字符串 enum 已转为说明文本（兼容 Ollama）")
	}
}
