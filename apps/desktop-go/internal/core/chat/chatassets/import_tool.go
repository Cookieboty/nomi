package chatassets

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"math/rand/v2"
	"os"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
	"time"

	"github.com/Cookieboty/nomi-ai/apps/desktop-go/internal/ai/bundleigbase/tools"
	"github.com/Cookieboty/nomi-ai/apps/desktop-go/internal/core/foundation/imgassets"
	util "github.com/Cookieboty/nomi-ai/apps/desktop-go/internal/jsutil"
)

const maxImportBatch = 40

// ImportedCanvasImage describes one imported image ready to be attached to a Studio canvas.
type ImportedCanvasImage struct {
	File   string
	URL    string
	Title  string
	Data   []byte
	Width  int
	Height int
}

// CanvasImportResult summarizes a canvas created or updated by artifact_import_images.
type CanvasImportResult struct {
	DocID          string
	StudioType     string
	Title          string
	ItemCount      int
	UpdatedItemIDs []string
	ChangedCount   int
	OpenComments   int
	HeadRevision   int
}

// ImportToolDeps configures the artifact_import_images tool shared by Nomi API and nomi-context MCP.
type ImportToolDeps struct {
	Library             *Library
	ResolveAllowedRoots func(ctx context.Context, ec tools.ExecContext) []string
	AddToCanvas         func(ec tools.ExecContext, docID, title string, items []ImportedCanvasImage) (CanvasImportResult, error)
	CanvasAvailable     func() bool
}

type importImageItem struct {
	Path     string   `json:"path"`
	Title    string   `json:"title,omitempty"`
	Tags     []string `json:"tags,omitempty"`
	Category string   `json:"category,omitempty"`
}

type importImagesArgs struct {
	Images      []importImageItem `json:"images"`
	AddToCanvas bool              `json:"addToCanvas,omitempty"`
	CanvasTitle string            `json:"canvasTitle,omitempty"`
	DocID       string            `json:"docId,omitempty"`
}

var importMimeByExt = map[string]string{
	".png":  "image/png",
	".jpg":  "image/jpeg",
	".jpeg": "image/jpeg",
	".webp": "image/webp",
	".gif":  "image/gif",
}

func importSchemaObj() *util.Obj {
	raw := `{"$schema":"http://json-schema.org/draft-07/schema#","type":"object","properties":{` +
		`"images":{"type":"array","minItems":1,"maxItems":40,"items":{"type":"object","properties":{` +
		`"path":{"type":"string","minLength":1,"description":"Absolute or workspace-relative path to a generated image (.png/.jpg/.jpeg/.webp/.gif)"},` +
		`"title":{"type":"string","maxLength":200},` +
		`"tags":{"type":"array","maxItems":12,"items":{"type":"string","maxLength":20}},` +
		`"category":{"type":"string","enum":["illustration","people","landscape","animal","other"]}` +
		`},"required":["path"],"additionalProperties":false}},` +
		`"addToCanvas":{"type":"boolean","description":"Also place all imported images onto a Spatial Canvas (ui-canvas) in the Artifact Library"},` +
		`"canvasTitle":{"type":"string","maxLength":120},` +
		`"docId":{"type":"string","description":"Optional existing ui-canvas document ID in the current project/session"}` +
		`},"required":["images"],"additionalProperties":false}`
	v, err := util.ParseString(raw)
	if err != nil {
		panic(err)
	}
	return v.(*util.Obj)
}

func sourceForProvider(p *tools.ToolCallProvider) string {
	if p == nil || p.ID == "" {
		return "nomi"
	}
	raw := strings.ToLower(strings.TrimSpace(p.ID))
	raw = strings.TrimPrefix(raw, "cli:")
	if raw == "" || raw == userSource {
		return "nomi"
	}
	if slices.Contains(imgassets.Sources, raw) {
		return raw
	}
	return "nomi"
}

func canonicalAllowedRoots(raw []string) []string {
	out := make([]string, 0, len(raw))
	seen := map[string]bool{}
	for _, dir := range raw {
		d := strings.TrimSpace(dir)
		if d == "" {
			continue
		}
		abs, err := filepath.Abs(d)
		if err != nil {
			continue
		}
		real, err := filepath.EvalSymlinks(abs)
		if err != nil {
			continue
		}
		clean := filepath.Clean(real)
		if !seen[clean] {
			seen[clean] = true
			out = append(out, clean)
		}
	}
	return out
}

