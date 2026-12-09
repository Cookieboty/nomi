package extensions

import (
	"context"
	"os"
	"path/filepath"
	"testing"
)

func TestPluginMcpServersListedButNotPersisted(t *testing.T) {
	dir := t.TempDir()
	svc := New(Deps{Root: dir, SkillsRoot: filepath.Join(dir, "skills")})
	svc.SetPluginMcpServers([]PluginMcpInput{{
		PluginID: "demo.plugin",
		Entry:    "mcp/demo.json",
		RawJSON:  `{"name":"Demo MCP","transport":"stdio","command":"echo","args":["hi"]}`,
		Dir:      dir,
	}})
	list := svc.ListMcp()
	servers, _ := list["servers"].([]any)
	if len(servers) != 1 {
		t.Fatalf("expected plugin server in list, got %#v", list["servers"])
	}
	if _, err := os.Stat(filepath.Join(dir, "mcp.json")); err == nil {
		b, _ := os.ReadFile(filepath.Join(dir, "mcp.json"))
		if len(b) > 0 && string(b) != "[]" && string(b) != "null" {
			t.Fatalf("plugin server leaked into mcp.json: %s", b)
		}
	}
	id := ""
	svc.mu.Lock()
	if len(svc.pluginServers) == 1 {
		id = svc.pluginServers[0].ID
		if svc.pluginServers[0].Enabled {
			t.Fatal("plugin MCP should stay disabled until the user enables it")
		}
		if svc.pluginServers[0].Origin != "plugin" {
			t.Fatalf("origin = %q", svc.pluginServers[0].Origin)
		}
	}
	svc.mu.Unlock()
	if id == "" {
		t.Fatal("missing plugin server")
	}
	if !svc.Toggle(context.Background(), id, true) {
		t.Fatal("toggle failed")
	}
	svc.mu.Lock()
	if !svc.pluginServers[0].Enabled {
		t.Fatal("toggle should enable plugin server")
	}
	svc.mu.Unlock()
	if svc.Remove(context.Background(), id) {
		t.Fatal("plugin server should not be removable from the user list")
	}
	svc.SetPluginMcpServers(nil)
	list = svc.ListMcp()
	servers, _ = list["servers"].([]any)
	if len(servers) != 0 {
		t.Fatalf("disabled plugin should drop its MCP servers, got %#v", servers)
	}
}
