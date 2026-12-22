package studio

import (
	"context"
	"encoding/base64"
	"encoding/json"
	"errors"
	"fmt"
	"path/filepath"
	"slices"
	"strings"

	"github.com/Cookieboty/nomi-ai/apps/desktop-go/internal/core/foundation/pluginport"
)

const maxExportBytes = 32 << 20 // 32 MiB

var allowedExportExts = []string{
	".png", ".svg", ".html", ".json", ".md", ".pptx", ".pdf", ".txt", ".csv",
}

type codedBridgeError struct {
	code string
	err  error
}

func (e codedBridgeError) Error() string      { return e.err.Error() }
func (e codedBridgeError) Unwrap() error      { return e.err }
func (e codedBridgeError) BridgeCode() string { return e.code }

func mapStudioBridgeErr(err error) error {
	if err == nil {
		return nil
	}
	switch {
	case errors.Is(err, ErrBadInput):
		return codedBridgeError{code: "BAD_INPUT", err: err}
	case errors.Is(err, ErrConflict):
		return codedBridgeError{code: "CONFLICT", err: err}
	case errors.Is(err, ErrNotFound):
		return codedBridgeError{code: "NOT_FOUND", err: err}
	case errors.Is(err, ErrEscape):
		return codedBridgeError{code: "FORBIDDEN", err: err}
	default:
		return err
	}
}

func registerBridgeSpec(br pluginport.BridgeRegistrar, method, perm string, fn pluginport.BridgeHandler) {
	br.Register(pluginport.BridgeMethodSpec{
		Method:             method,
		RequiredPermission: perm,
		Handler: func(ctx context.Context, call pluginport.BridgeCallContext, params map[string]any) (any, error) {
			res, err := fn(ctx, call, params)
			if err != nil {
				return nil, mapStudioBridgeErr(err)
			}
			return res, nil
		},
	})
}

func decodeParams[T any](params map[string]any) (T, error) {
	var out T
	if params == nil {
		return out, nil
	}
	b, err := json.Marshal(params)
	if err != nil {
		return out, err
	}
	if err := json.Unmarshal(b, &out); err != nil {
		return out, fmt.Errorf("%w: %v", ErrBadInput, err)
	}
	return out, nil
}

func declaredBridgeStudioTypes(p pluginport.InstalledPlugin) map[string]bool {
	out := make(map[string]bool, len(p.Manifest.Contributes.Studios))
	for _, st := range p.Manifest.Contributes.Studios {
		if t := strings.TrimSpace(st.StudioType); t != "" && t != "markdown" {
			out[t] = true
		}
	}
	return out
}

func authorizeBridgeDoc(svc *Service, call pluginport.BridgeCallContext, docID string) (StudioDocument, error) {
	declared := declaredBridgeStudioTypes(call.Plugin)
	if len(declared) == 0 {
		return StudioDocument{}, fmt.Errorf("%w: plugin declares no studio contributions", ErrEscape)
	}
	if call.Mount != nil && call.Mount.DocID != "" && docID != call.Mount.DocID {
		return StudioDocument{}, fmt.Errorf("%w: mount bound to docId %q", ErrEscape, call.Mount.DocID)
	}
	view, err := svc.GetDoc(docID, false)
	if err != nil {
		return StudioDocument{}, err
	}
	doc := view.Document
	if !declared[doc.StudioType] {
		return StudioDocument{}, fmt.Errorf("%w: studioType %q is not contributed by plugin", ErrEscape, doc.StudioType)
	}
	if call.Mount != nil {
		if call.Mount.StudioType != "" && doc.StudioType != call.Mount.StudioType {
			return StudioDocument{}, fmt.Errorf("%w: mount studioType mismatch", ErrEscape)
		}
		if call.Mount.ProjectID != "" {
			if doc.ProjectID != call.Mount.ProjectID {
				return StudioDocument{}, fmt.Errorf("%w: cross-project studio doc access forbidden", ErrEscape)
			}
		} else if call.Mount.DocID == "" && doc.ProjectID != "" {
			return StudioDocument{}, fmt.Errorf("%w: unbound mount cannot access project doc", ErrEscape)
		}
	}
	return doc, nil
}