func isWithinRoot(target, root string) bool {
	if target == root {
		return true
	}
	return strings.HasPrefix(target, root+string(filepath.Separator))
}

func resolveSafeImagePath(rawPath string, roots []string) (string, string, error) {
	if len(roots) == 0 {
		return "", "", imgassets.ErrLocalImageDenied
	}
	s := strings.TrimSpace(rawPath)
	if s == "" || strings.ContainsRune(s, '\x00') {
		return "", "", imgassets.ErrLocalImageDenied
	}
	candidate := s
	if p, ok := imgassets.LocalImagePath(s); ok {
		candidate = p
	} else if !filepath.IsAbs(s) {
		candidate = filepath.Join(roots[0], filepath.FromSlash(s))
	} else {
		candidate = filepath.Clean(s)
	}
	ext := strings.ToLower(filepath.Ext(candidate))
	mime, ok := importMimeByExt[ext]
	if !ok {
		return "", "", fmt.Errorf("unsupported image extension %q", ext)
	}
	real, err := filepath.EvalSymlinks(candidate)
	if err != nil {
		return "", "", err
	}
	real = filepath.Clean(real)
	allowed := false
	for _, root := range roots {
		if isWithinRoot(real, root) {
			allowed = true
			break
		}
	}
	if !allowed {
		return "", "", fmt.Errorf("%w: path is outside allowed workspace directories", imgassets.ErrLocalImageDenied)
	}
	st, err := os.Stat(real)
	if err != nil || !st.Mode().IsRegular() {
		return "", "", imgassets.ErrLocalImageDenied
	}
	if st.Size() <= 0 || st.Size() > imgassets.ImportMaxBytes {
		return "", "", fmt.Errorf("image size %d exceeds limit %d bytes", st.Size(), imgassets.ImportMaxBytes)
	}
	return real, mime, nil
}

