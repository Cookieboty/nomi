package codex

import (
	"math"
	"regexp"
	"sort"
	"strings"

	sh "github.com/Cookieboty/nomi-ai/apps/desktop-go/internal/cliplugins/shared"
	"github.com/Cookieboty/nomi-ai/apps/desktop-go/internal/clisdk"
	"github.com/Cookieboty/nomi-ai/apps/desktop-go/internal/jsutil"
)

const maxSafeInt = 9007199254740991

// ParseModels：解析模型列表（兼容 debug models / models_cache.json 与 app-server model/list；configModel/configEffort 原样传入 any）。
func ParseModels(json any, configModel, configEffort any) *util.Obj {
	root := sh.AsObj(json)
	raw, _ := root.Get("models").([]any)
	if len(raw) == 0 {
		raw, _ = root.Get("data").([]any)
	}
	type row struct {
		m         *util.Obj
		efforts   []string
		priority  float64
		isDefault bool
	}
	rows := []row{}
	for _, item := range raw {
		o := sh.AsObj(item)
		id, ok := sh.AsStr(o.Get("slug"))
		if !ok {
			id, ok = sh.AsStr(o.Get("model"))
		}
		if !ok {
			id, ok = sh.AsStr(o.Get("id"))
		}
		if !ok || (o.Has("visibility") && o.Get("visibility") != "list") {
			continue
		}
		if hidden, _ := o.Get("hidden").(bool); hidden {
			continue
		}
		levels, _ := o.Get("supported_reasoning_levels").([]any)
		if len(levels) == 0 {
			levels, _ = o.Get("supportedReasoningEfforts").([]any)
		}
		eff := make([]any, len(levels))
		for i, l := range levels {
			lo := sh.AsObj(l)
			ev := lo.Get("effort")
			if ev == nil || ev == util.Undefined {
				ev = lo.Get("reasoningEffort")
			}
			eff[i] = ev
		}
		efforts := clisdk.NormalizeEfforts(eff)
		label := sh.AsStrV(o.Get("display_name"))
		if sh.IsUndef(label) {
			label = sh.AsStrV(o.Get("displayName"))
		}
		m := util.NewObj("id", id, "label", label, "description", sh.AsStrV(o.Get("description")),
			"reasoning", len(efforts) > 0, "efforts", sh.StrsAny(efforts))
		d := o.Get("default_reasoning_level")
		if d == nil || d == util.Undefined {
			d = o.Get("defaultReasoningEffort")
		}
		if clisdk.IsReasoningEffort(d) {
			m.Set("defaultEffort", d)
		}
		mods, hasMods := o.Get("input_modalities").([]any)
		if !hasMods {
			mods, hasMods = o.Get("inputModalities").([]any)
		}
		if hasMods {
			vision := false
			for _, x := range mods {
				if x == "image" {
					vision = true
				}
			}
			m.Set("vision", vision)
		}
		p := float64(maxSafeInt)
		switch n := o.Get("priority").(type) {
		case float64:
			p = n
		case int:
			p = float64(n)
		case int64:
			p = float64(n)
		}
		isDef, _ := o.Get("isDefault").(bool)
		rows = append(rows, row{m, efforts, p, isDef})
	}
	// Array.prototype.sort 稳定；比较器返回 NaN 视为 0。
	sort.SliceStable(rows, func(i, j int) bool {
		d := rows[i].priority - rows[j].priority
		return !math.IsNaN(d) && d < 0
	})
	models := make([]any, len(rows))
	for i, r := range rows {
		models[i] = r.m
	}
	var def any
	cfg := ""
	if s, ok := configModel.(string); ok {
		cfg = util.JSTrim(s)
	}
	applyEffort := func(r row) any {
		if clisdk.IsReasoningEffort(configEffort) && sh.HasStr(r.efforts, configEffort) {
			cp := r.m.Clone()
			cp.Set("defaultEffort", configEffort)
			return cp
		}
		return r.m
	}
	if cfg != "" {
		for _, r := range rows {
			if r.m.Get("id") == cfg {
				def = applyEffort(r)
				break
			}
		}
	}
	if def == nil {
		for _, r := range rows {
			if r.isDefault {
				def = applyEffort(r)
				break
			}
		}
	}
	return sh.CatalogOut("codex", models, def, json)
}

var cfgLine = regexp.MustCompile(`^(model|model_reasoning_effort)` + util.JSWhitespace + `*=` + util.JSWhitespace + `*(?:"(.*?)"|'(.*?)')`)
var nlRe = regexp.MustCompile(`\r?\n`)

// ReadConfigDefaults：从 config.toml 读默认模型与推理强度（"" = null）。
func ReadConfigDefaults(toml string) (model, effort string) {
	for _, line := range nlRe.Split(toml, -1) {
		s := util.JSTrim(line)
		if strings.HasPrefix(s, "[") {
			break
		}
		ix := cfgLine.FindStringSubmatchIndex(s)
		if ix == nil {
			continue
		}
		key := s[ix[2]:ix[3]]
		var v string
		if ix[4] >= 0 {
			v = s[ix[4]:ix[5]]
		} else {
			v = s[ix[6]:ix[7]]
		}
		v = util.JSTrim(v)
		if key == "model" {
			model = v
		} else {
			effort = v
		}
	}
	return
}

func tomlQuoted(s string) string {
	return `"` + strings.ReplaceAll(strings.ReplaceAll(s, `\`, `\\`), `"`, `\"`) + `"`
}

func ModelArgs(o sh.ModelArgsIn) []string {
	out := []string{}
	if m := sh.TrimModel(o.Model); m != "" {
		out = append(out, "-c", "model="+tomlQuoted(m))
	}
	if o.Effort != "" {
		out = append(out, "-c", "model_reasoning_effort="+tomlQuoted(o.Effort))
	}
	return out
}