func pluginAuthor(call pluginport.BridgeCallContext) string {
	return "plugin:" + call.Plugin.ID
}

// RegisterBridgeMethods mounts Studio microkernel RPCs and secure file export onto M0's BridgeRouter.
func RegisterBridgeMethods(
	br pluginport.BridgeRegistrar,
	svc *Service,
	pluginSvc pluginport.RegistryPort,
	saveFile func(title, defaultName, filterName string, exts []string) (string, error),
) {
	if br == nil || svc == nil {
		return
	}

	registerBridgeSpec(br, "studio.listDocs", "bridge:studio.read", func(_ context.Context, call pluginport.BridgeCallContext, params map[string]any) (any, error) {
		f, err := decodeParams[ListFilter](params)
		if err != nil {
			return nil, err
		}
		declared := declaredBridgeStudioTypes(call.Plugin)
		if len(declared) == 0 {
			return []StudioDocIndexEntry{}, nil
		}
		if call.Mount != nil && call.Mount.ProjectID != "" {
			if f.ProjectID != "" && f.ProjectID != call.Mount.ProjectID {
				return nil, fmt.Errorf("%w: cross-project studio list forbidden", ErrEscape)
			}
			f.ProjectID = call.Mount.ProjectID
		}
		all := svc.ListDocs(f)
		out := make([]StudioDocIndexEntry, 0, len(all))
		for _, entry := range all {
			if !declared[entry.StudioType] {
				continue
			}
			if call.Mount != nil {
				if call.Mount.DocID != "" && entry.ID != call.Mount.DocID {
					continue
				}
				if call.Mount.StudioType != "" && entry.StudioType != call.Mount.StudioType {
					continue
				}
				if call.Mount.ProjectID == "" && call.Mount.DocID == "" && entry.ProjectID != "" {
					continue
				}
			}
			out = append(out, entry)
		}
		return out, nil
	})

	registerBridgeSpec(br, "studio.getDoc", "bridge:studio.read", func(_ context.Context, call pluginport.BridgeCallContext, params map[string]any) (any, error) {
		docID, _ := params["docId"].(string)
		if _, err := authorizeBridgeDoc(svc, call, docID); err != nil {
			return nil, err
		}
		includePayloads, _ := params["includePayloads"].(bool)
		return svc.GetDoc(docID, includePayloads)
	})

	registerBridgeSpec(br, "studio.getOutline", "bridge:studio.read", func(_ context.Context, call pluginport.BridgeCallContext, params map[string]any) (any, error) {
		docID, _ := params["docId"].(string)
		if _, err := authorizeBridgeDoc(svc, call, docID); err != nil {
			return nil, err
		}
		return svc.GetOutline(docID)
	})

	registerBridgeSpec(br, "studio.getItems", "bridge:studio.read", func(_ context.Context, call pluginport.BridgeCallContext, params map[string]any) (any, error) {
		in, err := decodeParams[struct {
			DocID   string   `json:"docId"`
			ItemIDs []string `json:"itemIds"`
		}](params)
		if err != nil {
			return nil, err
		}
		if _, err := authorizeBridgeDoc(svc, call, in.DocID); err != nil {
			return nil, err
		}
		return svc.GetItems(in.DocID, in.ItemIDs)
	})

	registerBridgeSpec(br, "studio.getRevisionDiff", "bridge:studio.read", func(_ context.Context, call pluginport.BridgeCallContext, params map[string]any) (any, error) {
		in, err := decodeParams[struct {
			DocID    string `json:"docId"`
			Revision int    `json:"revision"`
		}](params)
		if err != nil {
			return nil, err
		}
		if _, err := authorizeBridgeDoc(svc, call, in.DocID); err != nil {
			return nil, err
		}
		return svc.GetRevisionDiff(in.DocID, in.Revision)
	})

	registerBridgeSpec(br, "studio.readAssetUrl", "bridge:studio.read", func(_ context.Context, call pluginport.BridgeCallContext, params map[string]any) (any, error) {
		docID, _ := params["docId"].(string)
		if _, err := authorizeBridgeDoc(svc, call, docID); err != nil {
			return nil, err
		}
		relPath, _ := params["relPath"].(string)
		u, err := svc.ReadAssetURL(docID, relPath)
		if err != nil {
			return nil, err
		}
		return map[string]any{"url": u}, nil
	})

	registerBridgeSpec(br, "studio.listPlugins", "bridge:studio.read", func(_ context.Context, _ pluginport.BridgeCallContext, _ map[string]any) (any, error) {
		if pluginSvc == nil {
			return []pluginport.PluginStudioAsset{}, nil
		}
		assets := pluginSvc.ActiveStudioAssets()
		if assets == nil {
			assets = []pluginport.PluginStudioAsset{}
		}
		return assets, nil
	})

	registerBridgeSpec(br, "studio.createDoc", "bridge:studio.write", func(_ context.Context, call pluginport.BridgeCallContext, params map[string]any) (any, error) {
		in, err := decodeParams[CreateDocInput](params)
		if err != nil {
			return nil, err
		}
		declared := declaredBridgeStudioTypes(call.Plugin)
		if !declared[strings.TrimSpace(in.StudioType)] {
			return nil, fmt.Errorf("%w: studioType %q is not contributed by plugin", ErrEscape, in.StudioType)
		}
		if call.Mount != nil {
			if call.Mount.StudioType != "" && strings.TrimSpace(in.StudioType) != call.Mount.StudioType {
				return nil, fmt.Errorf("%w: mount studioType mismatch", ErrEscape)
			}
			if call.Mount.ProjectID != "" {
				if in.ProjectID != "" && in.ProjectID != call.Mount.ProjectID {
					return nil, fmt.Errorf("%w: cross-project studio create forbidden", ErrEscape)
				}
				in.ProjectID = call.Mount.ProjectID
			} else if strings.TrimSpace(in.ProjectID) != "" {
				return nil, fmt.Errorf("%w: unbound mount cannot create project doc", ErrEscape)
			}
		}
		return svc.CreateDoc(in)
	})

	registerBridgeSpec(br, "studio.upsertItems", "bridge:studio.write", func(_ context.Context, call pluginport.BridgeCallContext, params map[string]any) (any, error) {
		in, err := decodeParams[UpsertItemsInput](params)
		if err != nil {
			return nil, err
		}
		if _, err := authorizeBridgeDoc(svc, call, in.DocID); err != nil {
			return nil, err
		}
		in.Author = pluginAuthor(call)
		doc, updated, err := svc.UpsertItems(in)
		if err != nil {
			return nil, err
		}
		return map[string]any{"document": doc, "updatedItemIds": updated}, nil
	})

	registerBridgeSpec(br, "studio.patchItems", "bridge:studio.write", func(_ context.Context, call pluginport.BridgeCallContext, params map[string]any) (any, error) {
		in, err := decodeParams[PatchItemsInput](params)
		if err != nil {
			return nil, err
		}
		if _, err := authorizeBridgeDoc(svc, call, in.DocID); err != nil {
			return nil, err
		}
		in.Author = pluginAuthor(call)
		return svc.PatchItems(in)
	})

	registerBridgeSpec(br, "studio.updatePages", "bridge:studio.write", func(_ context.Context, call pluginport.BridgeCallContext, params map[string]any) (any, error) {
		in, err := decodeParams[struct {
			DocID            string       `json:"docId"`
			ExpectedRevision int          `json:"expectedRevision"`
			Pages            []StudioPage `json:"pages"`
		}](params)
		if err != nil {
			return nil, err
		}
		if _, err := authorizeBridgeDoc(svc, call, in.DocID); err != nil {
			return nil, err
		}
		return svc.UpdatePages(in.DocID, in.ExpectedRevision, in.Pages)
	})

	registerBridgeSpec(br, "studio.upsertEdges", "bridge:studio.write", func(_ context.Context, call pluginport.BridgeCallContext, params map[string]any) (any, error) {
		in, err := decodeParams[struct {
			DocID            string       `json:"docId"`
			ExpectedRevision int          `json:"expectedRevision"`
			Edges            []StudioEdge `json:"edges"`
			Replace          bool         `json:"replace"`
		}](params)
		if err != nil {
			return nil, err
		}
		if _, err := authorizeBridgeDoc(svc, call, in.DocID); err != nil {
			return nil, err
		}
		return svc.UpsertEdges(in.DocID, in.ExpectedRevision, in.Edges, in.Replace)
	})

	registerBridgeSpec(br, "studio.arrangeLayout", "bridge:studio.write", func(_ context.Context, call pluginport.BridgeCallContext, params map[string]any) (any, error) {
		in, err := decodeParams[ArrangeLayoutInput](params)
		if err != nil {
			return nil, err
		}
		if _, err := authorizeBridgeDoc(svc, call, in.DocID); err != nil {
			return nil, err
		}
		return svc.ArrangeLayout(in)
	})

	registerBridgeSpec(br, "studio.addComment", "bridge:studio.write", func(_ context.Context, call pluginport.BridgeCallContext, params map[string]any) (any, error) {
		in, err := decodeParams[AddCommentInput](params)
		if err != nil {
			return nil, err
		}
		if _, err := authorizeBridgeDoc(svc, call, in.DocID); err != nil {
			return nil, err
		}
		in.Author = pluginAuthor(call)
		ann, doc, err := svc.AddComment(in)
		if err != nil {
			return nil, err
		}
		return map[string]any{"annotation": ann, "headRevision": doc.HeadRevision}, nil
	})

	registerBridgeSpec(br, "studio.replyComment", "bridge:studio.write", func(_ context.Context, call pluginport.BridgeCallContext, params map[string]any) (any, error) {
		in, err := decodeParams[struct {
			DocID        string `json:"docId"`
			AnnotationID string `json:"annotationId"`
			Author       string `json:"author"`
			Body         string `json:"body"`
		}](params)
		if err != nil {
			return nil, err
		}
		if _, err := authorizeBridgeDoc(svc, call, in.DocID); err != nil {
			return nil, err
		}
		ann, doc, err := svc.ReplyComment(in.DocID, in.AnnotationID, pluginAuthor(call), in.Body)
		if err != nil {
			return nil, err
		}
		return map[string]any{"annotation": ann, "headRevision": doc.HeadRevision}, nil
	})

	registerBridgeSpec(br, "studio.resolveComment", "bridge:studio.write", func(_ context.Context, call pluginport.BridgeCallContext, params map[string]any) (any, error) {
		in, err := decodeParams[struct {
			DocID             string `json:"docId"`
			AnnotationID      string `json:"annotationId"`
			Status            string `json:"status"`
			ResolvedByRunID   string `json:"resolvedByRunId"`
			ResolutionSummary string `json:"resolutionSummary"`
		}](params)
		if err != nil {
			return nil, err
		}
		if _, err := authorizeBridgeDoc(svc, call, in.DocID); err != nil {
			return nil, err
		}
		ann, doc, err := svc.ResolveComment(in.DocID, in.AnnotationID, in.Status, in.ResolvedByRunID, in.ResolutionSummary)
		if err != nil {
			return nil, err
		}
		return map[string]any{"annotation": ann, "headRevision": doc.HeadRevision}, nil
	})

	registerBridgeSpec(br, "studio.acceptRevision", "bridge:studio.write", func(_ context.Context, call pluginport.BridgeCallContext, params map[string]any) (any, error) {
		in, err := decodeParams[struct {
			DocID   string   `json:"docId"`
			ItemIDs []string `json:"itemIds"`
		}](params)
		if err != nil {
			return nil, err
		}
		if _, err := authorizeBridgeDoc(svc, call, in.DocID); err != nil {
			return nil, err
		}
		return svc.AcceptRevision(in.DocID, in.ItemIDs)
	})

	registerBridgeSpec(br, "studio.restoreRevision", "bridge:studio.write", func(_ context.Context, call pluginport.BridgeCallContext, params map[string]any) (any, error) {
		in, err := decodeParams[struct {
			DocID    string `json:"docId"`
			Revision int    `json:"revision"`
		}](params)
		if err != nil {
			return nil, err
		}
		if _, err := authorizeBridgeDoc(svc, call, in.DocID); err != nil {
			return nil, err
		}
		return svc.RestoreRevision(in.DocID, in.Revision, pluginAuthor(call))
	})

	registerBridgeSpec(br, "studio.handoff", "bridge:studio.write", func(_ context.Context, call pluginport.BridgeCallContext, params map[string]any) (any, error) {
		in, err := decodeParams[HandoffInput](params)
		if err != nil {
			return nil, err
		}
		if _, err := authorizeBridgeDoc(svc, call, in.SourceDocID); err != nil {
			return nil, err
		}
		if strings.TrimSpace(in.TargetDocID) != "" {
			if _, err := authorizeBridgeDoc(svc, call, in.TargetDocID); err != nil {
				return nil, err
			}
		} else if call.Mount != nil && call.Mount.ProjectID != "" {
			if in.ProjectID != "" && in.ProjectID != call.Mount.ProjectID {
				return nil, fmt.Errorf("%w: cross-project handoff forbidden", ErrEscape)
			}
			in.ProjectID = call.Mount.ProjectID
		}
		return svc.Handoff(in)
	})

	registerBridgeSpec(br, "export.saveFile", "bridge:studio.export", func(_ context.Context, _ pluginport.BridgeCallContext, params map[string]any) (any, error) {
		return handleBridgeExport(params, saveFile)
	})
}

