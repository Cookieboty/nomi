package knowledgehandlers

import (
	"context"
	"strings"
	"testing"

	"github.com/Cookieboty/nomi-ai/apps/desktop-go/internal/contract"
	"github.com/Cookieboty/nomi-ai/apps/desktop-go/internal/contract/gen"
)

type testSecretBox struct{}

func (testSecretBox) CanEncrypt() bool                    { return true }
func (testSecretBox) Encrypt(v, _ string) (string, error) { return "enc:" + v, nil }
func (testSecretBox) Decrypt(v string) string             { return strings.TrimPrefix(v, "enc:") }

func TestBotsBlackboardsConnectorsContractRoundtrip(t *testing.T) {
	router := contract.NewRouter()
	b := Wire(WireDeps{
		UserData: t.TempDir(),
		Router:   router,
		Secrets:  testSecretBox{},
	})
	if err := b.BotConnectors.Webhook.Start(0); err != nil {
		t.Fatalf("start webhook ephemeral: %v", err)
	}
	if err := b.Bots.Start(context.Background()); err != nil {
		t.Fatalf("start bots: %v", err)
	}
	t.Cleanup(func() { b.Stop() })

	// 1. NL compile -> bots.generateFromPrompt
	genRes := callOK[gen.BotsGenerateFromPromptOutput](t, router, "bots.generateFromPrompt", `{"prompt":"Monitor GitHub issues daily and ask me for approval"}`)
	if !genRes.Validation.Valid {
		t.Fatalf("generateFromPrompt failed: %+v", genRes)
	}

	// 2. Instantiate template (multi-bot Blackboard team)
	inst := callOK[[]gen.BotsInstantiateTemplateOutputItem](t, router, "bots.instantiateTemplate", `{"templateId":"intel-blackboard-team"}`)
	if len(inst) != 3 {
		t.Fatalf("instantiateTemplate expected 3 bots, got %d", len(inst))
	}

	// 3. List bots
	list := callOK[[]gen.BotsListOutputItem](t, router, "bots.list", `null`)
	if len(list) != 3 {
		t.Fatalf("bots.list expected 3, got %d", len(list))
	}

	// 4. Blackboard putEntry & listRevisions
	entry := callOK[gen.BlackboardsPutEntryOutput](t, router, "blackboards.putEntry", `{"boardId":"intel-board","key":"note/hello","value":{"msg":"hi"}}`)
	if entry.Version != 1 {
		t.Fatalf("blackboards.putEntry expected version 1, got %+v", entry)
	}
	revs := callOK[[]gen.BlackboardsListRevisionsOutputItem](t, router, "blackboards.listRevisions", `{"boardId":"intel-board"}`)
	if len(revs) != 1 {
		t.Fatalf("blackboards.listRevisions expected 1, got %d", len(revs))
	}

	// 5. Connectors create + webhookStatus
	conn := callOK[gen.ConnectorsCreateOutput](t, router, "connectors.create", `{"provider":"webhook","name":"Incoming Hook","enabled":true,"settings":{"routeId":"demo"}}`)
	if !conn.HasSecret {
		t.Fatalf("connectors.create expected secret generated, got %+v", conn)
	}
	st := callOK[gen.ConnectorsWebhookStatusOutput](t, router, "connectors.webhookStatus", `null`)
	if !st.Listening || len(st.Routes) != 1 {
		t.Fatalf("connectors.webhookStatus failed: %+v", st)
	}
}
