package studio

import (
	"encoding/json"
	"sort"
	"strings"

	"github.com/Cookieboty/nomi-ai/apps/desktop-go/internal/core/foundation/pluginport"
)

const maxStudioTemplateBytes = 256 << 10

// StudioTemplateItem defines a starter artboard/slide/item materialized when creating a doc from a template.
type StudioTemplateItem struct {
	ID          string  `json:"id,omitempty"`
	PageTitle   string  `json:"pageTitle,omitempty"`
	Title       string  `json:"title"`
	Group       string  `json:"group,omitempty"`
	Variant     string  `json:"variant,omitempty"`
	ContentType string  `json:"contentType"`
	Payload     string  `json:"payload"`
	W           float64 `json:"w,omitempty"`
	H           float64 `json:"h,omitempty"`
}

// StudioTemplate defines a user-facing structured artifact template (markdown / ui-canvas / slides-ppt / etc.)
// contributed either by the built-in Artifact Library or enabled .nomiplugin packages.
type StudioTemplate struct {
	ID           string               `json:"id"`
	PluginID     string               `json:"pluginId,omitempty"`
	Builtin      bool                 `json:"builtin,omitempty"`
	StudioType   string               `json:"studioType"`
	Category     string               `json:"category,omitempty"`
	Title        map[string]string    `json:"title"`
	Description  map[string]string    `json:"description,omitempty"`
	Guidance     string               `json:"guidance,omitempty"`
	StarterBody  string               `json:"starterBody,omitempty"`
	StarterItems []StudioTemplateItem `json:"starterItems,omitempty"`
}

