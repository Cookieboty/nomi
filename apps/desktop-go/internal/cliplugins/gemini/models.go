package gemini

import (
	sh "github.com/Cookieboty/nomi-ai/apps/desktop-go/internal/cliplugins/shared"
	"github.com/Cookieboty/nomi-ai/apps/desktop-go/internal/jsutil"
)

// ParseModelsCLI parses JSON output of `gemini models -o json` into a normalized model catalog.
func ParseModelsCLI(raw string) *util.Obj {
	v, err := util.ParseString(raw)
	if err != nil {
		return sh.CatalogOut("gemini", []any{}, nil, nil)
	}
	arr, ok := v.([]any)
	if !ok {
		if root := sh.AsObj(v); root != nil {
			if list, ok := root.Get("models").([]any); ok {
				arr = list
			}
		}
	}
	models := []any{}
	seen := map[string]bool{}
	var firstConcrete any
	for _, entry := range arr {
		o := sh.AsObj(entry)
		if o == nil {
			continue
		}
		id, ok := sh.AsStr(o.Get("modelId"))
		if !ok {
			id, ok = sh.AsStr(o.Get("id"))
		}
		if !ok || id == "" || id == "auto" || seen[id] {
			continue
		}
		seen[id] = true
		label, _ := sh.AsStr(o.Get("displayName"))
		if label == "" {
			label, _ = sh.AsStr(o.Get("name"))
		}
		if label == "" {
			label = id
		}
		item := util.NewObj(
			"id", id,
			"label", label,
			"description", sh.AsStrV(o.Get("description")),
			"reasoning", false,
			"efforts", []any{},
		)
		if limits := sh.AsObj(o.Get("contextLimits")); limits != nil {
			if ctxTok, ok := limits.Get("inputTokens").(float64); ok && ctxTok > 0 {
				item.Set("contextWindow", ctxTok)
			}
		}
		models = append(models, item)
		if firstConcrete == nil {
			firstConcrete = item
		}
	}
	return sh.CatalogOut("gemini", models, firstConcrete, nil)
}

// ModelArgs formats CLI `-m` arguments for Gemini CLI.
func ModelArgs(o sh.ModelArgsIn) []string {
	if m := sh.TrimModel(o.Model); m != "" {
		return []string{"-m", m}
	}
	return []string{}
}
