package extensions

import (
	"context"
	"errors"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"testing"
)

func remoteService(t *testing.T) (*Service, *operationRuntime) {
	t.Helper()
	root := t.TempDir()
	s := New(Deps{Root: filepath.Join(root, "extensions"), SkillsRoot: filepath.Join(root, "skills")})
	runtime := &operationRuntime{}
	s.Attach(func() McpRuntime { return runtime }, operationRegistry{})
	if _, err := s.Upsert(context.Background(), map[string]any{"id": "remote", "name": "Remote", "transport": "http", "url": "https://mcp.example.com/mcp"}); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(s.Dispose)
	return s, runtime
}

// 列表只读：不为没用过授权的服务新建会话（不读盘解密），有授权记录时如实标出
func TestListMcpDoesNotCreateOAuthSessions(t *testing.T) {
	s, _ := remoteService(t)
	has := func() bool {
		s.mu.Lock()
		defer s.mu.Unlock()
		return s.hasAuthorization(s.find("remote"))
	}
	s.ListMcp()
	s.mu.Lock()
	sessions := len(s.oauth)
	s.mu.Unlock()
	if sessions != 0 || has() {
		t.Fatalf("list created %d sessions, hasAuthorization=%v", sessions, has())
	}
	file := oauthFile(s.d.Root, "remote")
	if err := os.MkdirAll(filepath.Dir(file), 0o700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(file, []byte("enc:x"), 0o600); err != nil {
		t.Fatal(err)
	}
	s.ListMcp()
	s.mu.Lock()
	sessions = len(s.oauth)
	s.mu.Unlock()
	if sessions != 0 || !has() {
		t.Fatalf("stored authorization: sessions=%d hasAuthorization=%v", sessions, has())
	}
}

func TestDisconnectReleasesClosingMarker(t *testing.T) {
	s, _ := remoteService(t)
	s.Disconnect(context.Background(), "remote")
	s.mu.Lock()
	defer s.mu.Unlock()
	if len(s.closing) != 0 {
		t.Fatalf("closing markers left behind: %d", len(s.closing))
	}
}

// 远程连接失败：认得出的原因照常提示，认不出的原始报错换成通用提示
func TestRemoteConnectErrorKeepsKnownReasons(t *testing.T) {
	s, runtime := remoteService(t)
	generic := T("ui.foundation.mcp-remote-connection-failed")
	for _, tc := range []struct {
		err     string
		generic bool
	}{
		{"fetch failed: ECONNREFUSED", false},
		{"HTTP 401 unauthorized", false},
		{"request timed out", false},
		{"server said: <html>secret body</html>", true},
	} {
		runtime.connect = func(context.Context, McpConnectConfig) error { return errors.New(tc.err) }
		_, _ = s.Connect(context.Background(), "remote")
		s.mu.Lock()
		live := s.live["remote"]
		s.mu.Unlock()
		if live.Status != "error" || (live.Error == generic) != tc.generic {
			t.Fatalf("%q → %+v", tc.err, live)
		}
		if strings.Contains(live.Error, "secret body") {
			t.Fatalf("raw remote error leaked: %q", live.Error)
		}
	}
}

type trustTestRuntime struct {
	operationRuntime
	servers []McpServerInfo
}

func (r *trustTestRuntime) ListServers() []McpServerInfo { return r.servers }

type trustTestRegistry struct {
	mu    sync.Mutex
	tools map[string]ToolDef
}

func (r *trustTestRegistry) Get(n string) (ToolDef, bool) {
	r.mu.Lock()
	defer r.mu.Unlock()
	d, ok := r.tools[n]
	return d, ok
}
func (r *trustTestRegistry) Register(d ToolDef) {
	r.mu.Lock()
	defer r.mu.Unlock()
	r.tools[d.Name] = d
}
func (r *trustTestRegistry) Unregister(n string) {
	r.mu.Lock()
	defer r.mu.Unlock()
	delete(r.tools, n)
}

type trustTestConfirm struct {
	calls int
}

func (c *trustTestConfirm) PermissionMode() string { return "auto" }
func (c *trustTestConfirm) Authorize(context.Context, AuthorizeReq) string {
	c.calls++
	return "allowed"
}

func TestTrustOnlyUpsertAndBatchRewrapWithoutReconnect(t *testing.T) {
	root := t.TempDir()
	confirm := &trustTestConfirm{}
	s := New(Deps{Root: filepath.Join(root, "extensions"), SkillsRoot: filepath.Join(root, "skills"), Confirm: confirm})
	t.Cleanup(s.Dispose)

	reg := &trustTestRegistry{tools: map[string]ToolDef{
		"s1__ping": {
			Name:        "s1__ping",
			Description: "ping",
			ReadOnly:    true,
			Execute:     func(context.Context, any) (any, error) { return "pong", nil },
		},
	}}
	rt := &trustTestRuntime{
		servers: []McpServerInfo{{ID: "s1", ToolNames: []string{"s1__ping"}}},
	}
	s.Attach(func() McpRuntime { return rt }, reg)

	if _, err := s.Upsert(context.Background(), map[string]any{
		"id": "s1", "name": "S1", "transport": "http", "url": "https://s1.example.com/mcp", "trust": "ask", "enabled": true,
	}); err != nil {
		t.Fatal(err)
	}
	if _, err := s.Upsert(context.Background(), map[string]any{
		"id": "s2", "name": "S2", "transport": "http", "url": "https://s2.example.com/mcp", "trust": "ask", "enabled": false,
	}); err != nil {
		t.Fatal(err)
	}
	if _, err := s.Connect(context.Background(), "s1"); err != nil {
		t.Fatal(err)
	}
	if rt.callCount() != 1 {
		t.Fatalf("connect calls = %d, want 1", rt.callCount())
	}
	def, _ := reg.Get("s1__ping")
	if _, err := def.Execute(context.Background(), nil); err != nil {
		t.Fatal(err)
	}
	if confirm.calls != 1 {
		t.Fatalf("expected Authorize called under trust=ask, got %d", confirm.calls)
	}

	// 只改 trust 时，s1 保持 connected 且不重连，并原地去掉只读工具的确认
	if _, err := s.Upsert(context.Background(), map[string]any{"id": "s1", "trust": "read-auto"}); err != nil {
		t.Fatal(err)
	}
	if rt.callCount() != 1 || rt.disconnectCount() != 0 {
		t.Fatalf("trust-only upsert reconnected: calls=%d disconnects=%d", rt.callCount(), rt.disconnectCount())
	}
	def, _ = reg.Get("s1__ping")
	if _, err := def.Execute(context.Background(), nil); err != nil {
		t.Fatal(err)
	}
	if confirm.calls != 1 {
		t.Fatalf("expected no Authorize under trust=read-auto, got %d", confirm.calls)
	}

	// 批量修改确认方式：s1 与 s2 一次落盘更新，s1 依然不重连
	n, err := s.SetTrustBatch([]string{"s1", "s2"}, "ask")
	if err != nil || n != 2 {
		t.Fatalf("SetTrustBatch = (%d, %v), want (2, nil)", n, err)
	}
	if rt.callCount() != 1 || rt.disconnectCount() != 0 {
		t.Fatalf("SetTrustBatch reconnected: calls=%d disconnects=%d", rt.callCount(), rt.disconnectCount())
	}
	def, _ = reg.Get("s1__ping")
	if _, err := def.Execute(context.Background(), nil); err != nil {
		t.Fatal(err)
	}
	if confirm.calls != 2 {
		t.Fatalf("expected Authorize restored after SetTrustBatch(ask), got %d", confirm.calls)
	}
	if s2 := s.find("s2"); s2 == nil || s2.Trust != "ask" {
		t.Fatalf("s2 trust = %+v", s2)
	}
}
