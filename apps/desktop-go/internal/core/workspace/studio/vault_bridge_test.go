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

	// 未携带宿主确认令牌时不得直接删除图片，应返回 needsConfirmation + confirmToken
	imgPrompt, err := reg.specs["artifacts.deleteImage"].Handler(ctx, call, map[string]any{"file": "nomi-abc.png"})
	if err != nil {
		t.Fatalf("deleteImage prompt: %v", err)
	}
	imgMap := imgPrompt.(map[string]any)
	if imgMap["deleted"] != false || imgMap["needsConfirmation"] != true || imgs.del != "" {
		t.Fatalf("expected confirmation required before deleting image, got %+v del=%q", imgMap, imgs.del)
	}
	imgTok, _ := imgMap["confirmToken"].(string)
	if imgTok == "" {
		t.Fatal("expected confirmToken for deleteImage")
	}
	// 篡改插件 ID 或目标文件不能重放令牌
	otherCall := pluginport.BridgeCallContext{
		Plugin: pluginport.InstalledPlugin{ID: "other.plugin"},
	}
	replayOther, err := reg.specs["artifacts.deleteImage"].Handler(ctx, otherCall, map[string]any{"file": "nomi-abc.png", "confirmToken": imgTok})
	if err != nil || replayOther.(map[string]any)["deleted"] != false || imgs.del != "" {
		t.Fatalf("expected cross-plugin token replay rejected, got %+v err=%v", replayOther, err)
	}
	replayTarget, err := reg.specs["artifacts.deleteImage"].Handler(ctx, call, map[string]any{"file": "nomi-other.png", "confirmToken": imgTok})
	if err != nil || replayTarget.(map[string]any)["deleted"] != false || imgs.del != "" {
		t.Fatalf("expected cross-target token replay rejected, got %+v err=%v", replayTarget, err)
	}
	// 携带匹配令牌确认后执行删除，且令牌一次性失效
	delImgRes, err := reg.specs["artifacts.deleteImage"].Handler(ctx, call, map[string]any{"file": "nomi-abc.png", "confirmToken": imgTok})
	if err != nil || delImgRes.(map[string]any)["deleted"] != true {
		t.Fatalf("delete generated image with token: %+v err=%v", delImgRes, err)
	}
	if imgs.del != "nomi-abc.png" {
		t.Fatalf("expected deleted file nomi-abc.png, got %q", imgs.del)
	}
	imgs.del = ""
	replayUsed, err := reg.specs["artifacts.deleteImage"].Handler(ctx, call, map[string]any{"file": "nomi-abc.png", "confirmToken": imgTok})
	if err != nil || replayUsed.(map[string]any)["deleted"] != false || imgs.del != "" {
		t.Fatalf("expected consumed token replay rejected, got %+v err=%v", replayUsed, err)
	}

	if _, err := reg.specs["artifacts.updateImageCategory"].Handler(ctx, call, map[string]any{"file": "nomi-abc.png", "category": "landscape"}); err != nil {
		t.Fatalf("update category: %v", err)
	}
	if imgs.cat != "nomi-abc.png:landscape" {
		t.Fatalf("unexpected category update: %q", imgs.cat)
	}

	// 删除文档同样需要宿主一次性确认令牌
	docPrompt, err := reg.specs["artifacts.deleteDoc"].Handler(ctx, call, map[string]any{"docId": doc.ID})
	if err != nil {
		t.Fatalf("deleteDoc prompt: %v", err)
	}
	docMap := docPrompt.(map[string]any)
	if docMap["deleted"] != false || docMap["needsConfirmation"] != true || len(svc.ListDocs(ListFilter{})) != 1 {
		t.Fatalf("expected confirmation required before deleting doc, got %+v", docMap)
	}
	docTok, _ := docMap["confirmToken"].(string)
	if docMap["targetTitle"] != "Plan" || docTok == "" {
		t.Fatalf("expected targetTitle=Plan and confirmToken, got %+v", docMap)
	}
	delDocRes, err := reg.specs["artifacts.deleteDoc"].Handler(ctx, call, map[string]any{"docId": doc.ID, "confirmToken": docTok})
	if err != nil || delDocRes.(map[string]any)["deleted"] != true {
		t.Fatalf("deleteDoc with token: %+v err=%v", delDocRes, err)
	}
	if len(svc.ListDocs(ListFilter{})) != 0 {
		t.Fatalf("expected doc deleted")
	}
}
