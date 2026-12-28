package providers

import (
	_ "embed"
	"sync"
	"time"

	u "github.com/Cookieboty/nomi-ai/apps/desktop-go/internal/jsutil"
)

// presets_gen.json 是内置官方厂商与本地服务预设（含 GATEWAY_EXT 合并后的结果，键序即展示顺序）；
// 第三方中转/聚合平台已迁入独立仓库 nomi-agents/nomi-plugins 插件市场。
//
//go:embed presets_gen.json
var presetsJSON []byte

// sponsored_gen.json 是官方审核的付费赞助扩展位列表（默认 []；通过版本 PR 维护）。
//
//go:embed sponsored_gen.json
var sponsoredJSON []byte

const (
	PresetsCheckedAt        = "2026-10-11"
	GatewayPresetsCheckedAt = "2026-10-21"
)

var (
	presetsOnce   sync.Once
	builtinList   []*u.Obj
	sponsoredOnce sync.Once
	sponsoredList []*u.Obj

	pluginMu      sync.RWMutex
	pluginPresets []*u.Obj
)

// BuiltinPresets 返回内置官方厂商、本地服务与自定义预设（只读）。
func BuiltinPresets() []*u.Obj {
	presetsOnce.Do(func() {
		v, err := u.Parse(presetsJSON)
		if err != nil {
			panic("providers: presets_gen.json: " + err.Error())
		}
		for _, p := range v.([]any) {
			obj := p.(*u.Obj)
			if !obj.Has("tier") {
				obj.Set("tier", "builtin")
			}
			builtinList = append(builtinList, obj)
		}
	})
	return builtinList
}

// ParseSponsoredPresets 解析付费赞助预设列表并按给定日期过滤已过期条目（格式 YYYY-MM-DD）。
func ParseSponsoredPresets(raw []byte, now time.Time) ([]*u.Obj, error) {
	v, err := u.Parse(raw)
	if err != nil {
		return nil, err
	}
	arr, ok := v.([]any)
	if !ok {
		return nil, nil
	}
	today := now.UTC().Format("2006-01-02")
	out := make([]*u.Obj, 0, len(arr))
	for _, item := range arr {
		obj, ok := item.(*u.Obj)
		if !ok || obj == nil {
			continue
		}
		if exp, ok := obj.Get("sponsorExpiresAt").(string); ok && exp != "" {
			if _, perr := time.Parse("2006-01-02", exp); perr == nil && today > exp {
				continue
			}
		}
		cloned := obj.Clone()
		cloned.Set("tier", "sponsored")
		cloned.Set("sponsored", true)
		out = append(out, cloned)
	}
	return out, nil
}

// SponsoredPresets 返回当前未过期的官方付费赞助扩展位预设（只读）。
func SponsoredPresets() []*u.Obj {
	sponsoredOnce.Do(func() {
		list, err := ParseSponsoredPresets(sponsoredJSON, time.Now())
		if err != nil {
			panic("providers: sponsored_gen.json: " + err.Error())
		}
		sponsoredList = list
	})
	return sponsoredList
}

// PluginPresets 返回当前已启用的第三方供应商插件预设副本。
func PluginPresets() []*u.Obj {
	pluginMu.RLock()
	defer pluginMu.RUnlock()
	if len(pluginPresets) == 0 {
		return nil
	}
	out := make([]*u.Obj, len(pluginPresets))
	copy(out, pluginPresets)
	return out
}

// SetPluginPresets 更新运行时动态加载的供应商插件预设列表。
func SetPluginPresets(list []*u.Obj) {
	copied := make([]*u.Obj, 0, len(list))
	for _, item := range list {
		if item == nil {
			continue
		}
		copied = append(copied, item)
	}
	pluginMu.Lock()
	pluginPresets = copied
	pluginMu.Unlock()
}

// ProviderPresets：PROVIDER_PRESETS（内置官方 + 赞助扩展位 + 已启用市场插件，只读；按 id 去重且内置优先）。
func ProviderPresets() []*u.Obj {
	b := BuiltinPresets()
	sp := SponsoredPresets()
	pl := PluginPresets()
	out := make([]*u.Obj, 0, len(b)+len(sp)+len(pl))
	seen := make(map[string]bool, len(b)+len(sp)+len(pl))
	appendUnique := func(list []*u.Obj) {
		for _, item := range list {
			if item == nil {
				continue
			}
			id, _ := item.Get("id").(string)
			if id != "" {
				if seen[id] {
					continue
				}
				seen[id] = true
			}
			out = append(out, item)
		}
	}
	appendUnique(b)
	appendUnique(sp)
	appendUnique(pl)
	return out
}

// PresetCategoryLabels：PRESET_CATEGORY_LABELS
func PresetCategoryLabels() *u.Obj {
	return u.NewObj(
		"custom", "ai-runtime.providers.preset-custom",
		"vendor", "ai-runtime.providers.category-vendor",
		"platform", "ai-runtime.providers.category-platform",
	)
}

// FindPreset：findPreset(id)；id 为 nil（undefined）时没有匹配
func FindPreset(id any) *u.Obj {
	for _, p := range ProviderPresets() {
		if p.Get("id") == id {
			return p
		}
	}
	return nil
}
