package cursor

import (
	sh "github.com/Cookieboty/nomi-ai/apps/desktop-go/internal/cliplugins/shared"
	"github.com/Cookieboty/nomi-ai/apps/desktop-go/internal/jsutil"
)

// ParseModels 解析 Cursor ACP session/new 返回的 models.availableModels。
func ParseModels(sessionRaw sh.Json) *util.Obj {
	if sessionRaw == nil {
		return nil
	}
	modelsObj := sh.AsObj(sessionRaw.Get("models"))
	if modelsObj == nil {
		return nil
	}
	rawList, _ := modelsObj.Get("availableModels").([]any)
	if len(rawList) == 0 {
		return nil
	}
	currentID, _ := sh.AsStr(modelsObj.Get("currentModelId"))
	items := make([]any, 0, len(rawList))
	seen := make(map[string]bool, len(rawList))
	for _, entry := range rawList {
		m := sh.AsObj(entry)
		if m == nil {
			continue
		}
		id, _ := sh.AsStr(m.Get("modelId"))
		if id == "" {
			id, _ = sh.AsStr(m.Get("id"))
		}
		if id == "" || seen[id] {
			continue
		}
		seen[id] = true
		label, _ := sh.AsStr(m.Get("name"))
		if label == "" {
			label = id
		}
		item := util.NewObj("id", id, "label", label)
		if desc, ok := sh.AsStr(m.Get("description")); ok && desc != "" {
			item.Set("description", desc)
		}
		items = append(items, item)
	}
	if len(items) == 0 {
		return nil
	}
	if currentID == "" || !seen[currentID] {
		currentID, _ = items[0].(*util.Obj).Get("id").(string)
	}
	return util.NewObj("current", currentID, "models", items)
}

// ModelArgs 组装命令行 `--model` 参数。
func ModelArgs(o sh.ModelArgsIn) []string {
	if m := sh.TrimModel(o.Model); m != "" {
		return []string{"--model", m}
	}
	return []string{}
}
