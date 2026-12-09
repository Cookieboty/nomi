package workbench

import (
	"math"
	"strings"
)

const (
	MaxCssCodeBytes    = 512 << 10
	MaxShaderCodeBytes = 128 << 10
	MaxHtmlCodeBytes   = 512 << 10
	MaxImageBytes      = 25 << 20
	MaxVideoBytes      = 150 << 20
	MaxFontBytes       = 15 << 20
	MediaURLPrefix     = "workbench-asset://media/"
)

type CssSnippet struct {
	ID       string `json:"id"`
	Name     string `json:"name"`
	Enabled  bool   `json:"enabled"`
	Code     string `json:"code"`
	Scope    string `json:"scope"`
	Priority int    `json:"priority"`
}

type BackgroundLayer struct {
	ID           string  `json:"id"`
	Name         string  `json:"name"`
	Kind         string  `json:"kind"`
	Enabled      bool    `json:"enabled"`
	Src          string  `json:"src,omitempty"`
	ShaderPreset string  `json:"shaderPreset,omitempty"`
	ShaderCode   string  `json:"shaderCode,omitempty"`
	HtmlCode     string  `json:"htmlCode,omitempty"`
	Gradient     string  `json:"gradient,omitempty"`
	Opacity      float64 `json:"opacity"`
	Blur         float64 `json:"blur"`
	BlendMode    string  `json:"blendMode,omitempty"`
	Speed        float64 `json:"speed"`
	Interactive  bool    `json:"interactive"`
	PlaybackRate float64 `json:"playbackRate"`
}

type ScopedBackground struct {
	ID       string            `json:"id"`
	Scope    string            `json:"scope"`
	TargetID string            `json:"targetId"`
	Layers   []BackgroundLayer `json:"layers"`
}

type BackgroundState struct {
	Enabled bool               `json:"enabled"`
	Layers  []BackgroundLayer  `json:"layers"`
	Scoped  []ScopedBackground `json:"scoped"`
}

type LayoutPreset struct {
	ID                string  `json:"id"`
	Name              string  `json:"name"`
	MessageStyle      string  `json:"messageStyle"`
	Density           string  `json:"density"`
	GlassBlur         float64 `json:"glassBlur"`
	SurfaceOpacity    float64 `json:"surfaceOpacity"`
	RadiusScale       float64 `json:"radiusScale"`
	FontFamily        string  `json:"fontFamily,omitempty"`
	MonoFontFamily    string  `json:"monoFontFamily,omitempty"`
	HideTitlebar      bool    `json:"hideTitlebar"`
	HideSidebar       bool    `json:"hideSidebar"`
	HideRail          bool    `json:"hideRail"`
	HideSideWorkspace bool    `json:"hideSideWorkspace"`
	SidebarPosition   string  `json:"sidebarPosition"`
	ComposerPosition  string  `json:"composerPosition"`
	MaxContentWidth   int     `json:"maxContentWidth"`
}

type LayoutState struct {
	ActivePresetID string         `json:"activePresetId"`
	Presets        []LayoutPreset `json:"presets"`
}

type State struct {
	SafeMode    bool            `json:"safeMode"`
	CssSnippets []CssSnippet    `json:"cssSnippets"`
	Background  BackgroundState `json:"background"`
	Layout      LayoutState     `json:"layout"`
}

type MediaAsset struct {
	URL  string `json:"url"`
	Kind string `json:"kind"`
	Mime string `json:"mime"`
	Name string `json:"name"`
	Size int64  `json:"size"`
}

func DefaultPresets() []LayoutPreset {
	return []LayoutPreset{
		{
			ID:               "default",
			Name:             "Standard Workbench",
			MessageStyle:     "default",
			Density:          "comfortable",
			GlassBlur:        0,
			SurfaceOpacity:   1,
			RadiusScale:      1,
			SidebarPosition:  "left",
			ComposerPosition: "bottom",
			MaxContentWidth:  0,
		},
		{
			ID:                "focus",
			Name:              "Focus Writing",
			MessageStyle:      "document",
			Density:           "spacious",
			GlassBlur:         8,
			SurfaceOpacity:    0.92,
			RadiusScale:       1.2,
			HideSidebar:       true,
			HideSideWorkspace: true,
			SidebarPosition:   "left",
			ComposerPosition:  "floating",
			MaxContentWidth:   860,
		},
		{
			ID:               "command-deck",
			Name:             "Command Deck",
			MessageStyle:     "card",
			Density:          "compact",
			GlassBlur:        14,
			SurfaceOpacity:   0.82,
			RadiusScale:      0.85,
			SidebarPosition:  "left",
			ComposerPosition: "bottom",
			MaxContentWidth:  0,
		},
	}
}

func DefaultState() State {
	return State{
		SafeMode:    false,
		CssSnippets: []CssSnippet{},
		Background: BackgroundState{
			Enabled: false,
			Layers:  []BackgroundLayer{},
			Scoped:  []ScopedBackground{},
		},
		Layout: LayoutState{
			ActivePresetID: "default",
			Presets:        DefaultPresets(),
		},
	}
}

func clampFloat(v, lo, hi, fallback float64) float64 {
	if math.IsNaN(v) || math.IsInf(v, 0) {
		return fallback
	}
	if v < lo {
		return lo
	}
	if v > hi {
		return hi
	}
	return v
}

func truncateBytes(s string, max int) string {
	if len(s) <= max {
		return s
	}
	return s[:max]
}

