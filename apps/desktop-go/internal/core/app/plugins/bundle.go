package plugins

import (
	"archive/zip"
	"bytes"
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"strings"
)

type ExportCssSnippet struct {
	ID   string `json:"id"`
	Name string `json:"name"`
	Code string `json:"code"`
}

type ExportBundleRequest struct {
	ID                    string                     `json:"id"`
	Version               string                     `json:"version"`
	Name                  map[string]string          `json:"name"`
	Description           map[string]string          `json:"description,omitempty"`
	Author                string                     `json:"author,omitempty"`
	CssSnippets           []ExportCssSnippet         `json:"cssSnippets,omitempty"`
	Background            json.RawMessage            `json:"background,omitempty"`
	Layouts               []json.RawMessage          `json:"layouts,omitempty"`
	Themes                []json.RawMessage          `json:"themes,omitempty"`
	ResolveWorkbenchMedia func(rawURL string) string `json:"-"`
}

// ExportBundle 将当前选中的工作台样式、背景（含内嵌本地媒体）、布局与主题打包为合法的 .nomiplugin zip。
func ExportBundle(req ExportBundleRequest) ([]byte, error) {
	if !IsValidID(strings.TrimSpace(req.ID)) {
		return nil, invalidf("invalid export plugin id %q", req.ID)
	}
	ver := strings.TrimSpace(req.Version)
	if ver == "" {
		ver = "1.0.0"
	}
	m := Manifest{
		SchemaVersion: CurrentSchemaVersion,
		ID:            strings.TrimSpace(req.ID),
		Version:       ver,
		Name:          req.Name,
		Description:   req.Description,
		Author:        strings.TrimSpace(req.Author),
	}
	var permSet = map[string]bool{}
	var buf bytes.Buffer
	zw := zip.NewWriter(&buf)

	writeZip := func(rel string, data []byte) error {
		w, err := zw.Create(rel)
		if err != nil {
			return err
		}
		_, err = w.Write(data)
		return err
	}

	for i, snip := range req.CssSnippets {
		if strings.TrimSpace(snip.Code) == "" {
			continue
		}
		rel := fmt.Sprintf("styles/snippet-%d.css", i+1)
		if err := writeZip(rel, []byte(snip.Code)); err != nil {
			return nil, err
		}
		m.Contributes.Styles = append(m.Contributes.Styles, rel)
		permSet["ui:css"] = true
	}

	if len(req.Background) > 0 && string(req.Background) != "null" {
		bgBytes, mediaFiles, hasHTML, err := rewriteBackgroundForExport(req.Background, req.ResolveWorkbenchMedia)
		if err != nil {
			return nil, err
		}
		if err := writeZip("backgrounds/background.json", bgBytes); err != nil {
			return nil, err
		}
		for rel, filePath := range mediaFiles {
			raw, err := os.ReadFile(filePath)
			if err != nil {
				continue
			}
			if err := writeZip(rel, raw); err != nil {
				return nil, err
			}
		}
		m.Contributes.Backgrounds = append(m.Contributes.Backgrounds, "backgrounds/background.json")
		if hasHTML {
			permSet["background:sandbox-html"] = true
		}
	}

	for i, layoutRaw := range req.Layouts {
		if len(layoutRaw) == 0 || string(layoutRaw) == "null" {
			continue
		}
		rel := fmt.Sprintf("layouts/preset-%d.json", i+1)
		if err := writeZip(rel, layoutRaw); err != nil {
			return nil, err
		}
		m.Contributes.Layouts = append(m.Contributes.Layouts, rel)
	}

	for i, themeRaw := range req.Themes {
		if len(themeRaw) == 0 || string(themeRaw) == "null" {
			continue
		}
		rel := fmt.Sprintf("themes/theme-%d.json", i+1)
		if err := writeZip(rel, themeRaw); err != nil {
			return nil, err
		}
		m.Contributes.Themes = append(m.Contributes.Themes, rel)
	}

	for perm := range permSet {
		m.Permissions = append(m.Permissions, perm)
	}
	if err := ValidateManifest(&m); err != nil {
		return nil, err
	}
	mRaw, err := json.MarshalIndent(m, "", "  ")
	if err != nil {
		return nil, err
	}
	if err := writeZip(manifestFileName, mRaw); err != nil {
		return nil, err
	}
	if err := zw.Close(); err != nil {
		return nil, err
	}
	return buf.Bytes(), nil
}

func rewriteBackgroundForExport(raw json.RawMessage, resolveMedia func(string) string) ([]byte, map[string]string, bool, error) {
	var bg map[string]any
	if err := json.Unmarshal(raw, &bg); err != nil {
		return nil, nil, false, err
	}
	mediaFiles := map[string]string{}
	hasHTML := false
	rewriteLayers := func(list []any) {
		for _, item := range list {
			layer, ok := item.(map[string]any)
			if !ok {
				continue
			}
			if kind, _ := layer["kind"].(string); kind == "html" {
				hasHTML = true
			}
			if src, _ := layer["src"].(string); strings.HasPrefix(src, "workbench-asset://media/") && resolveMedia != nil {
				if diskPath := resolveMedia(src); diskPath != "" {
					rel := "backgrounds/media/" + filepath.Base(diskPath)
					mediaFiles[rel] = diskPath
					layer["src"] = rel
				}
			}
		}
	}
	if layers, ok := bg["layers"].([]any); ok {
		rewriteLayers(layers)
	}
	if scoped, ok := bg["scoped"].([]any); ok {
		for _, item := range scoped {
			sc, ok := item.(map[string]any)
			if !ok {
				continue
			}
			if layers, ok := sc["layers"].([]any); ok {
				rewriteLayers(layers)
			}
		}
	}
	out, err := json.MarshalIndent(bg, "", "  ")
	return out, mediaFiles, hasHTML, err
}
