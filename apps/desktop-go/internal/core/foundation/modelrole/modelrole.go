package modelrole

import "strings"

// ModelRolePrefix：按指定的 Nomi 模型路由的角色前缀（"model:<供应商 id>/<模型 id>"）
const ModelRolePrefix = "model:"

// ModelRef：角色是不是 "model:<供应商/模型>"；是的话返回模型引用
func ModelRef(role any) (string, bool) {
	r, ok := role.(string)
	if !ok || !strings.HasPrefix(r, ModelRolePrefix) {
		return "", false
	}
	ref := r[len(ModelRolePrefix):]
	if i := strings.Index(ref, "/"); i <= 0 || i == len(ref)-1 || len(ref) > 300 {
		return "", false
	}
	return ref, true
}

// KnownRole：chat / agent-tools / summary，或 "model:<引用>"
func KnownRole(role any) bool {
	if r, ok := role.(string); ok && (r == "chat" || r == "agent-tools" || r == "summary") {
		return true
	}
	_, ok := ModelRef(role)
	return ok
}
