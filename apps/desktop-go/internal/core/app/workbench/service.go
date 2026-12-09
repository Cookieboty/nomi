package workbench

import (
	"crypto/rand"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"sort"
	"strings"
	"sync"

	"github.com/Cookieboty/nomi-ai/apps/desktop-go/internal/core/foundation/assetproto"
	"github.com/Cookieboty/nomi-ai/apps/desktop-go/internal/core/foundation/utils"
)

var (
	ErrUnsupportedMedia = errors.New("unsupported workbench media file")
	ErrMediaTooLarge    = errors.New("workbench media file too large")
)

type mediaRule struct {
	kind     string
	maxBytes int64
}

var mediaRules = map[string]mediaRule{
	".png":   {kind: "image", maxBytes: MaxImageBytes},
	".jpg":   {kind: "image", maxBytes: MaxImageBytes},
	".jpeg":  {kind: "image", maxBytes: MaxImageBytes},
	".webp":  {kind: "image", maxBytes: MaxImageBytes},
	".gif":   {kind: "image", maxBytes: MaxImageBytes},
	".avif":  {kind: "image", maxBytes: MaxImageBytes},
	".svg":   {kind: "image", maxBytes: MaxImageBytes},
	".mp4":   {kind: "video", maxBytes: MaxVideoBytes},
	".webm":  {kind: "video", maxBytes: MaxVideoBytes},
	".woff":  {kind: "font", maxBytes: MaxFontBytes},
	".woff2": {kind: "font", maxBytes: MaxFontBytes},
	".ttf":   {kind: "font", maxBytes: MaxFontBytes},
	".otf":   {kind: "font", maxBytes: MaxFontBytes},
}

// Service 管理工作台自由定制状态（SafeMode / CSS Snippets / 动态背景 / 布局预设与媒体库）。
type Service struct {
	mu                     sync.Mutex
	file                   string
	mediaDir               string
	state                  State
	emit                   func(State)
	pluginLayouts          []LayoutPreset
	pluginBackground       *BackgroundState
	pluginBackgroundSource string
}

func New(userData string, emit func(State)) *Service {
	s := &Service{
		file:     filepath.Join(userData, "workbench.json"),
		mediaDir: filepath.Join(userData, "workbench", "media"),
		state:    DefaultState(),
		emit:     emit,
	}
	if raw, err := os.ReadFile(s.file); err == nil {
		var saved State
		if json.Unmarshal(raw, &saved) == nil {
			s.state = sanitizeState(saved)
		}
	}
	if os.Getenv("NOMI_SAFE_MODE") == "1" {
		s.state.SafeMode = true
	}
	return s
}

func (s *Service) MediaDir() string { return s.mediaDir }

func (s *Service) Get() State {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.effectiveLocked()
}

func cloneBackground(bg BackgroundState) BackgroundState {
	out := BackgroundState{
		Enabled: bg.Enabled,
		Layers:  append([]BackgroundLayer{}, bg.Layers...),
		Scoped:  make([]ScopedBackground, len(bg.Scoped)),
	}
	for i, sc := range bg.Scoped {
		scCopy := sc
		scCopy.Layers = append([]BackgroundLayer{}, sc.Layers...)
		out.Scoped[i] = scCopy
	}
	return out
}

func (s *Service) effectiveLocked() State {
	st := cloneState(s.state)
	if len(s.pluginLayouts) > 0 {
		seen := map[string]bool{}
		for _, p := range st.Layout.Presets {
			seen[p.ID] = true
		}
		for _, p := range s.pluginLayouts {
			if p.ID == "" || seen[p.ID] {
				continue
			}
			seen[p.ID] = true
			st.Layout.Presets = append(st.Layout.Presets, p)
		}
	}
	activeOK := false
	for _, p := range st.Layout.Presets {
		if p.ID == st.Layout.ActivePresetID {
			activeOK = true
			break
		}
	}
	if !activeOK && len(st.Layout.Presets) > 0 {
		st.Layout.ActivePresetID = st.Layout.Presets[0].ID
	}
	if s.pluginBackground != nil {
		st.Background = cloneBackground(*s.pluginBackground)
	}
	return st
}