func builtinStudioTemplates() []StudioTemplate {
	return []StudioTemplate{
		{
			ID:         "tech-design-rfc",
			Builtin:    true,
			StudioType: "markdown",
			Category:   "engineering",
			Title: map[string]string{
				"zh": "技术架构设计 (RFC)",
				"en": "Technical Design (RFC)",
			},
			Description: map[string]string{
				"zh": "包含目标与非目标、系统架构与数据流、接口契约、安全风险与验证计划。",
				"en": "Covers goals, non-goals, architecture, contracts, security risks, and rollout checks.",
			},
			Guidance: "Write a concrete, decision-complete engineering RFC covering Goals & Non-goals, Architecture & Data Flow, API/Data Contracts, Edge Cases & Security Risks, Rollout & Rollback, and Verification Plan. Use concise tables and Mermaid diagrams where helpful.",
			StarterBody: `# <Title>

## 1. Goals & Non-Goals
- **Goals**:
- **Non-Goals**:

## 2. Architecture & Data Flow
Describe components, ownership boundaries, and key state transitions.

## 3. Interfaces & Data Model
| Interface / Field | Type | Notes |
| --- | --- | --- |

## 4. Risks, Security & Edge Cases
- Failure modes & rollback path:
- Permission / privacy boundaries:

## 5. Verification Plan
- Unit / integration tests:
- Acceptance criteria:
`,
		},
		{
			ID:         "product-prd",
			Builtin:    true,
			StudioType: "markdown",
			Category:   "product",
			Title: map[string]string{
				"zh": "产品需求文档 (PRD)",
				"en": "Product Requirements (PRD)",
			},
			Description: map[string]string{
				"zh": "梳理用户痛点、核心场景、功能范围、交互状态矩阵与验收指标。",
				"en": "Defines user problem, core flows, scope, state matrix, error handling, and success metrics.",
			},
			Guidance: "Deliver a structured PRD with Background & Problem Statement, Target Users & Key Scenarios, In-Scope / Out-of-Scope, UX State Matrix (empty/loading/error/success), Exception & Fallback Rules, and Measurable Acceptance Criteria.",
			StarterBody: `# <Feature Name> PRD

## 1. Problem & Opportunity
- User pain point:
- Why now:

## 2. Core Scenarios
1. 

## 3. Scope
- **In Scope**:
- **Out of Scope**:

## 4. Interaction & State Matrix
| State | Trigger | UI Behavior | Fallback |
| --- | --- | --- | --- |
| Empty | | | |
| Loading | | | |
| Error | | | |
| Success | | | |

## 5. Metrics & Acceptance Criteria
- 
`,
		},
		{
			ID:         "incident-postmortem",
			Builtin:    true,
			StudioType: "markdown",
			Category:   "operations",
			Title: map[string]string{
				"zh": "线上故障复盘报告",
				"en": "Incident Postmortem",
			},
			Description: map[string]string{
				"zh": "记录故障摘要、影响面、关键时间线、5-Whys 根因分析与改进项。",
				"en": "Captures executive summary, impact, timeline, 5-Whys root cause, and action items.",
			},
			Guidance: "Write a blameless incident postmortem including Summary & Impact (duration, affected users/scope), Chronological Timeline (UTC/local), 5-Whys Root Cause Analysis, What Went Well / What Didn't, and Prioritized Action Items with owners and due dates.",
			StarterBody: `# Incident Postmortem: <Short Title>

## 1. Summary & Impact
- **Severity**:
- **Duration**:
- **Affected Scope**:

## 2. Timeline
| Time | Event |
| --- | --- |

## 3. Root Cause (5 Whys)
1. Why:
2. Why:
3. Why:

## 4. Action Items
| Priority | Action | Type (Mitigation / Prevention) | Owner |
| --- | --- | --- | --- |
`,
		},
		{
			ID:         "ui-comparison-board",
			Builtin:    true,
			StudioType: "ui-canvas",
			Category:   "design",
			Title: map[string]string{
				"zh": "多端多主题对比画板",
				"en": "Multi-Device Theme Board",
			},
			Description: map[string]string{
				"zh": "预设 Desktop / Mobile × Light / Dark 四格对比画框矩阵。",
				"en": "Starter Desktop/Mobile × Light/Dark matrix for side-by-side HTML UI mockups.",
			},
			Guidance: "Populate all four starter frames with self-contained responsive HTML/CSS mockups matching each device viewport and light/dark polarity. Keep layout geometry consistent across variants and call studio_arrange_layout(mode='matrix') after updates.",
			StarterItems: []StudioTemplateItem{
				{
					ID:          "desktop-light",
					PageTitle:   "Comparison",
					Title:       "Desktop · Light",
					Group:       "Desktop",
					Variant:     "Light",
					ContentType: "html",
					W:           1280,
					H:           800,
					Payload:     `<div style="font-family:system-ui;background:#faf9f6;color:#211d19;padding:32px;min-height:100vh"><h2>Desktop Light</h2><p>Replace with high-fidelity mockup.</p></div>`,
				},
				{
					ID:          "desktop-dark",
					PageTitle:   "Comparison",
					Title:       "Desktop · Dark",
					Group:       "Desktop",
					Variant:     "Dark",
					ContentType: "html",
					W:           1280,
					H:           800,
					Payload:     `<div style="font-family:system-ui;background:#141414;color:#f2f2f2;padding:32px;min-height:100vh"><h2>Desktop Dark</h2><p>Replace with high-fidelity mockup.</p></div>`,
				},
				{
					ID:          "mobile-light",
					PageTitle:   "Comparison",
					Title:       "Mobile · Light",
					Group:       "Mobile",
					Variant:     "Light",
					ContentType: "html",
					W:           390,
					H:           844,
					Payload:     `<div style="font-family:system-ui;background:#faf9f6;color:#211d19;padding:24px;min-height:100vh"><h3>Mobile Light</h3><p>Replace with mobile mockup.</p></div>`,
				},
				{
					ID:          "mobile-dark",
					PageTitle:   "Comparison",
					Title:       "Mobile · Dark",
					Group:       "Mobile",
					Variant:     "Dark",
					ContentType: "html",
					W:           390,
					H:           844,
					Payload:     `<div style="font-family:system-ui;background:#141414;color:#f2f2f2;padding:24px;min-height:100vh"><h3>Mobile Dark</h3><p>Replace with mobile mockup.</p></div>`,
				},
			},
		},
	}
}

func hasNonEmptyLocale(m map[string]string) bool {
	for _, v := range m {
		if strings.TrimSpace(v) != "" {
			return true
		}
	}
	return false
}

// ParsePluginStudioTemplates decodes and validates JSON template assets from enabled plugins.
// Each file may contain either a single StudioTemplate object or an array of StudioTemplate objects.
func ParsePluginStudioTemplates(assets []pluginport.PluginStudioTemplateAsset) []StudioTemplate {
	var out []StudioTemplate
	for _, asset := range assets {
		if len(asset.RawJSON) == 0 || len(asset.RawJSON) > maxStudioTemplateBytes {
			continue
		}
		trimmed := strings.TrimSpace(asset.RawJSON)
		var list []StudioTemplate
		if strings.HasPrefix(trimmed, "[") {
			if json.Unmarshal([]byte(trimmed), &list) != nil {
				continue
			}
		} else {
			var single StudioTemplate
			if json.Unmarshal([]byte(trimmed), &single) != nil {
				continue
			}
			list = []StudioTemplate{single}
		}
		for _, tpl := range list {
			rawID := strings.TrimSpace(tpl.ID)
			studioType := strings.TrimSpace(tpl.StudioType)
			if !IsValidID(rawID) || !IsValidID(studioType) || !hasNonEmptyLocale(tpl.Title) {
				continue
			}
			tpl.ID = "plugin:" + asset.PluginID + ":" + rawID
			tpl.PluginID = asset.PluginID
			tpl.Builtin = false
			tpl.StudioType = studioType
			if tpl.Category == "" {
				tpl.Category = "custom"
			}
			out = append(out, tpl)
		}
	}
	return out
}

