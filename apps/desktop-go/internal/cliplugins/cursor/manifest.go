package cursor

import (
	"github.com/Cookieboty/nomi-ai/apps/desktop-go/internal/cliplugins/catalog"
	sh "github.com/Cookieboty/nomi-ai/apps/desktop-go/internal/cliplugins/shared"
)

// Manifest：清单只写在 packages/cli-catalog/src/cursor/manifest.ts，生成到 cliplugins/catalog
var Manifest = catalog.Manifest("cursor")

// Renderer：渲染进程用的插件信息
var Renderer = sh.RendererInfo(Manifest)
