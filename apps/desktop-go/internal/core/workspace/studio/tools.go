package studio

import (
	"context"
	"encoding/json"
	"fmt"
	"strings"

	"github.com/Cookieboty/nomi-ai/apps/desktop-go/internal/ai/bundleigbase/tools"
	util "github.com/Cookieboty/nomi-ai/apps/desktop-go/internal/jsutil"
)

func mustSchemaObj(raw string) *util.Obj {
	v, err := util.ParseString(raw)
	if err != nil {
		panic(err)
	}
	return v.(*util.Obj)
}

func decodeToolInput[T any](in any) (T, error) {
	var out T
	if in == nil {
		return out, nil
	}
	var raw string
	switch v := in.(type) {
	case *util.Obj:
		raw = util.Stringify(v)
	default:
		b, err := json.Marshal(v)
		if err != nil {
			return out, err
		}
		raw = string(b)
	}
	if err := json.Unmarshal([]byte(raw), &out); err != nil {
		return out, err
	}
	return out, nil
}

// Check availability both on discovery and invocation. A long-lived CLI connection
// may still hold definitions after the user disables an editor.
func ToolDefinitions(svc *Service) []tools.Definition {
	if svc == nil {
		return nil
	}
	out := append(EditorToolDefinitions(svc), svc.documentTool())
	return append(out, svc.listTemplatesTool())
}

// CLI sessions do not carry the user message ID or document selection.
func EditorToolDefinitions(svc *Service) []tools.Definition {
	defs := editorTools(svc)
	for i := range defs {
		run := defs[i].Execute
		name := defs[i].Name
		defs[i].Available = func() bool {
			return len(svc.ListPluginStudios()) > 0
		}
		defs[i].Execute = func(ctx context.Context, input any, ec tools.ExecContext) (any, error) {
			if ec.ConversationID == "" || len(svc.ListPluginStudios()) == 0 {
				return nil, ErrEscape
			}
			if name != "studio_list_docs" && name != "studio_create_doc" {
				in, err := decodeToolInput[struct{ DocID string }](input)
				if err != nil {
					return nil, err
				}
				doc, err := svc.AuthorizeDocScope(in.DocID, ec.ProjectID, ec.ConversationID)
				if err != nil {
					return nil, err
				}
				if !svc.editorEnabled(doc.StudioType) {
					return nil, ErrEscape
				}
			}
			return run(ctx, input, ec)
		}
	}
	return defs
}

func (s *Service) editorEnabled(kind string) bool {
	if kind == "markdown" {
		return false
	}
	for _, editor := range s.ListPluginStudios() {
		if editor.StudioType == kind {
			return true
		}
	}
	return false
}