func sanitizeSnippet(in CssSnippet) CssSnippet {
	out := in
	out.ID = strings.TrimSpace(out.ID)
	out.Name = strings.TrimSpace(out.Name)
	if out.Name == "" {
		out.Name = "Untitled CSS"
	}
	switch out.Scope {
	case "global", "chat", "mascot":
	default:
		out.Scope = "chat"
	}
	out.Code = truncateBytes(out.Code, MaxCssCodeBytes)
	return out
}

func sanitizeLayer(in BackgroundLayer) BackgroundLayer {
	out := in
	out.ID = strings.TrimSpace(out.ID)
	out.Name = strings.TrimSpace(out.Name)
	switch out.Kind {
	case "image", "video", "shader", "html", "gradient":
	default:
		out.Kind = "image"
	}
	switch out.ShaderPreset {
	case "aurora", "cyber-grid", "rain", "particles", "custom", "":
	default:
		out.ShaderPreset = "aurora"
	}
	out.ShaderCode = truncateBytes(out.ShaderCode, MaxShaderCodeBytes)
	out.HtmlCode = truncateBytes(out.HtmlCode, MaxHtmlCodeBytes)
	out.Opacity = clampFloat(out.Opacity, 0, 1, 0.85)
	out.Blur = clampFloat(out.Blur, 0, 40, 0)
	out.Speed = clampFloat(out.Speed, 0, 4, 1)
	out.PlaybackRate = clampFloat(out.PlaybackRate, 0.1, 4, 1)
	if strings.TrimSpace(out.BlendMode) == "" {
		out.BlendMode = "normal"
	}
	return out
}

func sanitizePreset(in LayoutPreset) LayoutPreset {
	out := in
	out.ID = strings.TrimSpace(out.ID)
	out.Name = strings.TrimSpace(out.Name)
	if out.Name == "" {
		out.Name = out.ID
	}
	switch out.MessageStyle {
	case "default", "flat", "bubble", "card", "document", "terminal":
	default:
		out.MessageStyle = "default"
	}
	switch out.Density {
	case "compact", "comfortable", "spacious":
	default:
		out.Density = "comfortable"
	}
	out.GlassBlur = clampFloat(out.GlassBlur, 0, 40, 0)
	out.SurfaceOpacity = clampFloat(out.SurfaceOpacity, 0.15, 1, 1)
	out.RadiusScale = clampFloat(out.RadiusScale, 0, 2, 1)
	if out.SidebarPosition != "right" {
		out.SidebarPosition = "left"
	}
	if out.ComposerPosition != "floating" {
		out.ComposerPosition = "bottom"
	}
	if out.MaxContentWidth < 0 {
		out.MaxContentWidth = 0
	} else if out.MaxContentWidth > 3840 {
		out.MaxContentWidth = 3840
	}
	return out
}

func sanitizeBackground(in BackgroundState) BackgroundState {
	out := BackgroundState{
		Enabled: in.Enabled,
		Layers:  make([]BackgroundLayer, 0, len(in.Layers)),
		Scoped:  make([]ScopedBackground, 0, len(in.Scoped)),
	}
	for _, l := range in.Layers {
		if strings.TrimSpace(l.ID) == "" {
			continue
		}
		out.Layers = append(out.Layers, sanitizeLayer(l))
	}
	for _, sc := range in.Scoped {
		if strings.TrimSpace(sc.ID) == "" || strings.TrimSpace(sc.TargetID) == "" {
			continue
		}
		switch sc.Scope {
		case "project", "agent", "character":
		default:
			continue
		}
		layers := make([]BackgroundLayer, 0, len(sc.Layers))
		for _, l := range sc.Layers {
			if strings.TrimSpace(l.ID) == "" {
				continue
			}
			layers = append(layers, sanitizeLayer(l))
		}
		out.Scoped = append(out.Scoped, ScopedBackground{
			ID:       strings.TrimSpace(sc.ID),
			Scope:    sc.Scope,
			TargetID: strings.TrimSpace(sc.TargetID),
			Layers:   layers,
		})
	}
	return out
}

func sanitizeState(in State) State {
	out := DefaultState()
	out.SafeMode = in.SafeMode
	if len(in.CssSnippets) > 0 {
		out.CssSnippets = make([]CssSnippet, 0, len(in.CssSnippets))
		for _, sn := range in.CssSnippets {
			if strings.TrimSpace(sn.ID) == "" {
				continue
			}
			out.CssSnippets = append(out.CssSnippets, sanitizeSnippet(sn))
		}
	}
	out.Background = sanitizeBackground(in.Background)
	if len(in.Layout.Presets) > 0 {
		presets := make([]LayoutPreset, 0, len(in.Layout.Presets))
		seen := map[string]bool{}
		for _, p := range in.Layout.Presets {
			sp := sanitizePreset(p)
			if sp.ID == "" || seen[sp.ID] {
				continue
			}
			seen[sp.ID] = true
			presets = append(presets, sp)
		}
		if len(presets) > 0 {
			out.Layout.Presets = presets
		}
	}
	active := strings.TrimSpace(in.Layout.ActivePresetID)
	found := false
	for _, p := range out.Layout.Presets {
		if p.ID == active {
			found = true
			break
		}
	}
	if found {
		out.Layout.ActivePresetID = active
	} else {
		out.Layout.ActivePresetID = out.Layout.Presets[0].ID
	}
	return out
}
