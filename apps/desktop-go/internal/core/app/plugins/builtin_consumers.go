package plugins

import (
	"context"
	"encoding/json"
	"log"
	"os"
	"path/filepath"
	"strings"

	"github.com/Cookieboty/nomi-ai/apps/desktop-go/internal/core/foundation/pluginport"
	"github.com/Cookieboty/nomi-ai/apps/desktop-go/internal/core/foundation/utils"
)

// BuildPluginMap indexes installed plugins by ID for consumer lookups.
func BuildPluginMap(list []InstalledPlugin) map[string]InstalledPlugin {
	return pluginport.BuildPluginMap(list)
}

// HasDeclaredPermission reports whether perm appears in the plugin's declared manifest permissions.
func HasDeclaredPermission(p InstalledPlugin, perm string) bool {
	for _, declared := range p.Manifest.Permissions {
		if declared == perm {
			return true
		}
	}
	return false
}

// NewSkillsConsumer returns a ContributionConsumer that syncs enabled plugin skill directories
// into userData/skills/plugin.* without touching user-owned skills.
func NewSkillsConsumer(s *Service) ContributionConsumer {
	return ContributionConsumerFunc{
		KindName: "skills",
		Fn: func(_ context.Context, _ []InstalledPlugin, _ *PluginScope) error {
			if s == nil {
				return nil
			}
			syncPluginSkills(s)
			return nil
		},
	}
}

// NewCharacterRegistryConsumer returns a ContributionConsumer that records enabled plugin
// character packs in userData/character-pack-plugins/registry.json for discovery without
// overriding or auto-switching the active character pack (A1).
func NewCharacterRegistryConsumer(s *Service) ContributionConsumer {
	return ContributionConsumerFunc{
		KindName: "characters",
		Fn: func(_ context.Context, _ []InstalledPlugin, _ *PluginScope) error {
			if s == nil {
				return nil
			}
			syncPluginCharacterRegistry(s)
			return nil
		},
	}
}

func pluginSkillLinkName(pluginID, name string) string {
	safePlugin := strings.Map(func(r rune) rune {
		switch {
		case r >= 'a' && r <= 'z', r >= '0' && r <= '9', r == '.', r == '-', r == '_':
			return r
		default:
			return '-'
		}
	}, strings.ToLower(pluginID))
	safeName := strings.Map(func(r rune) rune {
		switch {
		case r >= 'a' && r <= 'z', r >= '0' && r <= '9', r == '-', r == '_':
			return r
		default:
			return '-'
		}
	}, strings.ToLower(name))
	return "plugin." + safePlugin + "." + safeName
}

func syncPluginSkills(s *Service) {
	skillsRoot := filepath.Join(filepath.Dir(s.RootDir()), "skills")
	if err := os.MkdirAll(skillsRoot, 0o700); err != nil {
		log.Printf("[plugin-sync] mkdir skillsRoot %s: %v", skillsRoot, err)
		return
	}

	type skillTarget struct {
		absPath string
		marker  string
	}
	wanted := map[string]skillTarget{}
	for _, asset := range s.ActiveSkillAssets() {
		link := pluginSkillLinkName(asset.PluginID, asset.Name)
		wanted[link] = skillTarget{
			absPath: asset.AbsPath,
			marker:  asset.AbsPath + "\n" + asset.RuntimeRevision,
		}
	}

	entries, _ := os.ReadDir(skillsRoot)
	for _, ent := range entries {
		name := ent.Name()
		if !strings.HasPrefix(name, "plugin.") {
			continue
		}
		if _, ok := wanted[name]; ok {
			continue
		}
		removePluginSkillEntry(filepath.Join(skillsRoot, name))
	}
	for name, target := range wanted {
		linkPath := filepath.Join(skillsRoot, name)
		if info, err := os.Lstat(linkPath); err == nil {
			if info.Mode()&os.ModeSymlink != 0 {
				if cur, err := os.Readlink(linkPath); err == nil && cur == target.absPath {
					continue
				}
			} else if marker, err := os.ReadFile(filepath.Join(linkPath, ".plugin-sync-source")); err == nil && string(marker) == target.marker {
				continue
			}
			removePluginSkillEntry(linkPath)
		}
		if err := os.Symlink(target.absPath, linkPath); err != nil {
			if copyErr := copyDirNoSymlinks(target.absPath, linkPath); copyErr == nil {
				if err := utils.WritePrivateFileAtomic(filepath.Join(linkPath, ".plugin-sync-source"), []byte(target.marker)); err != nil {
					log.Printf("[plugin-sync] write skill marker %s: %v", linkPath, err)
				}
			}
		}
	}
}

func removePluginSkillEntry(p string) {
	info, err := os.Lstat(p)
	if err != nil {
		return
	}
	if info.Mode()&os.ModeSymlink != 0 {
		_ = os.Remove(p)
		return
	}
	_ = os.RemoveAll(p)
}

func copyDirNoSymlinks(src, dst string) error {
	if err := os.MkdirAll(dst, 0o700); err != nil {
		return err
	}
	entries, err := os.ReadDir(src)
	if err != nil {
		return err
	}
	for _, ent := range entries {
		if ent.Type()&os.ModeSymlink != 0 {
			continue
		}
		s := filepath.Join(src, ent.Name())
		d := filepath.Join(dst, ent.Name())
		if ent.IsDir() {
			if err := copyDirNoSymlinks(s, d); err != nil {
				return err
			}
			continue
		}
		data, err := os.ReadFile(s)
		if err != nil {
			return err
		}
		if err := utils.WritePrivateFileAtomic(d, data); err != nil {
			return err
		}
	}
	return nil
}

func syncPluginCharacterRegistry(s *Service) {
	dir := filepath.Join(filepath.Dir(s.RootDir()), "character-pack-plugins")
	type entry struct {
		PluginID string `json:"pluginId"`
		Entry    string `json:"entry"`
		AbsPath  string `json:"absPath"`
	}
	list := make([]entry, 0)
	for _, a := range s.ActiveCharacterAssets() {
		list = append(list, entry{PluginID: a.PluginID, Entry: a.Entry, AbsPath: a.AbsPath})
	}
	raw, err := json.MarshalIndent(map[string]any{"characters": list}, "", "  ")
	if err != nil {
		log.Printf("[plugin-sync] marshal character registry.json: %v", err)
		return
	}
	if err := utils.WritePrivateFileAtomic(filepath.Join(dir, "registry.json"), raw); err != nil {
		log.Printf("[plugin-sync] write character registry.json: %v", err)
	}
}
