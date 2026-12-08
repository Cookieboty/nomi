package airouter

import (
	blm "github.com/Cookieboty/nomi-ai/apps/desktop-go/internal/ai/bundleigbase/llm"
	"testing"
)

func TestManagedActiveImagesDoNotDuplicateCurrentOriginal(t *testing.T) {
	a := blm.ChatImage{Mime: "image/png", Data: "conversation-attachment:a"}
	b := blm.ChatImage{Mime: "image/jpeg", Data: "conversation-attachment:a"}
	c := blm.ChatImage{Mime: "image/png", Data: "conversation-attachment:c"}
	out := mergeManagedImages([]blm.ChatImage{a}, []blm.ChatImage{b, c})
	if len(out) != 2 || out[0].Mime != "image/png" || out[1].Data != c.Data {
		t.Fatal(out)
	}
}
