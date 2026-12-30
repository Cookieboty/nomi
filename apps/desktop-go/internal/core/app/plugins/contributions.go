package plugins

import (
	"encoding/json"
	"io"
	"os"
	"path"
	"path/filepath"
	"regexp"
	"sort"
	"strings"

	"github.com/Cookieboty/nomi-ai/apps/desktop-go/internal/core/foundation/pluginport"
)

const (
	maxContribAssetBytes = 512 << 10
	maxSlotIconBytes     = 64 << 10
)

var (
	slotSvgTagRe    = regexp.MustCompile(`(?i)<svg[\s>]`)
	slotSvgBadTagRe = regexp.MustCompile(`(?i)<(?:script|foreignObject|iframe)\b`)
	slotSvgOnAttrRe = regexp.MustCompile(`(?i)\bon[a-z]+\s*=`)
	slotSvgProtoRe  = regexp.MustCompile(`(?i)(?:javascript|data):`)
	slotSvgHTTPRe   = regexp.MustCompile(`(?i)https?://`)
)

func isSafeStaticSVG(data []byte) bool {
	if len(data) == 0 || len(data) > maxSlotIconBytes {
		return false
	}
	s := string(data)
	if !slotSvgTagRe.MatchString(s) ||
		slotSvgBadTagRe.MatchString(s) ||
		slotSvgOnAttrRe.MatchString(s) ||
		slotSvgProtoRe.MatchString(s) {
		return false
	}
	for _, idx := range slotSvgHTTPRe.FindAllStringIndex(s, -1) {
		rest := s[idx[0]:]
		if !strings.HasPrefix(strings.ToLower(rest), "http://www.w3.org/2000/svg") {
			return false
		}
	}
	return true
}

type PluginUISlotAsset = pluginport.PluginUISlotAsset
type PluginStudioAsset = pluginport.PluginStudioAsset
type PluginAgentAsset = pluginport.PluginAgentAsset
type PluginHookAsset = pluginport.PluginHookAsset

func resolveSafeAssetFile(dir, rel string) (string, []byte, bool) {
	if ValidateRelPath(rel) != nil {
		return "", nil, false
	}
	baseAbs, err := filepath.Abs(dir)
	if err != nil {
		return "", nil, false
	}
	target := filepath.Join(baseAbs, filepath.FromSlash(rel))
	if !strings.HasPrefix(target, baseAbs+string(filepath.Separator)) {
		return "", nil, false
	}
	// Resolve symlinks to prevent DevPath symlink escapes outside the plugin directory.
	realBase, err := filepath.EvalSymlinks(baseAbs)
	if err != nil {
		return "", nil, false
	}
	realTarget, err := filepath.EvalSymlinks(target)
	if err != nil {
		return "", nil, false
	}
	if !strings.HasPrefix(realTarget, realBase+string(filepath.Separator)) {
		return "", nil, false
	}
	f, err := os.Open(realTarget)
	if err != nil {
		return "", nil, false
	}
	defer func() { _ = f.Close() }()
	data, err := io.ReadAll(io.LimitReader(f, maxContribAssetBytes+1))
	if err != nil || len(data) > maxContribAssetBytes {
		return "", nil, false
	}
	return realTarget, data, true
}

func resolveSafeAssetDir(dir, rel string) (string, bool) {
	if ValidateRelPath(rel) != nil {
		return "", false
	}
	baseAbs, err := filepath.Abs(dir)
	if err != nil {
		return "", false
	}
	target := filepath.Join(baseAbs, filepath.FromSlash(rel))
	if !strings.HasPrefix(target, baseAbs+string(filepath.Separator)) {
		return "", false
	}
	realBase, err := filepath.EvalSymlinks(baseAbs)
	if err != nil {
		return "", false
	}
	realTarget, err := filepath.EvalSymlinks(target)
	if err != nil {
		return "", false
	}
	if !strings.HasPrefix(realTarget, realBase+string(filepath.Separator)) {
		return "", false
	}
	info, err := os.Stat(realTarget)
	if err != nil || !info.IsDir() {
		return "", false
	}
	return realTarget, true
}