func handleBridgeExport(
	params map[string]any,
	saveFile func(title, defaultName, filterName string, exts []string) (string, error),
) (any, error) {
	defaultName := filepath.Base(strings.TrimSpace(stringField(params, "defaultName")))
	if defaultName == "" || defaultName == "." || defaultName == ".." {
		return nil, fmt.Errorf("%w: invalid defaultName", ErrBadInput)
	}
	ext := strings.ToLower(filepath.Ext(defaultName))
	if !slices.Contains(allowedExportExts, ext) {
		return nil, fmt.Errorf("%w: extension %q not allowed", ErrBadInput, ext)
	}

	var data []byte
	if b64 := stringField(params, "contentBase64"); b64 != "" {
		if len(b64) > (maxExportBytes*4/3 + 4) {
			return nil, fmt.Errorf("%w: export exceeds 32 MiB limit", ErrBadInput)
		}
		dec, err := base64.StdEncoding.DecodeString(b64)
		if err != nil {
			return nil, fmt.Errorf("%w: invalid base64 payload", ErrBadInput)
		}
		data = dec
	} else if txt, ok := params["contentText"].(string); ok {
		data = []byte(txt)
	} else {
		return nil, fmt.Errorf("%w: contentBase64 or contentText required", ErrBadInput)
	}
	if len(data) > maxExportBytes {
		return nil, fmt.Errorf("%w: export exceeds 32 MiB limit", ErrBadInput)
	}
	if saveFile == nil {
		return nil, errors.New("save dialog unavailable")
	}
	filterName := stringField(params, "filterName")
	if filterName == "" {
		filterName = "Export"
	}
	picked, err := saveFile("Export Studio Artifact", defaultName, filterName, []string{strings.TrimPrefix(ext, ".")})
	if err != nil {
		return nil, err
	}
	if strings.TrimSpace(picked) == "" {
		return map[string]any{"saved": false, "cancelled": true}, nil
	}
	chosenExt := strings.ToLower(filepath.Ext(picked))
	if chosenExt == "" {
		picked += ext
	} else if !slices.Contains(allowedExportExts, chosenExt) {
		return nil, fmt.Errorf("%w: chosen extension %q not allowed", ErrBadInput, chosenExt)
	}
	if err := writeBytesAtomic(picked, data); err != nil {
		return nil, err
	}
	return map[string]any{
		"saved":    true,
		"filename": filepath.Base(picked),
		"bytes":    len(data),
	}, nil
}

func stringField(m map[string]any, key string) string {
	v, _ := m[key].(string)
	return v
}
