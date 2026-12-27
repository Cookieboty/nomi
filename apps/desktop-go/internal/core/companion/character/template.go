package character

import (
	"archive/zip"
	"bytes"
	"encoding/json"
	"fmt"
	"image"
	"image/color"
	"image/png"
)

// BuildTemplateZip generates a self-contained starter .nomiplugin zip archive
// for the requested character rendering mode ("static", "sprite", or "rive").
func BuildTemplateZip(mode string) ([]byte, string, error) {
	switch mode {
	case "static", "sprite", "rive":
	default:
		return nil, "", fmt.Errorf("unsupported character template mode: %q", mode)
	}

	var buf bytes.Buffer
	zw := zip.NewWriter(&buf)
	add := func(name string, data []byte) error {
		w, err := zw.Create(name)
		if err != nil {
			return err
		}
		_, err = w.Write(data)
		return err
	}
	addJSON := func(name string, v any) error {
		b, err := json.MarshalIndent(v, "", "  ")
		if err != nil {
			return err
		}
		return add(name, append(b, '\n'))
	}

	titles := map[string]map[string]string{
		"static": {"zh": "我的静态桌面角色", "en": "My Static Character"},
		"sprite": {"zh": "我的分层桌面角色", "en": "My Sprite Character"},
		"rive":   {"zh": "我的 Rive 桌面角色", "en": "My Rive Character"},
	}

	if err := addJSON("manifest.json", map[string]any{
		"schemaVersion": 1,
		"id":            "com.example.character." + mode,
		"version":       "1.0.0",
		"name":          titles[mode],
		"description": map[string]string{
			"zh": "基于 Nomi 角色模板创建的自定义角色插件",
			"en": "Custom character plugin created from Nomi starter template",
		},
		"author": "Your Name",
		"contributes": map[string]any{
			"characters": []string{"character"},
		},
	}); err != nil {
		return nil, "", err
	}

	assets := map[string]any{"mode": mode}
	switch mode {
	case "static":
		assets["static"] = "static/character.png"
		pngBytes, err := placeholderPNG()
		if err != nil {
			return nil, "", err
		}
		if err := add("character/static/character.png", pngBytes); err != nil {
			return nil, "", err
		}
	case "sprite":
		assets["sprite"] = "sprite"
		if err := addJSON("character/sprite/manifest.json", map[string]any{
			"name":   "my-sprite-character",
			"layers": []any{},
		}); err != nil {
			return nil, "", err
		}
		if err := addJSON("character/mapping.json", starterMapping()); err != nil {
			return nil, "", err
		}
	case "rive":
		assets["rive"] = "rive/character.riv"
		assets["static"] = "static/character.png"
		assets["voice"] = "voice"
		pngBytes, err := placeholderPNG()
		if err != nil {
			return nil, "", err
		}
		if err := add("character/static/character.png", pngBytes); err != nil {
			return nil, "", err
		}
		if err := add("character/rive/README.txt", []byte("Place your exported character.riv file here (leave artboard/stateMachine empty to use file defaults).\n")); err != nil {
			return nil, "", err
		}
		if err := addJSON("character/voice/zh/manifest.json", map[string]any{
			"idSchema": "stable-v1",
			"clips":    []any{},
		}); err != nil {
			return nil, "", err
		}
		if err := addJSON("character/mapping.json", starterMapping()); err != nil {
			return nil, "", err
		}
	}

	if err := addJSON("character/manifest.json", map[string]any{
		"schema":          1,
		"id":              "my-" + mode + "-character",
		"contractVersion": 1,
		"version":         "1.0.0",
		"credits": map[string]string{
			"author":  "Your Name",
			"license": "CC-BY-4.0",
			"source":  "https://example.com",
		},
		"assets": assets,
		"defaults": map[string]any{
			"primaryLocale": "zh",
			"voiceHint":     "xiaoxiao",
			"voiceRate":     0.92,
			"voicePitch":    1.05,
		},
	}); err != nil {
		return nil, "", err
	}

	if err := addJSON("character/persona.json", map[string]any{
		"displayName":          "示例角色",
		"shortName":            "示例",
		"pronoun":              "它",
		"systemPromptIdentity": "你是一个住在用户桌面上的自定义 AI 角色。",
		"greetings":            []string{"你好！"},
	}); err != nil {
		return nil, "", err
	}

	if err := addJSON("character/locales/zh.json", map[string]any{
		"persona": map[string]string{"displayName": "示例角色", "shortName": "示例", "pronoun": "它"},
		"lines":   map[string]string{"greet-hello": "你好呀！"},
	}); err != nil {
		return nil, "", err
	}
	if err := addJSON("character/locales/en.json", map[string]any{
		"persona": map[string]string{
			"displayName":          "Sample Character",
			"shortName":            "Sample",
			"pronoun":              "it",
			"systemPromptIdentity": "You are a custom AI character on the user desktop.",
		},
		"lines": map[string]string{"greet-hello": "Hello!"},
	}); err != nil {
		return nil, "", err
	}

	readme := fmt.Sprintf(
		"# Nomi Character Starter Template (%s)\n\n"+
			"1. Replace the placeholder assets in `character/` with your own artwork/Rive/voice files.\n"+
			"2. Edit `manifest.json` (`id`, `name`, `author`) and `character/persona.json`.\n"+
			"3. Zip the contents of this folder (keeping `manifest.json` at the archive root) and rename it to `.nomiplugin`.\n"+
			"4. Import it inside Nomi Settings -> General -> Desktop character -> Import local pack.\n",
		mode,
	)
	if err := add("README.md", []byte(readme)); err != nil {
		return nil, "", err
	}
	if err := zw.Close(); err != nil {
		return nil, "", err
	}
	return buf.Bytes(), "template-character-" + mode + ".nomiplugin.zip", nil
}

func starterMapping() map[string]any {
	return map[string]any{
		"emotions":   map[string]string{"neutral": "neutral", "happy": "happy"},
		"activities": map[string]string{"thinking": "think", "toolRunning": "work"},
		"gestures":   map[string]string{"wave": "wave", "nod": "nod"},
	}
}

func placeholderPNG() ([]byte, error) {
	img := image.NewNRGBA(image.Rect(0, 0, 256, 256))
	// Soft transparent-background circle placeholder (warm cream & peach).
	for y := 0; y < 256; y++ {
		for x := 0; x < 256; x++ {
			dx, dy := float64(x-128), float64(y-128)
			d := dx*dx + dy*dy
			if d <= 92*92 {
				img.SetNRGBA(x, y, color.NRGBA{R: 251, G: 148, B: 102, A: 220})
			} else if d <= 96*96 {
				img.SetNRGBA(x, y, color.NRGBA{R: 252, G: 239, B: 225, A: 180})
			}
		}
	}
	var out bytes.Buffer
	if err := png.Encode(&out, img); err != nil {
		return nil, err
	}
	return out.Bytes(), nil
}
