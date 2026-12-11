package gwstore

import (
	"os"
	"path/filepath"
	"strings"
	"sync/atomic"
	"testing"
	"time"
)

func TestServiceRuntimeStartsGateway(t *testing.T) {
	dir := t.TempDir() // Dispose 等网关循环退出，TempDir 清理时不再有写入
	s := NewServiceForUserData(dir, nil, nil)
	var changed atomic.Int32
	// 端口 0 = 系统分配：默认 18721 在整仓并行 go test（或本机正跑着的 Nomi）下会被占用，是不稳定的根因
	port := 0
	s.AttachRuntime(RuntimeDeps{Root: dir, Lazy: true, Port: &port, Env: map[string]string{}})
	s.OnChange(func() { changed.Add(1) })
	if err := s.Init(); err != nil {
		t.Fatal(err)
	}
	s.Start()
	defer func() {
		// Dispose 等网关循环结束（Stop + sessions 落盘）后才返回
		s.Dispose()
		if _, err := os.Stat(filepath.Join(dir, "sessions.json")); err != nil {
			t.Errorf("sessions.json not flushed before Dispose returned: %v", err)
		}
	}()
	if !s.WhenReady(30 * time.Second) {
		t.Fatalf("not ready: %+v", s.Status())
	}
	if st := s.Status(); st.State != "running" || st.URL == "" {
		t.Fatalf("status %+v", st)
	}
	if ep := s.Endpoint("nomi"); ep == nil || ep.Token == "" {
		t.Fatalf("endpoint %+v", ep)
	}
	if r := s.NomiRoute("main"); r != nil {
		t.Fatalf("no models configured, want nil route, got %+v", r)
	}
	if rc := s.RuntimeConfig(); rc.Get("routePlan") != "active" || rc.Get("sessionsFile") == nil {
		t.Fatalf("runtimeConfig %s", rc)
	}

	// 熔断降级默认关闭；通过 SetOptions 开启并关闭后同步反映到 State 与 RuntimeConfig
	stDefault := s.State()
	if stDefault.Get("failoverEnabled") != false {
		t.Fatalf("expected default failoverEnabled=false, got %v", stDefault.Get("failoverEnabled"))
	}
	if s.RuntimeConfig().Get("failoverEnabled") != nil {
		t.Fatalf("expected runtimeConfig failoverEnabled unset by default, got %v", s.RuntimeConfig().Get("failoverEnabled"))
	}
	stOn, err := s.SetOptions(mustObj(t, `{"failoverEnabled":true}`))
	if err != nil {
		t.Fatal(err)
	}
	if stOn.Get("failoverEnabled") != true || s.RuntimeConfig().Get("failoverEnabled") != true {
		t.Fatalf("expected failoverEnabled=true in state and runtime, got state=%v runtime=%v",
			stOn.Get("failoverEnabled"), s.RuntimeConfig().Get("failoverEnabled"))
	}
	stOff, err := s.SetOptions(mustObj(t, `{"failoverEnabled":false}`))
	if err != nil {
		t.Fatal(err)
	}
	if stOff.Get("failoverEnabled") != false || s.RuntimeConfig().Get("failoverEnabled") != nil {
		t.Fatalf("expected failoverEnabled=false after toggle off, got state=%v runtime=%v",
			stOff.Get("failoverEnabled"), s.RuntimeConfig().Get("failoverEnabled"))
	}

	// helperModel 与 subrequestRouting 同步反映到 State 与 RuntimeConfig
	if stDefault.Get("subrequestRouting") != true {
		t.Fatalf("expected default subrequestRouting=true, got %v", stDefault.Get("subrequestRouting"))
	}
	stSub, err := s.SetOptions(mustObj(t, `{"helperModel":"p1/fast","subrequestRouting":false}`))
	if err != nil {
		t.Fatal(err)
	}
	rcSub := s.RuntimeConfig()
	if stSub.Get("helperModel") != "p1/fast" || rcSub.Get("helperModel") != "p1/fast" {
		t.Fatalf("expected helperModel in state and runtimeConfig, got state=%v rc=%v", stSub.Get("helperModel"), rcSub.Get("helperModel"))
	}
	if stSub.Get("subrequestRouting") != false || rcSub.Get("subrequestRouting") != false {
		t.Fatalf("expected subrequestRouting=false in state and runtimeConfig, got state=%v rc=%v", stSub.Get("subrequestRouting"), rcSub.Get("subrequestRouting"))
	}
}

func TestNomiRouteWithReasonExplainsFailures(t *testing.T) {
	ud := t.TempDir()
	s := newTestGateway(t, ud)
	defer s.Dispose()

	// 1. 尚未分配模型
	if r, reason := s.NomiRouteWithReason("chat"); r != nil || !strings.Contains(reason, "尚未给 Nomi 分配可用模型") {
		t.Fatalf("expected unassigned model reason, got r=%+v reason=%q", r, reason)
	}

	// 2. 分配了一个已停用的供应商：返回具体原因「已停用」
	res, err := s.UpsertProvider(mustObj(t, `{"name":"Amux AI","enabled":false,"urls":{"chat":"https://amux.example.com/v1"},"newKeys":[{"value":"sk-amux-123"}],"models":[{"id":"gpt-6.2-sol","enabled":true}]}`))
	if err != nil {
		t.Fatal(err)
	}
	pid, _ := res.Get("id").(string)
	// 先激活 Endpoint token 以便绕过未启动/无 token 分支，再断言模型路由失败原因
	_ = s.Endpoint("nomi")
	if err := s.SetAssignment("nomi", mustObj(t, `{"models":{"main":"`+pid+`/gpt-6.2-sol"}}`)); err != nil {
		t.Fatal(err)
	}
	if r, reason := s.NomiRouteWithReason("chat"); r != nil || !strings.Contains(reason, "已停用") {
		t.Fatalf("expected disabled provider reason, got r=%+v reason=%q", r, reason)
	}

	// 3. 启用供应商但移除所有协议地址：返回具体原因「没有可用的 Key 或协议地址」
	if _, err := s.UpsertProvider(mustObj(t, `{"id":"`+pid+`","name":"Amux AI","enabled":true,"urls":{"chat":""},"models":[{"id":"gpt-6.2-sol","enabled":true}]}`)); err != nil {
		t.Fatal(err)
	}
	if r, reason := s.NomiRouteWithReason("chat"); r != nil || !strings.Contains(reason, "没有可用的 Key 或协议地址") {
		t.Fatalf("expected no usable key/url reason, got r=%+v reason=%q", r, reason)
	}
}

func TestDisposeDoesNotFireOnChangeListeners(t *testing.T) {
	s := newTestGateway(t, t.TempDir())
	calls := 0
	s.OnChange(func() { calls++ })
	s.Dispose()
	if calls != 0 {
		t.Fatalf("Dispose fired OnChange %d times, want 0 (avoid shutdown main-thread tray deadlock)", calls)
	}
}