// SetPluginTemplates replaces active plugin-contributed artifact templates.
func (s *Service) SetPluginTemplates(templates []StudioTemplate) {
	s.mu.Lock()
	s.pluginTemplates = append([]StudioTemplate(nil), templates...)
	s.mu.Unlock()
}

// ListTemplates returns available built-in and plugin-contributed Studio templates.
// When studioType is non-empty, only templates matching that studioType are returned.
func (s *Service) ListTemplates(studioType string) []StudioTemplate {
	filter := strings.TrimSpace(studioType)
	libOn, _ := s.libraryState()
	enabledEditors := map[string]bool{}
	for _, ed := range s.ListPluginStudios() {
		enabledEditors[ed.StudioType] = true
	}

	s.mu.RLock()
	plugTpls := append([]StudioTemplate(nil), s.pluginTemplates...)
	s.mu.RUnlock()

	all := make([]StudioTemplate, 0, len(plugTpls)+4)
	if libOn || filter != "" {
		all = append(all, builtinStudioTemplates()...)
	}
	all = append(all, plugTpls...)

	out := make([]StudioTemplate, 0, len(all))
	for _, tpl := range all {
		if filter != "" && tpl.StudioType != filter {
			continue
		}
		if filter == "" {
			if tpl.StudioType == "markdown" && !libOn {
				continue
			}
			if tpl.StudioType != "markdown" && !enabledEditors[tpl.StudioType] {
				continue
			}
		}
		out = append(out, tpl)
	}
	sort.SliceStable(out, func(i, j int) bool {
		if out[i].Builtin != out[j].Builtin {
			return out[i].Builtin
		}
		return out[i].ID < out[j].ID
	})
	return out
}

// GetTemplate finds a template by exact ID (built-in or plugin:<pluginId>:<id>).
func (s *Service) GetTemplate(id string) (StudioTemplate, bool) {
	target := strings.TrimSpace(id)
	if target == "" {
		return StudioTemplate{}, false
	}
	for _, tpl := range builtinStudioTemplates() {
		if tpl.ID == target {
			return tpl, true
		}
	}
	s.mu.RLock()
	defer s.mu.RUnlock()
	for _, tpl := range s.pluginTemplates {
		if tpl.ID == target {
			return tpl, true
		}
	}
	return StudioTemplate{}, false
}

// ApplyTemplate seeds a newly created Studio document with the template's starter pages and items.
func (s *Service) ApplyTemplate(docID, templateID string) (StudioDocument, bool, error) {
	tpl, ok := s.GetTemplate(templateID)
	if !ok {
		return StudioDocument{}, false, ErrNotFound
	}
	if len(tpl.StarterItems) == 0 {
		return StudioDocument{}, false, nil
	}
	pageIDByTitle := map[string]string{}
	var pages []StudioPage
	items := make([]UpsertItemSpec, 0, len(tpl.StarterItems))
	for i, si := range tpl.StarterItems {
		pageTitle := strings.TrimSpace(si.PageTitle)
		if pageTitle == "" {
			pageTitle = "Page 1"
		}
		pid, exists := pageIDByTitle[pageTitle]
		if !exists {
			pid = "page_" + string(rune('1'+len(pages)))
			if len(pages) >= 9 {
				pid = newID("page")
			}
			pageIDByTitle[pageTitle] = pid
			pages = append(pages, StudioPage{ID: pid, Title: pageTitle, Order: len(pages)})
		}
		w, h := si.W, si.H
		if w <= 0 {
			w = 640
		}
		if h <= 0 {
			h = 480
		}
		ct := strings.TrimSpace(si.ContentType)
		if ct == "" {
			ct = "html"
		}
		items = append(items, UpsertItemSpec{
			ID:          strings.TrimSpace(si.ID),
			PageID:      pid,
			Title:       si.Title,
			Group:       si.Group,
			Variant:     si.Variant,
			ContentType: ct,
			Payload:     si.Payload,
			Layout:      &StudioLayout{X: float64(i%2) * (w + 64), Y: float64(i/2) * (h + 64), W: w, H: h, Order: i},
		})
	}
	if len(pages) > 0 {
		if _, err := s.UpdatePages(docID, 0, pages); err != nil {
			return StudioDocument{}, false, err
		}
	}
	doc, _, err := s.UpsertItems(UpsertItemsInput{
		DocID:   docID,
		Author:  "template:" + tpl.ID,
		Summary: "initialized from template " + tpl.ID,
		Items:   items,
	})
	if err != nil {
		return StudioDocument{}, false, err
	}
	return doc, true, nil
}