func resolveUISlots(pluginID, dir string, contribs []UISlotContrib) []PluginUISlotAsset {
	if len(contribs) == 0 {
		return nil
	}
	out := make([]PluginUISlotAsset, 0, len(contribs))
	for _, c := range contribs {
		asset := PluginUISlotAsset{
			Slot:     strings.TrimSpace(c.Slot),
			ID:       strings.TrimSpace(c.ID),
			Title:    strings.TrimSpace(c.Title),
			Order:    c.Order,
			Category: strings.TrimSpace(c.Category),
			Pinned:   c.Pinned,
		}
		if len(c.Titles) > 0 {
			cp := make(map[string]string, len(c.Titles))
			for k, v := range c.Titles {
				cp[k] = v
			}
			asset.Titles = cp
		}
		if c.DefaultSize != nil {
			sz := *c.DefaultSize
			asset.DefaultSize = &sz
		}
		hasAny := false
		if strings.TrimSpace(c.Entry) != "" {
			cleanEntry, ok := resolveSafeFileCleanEntry(dir, c.Entry)
			if !ok {
				continue
			}
			asset.Entry = cleanEntry
			asset.URL = "plugin://" + pluginID + "/" + cleanEntry
			hasAny = true
		}
		if strings.TrimSpace(c.PopoverEntry) != "" {
			cleanPop, ok := resolveSafeFileCleanEntry(dir, c.PopoverEntry)
			if !ok {
				continue
			}
			asset.PopoverEntry = cleanPop
			asset.PopoverURL = "plugin://" + pluginID + "/" + cleanPop
			hasAny = true
		}
		if strings.TrimSpace(c.ModalEntry) != "" {
			cleanModal, ok := resolveSafeFileCleanEntry(dir, c.ModalEntry)
			if !ok {
				continue
			}
			asset.ModalEntry = cleanModal
			asset.ModalURL = "plugin://" + pluginID + "/" + cleanModal
			hasAny = true
		}
		if !hasAny {
			continue
		}
		if strings.TrimSpace(c.Icon) != "" && strings.HasSuffix(strings.ToLower(strings.TrimSpace(c.Icon)), ".svg") {
			if cleanIcon, ok := resolveSafeFileCleanEntry(dir, c.Icon); ok {
				if _, svgBytes, okRead := resolveSafeAssetFile(dir, cleanIcon); okRead && isSafeStaticSVG(svgBytes) {
					asset.IconURL = "plugin://" + pluginID + "/" + cleanIcon
				}
			}
		}
		out = append(out, asset)
	}
	if len(out) == 0 {
		return nil
	}
	return out
}

func resolveSafeFileCleanEntry(dir, rel string) (string, bool) {
	if ValidateRelPath(rel) != nil {
		return "", false
	}
	baseAbs, err := filepath.Abs(dir)
	if err != nil {
		return "", false
	}
	target := filepath.Join(baseAbs, filepath.FromSlash(rel))
	if !strings.HasPrefix(target, baseAbs+string(filepath.Separator)) {
		return "", false
	}
	realBase, err := filepath.EvalSymlinks(baseAbs)
	if err != nil {
		return "", false
	}
	realTarget, err := filepath.EvalSymlinks(target)
	if err != nil {
		return "", false
	}
	if !strings.HasPrefix(realTarget, realBase+string(filepath.Separator)) {
		return "", false
	}
	info, err := os.Stat(realTarget)
	if err != nil || info.IsDir() {
		return "", false
	}
	return strings.TrimPrefix(path.Clean(rel), "/"), true
}

