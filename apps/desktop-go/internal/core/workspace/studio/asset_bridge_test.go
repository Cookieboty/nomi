package studio

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestResolveStudioImageDataURL(t *testing.T) {
	ud := t.TempDir()
	projDir := t.TempDir()
	svc := New(Options{
		UserData: ud,
		ResolveProjectRoot: func(id string) string {
			if id == "p1" {
				return projDir
			}
			return ""
		},
	})
	doc, err := svc.CreateDoc(CreateDocInput{
		StudioType: "ui-canvas",
		Title:      "Images",
		ProjectID:  "p1",
		SessionID:  "c1",
	})
	if err != nil {
		t.Fatal(err)
	}
	pngBytes := []byte("\x89PNG\r\n\x1a\nfake")
	assetURL, err := svc.WriteAsset(doc.ID, "assets/shot.png", pngBytes)
	if err != nil {
		t.Fatal(err)
	}
	// Studio image item payload should be stored as .txt reference string
	doc, _, err = svc.UpsertItems(UpsertItemsInput{
		DocID: doc.ID,
		Items: []UpsertItemSpec{{
			Title:       "Shot",
			ContentType: "image",
			Payload:     assetURL,
		}},
	})
	if err != nil {
		t.Fatal(err)
	}
	for _, it := range doc.Items {
		if !strings.HasSuffix(it.PayloadRef, ".txt") {
			t.Fatalf("expected image payload ref to end with .txt, got %s", it.PayloadRef)
		}
	}
	dataURL, err := resolveStudioImageDataURL(svc, doc, assetURL)
	if err != nil || !strings.HasPrefix(dataURL, "data:image/png;base64,") {
		t.Fatalf("unexpected dataURL: %q err=%v", dataURL, err)
	}

	// Cross-doc ref rejected
	if _, err := resolveStudioImageDataURL(svc, doc, "studio-asset://other_doc/assets/shot.png"); err == nil {
		t.Fatal("expected cross-doc ref rejection")
	}

	// Referenced chat-asset allowed, unreferenced rejected
	chatImgDir := filepath.Join(ud, "chat", "images")
	if err := os.MkdirAll(chatImgDir, 0o700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(chatImgDir, "nomi-ref.png"), pngBytes, 0o600); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(chatImgDir, "nomi-other.png"), pngBytes, 0o600); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(chatImgDir, "user-private.png"), pngBytes, 0o600); err != nil {
		t.Fatal(err)
	}
	if _, err := resolveStudioImageDataURL(svc, doc, "chat-asset://images/nomi-other.png"); err == nil {
		t.Fatal("expected unreferenced chat-asset rejection")
	}
	doc, _, err = svc.UpsertItems(UpsertItemsInput{
		DocID: doc.ID,
		Items: []UpsertItemSpec{{
			Title:        "ChatImg",
			ContentType:  "image",
			Payload:      "chat-asset://images/nomi-ref.png",
			ThumbnailRef: "chat-asset://images/user-private.png",
		}},
	})
	if err != nil {
		t.Fatal(err)
	}
	if _, err := resolveStudioImageDataURL(svc, doc, "chat-asset://images/user-private.png"); err == nil {
		t.Fatal("a document reference cannot authorize access to private uploads")
	}
	chatDataURL, err := resolveStudioImageDataURL(svc, doc, "chat-asset://images/nomi-ref.png")
	if err != nil || !strings.HasPrefix(chatDataURL, "data:image/png;base64,") {
		t.Fatalf("unexpected chat dataURL: %q err=%v", chatDataURL, err)
	}
}
