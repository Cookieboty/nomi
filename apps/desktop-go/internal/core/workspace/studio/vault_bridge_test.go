package studio

import (
	"context"
	"errors"
	"testing"

	"github.com/Cookieboty/nomi-ai/apps/desktop-go/internal/core/foundation/pluginport"
)

type fakeBridgeRegistrar struct {
	specs map[string]pluginport.BridgeMethodSpec
}

func (f *fakeBridgeRegistrar) Register(spec pluginport.BridgeMethodSpec) {
	if f.specs == nil {
		f.specs = map[string]pluginport.BridgeMethodSpec{}
	}
	f.specs[spec.Method] = spec
}

type fakeVaultImages struct {
	items []VaultImageItem
	del   string
	cat   string
}

func (f *fakeVaultImages) ListImages() []VaultImageItem { return f.items }
func (f *fakeVaultImages) ReadImageDataURL(file string) (string, error) {
	return "data:image/png;base64,AA==", nil
}
func (f *fakeVaultImages) DeleteImage(file string) error {
	f.del = file
	return nil
}
func (f *fakeVaultImages) UpdateImageCategory(file, category string) error {
	f.cat = file + ":" + category
	return nil
}

func TestVaultBridgeMethodsPermissionsAndUserImageGuard(t *testing.T) {
	svc := New(Options{UserData: t.TempDir()})
	doc, err := svc.CreateDoc(CreateDocInput{StudioType: "markdown", Title: "Plan"})
	if err != nil {
		t.Fatalf("create doc: %v", err)
	}
	reg := &fakeBridgeRegistrar{}
	imgs := &fakeVaultImages{
		items: []VaultImageItem{{File: "nomi-abc.png", Source: "nomi", Category: "other"}},
	}
	RegisterVaultBridgeMethods(reg, svc, imgs)

	if spec := reg.specs["artifacts.listDocs"]; spec.RequiredPermission != "bridge:artifacts.read" {
		t.Fatalf("expected bridge:artifacts.read, got %q", spec.RequiredPermission)
	}
	if spec := reg.specs["artifacts.deleteDoc"]; spec.RequiredPermission != "bridge:artifacts.write" {
		t.Fatalf("expected bridge:artifacts.write, got %q", spec.RequiredPermission)
	}
	if spec := reg.specs["artifacts.readImageDataUrl"]; spec.RequiredPermission != "bridge:artifacts.read" {
		t.Fatalf("expected bridge:artifacts.read, got %q", spec.RequiredPermission)
	}
	if spec := reg.specs["artifacts.deleteImage"]; spec.RequiredPermission != "bridge:artifacts.write" {
		t.Fatalf("expected bridge:artifacts.write, got %q", spec.RequiredPermission)
	}

	call := pluginport.BridgeCallContext{
		Plugin: pluginport.InstalledPlugin{ID: "nomi.artifact-library"},
	}
	ctx := context.Background()

	listRes, err := reg.specs["artifacts.listDocs"].Handler(ctx, call, nil)
	if err != nil {
		t.Fatalf("listDocs: %v", err)
	}
	entries := listRes.([]StudioDocIndexEntry)
	if len(entries) != 1 || entries[0].ID != doc.ID {
		t.Fatalf("unexpected docs: %+v", entries)
	}

	if _, err := reg.specs["artifacts.readImageDataUrl"].Handler(ctx, call, map[string]any{"file": "user-secret.png"}); !errors.Is(err, ErrEscape) {
		t.Fatalf("expected ErrEscape for user- image, got %v", err)
	}
	if _, err := reg.specs["artifacts.readImageDataUrl"].Handler(ctx, call, map[string]any{"file": "../nomi-abc.png"}); !errors.Is(err, ErrEscape) {
		t.Fatalf("expected ErrEscape for traversal, got %v", err)
	}
	if _, err := reg.specs["artifacts.readImageDataUrl"].Handler(ctx, call, map[string]any{"file": "nomi-abc.png"}); err != nil {
		t.Fatalf("expected generated image read success, got %v", err)
	}
	if _, err := reg.specs["artifacts.deleteImage"].Handler(ctx, call, map[string]any{"file": "user-secret.png"}); !errors.Is(err, ErrEscape) {
		t.Fatalf("expected ErrEscape deleting user- image, got %v", err)
	}
	if _, err := reg.specs["artifacts.deleteImage"].Handler(ctx, call, map[string]any{"file": "nomi-abc.png"}); err != nil {
		t.Fatalf("delete generated image: %v", err)
	}
	if imgs.del != "nomi-abc.png" {
		t.Fatalf("expected deleted file nomi-abc.png, got %q", imgs.del)
	}
	if _, err := reg.specs["artifacts.updateImageCategory"].Handler(ctx, call, map[string]any{"file": "nomi-abc.png", "category": "landscape"}); err != nil {
		t.Fatalf("update category: %v", err)
	}
	if imgs.cat != "nomi-abc.png:landscape" {
		t.Fatalf("unexpected category update: %q", imgs.cat)
	}
	if _, err := reg.specs["artifacts.deleteDoc"].Handler(ctx, call, map[string]any{"docId": doc.ID}); err != nil {
		t.Fatalf("deleteDoc: %v", err)
	}
	if len(svc.ListDocs(ListFilter{})) != 0 {
		t.Fatalf("expected doc deleted")
	}
}
