package cursor

import (
	sh "github.com/Cookieboty/nomi-ai/apps/desktop-go/internal/cliplugins/shared"
	"github.com/Cookieboty/nomi-ai/apps/desktop-go/internal/jsutil"
)

// ParseModels 解析 Cursor ACP session/new 返回的可选模型与推理深度（configOptions / models.availableModels）。
func ParseModels(sessionRaw sh.Json) *util.Obj {
	if sessionRaw == nil {
		return nil
	}
	return sh.ParseAcpSessionModels("cursor", sessionRaw)
}

// ModelArgs 组装命令行 `--model` 参数。
func ModelArgs(o sh.ModelArgsIn) []string {
	if m := sh.TrimModel(o.Model); m != "" {
		return []string{"--model", m}
	}
	return []string{}
}
