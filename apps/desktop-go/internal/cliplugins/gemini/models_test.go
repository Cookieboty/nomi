package gemini

import (
	"reflect"
	"testing"

	sh "github.com/Cookieboty/nomi-ai/apps/desktop-go/internal/cliplugins/shared"
	"github.com/Cookieboty/nomi-ai/apps/desktop-go/internal/jsutil"
)

func TestParseModelsCLIAndModelArgs(t *testing.T) {
	raw := `[
	  {"modelId":"auto","displayName":"Auto","description":"Auto model"},
	  {"modelId":"gemini-3.5-flash","displayName":"Gemini 3.5 Flash","contextLimits":{"inputTokens":1048576,"outputTokens":65536}},
	  {"modelId":"gemini-2.5-pro","displayName":"gemini-2.5-pro","contextLimits":{"inputTokens":1048576,"outputTokens":65536}}
	]`
	cat := ParseModelsCLI(raw)
	if cat.Get("backend") != "gemini" {
		t.Fatalf("backend = %v, want gemini", cat.Get("backend"))
	}
	models, _ := cat.Get("models").([]any)
	if len(models) != 2 {
		t.Fatalf("expected 2 concrete models (auto excluded), got %d", len(models))
	}
	first := util.AsObj(models[0])
	if first.Get("id") != "gemini-3.5-flash" || first.Get("label") != "Gemini 3.5 Flash" {
		t.Fatalf("unexpected first model: %s", util.Stringify(first))
	}
	if def := util.AsObj(cat.Get("defaultModel")); def == nil || def.Get("id") != "gemini-3.5-flash" {
		t.Fatalf("unexpected defaultModel: %s", util.Stringify(def))
	}
	if got := ModelArgs(sh.ModelArgsIn{Model: " gemini-3.5-flash "}); !reflect.DeepEqual(got, []string{"-m", "gemini-3.5-flash"}) {
		t.Fatalf("ModelArgs = %v", got)
	}
}
