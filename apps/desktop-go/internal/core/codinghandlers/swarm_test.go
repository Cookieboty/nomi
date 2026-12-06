package codinghandlers

import (
	"testing"

	"github.com/Cookieboty/nomi-ai/apps/desktop-go/internal/contract"
	"github.com/Cookieboty/nomi-ai/apps/desktop-go/internal/core/coding/swarm"
)

func TestRegisterSwarmAndErrorMapping(t *testing.T) {
	svc := swarm.New(swarm.Deps{
		Root:          t.TempDir(),
		InstalledCLIs: func() []string { return []string{"claude"} },
	})
	r := contract.NewRouter()
	RegisterSwarm(r, func() Swarm { return svc })

	// swarm.get 空返回 nil（线上序列化无非空 output）
	fr := callAccounts(t, r, "swarm.get", map[string]any{"conversationId": "missing"})
	if fr.T != "res" {
		t.Fatalf("expected res, got %+v", fr)
	}
	wire, err := contract.EncodeWire(fr)
	if err != nil {
		t.Fatal(err)
	}
	if string(wire) != `{"t":"res","id":"1","output":null}` && string(wire) != `{"t":"res","id":"1"}` {
		t.Fatalf("expected null/empty output on wire, got %s", wire)
	}

	// swarm.start 正常创建（含 preferredRunners）
	frStart := callAccounts(t, r, "swarm.start", map[string]any{
		"conversationId": "c1",
		"goal":           "重构",
		"preferredRunners": []map[string]any{
			{"cli": "claude", "source": "official", "model": "claude-opus-4-6", "reasoningEffort": "high"},
		},
	})
	if frStart.T != "res" {
		t.Fatalf("swarm.start failed: %+v", frStart)
	}
	cur := svc.GetByConversation("c1")
	if cur == nil || len(cur.PreferredRunners) != 1 || cur.PreferredRunners[0].Model != "claude-opus-4-6" {
		t.Fatalf("expected preferredRunners persisted on swarm, got %+v", cur)
	}

	// 重复启动同一会话返回 SWARM_ALREADY_ACTIVE
	frDup := callAccounts(t, r, "swarm.start", map[string]any{"conversationId": "c1", "goal": "重复"})
	if frDup.T != "err" || frDup.Error == nil || frDup.Error.Code != "SWARM_ALREADY_ACTIVE" {
		t.Fatalf("expected SWARM_ALREADY_ACTIVE, got %+v", frDup)
	}

	// swarm.stop 不存在返回 SWARM_NOT_FOUND
	frStop := callAccounts(t, r, "swarm.stop", map[string]any{"swarmId": "nope"})
	if frStop.T != "err" || frStop.Error == nil || frStop.Error.Code != "SWARM_NOT_FOUND" {
		t.Fatalf("expected SWARM_NOT_FOUND, got %+v", frStop)
	}

	// swarm.linkPeer / swarm.notifyPeer / swarm.inbox / swarm.ackNotification
	frLink := callAccounts(t, r, "swarm.linkPeer", map[string]any{
		"swarmId":        cur.ID,
		"conversationId": "c2",
		"title":          "移动端联调",
	})
	if frLink.T != "res" {
		t.Fatalf("swarm.linkPeer failed: %+v", frLink)
	}
	if len(svc.Get(cur.ID).LinkedPeers) != 1 {
		t.Fatalf("expected 1 linked peer, got %+v", svc.Get(cur.ID).LinkedPeers)
	}

	frNotify := callAccounts(t, r, "swarm.notifyPeer", map[string]any{
		"fromConversationId": "c1",
		"toConversationId":   "c2",
		"content":            "契约接口已完成更新",
		"kind":               "handoff",
	})
	if frNotify.T != "res" {
		t.Fatalf("swarm.notifyPeer failed: %+v", frNotify)
	}
	inbox := svc.Inbox("c2", false)
	if len(inbox) != 1 || inbox[0].Content != "契约接口已完成更新" {
		t.Fatalf("expected 1 inbox notification, got %+v", inbox)
	}
	frInbox := callAccounts(t, r, "swarm.inbox", map[string]any{"conversationId": "c2"})
	if frInbox.T != "res" {
		t.Fatalf("swarm.inbox failed: %+v", frInbox)
	}
	frAck := callAccounts(t, r, "swarm.ackNotification", map[string]any{
		"notificationId": inbox[0].ID,
		"status":         "acknowledged",
	})
	if frAck.T != "res" {
		t.Fatalf("swarm.ackNotification failed: %+v", frAck)
	}
	if len(svc.Inbox("c2", false)) != 0 {
		t.Fatalf("expected unread inbox empty after ack")
	}

	// swarm.clusters 返回连通编组与跨主通知轨迹
	frClusters := callAccounts(t, r, "swarm.clusters", nil)
	if frClusters.T != "res" {
		t.Fatalf("swarm.clusters failed: %+v", frClusters)
	}

	// swarm.setJoinable / swarm.joinables
	frSet := callAccounts(t, r, "swarm.setJoinable", map[string]any{
		"conversationId": "c3",
		"joinable":       true,
	})
	if frSet.T != "res" {
		t.Fatalf("swarm.setJoinable failed: %+v", frSet)
	}
	frJoinables := callAccounts(t, r, "swarm.joinables", map[string]any{})
	if frJoinables.T != "res" {
		t.Fatalf("swarm.joinables failed: %+v", frJoinables)
	}
	if len(svc.ListJoinables("")) != 1 || svc.ListJoinables("")[0].ConversationID != "c3" {
		t.Fatalf("expected c3 joinable, got %+v", svc.ListJoinables(""))
	}
}