// SetPluginWorkbench applies layout presets and optional background overlay from enabled plugins.
// Plugin layout IDs should be unique (e.g. plugin.<id>.<preset>). Background overlay takes effect
// immediately for Get()/UI; user SetBackground clears the overlay.
func (s *Service) SetPluginWorkbench(layouts []LayoutPreset, background *BackgroundState, backgroundSource string) State {
	s.mu.Lock()
	s.pluginLayouts = append([]LayoutPreset{}, layouts...)
	if background != nil {
		bg := sanitizeBackground(*background)
		s.pluginBackground = &bg
		s.pluginBackgroundSource = strings.TrimSpace(backgroundSource)
	} else {
		s.pluginBackground = nil
		s.pluginBackgroundSource = ""
	}
	// Layout activation is independent of whether the plugin also contributes a background.
	// If the user is still on the built-in default layout, switch to the first plugin layout.
	// If the active layout belonged to a plugin that is no longer enabled, fall back to default.
	if strings.HasPrefix(s.state.Layout.ActivePresetID, "plugin.") {
		still := false
		for _, p := range layouts {
			if p.ID == s.state.Layout.ActivePresetID {
				still = true
				break
			}
		}
		if !still {
			s.state.Layout.ActivePresetID = "default"
			_ = s.persistLocked()
		}
	}
	if len(layouts) > 0 && (s.state.Layout.ActivePresetID == "" || s.state.Layout.ActivePresetID == "default") {
		s.state.Layout.ActivePresetID = layouts[0].ID
		_ = s.persistLocked()
	}
	st := s.effectiveLocked()
	s.mu.Unlock()
	s.notify(st)
	return st
}

func (s *Service) persistLocked() error {
	data, err := json.MarshalIndent(s.state, "", "  ")
	if err != nil {
		return err
	}
	return utils.WritePrivateFileAtomic(s.file, data)
}

func (s *Service) commitLocked() (State, error) {
	s.state = sanitizeState(s.state)
	if err := s.persistLocked(); err != nil {
		return State{}, err
	}
	return s.effectiveLocked(), nil
}

func (s *Service) notify(st State) {
	if s.emit != nil {
		s.emit(st)
	}
}

func (s *Service) SetSafeMode(enabled bool) (State, error) {
	s.mu.Lock()
	s.state.SafeMode = enabled
	st, err := s.commitLocked()
	s.mu.Unlock()
	if err == nil {
		s.notify(st)
	}
	return st, err
}

func (s *Service) SaveCssSnippet(snip CssSnippet) (State, error) {
	s.mu.Lock()
	if strings.TrimSpace(snip.ID) == "" {
		snip.ID = randHex(6)
	}
	snip = sanitizeSnippet(snip)
	replaced := false
	for i, cur := range s.state.CssSnippets {
		if cur.ID == snip.ID {
			s.state.CssSnippets[i] = snip
			replaced = true
			break
		}
	}
	if !replaced {
		s.state.CssSnippets = append(s.state.CssSnippets, snip)
	}
	sort.SliceStable(s.state.CssSnippets, func(i, j int) bool {
		return s.state.CssSnippets[i].Priority < s.state.CssSnippets[j].Priority
	})
	st, err := s.commitLocked()
	s.mu.Unlock()
	if err == nil {
		s.notify(st)
	}
	return st, err
}

func (s *Service) DeleteCssSnippet(id string) (State, error) {
	s.mu.Lock()
	next := make([]CssSnippet, 0, len(s.state.CssSnippets))
	for _, cur := range s.state.CssSnippets {
		if cur.ID != id {
			next = append(next, cur)
		}
	}
	s.state.CssSnippets = next
	st, err := s.commitLocked()
	s.mu.Unlock()
	if err == nil {
		s.notify(st)
	}
	return st, err
}

func (s *Service) SetBackground(bg BackgroundState) (State, error) {
	s.mu.Lock()
	s.state.Background = sanitizeBackground(bg)
	// User explicitly set background — drop plugin overlay so the edit sticks.
	s.pluginBackground = nil
	s.pluginBackgroundSource = ""
	st, err := s.commitLocked()
	if err == nil {
		st = s.effectiveLocked()
	}
	s.mu.Unlock()
	if err == nil {
		s.notify(st)
	}
	return st, err
}

func (s *Service) SetLayout(layout LayoutState) (State, error) {
	s.mu.Lock()
	s.state.Layout = layout
	st, err := s.commitLocked()
	s.mu.Unlock()
	if err == nil {
		s.notify(st)
	}
	return st, err
}

