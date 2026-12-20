package igtools

import (
	"encoding/json"
	"strings"
	"testing"
)

func TestBrowserOpenSchemaAllowsDurableRecoveryWithoutURL(t *testing.T) {
	var schema map[string]any
	if err := json.Unmarshal([]byte(deskSchemas["browser_open"]), &schema); err != nil {
		t.Fatal(err)
	}
	if _, ok := schema["required"]; ok {
		t.Fatal("browser_open url must be optional for restart recovery")
	}
	props, ok := schema["properties"].(map[string]any)
	if !ok || !strings.Contains(props["url"].(map[string]any)["description"].(string), "恢复") {
		t.Fatalf("recovery guidance missing from schema: %+v", schema)
	}
}
