package plugins

import (
	_ "embed"
	"encoding/json"
	"sync"
)

//go:embed seed_catalog.json
var seedCatalogJSON []byte

type seedCatalogFile struct {
	SchemaVersion int             `json:"schemaVersion"`
	Plugins       []BundlePayload `json:"plugins"`
}

var (
	seedOnce sync.Once
	seedList []BundlePayload
)

// SeedPlugins 返回随客户端内嵌的首批市场插件种子（离线可用）。
func SeedPlugins() []BundlePayload {
	seedOnce.Do(func() {
		var f seedCatalogFile
		if err := json.Unmarshal(seedCatalogJSON, &f); err != nil {
			panic("plugins: seed_catalog.json: " + err.Error())
		}
		for i := range f.Plugins {
			p := f.Plugins[i]
			if err := ValidateManifest(p.Manifest, p.IconSvg); err != nil {
				panic("plugins: invalid seed " + p.ID + ": " + err.Error())
			}
			seedList = append(seedList, p)
		}
	})
	out := make([]BundlePayload, len(seedList))
	copy(out, seedList)
	return out
}