func resolveStudios(pluginID, dir string, contribs []StudioContrib) []PluginStudioAsset {
	if len(contribs) == 0 {
		return nil
	}
	out := make([]PluginStudioAsset, 0, len(contribs))
	for _, c := range contribs {
		cleanEntry, ok := resolveSafeFileCleanEntry(dir, c.Entry)
		if !ok {
			continue
		}
		var iconURL string
		if strings.TrimSpace(c.Icon) != "" {
			if cleanIcon, okIcon := resolveSafeFileCleanEntry(dir, c.Icon); okIcon {
				iconURL = "plugin://" + pluginID + "/" + cleanIcon
			}
		}
		titleCopy := make(map[string]string, len(c.Title))
		for k, v := range c.Title {
			titleCopy[k] = v
		}
		out = append(out, PluginStudioAsset{
			PluginID:       pluginID,
			StudioType:     strings.TrimSpace(c.StudioType),
			ID:             strings.TrimSpace(c.ID),
			Title:          titleCopy,
			IconURL:        iconURL,
			Entry:          cleanEntry,
			URL:            "plugin://" + pluginID + "/" + cleanEntry,
			FileExtensions: append([]string(nil), c.FileExtensions...),
			Capabilities:   append([]string(nil), c.Capabilities...),
		})
	}
	if len(out) == 0 {
		return nil
	}
	return out
}

type activePluginSnapshot struct {
	id              string
	dir             string
	runtimeRevision string
	manifest        Manifest
}

// snapshotEnabledContrib copies enabled plugin metadata under s.mu so disk I/O runs outside the lock.
func (s *Service) snapshotEnabledContrib(need func(Manifest) bool) []activePluginSnapshot {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.IsSafeMode() {
		return nil
	}
	ids := make([]string, 0, len(s.plugins))
	for id, p := range s.plugins {
		if p.Enabled && p.Error == "" && (need == nil || need(p.Manifest)) {
			ids = append(ids, id)
		}
	}
	sort.Strings(ids)
	out := make([]activePluginSnapshot, 0, len(ids))
	for _, id := range ids {
		p := s.plugins[id]
		entry, ok := s.entries[id]
		if !ok {
			continue
		}
		out = append(out, activePluginSnapshot{
			id:              id,
			dir:             s.dirForEntry(entry),
			runtimeRevision: p.RuntimeRevision,
			manifest:        p.Manifest,
		})
	}
	return out
}

// ActiveAgentAssets returns readable agent contributions across all enabled plugins.
func (s *Service) ActiveAgentAssets() []PluginAgentAsset {
	snaps := s.snapshotEnabledContrib(func(m Manifest) bool { return len(m.Contributes.Agents) > 0 })
	var out []PluginAgentAsset
	for _, sn := range snaps {
		for _, a := range sn.manifest.Contributes.Agents {
			_, data, ok := resolveSafeAssetFile(sn.dir, a.Entry)
			if !ok {
				continue
			}
			out = append(out, PluginAgentAsset{
				PluginID: sn.id,
				Type:     a.Type,
				Entry:    a.Entry,
				RawJSON:  string(data),
			})
		}
	}
	return out
}

// ActiveHookAssets returns readable hook contributions across all enabled plugins.
func (s *Service) ActiveHookAssets() []PluginHookAsset {
	snaps := s.snapshotEnabledContrib(func(m Manifest) bool { return len(m.Contributes.Hooks) > 0 })
	var out []PluginHookAsset
	for _, sn := range snaps {
		for _, h := range sn.manifest.Contributes.Hooks {
			absPath, data, ok := resolveSafeAssetFile(sn.dir, h.Entry)
			if !ok {
				continue
			}
			asset := PluginHookAsset{
				PluginID: sn.id,
				Event:    h.Event,
				Runtime:  h.Runtime,
				Entry:    h.Entry,
				AbsPath:  absPath,
			}
			if strings.HasSuffix(strings.ToLower(h.Entry), ".json") {
				asset.RawJSON = string(data)
			}
			out = append(out, asset)
		}
	}
	return out
}

