package settings_test

import (
	"encoding/json"
	"os"
	"path/filepath"
	"testing"

	"github.com/Cookieboty/nomi-ai/apps/desktop-go/internal/core/app/mobilecp"
	"github.com/Cookieboty/nomi-ai/apps/desktop-go/internal/core/app/settings"
)

func TestSettingsAndMobileCPPreserveEachOther(t *testing.T) {
	path := filepath.Join(t.TempDir(), "settings.json")
	st := settings.New(path)
	mcp := mobilecp.NewSettingsStore(path)

	if err := st.SetMascotRenderer("rive"); err != nil {
		t.Fatalf("SetMascotRenderer: %v", err)
	}
	if err := mcp.Update(func(next map[string]any) {
		next["allowPhone"] = true
		next["port"] = 18443
	}); err != nil {
		t.Fatalf("mobilecp.Update: %v", err)
	}
	// settings.Store must re-read disk so it does not wipe mobileCp changes made after New().
	if err := st.SetActiveCharacter("official:nomi"); err != nil {
		t.Fatalf("SetActiveCharacter: %v", err)
	}

	raw, err := os.ReadFile(path)
	if err != nil {
		t.Fatalf("ReadFile: %v", err)
	}
	var doc map[string]any
	if err := json.Unmarshal(raw, &doc); err != nil {
		t.Fatalf("Unmarshal: %v", err)
	}
	mascot, _ := doc["mascot"].(map[string]any)
	if mascot["renderer"] != "rive" || mascot["activeCharacter"] != "official:nomi" {
		t.Fatalf("mascot lost fields: %+v", mascot)
	}
	mobile, _ := doc["mobileCp"].(map[string]any)
	if mobile["allowPhone"] != true || mobile["port"] != float64(18443) {
		t.Fatalf("mobileCp lost fields: %+v", mobile)
	}
}
