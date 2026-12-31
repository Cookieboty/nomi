// Package settings：userData/settings.json（计划 的 mascot.renderer 等应用级开关）
package settings

import (
	"encoding/json"
	"errors"
	"io/fs"
	"os"
	"sync"

	"github.com/Cookieboty/nomi-ai/apps/desktop-go/internal/core/foundation/utils"
)

type MascotSettings struct {
	Renderer        string `json:"renderer"`                  // "svg" | "rive"
	ActiveCharacter string `json:"activeCharacter,omitempty"` // "<pluginId>:<characterId>"
}

type File struct {
	Mascot MascotSettings `json:"mascot"`
}

type Store struct {
	mu   sync.Mutex
	path string
	data File
	raw  map[string]any // 整个文件（写回时保留其他键）
}

func New(path string) *Store {
	s := &Store{path: path, data: File{Mascot: MascotSettings{Renderer: "svg"}}}
	_ = s.Load()
	return s
}

func (s *Store) Load() error {
	s.mu.Lock()
	defer s.mu.Unlock()
	raw, err := os.ReadFile(s.path)
	if err != nil {
		return nil
	}
	var f File
	if json.Unmarshal(raw, &f) != nil {
		return nil
	}
	var m map[string]any
	if json.Unmarshal(raw, &m) == nil {
		s.raw = m
	}
	if f.Mascot.Renderer != "svg" && f.Mascot.Renderer != "rive" {
		f.Mascot.Renderer = "svg"
	}
	s.data = f
	return nil
}

func (s *Store) Get() File {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.data
}

func (s *Store) SetMascotRenderer(r string) error {
	if r != "svg" && r != "rive" {
		r = "svg"
	}
	s.mu.Lock()
	s.data.Mascot.Renderer = r
	s.mu.Unlock()
	return s.save()
}

func (s *Store) SetActiveCharacter(uid string) error {
	s.mu.Lock()
	s.data.Mascot.ActiveCharacter = uid
	s.mu.Unlock()
	return s.save()
}

func (s *Store) save() error {
	unlock := utils.LockPath(s.path)
	defer unlock()
	s.mu.Lock()
	defer s.mu.Unlock()

	m := map[string]any{}
	if raw, err := os.ReadFile(s.path); err == nil {
		var disk map[string]any
		if json.Unmarshal(raw, &disk) == nil && disk != nil {
			m = disk
		}
	} else if errors.Is(err, fs.ErrNotExist) {
		for k, v := range s.raw {
			m[k] = v
		}
	} else {
		return err
	}
	mascot, _ := m["mascot"].(map[string]any)
	nm := map[string]any{}
	for k, v := range mascot {
		nm[k] = v
	}
	nm["renderer"] = s.data.Mascot.Renderer
	if s.data.Mascot.ActiveCharacter != "" {
		nm["activeCharacter"] = s.data.Mascot.ActiveCharacter
	} else {
		delete(nm, "activeCharacter")
	}
	m["mascot"] = nm
	b, err := json.MarshalIndent(m, "", "  ")
	if err != nil {
		return err
	}
	if err := utils.WritePrivateFileAtomic(s.path, append(b, '\n')); err != nil {
		return err
	}
	s.raw = m
	return nil
}