type PluginThemeAsset = pluginport.PluginThemeAsset
type PluginBackgroundAsset = pluginport.PluginBackgroundAsset
type PluginLayoutAsset = pluginport.PluginLayoutAsset
type PluginSkillAsset = pluginport.PluginSkillAsset
type PluginMcpAsset = pluginport.PluginMcpAsset
type PluginCharacterAsset = pluginport.PluginCharacterAsset
type PluginBotAsset = pluginport.PluginBotAsset
type PluginConnectorAsset = pluginport.PluginConnectorAsset

func rewriteBackgroundPluginMedia(pluginID string, raw []byte) string {
	var bg map[string]any
	if err := json.Unmarshal(raw, &bg); err != nil {
		return string(raw)
	}
	rewrite := func(list []any) {
		for _, item := range list {
			layer, ok := item.(map[string]any)
			if !ok {
				continue
			}
			src, _ := layer["src"].(string)
			src = strings.TrimSpace(src)
			if src == "" {
				continue
			}
			if strings.HasPrefix(src, "plugin://") || strings.HasPrefix(src, "workbench-asset://") || strings.HasPrefix(src, "http://") || strings.HasPrefix(src, "https://") || strings.HasPrefix(src, "data:") {
				continue
			}
			if ValidateRelPath(src) != nil {
				continue
			}
			clean := strings.TrimPrefix(path.Clean(src), "/")
			layer["src"] = "plugin://" + pluginID + "/" + clean
		}
	}
	if layers, ok := bg["layers"].([]any); ok {
		rewrite(layers)
	}
	if scoped, ok := bg["scoped"].([]any); ok {
		for _, item := range scoped {
			sc, ok := item.(map[string]any)
			if !ok {
				continue
			}
			if layers, ok := sc["layers"].([]any); ok {
				rewrite(layers)
			}
		}
	}
	out, err := json.Marshal(bg)
	if err != nil {
		return string(raw)
	}
	return string(out)
}

func rewriteThemePluginMedia(pluginID, dir string, raw []byte) string {
	var th map[string]any
	if err := json.Unmarshal(raw, &th); err != nil {
		return string(raw)
	}
	bg, ok := th["background"].(map[string]any)
	if !ok {
		return string(raw)
	}
	img, _ := bg["image"].(string)
	img = strings.TrimSpace(img)
	if img == "" || strings.HasPrefix(img, "plugin://") || strings.HasPrefix(img, "chat-asset://") || strings.HasPrefix(img, "http://") || strings.HasPrefix(img, "https://") || strings.HasPrefix(img, "data:") {
		return string(raw)
	}
	clean, ok := resolveSafeFileCleanEntry(dir, img)
	if !ok {
		return string(raw)
	}
	bg["image"] = "plugin://" + pluginID + "/" + clean
	out, err := json.Marshal(th)
	if err != nil {
		return string(raw)
	}
	return string(out)
}

func resolvePluginPreviewURL(pluginID, dir string) string {
	for _, cand := range []string{"preview.webp", "preview.png", "preview.svg"} {
		if clean, ok := resolveSafeFileCleanEntry(dir, cand); ok {
			return "plugin://" + pluginID + "/" + clean
		}
	}
	return ""
}

// ActiveThemeAssets returns theme JSON contributed by enabled plugins.
func (s *Service) ActiveThemeAssets() []PluginThemeAsset {
	snaps := s.snapshotEnabledContrib(func(m Manifest) bool { return len(m.Contributes.Themes) > 0 })
	var out []PluginThemeAsset
	for _, sn := range snaps {
		previewURL := resolvePluginPreviewURL(sn.id, sn.dir)
		for _, rel := range sn.manifest.Contributes.Themes {
			_, data, ok := resolveSafeAssetFile(sn.dir, rel)
			if !ok {
				continue
			}
			out = append(out, PluginThemeAsset{
				PluginID:   sn.id,
				Entry:      rel,
				RawJSON:    rewriteThemePluginMedia(sn.id, sn.dir, data),
				PreviewURL: previewURL,
			})
		}
	}
	return out
}

