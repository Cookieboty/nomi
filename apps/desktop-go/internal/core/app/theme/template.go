package theme

import (
	"archive/zip"
	"bytes"
	"encoding/json"
	"fmt"
)

// BuildTemplateZip generates an offline editable .nomiplugin starter archive for theme creators.
// Supported modes: "palette" (TierSafe), "workbench-suite" (TierSafe), "sandboxed-pro" (TierSandboxed).
func BuildTemplateZip(mode string) ([]byte, string, error) {
	var files map[string][]byte
	var fileName string

	mustJSON := func(v any) []byte {
		b, _ := json.MarshalIndent(v, "", "  ")
		return append(b, '\n')
	}

	paletteTheme := mustJSON(map[string]any{
		"format": 2,
		"name":   map[string]string{"zh": "我的自定义主题", "en": "My Custom Theme"},
		"author": "Community Creator",
		"base":   "light",
		"seeds": map[string]string{
			"accent":     "#2563eb",
			"background": "#f6f8fc",
			"surface":    "#ffffff",
			"text":       "#171d29",
		},
		"tokens": map[string]string{},
		"variants": map[string]any{
			"dark": map[string]any{
				"seeds": map[string]string{
					"accent":     "#60a5fa",
					"background": "#0b1020",
					"surface":    "#131a2e",
					"text":       "#e6ecf8",
				},
				"tokens": map[string]string{},
			},
		},
	})

	previewSVG := []byte(`<svg xmlns="http://www.w3.org/2000/svg" viewBox="0 0 320 180">
  <rect width="320" height="180" rx="16" fill="#0b1020"/>
  <rect x="20" y="20" width="280" height="140" rx="12" fill="#131a2e"/>
  <circle cx="52" cy="52" r="14" fill="#60a5fa"/>
  <rect x="80" y="42" width="140" height="10" rx="5" fill="#e6ecf8"/>
  <rect x="80" y="60" width="90" height="8" rx="4" fill="#60a5fa" opacity="0.65"/>
</svg>
`)

	switch mode {
	case "palette":
		fileName = "template-theme-palette.nomiplugin"
		files = map[string][]byte{
			"manifest.json": mustJSON(map[string]any{
				"schemaVersion": 1,
				"id":            "com.example.theme.palette",
				"version":       "1.0.0",
				"name":          map[string]string{"zh": "我的配色主题", "en": "My Palette Theme"},
				"description":   map[string]string{"zh": "纯色板双模主题模板（TierSafe）", "en": "Adaptive palette starter theme (TierSafe)"},
				"author":        "Community Creator",
				"license":       "MIT",
				"contributes":   map[string]any{"themes": []string{"themes/theme.json"}},
			}),
			"themes/theme.json": paletteTheme,
			"preview.svg":       previewSVG,
			"README.md":         []byte("# Palette Theme Template (TierSafe)\n\nEdit `themes/theme.json` and import this `.nomiplugin` archive in Nomi Settings.\n"),
		}
	case "workbench-suite":
		fileName = "template-theme-workbench-suite.nomiplugin"
		files = map[string][]byte{
			"manifest.json": mustJSON(map[string]any{
				"schemaVersion": 1,
				"id":            "com.example.theme.suite",
				"version":       "1.0.0",
				"name":          map[string]string{"zh": "我的工作台主题套装", "en": "My Workbench Suite"},
				"description":   map[string]string{"zh": "配色 + 布局预设 + 内置 Shader 动态背景（TierSafe）", "en": "Palette + layout preset + built-in shader background (TierSafe)"},
				"author":        "Community Creator",
				"license":       "MIT",
				"contributes": map[string]any{
					"themes":      []string{"themes/theme.json"},
					"layouts":     []string{"layouts/preset.json"},
					"backgrounds": []string{"backgrounds/scene.json"},
				},
			}),
			"themes/theme.json": paletteTheme,
			"layouts/preset.json": mustJSON(map[string]any{
				"id":             "glass",
				"name":           "Floating Glass",
				"messageStyle":   "bubble",
				"density":        "comfortable",
				"glassBlur":      12,
				"surfaceOpacity": 0.86,
				"radiusScale":    1.15,
			}),
			"backgrounds/scene.json": mustJSON(map[string]any{
				"enabled": true,
				"layers": []map[string]any{
					{
						"id":           "aurora",
						"name":         "Aurora",
						"kind":         "shader",
						"enabled":      true,
						"shaderPreset": "aurora",
						"opacity":      0.55,
						"blur":         0,
						"speed":        0.8,
						"interactive":  false,
						"playbackRate": 1,
					},
				},
				"scoped": []any{},
			}),
			"preview.svg": previewSVG,
			"README.md":   []byte("# Workbench Suite Template (TierSafe)\n\nCombine `themes/`, `layouts/`, and built-in shader `backgrounds/` with zero executable permissions.\n"),
		}
	case "sandboxed-pro":
		fileName = "template-theme-sandboxed-pro.nomiplugin"
		files = map[string][]byte{
			"manifest.json": mustJSON(map[string]any{
				"schemaVersion": 1,
				"id":            "com.example.theme.pro",
				"version":       "1.0.0",
				"name":          map[string]string{"zh": "我的高阶沙箱主题", "en": "My Sandboxed Pro Theme"},
				"description":   map[string]string{"zh": "自定义 CSS 片段 + 沙箱 HTML 动态场景（TierSandboxed）", "en": "Custom CSS snippet + sandboxed HTML background (TierSandboxed)"},
				"author":        "Community Creator",
				"license":       "MIT",
				"permissions":   []string{"ui:css", "background:sandbox-html"},
				"contributes": map[string]any{
					"themes":      []string{"themes/theme.json"},
					"styles":      []string{"styles/custom.css"},
					"backgrounds": []string{"backgrounds/scene.json"},
				},
			}),
			"themes/theme.json": paletteTheme,
			"styles/custom.css": []byte("/* Semantic anchors via [data-nomi-part]. Controlled by Safe Mode (Ctrl/Cmd+Shift+Alt+0). */\n[data-nomi-part='composer'] {\n  backdrop-filter: blur(12px);\n}\n"),
			"backgrounds/scene.json": mustJSON(map[string]any{
				"enabled": true,
				"layers": []map[string]any{
					{
						"id":           "custom-html",
						"name":         "Sandboxed Gradient",
						"kind":         "html",
						"enabled":      true,
						"src":          "backgrounds/scene.html",
						"opacity":      0.45,
						"blur":         0,
						"speed":        1,
						"interactive":  false,
						"playbackRate": 1,
					},
				},
				"scoped": []any{},
			}),
			"backgrounds/scene.html": []byte("<!doctype html><html><body style=\"margin:0;width:100vw;height:100vh;background:radial-gradient(circle at 20% 20%, #3b82f644, transparent 55%), radial-gradient(circle at 80% 80%, #8b5cf644, transparent 55%);\"></body></html>\n"),
			"preview.svg":            previewSVG,
			"README.md":              []byte("# Sandboxed Pro Theme Template (TierSandboxed)\n\nRequires explicit user grant (`ui:css`, `background:sandbox-html`) after installation.\n"),
		}
	default:
		return nil, "", fmt.Errorf("%w: unknown theme template mode %q", ErrInvalid, mode)
	}

	var buf bytes.Buffer
	zw := zip.NewWriter(&buf)
	for name, data := range files {
		w, err := zw.Create(name)
		if err != nil {
			return nil, "", err
		}
		if _, err := w.Write(data); err != nil {
			return nil, "", err
		}
	}
	if err := zw.Close(); err != nil {
		return nil, "", err
	}
	return buf.Bytes(), fileName, nil
}
