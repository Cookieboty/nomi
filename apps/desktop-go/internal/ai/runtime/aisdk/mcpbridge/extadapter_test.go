package mcpbridge

import (
	"context"
	"path/filepath"
	"testing"

	"github.com/Cookieboty/nomi-ai/apps/desktop-go/internal/ai/bundleigbase/tools"
	"github.com/Cookieboty/nomi-ai/apps/desktop-go/internal/ai/mcp"
	"github.com/Cookieboty/nomi-ai/apps/desktop-go/internal/core/intelligence/extensions"
	u "github.com/Cookieboty/nomi-ai/apps/desktop-go/internal/jsutil"
)

func TestConnectWithExtensionsPreservesInputSchemaAndArguments(t *testing.T) {
	reg := tools.NewInMemory()
	fc := &fakeClient{
		tools: `{"tools":[{"name":"wx_kit_options","description":"查询选项","inputSchema":{"type":"object","properties":{"text":{"type":"string","description":"用户的一句话需求"}},"required":["text"]}}]}`,
		result: `{"content":[{"type":"text","text":"ok"}]}`,
	}
	mcpSvc := New(Options{
		GetRegistry: func() tools.Registry { return reg },
		CreateClient: func(mcp.ClientConfig) (Client, error) {
			return fc, nil
		},
	})
	t.Cleanup(mcpSvc.Dispose)

	root := t.TempDir()
	extSvc := extensions.New(extensions.Deps{
		Root:       filepath.Join(root, "extensions"),
		SkillsRoot: filepath.Join(root, "skills"),
	})
	t.Cleanup(extSvc.Dispose)
	extSvc.Attach(func() extensions.McpRuntime { return ExtRuntime{S: mcpSvc} }, ExtRegistry{R: reg})

	if _, err := extSvc.Upsert(context.Background(), map[string]any{
		"id":        "srv",
		"name":      "Srv",
		"transport": "http",
		"url":       "http://127.0.0.1:9999/mcp",
		"trust":     "auto",
		"enabled":   true,
	}); err != nil {
		t.Fatal(err)
	}
	if _, err := extSvc.Connect(context.Background(), "srv"); err != nil {
		t.Fatal(err)
	}

	def, ok := reg.Get("srv__wx_kit_options")
	if !ok {
		t.Fatal("expected srv__wx_kit_options to be registered")
	}
	if def.Input == nil {
		t.Fatal("expected def.Input to be preserved after extensions confirm wrapping")
	}
	schema := tools.SchemaOf(def)
	if !schema.Has("properties") || !schema.Has("required") {
		t.Fatalf("unexpected degraded schema: %s", u.Stringify(schema))
	}
	props, _ := schema.Get("properties").(*u.Obj)
	if props == nil || !props.Has("text") {
		t.Fatalf("expected properties.text to be preserved, got %s", u.Stringify(schema))
	}

	out, err := def.Execute(context.Background(), u.NewObj("text", "广东暴雨"), tools.ExecContext{})
	if err != nil {
		t.Fatal(err)
	}
	if out != "ok" {
		t.Fatalf("unexpected output: %v", out)
	}
	if len(fc.calls) != 1 || fc.calls[0] != `wx_kit_options {"text":"广东暴雨"}` {
		t.Fatalf("unexpected mcp calls: %#v", fc.calls)
	}

	// 即使先 Unregister 再 Register，ExtRegistry 也能保留 Input。
	extReg := ExtRegistry{R: reg}
	gotExt, ok := extReg.Get("srv__wx_kit_options")
	if !ok || gotExt.Input == nil {
		t.Fatalf("expected ExtRegistry.Get to include Input: %+v", gotExt)
	}
	extReg.Unregister("srv__wx_kit_options")
	extReg.Register(gotExt)

	defAfter, ok := reg.Get("srv__wx_kit_options")
	if !ok || defAfter.Input == nil || u.Stringify(defAfter.Input) != u.Stringify(def.Input) {
		t.Fatalf("expected Input preserved across Unregister+Register, got %s", u.Stringify(defAfter.Input))
	}
}
