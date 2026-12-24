package delegate

import (
	"strings"
	"testing"

	u "github.com/Cookieboty/nomi-ai/apps/desktop-go/internal/jsutil"
)

func TestManagedResultBodyKeepsVideosApartFromImages(t *testing.T) {
	res := u.NewObj(
		"cli", "nomi",
		"status", "done",
		"summary", "做好了",
		"images", []any{"chat-asset://images/gen-1.png", "chat-asset://videos/nomi-2.mp4"},
		"videos", []any{"chat-asset://videos/nomi-1.mp4", "chat-asset://images/gen-9.png"},
	)
	if imgs := validDelegateImages(res); len(imgs) != 1 || imgs[0] != "chat-asset://images/gen-1.png" {
		t.Fatalf("images = %v", imgs)
	}
	if vids := validDelegateVideos(res); len(vids) != 1 || vids[0] != "chat-asset://videos/nomi-1.mp4" {
		t.Fatalf("videos = %v", vids)
	}
	body := formatManagedResultBody(res)
	if !strings.Contains(body, "![1](chat-asset://images/gen-1.png)") || !strings.Contains(body, "![video 1](chat-asset://videos/nomi-1.mp4)") {
		t.Fatalf("body = %q", body)
	}
	if strings.Contains(body, "nomi-2.mp4") || strings.Contains(body, "gen-9.png") {
		t.Fatalf("mismatched refs leaked: %q", body)
	}
}