func (s *Service) SaveLayoutPreset(preset LayoutPreset) (State, error) {
	s.mu.Lock()
	if strings.TrimSpace(preset.ID) == "" {
		preset.ID = randHex(6)
	}
	preset = sanitizePreset(preset)
	replaced := false
	for i, cur := range s.state.Layout.Presets {
		if cur.ID == preset.ID {
			s.state.Layout.Presets[i] = preset
			replaced = true
			break
		}
	}
	if !replaced {
		s.state.Layout.Presets = append(s.state.Layout.Presets, preset)
	}
	s.state.Layout.ActivePresetID = preset.ID
	st, err := s.commitLocked()
	s.mu.Unlock()
	if err == nil {
		s.notify(st)
	}
	return st, err
}

func (s *Service) DeleteLayoutPreset(id string) (State, error) {
	s.mu.Lock()
	if id == "default" {
		st := cloneState(s.state)
		s.mu.Unlock()
		return st, nil
	}
	next := make([]LayoutPreset, 0, len(s.state.Layout.Presets))
	for _, cur := range s.state.Layout.Presets {
		if cur.ID != id {
			next = append(next, cur)
		}
	}
	if len(next) == 0 {
		next = DefaultPresets()
	}
	s.state.Layout.Presets = next
	if s.state.Layout.ActivePresetID == id {
		s.state.Layout.ActivePresetID = next[0].ID
	}
	st, err := s.commitLocked()
	s.mu.Unlock()
	if err == nil {
		s.notify(st)
	}
	return st, err
}

func (s *Service) Reset() (State, error) {
	s.mu.Lock()
	s.state = DefaultState()
	st, err := s.commitLocked()
	s.mu.Unlock()
	if err == nil {
		s.notify(st)
	}
	return st, err
}

func (s *Service) ImportMediaFile(srcPath string) (MediaAsset, error) {
	ext := strings.ToLower(filepath.Ext(srcPath))
	rule, ok := mediaRules[ext]
	if !ok {
		return MediaAsset{}, fmt.Errorf("%w: %s", ErrUnsupportedMedia, ext)
	}
	info, err := os.Stat(srcPath)
	if err != nil {
		return MediaAsset{}, err
	}
	if info.IsDir() {
		return MediaAsset{}, ErrUnsupportedMedia
	}
	if info.Size() > rule.maxBytes {
		return MediaAsset{}, fmt.Errorf("%w: max %d bytes", ErrMediaTooLarge, rule.maxBytes)
	}
	if err := os.MkdirAll(s.mediaDir, 0o700); err != nil {
		return MediaAsset{}, err
	}
	dstName := randHex(8) + ext
	dstPath := filepath.Join(s.mediaDir, dstName)
	in, err := os.Open(srcPath)
	if err != nil {
		return MediaAsset{}, err
	}
	defer in.Close()
	out, err := os.OpenFile(dstPath, os.O_CREATE|os.O_WRONLY|os.O_TRUNC, 0o600)
	if err != nil {
		return MediaAsset{}, err
	}
	n, copyErr := io.Copy(out, io.LimitReader(in, rule.maxBytes+1))
	closeErr := out.Close()
	if copyErr != nil || closeErr != nil || n > rule.maxBytes {
		_ = os.Remove(dstPath)
		if n > rule.maxBytes {
			return MediaAsset{}, ErrMediaTooLarge
		}
		if copyErr != nil {
			return MediaAsset{}, copyErr
		}
		return MediaAsset{}, closeErr
	}
	return MediaAsset{
		URL:  MediaURLPrefix + dstName,
		Kind: rule.kind,
		Mime: assetproto.WorkbenchMimeFor(dstName),
		Name: filepath.Base(srcPath),
		Size: n,
	}, nil
}

// ResolveMediaURL 将 workbench-asset://media/<name> 解析为磁盘真实路径，供插件打包导出的内嵌媒体读取。
func (s *Service) ResolveMediaURL(rawURL string) string {
	return assetproto.ResolveWorkbenchAssetURL(s.mediaDir, rawURL)
}

func randHex(n int) string {
	b := make([]byte, n)
	if _, err := rand.Read(b); err != nil {
		return fmt.Sprintf("%d", os.Getpid())
	}
	return hex.EncodeToString(b)
}

func cloneState(st State) State {
	out := st
	out.CssSnippets = append([]CssSnippet{}, st.CssSnippets...)
	out.Background.Layers = append([]BackgroundLayer{}, st.Background.Layers...)
	out.Background.Scoped = make([]ScopedBackground, len(st.Background.Scoped))
	for i, sc := range st.Background.Scoped {
		scCopy := sc
		scCopy.Layers = append([]BackgroundLayer{}, sc.Layers...)
		out.Background.Scoped[i] = scCopy
	}
	out.Layout.Presets = append([]LayoutPreset{}, st.Layout.Presets...)
	return out
}
