package studio

import (
	"context"
	"errors"
	"fmt"
	"os"
	"strings"

	"github.com/Cookieboty/nomi-ai/apps/desktop-go/internal/core/foundation/imgassets"
	"github.com/Cookieboty/nomi-ai/apps/desktop-go/internal/core/foundation/pluginport"
)

type VaultImageItem = pluginport.VaultImageItem
type VaultImagePort = pluginport.VaultImagePort

func mapVaultImageErr(err error) error {
	if err == nil {
		return nil
	}
	switch {
	case errors.Is(err, os.ErrNotExist):
		return ErrNotFound
	case errors.Is(err, os.ErrPermission):
		return ErrEscape
	default:
		return err
	}
}

// RegisterVaultBridgeMethods registers cross-document Artifact Library RPCs on the Plugin BridgeRouter.
// All endpoints require explicit `bridge:artifacts.read` or `bridge:artifacts.write` permission grants
// (TierSandboxed, deny-by-default) and are automatically blocked under Safe Mode.
func RegisterVaultBridgeMethods(
	br pluginport.BridgeRegistrar,
	svc *Service,
	images VaultImagePort,
) {
	if br == nil || svc == nil {
		return
	}

	registerBridgeSpec(br, "artifacts.listDocs", "bridge:artifacts.read", func(_ context.Context, _ pluginport.BridgeCallContext, params map[string]any) (any, error) {
		f, err := decodeParams[ListFilter](params)
		if err != nil {
			return nil, err
		}
		out := svc.ListDocs(f)
		if out == nil {
			return []StudioDocIndexEntry{}, nil
		}
		return out, nil
	})

	registerBridgeSpec(br, "artifacts.getDoc", "bridge:artifacts.read", func(_ context.Context, _ pluginport.BridgeCallContext, params map[string]any) (any, error) {
		docID := strings.TrimSpace(stringField(params, "docId"))
		if docID == "" {
			return nil, fmt.Errorf("%w: docId is required", ErrBadInput)
		}
		includePayloads := true
		if raw, ok := params["includePayloads"].(bool); ok {
			includePayloads = raw
		}
		version := 0
		if v, ok := params["version"].(float64); ok && v > 0 {
			version = int(v)
		}
		return svc.GetVersion(docID, version, includePayloads)
	})

	registerBridgeSpec(br, "artifacts.listRevisions", "bridge:artifacts.read", func(_ context.Context, _ pluginport.BridgeCallContext, params map[string]any) (any, error) {
		docID := strings.TrimSpace(stringField(params, "docId"))
		if docID == "" {
			return nil, fmt.Errorf("%w: docId is required", ErrBadInput)
		}
		out, err := svc.ListRevisions(docID)
		if err != nil {
			return nil, err
		}
		if out == nil {
			return []StudioRevision{}, nil
		}
		return out, nil
	})

	registerBridgeSpec(br, "artifacts.deleteDoc", "bridge:artifacts.write", func(_ context.Context, _ pluginport.BridgeCallContext, params map[string]any) (any, error) {
		docID := strings.TrimSpace(stringField(params, "docId"))
		if docID == "" {
			return nil, fmt.Errorf("%w: docId is required", ErrBadInput)
		}
		if err := svc.DeleteDoc(docID); err != nil {
			return nil, err
		}
		return map[string]any{"deleted": true}, nil
	})

	registerBridgeSpec(br, "artifacts.acceptRevision", "bridge:artifacts.write", func(_ context.Context, _ pluginport.BridgeCallContext, params map[string]any) (any, error) {
		in, err := decodeParams[struct {
			DocID   string   `json:"docId"`
			ItemIDs []string `json:"itemIds"`
		}](params)
		if err != nil {
			return nil, err
		}
		if strings.TrimSpace(in.DocID) == "" {
			return nil, fmt.Errorf("%w: docId is required", ErrBadInput)
		}
		return svc.AcceptRevision(in.DocID, in.ItemIDs)
	})

	registerBridgeSpec(br, "artifacts.restoreRevision", "bridge:artifacts.write", func(_ context.Context, call pluginport.BridgeCallContext, params map[string]any) (any, error) {
		in, err := decodeParams[struct {
			DocID    string `json:"docId"`
			Revision int    `json:"revision"`
		}](params)
		if err != nil {
			return nil, err
		}
		if strings.TrimSpace(in.DocID) == "" || in.Revision <= 0 {
			return nil, fmt.Errorf("%w: docId and positive revision are required", ErrBadInput)
		}
		return svc.RestoreRevision(in.DocID, in.Revision, pluginAuthor(call))
	})

	registerBridgeSpec(br, "artifacts.listImages", "bridge:artifacts.read", func(_ context.Context, _ pluginport.BridgeCallContext, _ map[string]any) (any, error) {
		if images == nil {
			return []VaultImageItem{}, nil
		}
		out := images.ListImages()
		if out == nil {
			return []VaultImageItem{}, nil
		}
		return out, nil
	})

	registerBridgeSpec(br, "artifacts.readImageDataUrl", "bridge:artifacts.read", func(_ context.Context, _ pluginport.BridgeCallContext, params map[string]any) (any, error) {
		if images == nil {
			return nil, ErrNotFound
		}
		file := strings.TrimSpace(stringField(params, "file"))
		if !isPublicGeneratedImage(file) {
			return nil, ErrEscape
		}
		dataURL, err := images.ReadImageDataURL(file)
		if err != nil {
			return nil, mapVaultImageErr(err)
		}
		return map[string]any{"dataUrl": dataURL}, nil
	})

	registerBridgeSpec(br, "artifacts.deleteImage", "bridge:artifacts.write", func(_ context.Context, _ pluginport.BridgeCallContext, params map[string]any) (any, error) {
		if images == nil {
			return nil, ErrNotFound
		}
		file := strings.TrimSpace(stringField(params, "file"))
		if !isPublicGeneratedImage(file) {
			return nil, ErrEscape
		}
		if err := images.DeleteImage(file); err != nil {
			return nil, mapVaultImageErr(err)
		}
		return map[string]any{"deleted": true}, nil
	})

	registerBridgeSpec(br, "artifacts.updateImageCategory", "bridge:artifacts.write", func(_ context.Context, _ pluginport.BridgeCallContext, params map[string]any) (any, error) {
		if images == nil {
			return nil, ErrNotFound
		}
		file := strings.TrimSpace(stringField(params, "file"))
		category := strings.TrimSpace(stringField(params, "category"))
		if !isPublicGeneratedImage(file) {
			return nil, ErrEscape
		}
		if category == "" {
			return nil, fmt.Errorf("%w: category is required", ErrBadInput)
		}
		if err := images.UpdateImageCategory(file, category); err != nil {
			return nil, mapVaultImageErr(err)
		}
		return map[string]any{"updated": true}, nil
	})
}

func isPublicGeneratedImage(file string) bool {
	if file == "" || strings.ContainsAny(file, `/\`) {
		return false
	}
	src := imgassets.SourceOf(file)
	return src != "" && src != "user"
}
