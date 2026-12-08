package request

import (
	"strings"
	"testing"

	"github.com/Cookieboty/nomi-ai/apps/desktop-go/internal/gateway/ir"
	u "github.com/Cookieboty/nomi-ai/apps/desktop-go/internal/jsutil"
)

func TestMultimodalToolResultsSurviveEveryGatewayWire(t *testing.T) {
	body := u.NewObj("model", "test", "input", []any{
		u.NewObj("type", "function_call", "call_id", "call_image", "name", "view_image", "arguments", "{}"),
		u.NewObj("type", "function_call_output", "call_id", "call_image", "output", []any{u.NewObj("type", "input_text", "text", "original"), u.NewObj("type", "input_image", "image_url", "data:image/png;base64,AQID")}),
	})
	req := DecodeResponses(body)
	for _, wire := range ir.Wires {
		encoded := EncodeRequest(wire, req, nil, EncodeOptions{})
		if !strings.Contains(u.Stringify(encoded), "AQID") {
			t.Fatalf("%s dropped tool image: %s", wire, u.Stringify(encoded))
		}
		round := DecodeRequest(wire, encoded, DecodeOptions{})
		found := false
		for _, message := range round.Messages {
			for _, p := range message.Parts {
				if (p.Kind == "image" && p.Data != nil && *p.Data == "AQID") || (p.Kind == "tool_result" && len(p.Images) > 0) {
					found = true
				}
			}
		}
		if !found {
			t.Fatalf("%s dropped image on readback: %s", wire, u.Stringify(encoded))
		}
	}
}