func decodeImportArgs(in any) (importImagesArgs, error) {
	var out importImagesArgs
	if in == nil {
		return out, errors.New("images is required")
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

// ImportToolDefinitions returns the controlled artifact_import_images AI tool definition.
func ImportToolDefinitions(deps ImportToolDeps) []tools.Definition {
	if deps.Library == nil {
		return nil
	}
	return []tools.Definition{
		{
			Name:           "artifact_import_images",
			Description:    "Import generated local image files (.png/.jpg/.jpeg/.webp/.gif) from the workspace into the Nomi Artifact Library, bound to the current conversation and project. Set addToCanvas=true to also arrange them onto a Spatial Canvas (ui-canvas) for side-by-side review. Never write directly to Nomi application data directories.",
			DangerousUnset: true,
			Input:          importSchemaObj(),
			Execute: func(ctx context.Context, in any, ec tools.ExecContext) (any, error) {
				convID := strings.TrimPrefix(strings.TrimSpace(ec.ConversationID), "nomi:")
				if convID == "" {
					return nil, errors.New("conversation scope unavailable for artifact import")
				}
				args, err := decodeImportArgs(in)
				if err != nil {
					return nil, err
				}
				if len(args.Images) == 0 || len(args.Images) > maxImportBatch {
					return nil, fmt.Errorf("images must contain between 1 and %d entries", maxImportBatch)
				}
				var rawRoots []string
				if deps.ResolveAllowedRoots != nil {
					rawRoots = deps.ResolveAllowedRoots(ctx, ec)
				}
				roots := canonicalAllowedRoots(rawRoots)
				if len(roots) == 0 {
					return nil, fmt.Errorf("%w: no authorized workspace directory found", imgassets.ErrLocalImageDenied)
				}

				lib := deps.Library
				if err := os.MkdirAll(lib.imagesDir(), 0o700); err != nil {
					return nil, err
				}
				_ = os.Chmod(lib.imagesDir(), 0o700)

				srcPrefix := sourceForProvider(ec.Provider)
				modelLabel := "workspace-import"
				if srcPrefix != "nomi" {
					modelLabel = srcPrefix + "-import"
				}

				type preparedImg struct {
					realPath string
					mime     string
					ext      string
					data     []byte
					title    string
					tags     []string
					category string
				}
				prepared := make([]preparedImg, 0, len(args.Images))
				for _, item := range args.Images {
					realPath, mime, err := resolveSafeImagePath(item.Path, roots)
					if err != nil {
						return nil, fmt.Errorf("image %q rejected: %w", item.Path, err)
					}
					data, err := os.ReadFile(realPath)
					if err != nil {
						return nil, err
					}
					if len(data) == 0 || len(data) > imgassets.ImportMaxBytes {
						return nil, fmt.Errorf("image %q size out of bounds", item.Path)
					}
					if !ImageMagicMatches(mime, data) {
						return nil, fmt.Errorf("image %q content does not match %s", item.Path, mime)
					}
					title := strings.TrimSpace(item.Title)
					if title == "" {
						base := filepath.Base(realPath)
						title = strings.TrimSuffix(base, filepath.Ext(base))
					}
					cat := strings.TrimSpace(item.Category)
					if cat != "" && !isCategory(cat) {
						cat = ""
					}
					prepared = append(prepared, preparedImg{
						realPath: realPath,
						mime:     mime,
						ext:      importExt[mime],
						data:     data,
						title:    title,
						tags:     CleanTags(item.Tags),
						category: cat,
					})
				}

				importedSummary := make([]map[string]any, 0, len(prepared))
				canvasItems := make([]ImportedCanvasImage, 0, len(prepared))
				for _, p := range prepared {
					ext := p.ext
					if ext == "" {
						ext = strings.TrimPrefix(strings.ToLower(filepath.Ext(p.realPath)), ".")
					}
					var file string
					var dest string
					var f *os.File
					for range 8 {
						file = srcPrefix + "-" + strconv.FormatInt(time.Now().UnixMilli(), 36) + "-" +
							strconv.FormatUint(rand.Uint64(), 36)[:6] + "." + ext
						dest = filepath.Join(lib.imagesDir(), file)
						f, err = os.OpenFile(dest, os.O_WRONLY|os.O_CREATE|os.O_EXCL, 0o600)
						if err == nil {
							break
						}
					}
					if f == nil {
						return nil, fmt.Errorf("failed to allocate asset filename: %w", err)
					}
					if _, err := f.Write(p.data); err != nil {
						_ = f.Close()
						_ = os.Remove(dest)
						return nil, err
					}
					if err := f.Close(); err != nil {
						_ = os.Remove(dest)
						return nil, err
					}
					w, h, _ := imageSize(dest)
					meta := Meta{
						Model:          modelLabel,
						Prompt:         p.title,
						ConversationID: convID,
						ProjectID:      strings.TrimSpace(ec.ProjectID),
						MessageID:      strings.TrimSpace(ec.UserMessageID),
						Tags:           p.tags,
						Width:          w,
						Height:         h,
					}
					if p.category != "" {
						meta.Category = p.category
						meta.CategoryBy = "user"
					}
					lib.Record(file, meta)
					url := "chat-asset://images/" + file
					entry := map[string]any{
						"file":  file,
						"url":   url,
						"title": p.title,
					}
					if w > 0 && h > 0 {
						entry["width"] = w
						entry["height"] = h
					}
					importedSummary = append(importedSummary, entry)
					canvasItems = append(canvasItems, ImportedCanvasImage{
						File:   file,
						URL:    url,
						Title:  p.title,
						Data:   p.data,
						Width:  w,
						Height: h,
					})
				}

				res := map[string]any{
					"ok":            true,
					"importedCount": len(importedSummary),
					"images":        importedSummary,
				}
				if args.AddToCanvas && deps.AddToCanvas != nil && (deps.CanvasAvailable == nil || deps.CanvasAvailable()) {
					cr, err := deps.AddToCanvas(ec, strings.TrimSpace(args.DocID), strings.TrimSpace(args.CanvasTitle), canvasItems)
					if err != nil {
						res["canvasError"] = err.Error()
					} else {
						res["docId"] = cr.DocID
						res["studioType"] = cr.StudioType
						res["title"] = cr.Title
						res["itemCount"] = cr.ItemCount
						res["updatedItemIds"] = cr.UpdatedItemIDs
						res["changedCount"] = cr.ChangedCount
						res["openComments"] = cr.OpenComments
						res["headRevision"] = cr.HeadRevision
					}
				}
				return res, nil
			},
		},
	}
}