// ActiveBackgroundAssets returns background definitions contributed by enabled plugins.
func (s *Service) ActiveBackgroundAssets() []PluginBackgroundAsset {
	snaps := s.snapshotEnabledContrib(func(m Manifest) bool { return len(m.Contributes.Backgrounds) > 0 })
	var out []PluginBackgroundAsset
	for _, sn := range snaps {
		for _, rel := range sn.manifest.Contributes.Backgrounds {
			_, data, ok := resolveSafeAssetFile(sn.dir, rel)
			if !ok {
				continue
			}
			out = append(out, PluginBackgroundAsset{
				PluginID: sn.id,
				Entry:    rel,
				RawJSON:  rewriteBackgroundPluginMedia(sn.id, data),
			})
		}
	}
	return out
}

// ActiveLayoutAssets returns layout presets contributed by enabled plugins.
func (s *Service) ActiveLayoutAssets() []PluginLayoutAsset {
	snaps := s.snapshotEnabledContrib(func(m Manifest) bool { return len(m.Contributes.Layouts) > 0 })
	var out []PluginLayoutAsset
	for _, sn := range snaps {
		for _, rel := range sn.manifest.Contributes.Layouts {
			_, data, ok := resolveSafeAssetFile(sn.dir, rel)
			if !ok {
				continue
			}
			out = append(out, PluginLayoutAsset{PluginID: sn.id, Entry: rel, RawJSON: string(data)})
		}
	}
	return out
}

// ActiveSkillAssets returns skill directories contributed by enabled plugins.
func (s *Service) ActiveSkillAssets() []PluginSkillAsset {
	snaps := s.snapshotEnabledContrib(func(m Manifest) bool { return len(m.Contributes.Skills) > 0 })
	var out []PluginSkillAsset
	for _, sn := range snaps {
		for _, rel := range sn.manifest.Contributes.Skills {
			realTarget, ok := resolveSafeAssetDir(sn.dir, rel)
			if !ok {
				continue
			}
			if _, err := os.Stat(filepath.Join(realTarget, "SKILL.md")); err != nil {
				continue
			}
			out = append(out, PluginSkillAsset{
				PluginID:        sn.id,
				Entry:           rel,
				AbsPath:         realTarget,
				Name:            filepath.Base(realTarget),
				RuntimeRevision: sn.runtimeRevision,
			})
		}
	}
	return out
}

// ActiveMcpAssets returns MCP server JSON contributed by enabled plugins.
func (s *Service) ActiveMcpAssets() []PluginMcpAsset {
	snaps := s.snapshotEnabledContrib(func(m Manifest) bool { return len(m.Contributes.McpServers) > 0 })
	var out []PluginMcpAsset
	for _, sn := range snaps {
		for _, rel := range sn.manifest.Contributes.McpServers {
			target, data, ok := resolveSafeAssetFile(sn.dir, rel)
			if !ok {
				continue
			}
			out = append(out, PluginMcpAsset{PluginID: sn.id, Entry: rel, RawJSON: string(data), Dir: filepath.Dir(target)})
		}
	}
	return out
}

// ActiveCharacterAssets returns character-pack directories contributed by enabled plugins.
func (s *Service) ActiveCharacterAssets() []PluginCharacterAsset {
	snaps := s.snapshotEnabledContrib(func(m Manifest) bool { return len(m.Contributes.Characters) > 0 })
	var out []PluginCharacterAsset
	for _, sn := range snaps {
		previewURL := ""
		for _, cand := range []string{"preview.webp", "preview.png", "preview.svg"} {
			if clean, ok := resolveSafeFileCleanEntry(sn.dir, cand); ok {
				previewURL = "plugin://" + sn.id + "/" + clean
				break
			}
		}
		for _, rel := range sn.manifest.Contributes.Characters {
			realTarget, ok := resolveSafeAssetDir(sn.dir, rel)
			if !ok {
				continue
			}
			out = append(out, PluginCharacterAsset{
				PluginID:   sn.id,
				Entry:      rel,
				AbsPath:    realTarget,
				PreviewURL: previewURL,
				Version:    sn.manifest.Version,
				Author:     sn.manifest.Author,
			})
		}
	}
	return out
}