func editorTools(svc *Service) []tools.Definition {
	return []tools.Definition{
		{
			Name:           "studio_list_docs",
			Description:    "List Studio workspace documents filtered by projectId, sessionId, or studioType.",
			ReadOnly:       true,
			DangerousUnset: true,
			Input: mustSchemaObj(`{"$schema":"http://json-schema.org/draft-07/schema#","type":"object","properties":{` +
				`"projectId":{"type":"string"},` +
				`"sessionId":{"type":"string"},` +
				`"studioType":{"type":"string"}` +
				`},"additionalProperties":false}`),
			Execute: func(_ context.Context, input any, ec tools.ExecContext) (any, error) {
				f, err := decodeToolInput[ListFilter](input)
				if err != nil {
					return nil, err
				}
				if ec.ProjectID != "" {
					if f.ProjectID != "" && f.ProjectID != ec.ProjectID {
						return nil, fmt.Errorf("%w: cross-project studio list forbidden", ErrEscape)
					}
					f.ProjectID = ec.ProjectID
				}
				if f.SessionID != "" && !sameSession(f.SessionID, ec.ConversationID) {
					return nil, ErrEscape
				}
				f.SessionID = ec.ConversationID
				docs := []StudioDocIndexEntry{}
				for _, d := range svc.ListDocs(f) {
					if d.ProjectID == ec.ProjectID && sameSession(d.SessionID, ec.ConversationID) && svc.editorEnabled(d.StudioType) {
						docs = append(docs, d)
					}
				}
				return map[string]any{"docs": docs}, nil
			},
		},
		{
			Name:           "studio_create_doc",
			Description:    "Create a new spatial Studio document (e.g. ui-canvas or slides-ppt) bound to current project/session.",
			DangerousUnset: true,
			Input: mustSchemaObj(`{"$schema":"http://json-schema.org/draft-07/schema#","type":"object","properties":{` +
				`"studioType":{"type":"string","minLength":1},` +
				`"title":{"type":"string","minLength":1},` +
				`"templateId":{"type":"string"},` +
				`"projectId":{"type":"string"},` +
				`"sessionId":{"type":"string"},` +
				`"themePreset":{"type":"string"},` +
				`"pages":{"type":"array","items":{"type":"object","properties":{"id":{"type":"string"},"title":{"type":"string"},"order":{"type":"integer"}}}}` +
				`},"required":["studioType","title"],"additionalProperties":false}`),
			Execute: func(_ context.Context, input any, ec tools.ExecContext) (any, error) {
				raw, err := decodeToolInput[struct {
					CreateDocInput
					TemplateID string `json:"templateId"`
				}](input)
				if err != nil {
					return nil, err
				}
				in := raw.CreateDocInput
				if ec.ProjectID != "" {
					if in.ProjectID != "" && in.ProjectID != ec.ProjectID {
						return nil, fmt.Errorf("%w: cross-project studio create forbidden", ErrEscape)
					}
					in.ProjectID = ec.ProjectID
				} else if strings.TrimSpace(in.ProjectID) != "" {
					return nil, fmt.Errorf("%w: unbound session cannot create project doc", ErrEscape)
				}
				if !svc.editorEnabled(strings.TrimSpace(in.StudioType)) || (in.SessionID != "" && !sameSession(in.SessionID, ec.ConversationID)) {
					return nil, ErrEscape
				}
				in.SessionID = ec.ConversationID
				doc, err := svc.CreateDoc(in)
				if err != nil {
					return nil, err
				}
				if tplID := strings.TrimSpace(raw.TemplateID); tplID != "" {
					if seeded, applied, aerr := svc.ApplyTemplate(doc.ID, tplID); aerr == nil && applied {
						doc = seeded
					}
				}
				return map[string]any{
					"ok":           true,
					"docId":        doc.ID,
					"studioType":   doc.StudioType,
					"title":        doc.Title,
					"projectId":    doc.ProjectID,
					"sessionId":    doc.SessionID,
					"itemCount":    len(doc.Items),
					"headRevision": doc.HeadRevision,
				}, nil
			},
		},
		{
			Name:           "studio_get_outline",
			Description:    "Fetch lightweight outline (pages, item metadata, changed flags, open comment counts) without heavy payloads.",
			ReadOnly:       true,
			DangerousUnset: true,
			Input: mustSchemaObj(`{"$schema":"http://json-schema.org/draft-07/schema#","type":"object","properties":{` +
				`"docId":{"type":"string","minLength":1}` +
				`},"required":["docId"],"additionalProperties":false}`),
			Execute: func(_ context.Context, input any, ec tools.ExecContext) (any, error) {
				in, err := decodeToolInput[struct {
					DocID string `json:"docId"`
				}](input)
				if err != nil {
					return nil, err
				}
				if _, err := svc.AuthorizeDocScope(in.DocID, ec.ProjectID, ec.ConversationID); err != nil {
					return nil, err
				}
				return svc.GetOutline(in.DocID)
			},
		},
		{
			Name:           "studio_get_items",
			Description:    "Read full item payloads and pinned annotations for specific itemIds in a Studio document.",
			ReadOnly:       true,
			DangerousUnset: true,
			Input: mustSchemaObj(`{"$schema":"http://json-schema.org/draft-07/schema#","type":"object","properties":{` +
				`"docId":{"type":"string","minLength":1},` +
				`"itemIds":{"type":"array","items":{"type":"string"}}` +
				`},"required":["docId"],"additionalProperties":false}`),
			Execute: func(_ context.Context, input any, ec tools.ExecContext) (any, error) {
				in, err := decodeToolInput[struct {
					DocID   string   `json:"docId"`
					ItemIDs []string `json:"itemIds"`
				}](input)
				if err != nil {
					return nil, err
				}
				if _, err := svc.AuthorizeDocScope(in.DocID, ec.ProjectID, ec.ConversationID); err != nil {
					return nil, err
				}
				items, err := svc.GetItems(in.DocID, in.ItemIDs)
				if err != nil {
					return nil, err
				}
				return map[string]any{"docId": in.DocID, "items": items}, nil
			},
		},
		{
			Name:           "studio_upsert_items",
			Description:    "Create or update multiple Studio items (artboards, slides, cards) in batch with revision tracking.",
			DangerousUnset: true,
			Input: mustSchemaObj(`{"$schema":"http://json-schema.org/draft-07/schema#","type":"object","properties":{` +
				`"docId":{"type":"string","minLength":1},` +
				`"expectedRevision":{"type":"integer"},` +
				`"summary":{"type":"string"},` +
				`"items":{"type":"array","minItems":1,"items":{"type":"object","properties":{` +
				`"id":{"type":"string"},"pageId":{"type":"string"},"title":{"type":"string"},` +
				`"group":{"type":"string"},"variant":{"type":"string"},` +
				`"contentType":{"type":"string","enum":["html","svg","image","markdown","slide-json","custom-json"]},` +
				`"payload":{"type":"string"},` +
				`"layout":{"type":"object","properties":{"x":{"type":"number"},"y":{"type":"number"},"w":{"type":"number"},"h":{"type":"number"},"order":{"type":"integer"},"zIndex":{"type":"integer"}}}` +
				`},"required":["title","contentType","payload"]}}` +
				`},"required":["docId","items"],"additionalProperties":false}`),
			Execute: func(_ context.Context, input any, ec tools.ExecContext) (any, error) {
				in, err := decodeToolInput[UpsertItemsInput](input)
				if err != nil {
					return nil, err
				}
				if _, err := svc.AuthorizeDocScope(in.DocID, ec.ProjectID, ec.ConversationID); err != nil {
					return nil, err
				}
				if in.Author == "" {
					in.Author = "agent"
				}
				for i := range in.Items {
					if in.Items[i].Provenance == nil {
						in.Items[i].Provenance = &StudioProvenance{SessionID: ec.ConversationID}
					} else if in.Items[i].Provenance.SessionID == "" {
						in.Items[i].Provenance.SessionID = ec.ConversationID
					}
				}
				doc, updated, err := svc.UpsertItems(in)
				if err != nil {
					return nil, err
				}
				changedCount, openComments := docStats(doc)
				return map[string]any{
					"ok":             true,
					"docId":          doc.ID,
					"studioType":     doc.StudioType,
					"title":          doc.Title,
					"projectId":      doc.ProjectID,
					"sessionId":      doc.SessionID,
					"itemCount":      len(doc.Items),
					"updatedItemIds": updated,
					"changedCount":   changedCount,
					"openComments":   openComments,
					"headRevision":   doc.HeadRevision,
				}, nil
			},
		},
		{
			Name:           "studio_arrange_layout",
			Description:    "Auto-arrange Studio items into a clean grid, horizontal row, or group×variant matrix without rewriting payloads.",
			DangerousUnset: true,
			Input: mustSchemaObj(`{"$schema":"http://json-schema.org/draft-07/schema#","type":"object","properties":{` +
				`"docId":{"type":"string","minLength":1},` +
				`"pageId":{"type":"string"},` +
				`"mode":{"type":"string","enum":["grid","row","matrix"]},` +
				`"columns":{"type":"integer","minimum":1},` +
				`"gapX":{"type":"number"},"gapY":{"type":"number"}` +
				`},"required":["docId","mode"],"additionalProperties":false}`),
			Execute: func(_ context.Context, input any, ec tools.ExecContext) (any, error) {
				in, err := decodeToolInput[ArrangeLayoutInput](input)
				if err != nil {
					return nil, err
				}
				if _, err := svc.AuthorizeDocScope(in.DocID, ec.ProjectID, ec.ConversationID); err != nil {
					return nil, err
				}
				doc, err := svc.ArrangeLayout(in)
				if err != nil {
					return nil, err
				}
				return map[string]any{
					"ok":           true,
					"docId":        doc.ID,
					"studioType":   doc.StudioType,
					"title":        doc.Title,
					"itemCount":    len(doc.Items),
					"headRevision": doc.HeadRevision,
				}, nil
			},
		},
		{
			Name:           "studio_list_annotations",
			Description:    "List pin comments/annotations on a Studio document, optionally filtering by status ('open' | 'resolved') or itemId.",
			ReadOnly:       true,
			DangerousUnset: true,
			Input: mustSchemaObj(`{"$schema":"http://json-schema.org/draft-07/schema#","type":"object","properties":{` +
				`"docId":{"type":"string","minLength":1},` +
				`"status":{"type":"string","enum":["open","resolved"]},` +
				`"itemId":{"type":"string"}` +
				`},"required":["docId"],"additionalProperties":false}`),
			Execute: func(_ context.Context, input any, ec tools.ExecContext) (any, error) {
				in, err := decodeToolInput[struct {
					DocID  string `json:"docId"`
					ItemID string `json:"itemId"`
					Status string `json:"status"`
				}](input)
				if err != nil {
					return nil, err
				}
				if _, err := svc.AuthorizeDocScope(in.DocID, ec.ProjectID, ec.ConversationID); err != nil {
					return nil, err
				}
				view, err := svc.GetDoc(in.DocID, false)
				if err != nil {
					return nil, err
				}
				out := make([]StudioAnnotation, 0)
				for _, a := range view.Document.Annotations {
					if in.Status != "" && a.Status != in.Status {
						continue
					}
					if in.ItemID != "" && a.ItemID != in.ItemID {
						continue
					}
					out = append(out, a)
				}
				return map[string]any{"docId": in.DocID, "annotations": out}, nil
			},
		},
		{
			Name:           "studio_resolve_annotation",
			Description:    "Mark a pin annotation as resolved (or reopen) with an optional resolution summary after applying fixes.",
			DangerousUnset: true,
			Input: mustSchemaObj(`{"$schema":"http://json-schema.org/draft-07/schema#","type":"object","properties":{` +
				`"docId":{"type":"string","minLength":1},` +
				`"annotationId":{"type":"string","minLength":1},` +
				`"status":{"type":"string","enum":["open","resolved"]},` +
				`"summary":{"type":"string"}` +
				`},"required":["docId","annotationId"],"additionalProperties":false}`),
			Execute: func(_ context.Context, input any, ec tools.ExecContext) (any, error) {
				in, err := decodeToolInput[struct {
					DocID        string `json:"docId"`
					AnnotationID string `json:"annotationId"`
					Status       string `json:"status"`
					Summary      string `json:"summary"`
				}](input)
				if err != nil {
					return nil, err
				}
				if strings.TrimSpace(in.Status) == "" {
					in.Status = "resolved"
				}
				if _, err := svc.AuthorizeDocScope(in.DocID, ec.ProjectID, ec.ConversationID); err != nil {
					return nil, err
				}
				ann, doc, err := svc.ResolveComment(in.DocID, in.AnnotationID, in.Status, ec.ReqID, in.Summary)
				if err != nil {
					return nil, err
				}
				return map[string]any{
					"ok":           true,
					"docId":        doc.ID,
					"studioType":   doc.StudioType,
					"title":        doc.Title,
					"annotation":   ann,
					"headRevision": doc.HeadRevision,
				}, nil
			},
		},
		{
			Name:           "studio_link_items",
			Description:    "Create or replace directional relationship edges (flow, derive, reference) between Studio items.",
			DangerousUnset: true,
			Input: mustSchemaObj(`{"$schema":"http://json-schema.org/draft-07/schema#","type":"object","properties":{` +
				`"docId":{"type":"string","minLength":1},` +
				`"replace":{"type":"boolean"},` +
				`"edges":{"type":"array","minItems":1,"items":{"type":"object","properties":{` +
				`"id":{"type":"string"},"fromItemId":{"type":"string"},"toItemId":{"type":"string"},"kind":{"type":"string"},"label":{"type":"string"}` +
				`},"required":["fromItemId","toItemId","kind"]}}` +
				`},"required":["docId","edges"],"additionalProperties":false}`),
			Execute: func(_ context.Context, input any, ec tools.ExecContext) (any, error) {
				in, err := decodeToolInput[struct {
					DocID   string       `json:"docId"`
					Replace bool         `json:"replace"`
					Edges   []StudioEdge `json:"edges"`
				}](input)
				if err != nil {
					return nil, err
				}
				if _, err := svc.AuthorizeDocScope(in.DocID, ec.ProjectID, ec.ConversationID); err != nil {
					return nil, err
				}
				for _, e := range in.Edges {
					if strings.TrimSpace(e.FromItemID) == "" || strings.TrimSpace(e.ToItemID) == "" {
						return nil, fmt.Errorf("%w: fromItemId and toItemId required", ErrBadInput)
					}
				}
				doc, err := svc.UpsertEdges(in.DocID, 0, in.Edges, in.Replace)
				if err != nil {
					return nil, err
				}
				return map[string]any{
					"ok":           true,
					"docId":        doc.ID,
					"studioType":   doc.StudioType,
					"title":        doc.Title,
					"edgeCount":    len(doc.Edges),
					"headRevision": doc.HeadRevision,
				}, nil
			},
		},
	}
}
