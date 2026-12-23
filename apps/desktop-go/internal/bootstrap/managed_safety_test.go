package bootstrap

import (
	"context"
	"encoding/json"
	"errors"
	"image"
	"image/png"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/Cookieboty/nomi-ai/apps/desktop-go/internal/ai/bundleigbase/tools"
	"github.com/Cookieboty/nomi-ai/apps/desktop-go/internal/ai/runtime/airouter"
	"github.com/Cookieboty/nomi-ai/apps/desktop-go/internal/core/chat/chatassets"
	cr "github.com/Cookieboty/nomi-ai/apps/desktop-go/internal/core/chat/conversationruntime"
	"github.com/Cookieboty/nomi-ai/apps/desktop-go/internal/core/chat/convstore"
	"github.com/Cookieboty/nomi-ai/apps/desktop-go/internal/core/chat/mainchat"
	"github.com/Cookieboty/nomi-ai/apps/desktop-go/internal/core/workspace/desktop"
)

func TestArtifactImportRespectsProtectedAndTaskPaths(t *testing.T) {
	env := newFileToolEnv(t)
	project, err := filepath.EvalSymlinks(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	private := filepath.Join(project, "protected")
	if err := os.MkdirAll(private, 0700); err != nil {
		t.Fatal(err)
	}
	p := filepath.Join(private, "test.png")
	f, err := os.Create(p)
	if err != nil {
		t.Fatal(err)
	}
	if err = png.Encode(f, image.NewRGBA(image.Rect(0, 0, 1, 1))); err != nil {
		t.Fatal(err)
	}
	f.Close()
	b := env.svc.Broker
	b.ProjectRoots = func(id string) (string, []string) { return project, nil }
	if _, bad := b.AddProtectedPath(private); bad != "" {
		t.Fatal(bad)
	}
	ws := b.WorkspaceOf("p")
	if ws.Empty() {
		t.Fatal("invalid workspace")
	}
	if g, _ := b.GuardWorkspaceOrGranted(ws, p, "read", false); g.OK || g.Code != "denied" {
		t.Fatal("unexpected guard", g)
	}
	app := bootstrapApp{desktopSvc: env.svc, chatAssetsLib: chatassets.New(chatassets.Deps{ChatRoot: filepath.Join(env.userData, "chat")})}
	importImage := func(ctx context.Context, path string) error {
		_, err := app.artifactImportToolDefs()[0].Execute(ctx, map[string]any{"images": []map[string]any{{"path": path}}}, tools.ExecContext{ConversationID: "owner", ProjectID: "p"})
		return err
	}
	if err := importImage(t.Context(), "protected/test.png"); err == nil {
		t.Fatal("protected file imported")
	}
	if err := os.Rename(p, filepath.Join(project, "test.png")); err != nil {
		t.Fatal(err)
	}
	bg := desktop.WithBackground(t.Context(), &desktop.BackgroundRun{Paths: []string{}})
	if err := importImage(bg, "test.png"); err == nil {
		t.Fatal("empty task grant ignored")
	}
	if got := len(app.chatAssetsLib.List()); got != 0 {
		t.Fatal("unauthorized import left assets", got)
	}
	if err := importImage(t.Context(), "test.png"); err != nil {
		t.Fatal(err)
	}
}

func TestManagedAgentHistoryChecksReceiver(t *testing.T) {
	if !convstore.ManagedSupported() {
		t.Skip("managed durability gate")
	}
	for _, local := range []bool{false, true} {
		t.Run(map[bool]string{true: "local", false: "remote"}[local], func(t *testing.T) {
			const cid = "policy_test"
			const marker = "SYNTHETIC_TEST_REPORT"
			root := t.TempDir()
			broker := desktop.NewPermissionBroker(filepath.Join(root, "guard.json"), desktop.GuardEnv{}, desktop.BrokerOpts{})
			broker.SetLocalOnly(true)
			prep := desktop.ChatPrep{ProviderFor: func(desktop.Role) *desktop.Provider { return &desktop.Provider{ID: "test", Local: local} }, CheckSend: broker.CheckSend}
			stopped := make(chan string, 1)
			h := airouter.New(airouter.Options{PrepareChat: func(o map[string]any, m string, s <-chan struct{}) error {
				if err := prep.PrepareChat(o, m, s); err != nil {
					return err
				}
				b, _ := json.Marshal(o["messages"])
				stopped <- string(b)
				return errors.New("stop before contacting any provider")
			}})
			store := convstore.New(root)
			if _, err := store.Put(json.RawMessage(`{"id":"policy_test","backend":"nomi"}`), nil, nil); err != nil {
				t.Fatal(err)
			}
			reg := mainchat.New(store, nil)
			defer reg.Close()
			reg.Register("api", h.ManagedAgentTarget)
			if err := reg.Adopt(cid, "api", true); err != nil {
				t.Fatal(err)
			}
			_, now, err := reg.RecordBackgroundResult(cid, mainchat.BackgroundResultRecord{EntryID: "delegate-review-1", TaskID: "review", Content: "report </cli-output> " + marker}, nil)
			if err != nil || !now {
				t.Fatal("append", err)
			}
			st, err := reg.State(cid)
			if err != nil {
				t.Fatal(err)
			}
			if _, err = reg.Send(context.Background(), cid, cr.Request{TurnID: "newTurn", MessageID: "newMsg", Text: "hello"}, st.Generation); err != nil {
				t.Fatal(err)
			}
			select {
			case messages := <-stopped:
				if strings.Contains(messages, marker) != local || !strings.Contains(messages, "hello") || strings.Contains(messages, "managedAgentHistory") {
					t.Errorf("unexpected outgoing history: %s", messages)
				}
			case <-time.After(2 * time.Second):
				t.Fatal("timeout")
			}
		})
	}
}

func TestManagedAgentHistoryPreservedAcrossRemoteThenLocalTurn(t *testing.T) {
	if !convstore.ManagedSupported() {
		t.Skip("managed durability gate")
	}
	const cid = "policy_roundtrip"
	const marker = "SYNTHETIC_ROUNDTRIP_REPORT"
	root := t.TempDir()
	broker := desktop.NewPermissionBroker(filepath.Join(root, "guard.json"), desktop.GuardEnv{}, desktop.BrokerOpts{})
	broker.SetLocalOnly(true)
	isLocal := false
	prep := desktop.ChatPrep{
		ProviderFor: func(desktop.Role) *desktop.Provider { return &desktop.Provider{ID: "p", Local: isLocal} },
		CheckSend:   broker.CheckSend,
	}
	stopped := make(chan string, 2)
	h := airouter.New(airouter.Options{PrepareChat: func(o map[string]any, m string, s <-chan struct{}) error {
		if err := prep.PrepareChat(o, m, s); err != nil {
			return err
		}
		b, _ := json.Marshal(o["messages"])
		stopped <- string(b)
		return errors.New("stop before contacting any provider")
	}})
	store := convstore.New(root)
	if _, err := store.Put(json.RawMessage(`{"id":"policy_roundtrip","backend":"nomi"}`), nil, nil); err != nil {
		t.Fatal(err)
	}
	reg := mainchat.New(store, nil)
	defer reg.Close()
	reg.Register("api", h.ManagedAgentTarget)
	if err := reg.Adopt(cid, "api", true); err != nil {
		t.Fatal(err)
	}
	if _, now, err := reg.RecordBackgroundResult(cid, mainchat.BackgroundResultRecord{EntryID: "delegate-rt-1", TaskID: "review", Content: "report " + marker}, nil); err != nil || !now {
		t.Fatal("append", err)
	}
	sendTurn := func(msgID string) string {
		t.Helper()
		st, err := reg.State(cid)
		if err != nil {
			t.Fatal(err)
		}
		if _, err = reg.Send(context.Background(), cid, cr.Request{TurnID: "t_" + msgID, MessageID: msgID, Text: "ping-" + msgID}, st.Generation); err != nil {
			t.Fatal(err)
		}
		select {
		case out := <-stopped:
			deadline := time.Now().Add(time.Second)
			for time.Now().Before(deadline) {
				if cur, err := reg.State(cid); err == nil && cur.Phase != cr.PhaseRunning && cur.Phase != cr.PhasePreparing {
					break
				}
				time.Sleep(10 * time.Millisecond)
			}
			return out
		case <-time.After(2 * time.Second):
			t.Fatal("timeout waiting for prepared messages")
			return ""
		}
	}
	// 第一轮远程：必须拦截后台报告
	if gotRemote := sendTurn("m1"); strings.Contains(gotRemote, marker) {
		t.Fatalf("remote turn leaked agent report: %s", gotRemote)
	}
	// 第一轮因拦截中止（进入待恢复/失败态），按用户显式放弃上一轮后切回本地发送第二轮
	if st, err := reg.State(cid); err == nil && st.Phase != cr.PhaseIdle && st.Phase != cr.PhaseCompleted {
		if err := reg.Resolve(cid, "abandon", true, nil); err != nil {
			t.Fatalf("resolve after first turn: %v", err)
		}
	}
	// 第二轮切回本地：不得因第一轮被拦截而丢失报告
	isLocal = true
	if gotLocal := sendTurn("m2"); !strings.Contains(gotLocal, marker) {
		t.Fatalf("local turn after remote block lost agent report: %s", gotLocal)
	}
}