// ActiveBotAssets returns Bot blueprint files contributed by enabled plugins.
func (s *Service) ActiveBotAssets() []PluginBotAsset {
	snaps := s.snapshotEnabledContrib(func(m Manifest) bool { return len(m.Contributes.Bots) > 0 })
	var out []PluginBotAsset
	for _, sn := range snaps {
		for _, rel := range sn.manifest.Contributes.Bots {
			_, data, ok := resolveSafeAssetFile(sn.dir, rel)
			if !ok {
				continue
			}
			out = append(out, PluginBotAsset{PluginID: sn.id, Entry: rel, RawData: string(data)})
		}
	}
	return out
}

// ActiveConnectorAssets returns Connector preset JSON files contributed by enabled plugins.
func (s *Service) ActiveConnectorAssets() []PluginConnectorAsset {
	snaps := s.snapshotEnabledContrib(func(m Manifest) bool { return len(m.Contributes.Connectors) > 0 })
	var out []PluginConnectorAsset
	for _, sn := range snaps {
		for _, rel := range sn.manifest.Contributes.Connectors {
			_, data, ok := resolveSafeAssetFile(sn.dir, rel)
			if !ok {
				continue
			}
			out = append(out, PluginConnectorAsset{PluginID: sn.id, Entry: rel, RawJSON: string(data)})
		}
	}
	return out
}

// ActiveStudioAssets returns enabled Studio surfaces across enabled plugins.
func (s *Service) ActiveStudioAssets() []PluginStudioAsset {
	snaps := s.snapshotEnabledContrib(func(m Manifest) bool { return len(m.Contributes.Studios) > 0 })
	var out []PluginStudioAsset
	for _, sn := range snaps {
		out = append(out, resolveStudios(sn.id, sn.dir, sn.manifest.Contributes.Studios)...)
	}
	return out
}

// ActiveStudioTemplateAssets returns structured artifact/canvas templates contributed by enabled plugins.
func (s *Service) ActiveStudioTemplateAssets() []pluginport.PluginStudioTemplateAsset {
	snaps := s.snapshotEnabledContrib(func(m Manifest) bool { return len(m.Contributes.StudioTemplates) > 0 })
	var out []pluginport.PluginStudioTemplateAsset
	for _, sn := range snaps {
		for _, rel := range sn.manifest.Contributes.StudioTemplates {
			_, data, ok := resolveSafeAssetFile(sn.dir, rel)
			if !ok {
				continue
			}
			out = append(out, pluginport.PluginStudioTemplateAsset{
				PluginID: sn.id,
				Entry:    rel,
				RawJSON:  string(data),
			})
		}
	}
	return out
}

// ActiveCommandAssets returns slash command templates contributed by enabled plugins.
func (s *Service) ActiveCommandAssets() []pluginport.PluginCommandAsset {
	snaps := s.snapshotEnabledContrib(func(m Manifest) bool { return len(m.Contributes.Commands) > 0 })
	var out []pluginport.PluginCommandAsset
	for _, sn := range snaps {
		for _, c := range sn.manifest.Contributes.Commands {
			asset := pluginport.PluginCommandAsset{
				PluginID:     sn.id,
				ID:           strings.TrimSpace(c.ID),
				Title:        c.Title,
				Description:  c.Description,
				Category:     strings.TrimSpace(c.Category),
				ArgumentHint: strings.TrimSpace(c.ArgumentHint),
				Entry:        strings.TrimSpace(c.Entry),
				Body:         c.Prompt,
			}
			if asset.Entry != "" {
				if absPath, data, ok := resolveSafeAssetFile(sn.dir, asset.Entry); ok {
					asset.AbsPath = absPath
					asset.Body = string(data)
				} else {
					continue
				}
			}
			out = append(out, asset)
		}
	}
	return out
}

