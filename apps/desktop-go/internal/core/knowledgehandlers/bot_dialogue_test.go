package knowledgehandlers

import (
	"context"
	"strings"
	"testing"
	"time"

	"github.com/Cookieboty/nomi-ai/apps/desktop-go/internal/contract"
	"github.com/Cookieboty/nomi-ai/apps/desktop-go/internal/contract/gen"
	"github.com/Cookieboty/nomi-ai/apps/desktop-go/internal/core/foundation/deps"
)

func TestBotChatSuggestsButOnlyExplicitChoiceExecutes(t *testing.T) {
	r := contract.NewRouter()
	b := Wire(WireDeps{UserData: t.TempDir(), Router: r, Secrets: testSecretBox{}, Complete: func(ctx context.Context, msgs []deps.Msg) (string, error) {
		if !strings.Contains(msgs[0].Content, "Reports") || !strings.Contains(msgs[0].Content, "Notes") || strings.Contains(msgs[0].Content, "secret-prompt") {
			t.Errorf("wrong workflow context")
		}
		switch msgs[len(msgs)-1].Content {
		case "Help":
			return "Here is an example", nil
		case "Report":
			if len(msgs) != 4 || msgs[2].Content != "Here is an example" {
				t.Error("missing chat history")
			}
			return `{"reply":"Try reports","workflowId":"reports"}`, nil
		default:
			return `{"reply":"Which task?","workflowId":"unknown"}`, nil
		}
	}})
	t.Cleanup(func() { b.Stop() })
	if err := b.Bots.Start(context.Background()); err != nil {
		t.Fatal(err)
	}
	const definition = `{"id":"team","name":"Notes","enabled":true,"capabilities":{"allowedTools":["private"]},
 "playbook":{"schemaVersion":1,"nodes":[{"id":"main","type":"trigger","label":"Start","position":{"x":0,"y":0},"config":{"prompt":"secret-prompt"}}],"edges":[]},
 "workflows":[{"id":"reports","name":"Reports","description":"Prepare weekly reports","triggers":[{"id":"m","enabled":true,"kind":"manual"}],"capabilities":{},"playbook":{"schemaVersion":1,"nodes":[{"id":"second","type":"trigger","label":"Report","position":{"x":0,"y":0}}],"edges":[]}}]}`
	callOK[gen.BotsCreateOutput](t, r, "bots.create", definition)
	bot := callOK[gen.BotsGetOutput](t, r, "bots.get", `{"id":"team"}`)
	if len(bot.Workflows) != 1 || bot.Workflows[0].Id != "reports" {
		t.Fatalf("workflows not persisted: %+v", bot)
	}
	chat := callOK[gen.BotsChatOutput](t, r, "bots.chat", `{"botId":"team","message":"Help","chatOnly":true}`)
	if chat.WorkflowId != nil || chat.Reply != "Here is an example" {
		t.Fatalf("bad reply: %+v", chat)
	}
	suggested := callOK[gen.BotsChatOutput](t, r, "bots.chat", `{"botId":"team","message":"Report","chatOnly":false}`)
	if derefStr(suggested.WorkflowId) != "reports" {
		t.Fatalf("missing suggestion: %+v", suggested)
	}
	unknown := callOK[gen.BotsChatOutput](t, r, "bots.chat", `{"botId":"team","message":"What?","chatOnly":false}`)
	if unknown.WorkflowId != nil {
		t.Fatal("unknown suggestion accepted")
	}
	history := callOK[[]gen.BotsDialogueOutputItem](t, r, "bots.dialogue", `{"id":"team"}`)
	if len(history) != 3 || history[2].Reply != chat.Reply {
		t.Fatalf("bad history %+v", history)
	}
	if fr := callRouter(t, r, "bots.triggerManual", `{"botId":"team","workflowId":"gone"}`); fr.Error == nil {
		t.Fatal("unknown workflow executed")
	}
	if runs, err := b.Bots.ListRuns("team", 10); err != nil || len(runs) != 0 {
		t.Fatal("chat ran workflow")
	}
	result := callOK[gen.BotsTriggerManualOutput](t, r, "bots.triggerManual", `{"botId":"team","workflowId":"reports","payload":{"message":"Report"}}`)
	waitForCondition(t, 2*time.Second, func() bool {
		detail, err := b.Bots.GetRunDetail(result.Id)
		return err == nil && detail.Run.Status == "completed"
	})
	detail, err := b.Bots.GetRunDetail(result.Id)
	if err != nil || detail.Run.WorkflowID != "reports" || len(detail.Checkpoints) != 1 || detail.Checkpoints[0].NodeID != "second" || len(detail.Run.PlaybookSnapshot.Capabilities.AllowedTools) > 0 {
		t.Fatalf("wrong execution: %+v %v", detail, err)
	}
}