// ActiveWorkflowAssets returns declarative workflow.yaml / JSON files contributed by enabled plugins.
func (s *Service) ActiveWorkflowAssets() []PluginBotAsset {
	snaps := s.snapshotEnabledContrib(func(m Manifest) bool { return len(m.Contributes.Workflows) > 0 })
	var out []PluginBotAsset
	for _, sn := range snaps {
		for _, rel := range sn.manifest.Contributes.Workflows {
			_, data, ok := resolveSafeAssetFile(sn.dir, rel)
			if !ok {
				continue
			}
			out = append(out, PluginBotAsset{PluginID: sn.id, Entry: rel, RawData: string(data)})
		}
	}
	return out
}

// ActiveProviderAssets returns declarative model-provider JSON manifests contributed by enabled plugins.
func (s *Service) ActiveProviderAssets() []pluginport.PluginProviderAsset {
	snaps := s.snapshotEnabledContrib(func(m Manifest) bool { return len(m.Contributes.Providers) > 0 })
	var out []pluginport.PluginProviderAsset
	for _, sn := range snaps {
		for _, rel := range sn.manifest.Contributes.Providers {
			target, data, ok := resolveSafeAssetFile(sn.dir, rel)
			if !ok {
				continue
			}
			iconSVG := ""
			var meta struct {
				Icon *struct {
					File string `json:"file"`
				} `json:"icon"`
			}
			if json.Unmarshal(data, &meta) == nil && meta.Icon != nil && strings.TrimSpace(meta.Icon.File) != "" {
				if _, ib, okIcon := resolveSafeAssetFile(filepath.Dir(target), meta.Icon.File); okIcon {
					iconSVG = string(ib)
				}
			}
			out = append(out, pluginport.PluginProviderAsset{
				PluginID: sn.id,
				Entry:    rel,
				RawJSON:  string(data),
				IconSVG:  iconSVG,
			})
		}
	}
	return out
}

// ActiveToolAssets returns sandboxed tool contributions from enabled plugins that have granted permissions.
func (s *Service) ActiveToolAssets() []pluginport.PluginToolAsset {
	s.mu.Lock()
	if s.IsSafeMode() {
		s.mu.Unlock()
		return nil
	}
	type toolSnap struct {
		id       string
		dir      string
		manifest Manifest
		settings map[string]any
		granted  []string
	}
	ids := make([]string, 0, len(s.plugins))
	for id, p := range s.plugins {
		if p.Enabled && p.Error == "" && len(p.Manifest.Contributes.Tools) > 0 {
			ids = append(ids, id)
		}
	}
	sort.Strings(ids)
	snaps := make([]toolSnap, 0, len(ids))
	for _, id := range ids {
		p := s.plugins[id]
		entry, ok := s.entries[id]
		if !ok {
			continue
		}
		snaps = append(snaps, toolSnap{
			id:       id,
			dir:      s.dirForEntry(entry),
			manifest: p.Manifest,
			settings: cloneSettings(p.Settings),
			granted:  pluginport.EffectivePermissions(p),
		})
	}
	s.mu.Unlock()

	var out []pluginport.PluginToolAsset
	for _, sn := range snaps {
		for _, t := range sn.manifest.Contributes.Tools {
			absPath, data, ok := resolveSafeAssetFile(sn.dir, t.Entry)
			if !ok {
				continue
			}
			asset := pluginport.PluginToolAsset{
				PluginID:           sn.id,
				Name:               strings.TrimSpace(t.Name),
				Description:        strings.TrimSpace(t.Description),
				Runtime:            strings.TrimSpace(t.Runtime),
				Entry:              t.Entry,
				AbsPath:            absPath,
				ReadOnly:           t.ReadOnly,
				InputSchema:        t.InputSchema,
				Settings:           sn.settings,
				GrantedPermissions: append([]string(nil), sn.granted...),
			}
			if asset.Runtime == "declarative-http" {
				asset.RawJSON = string(data)
			}
			out = append(out, asset)
		}
	}
	return out
}
