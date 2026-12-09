package shellhandlers_test

import (
	"context"
	"encoding/json"
	"strings"
	"testing"

	"github.com/Cookieboty/nomi-ai/apps/desktop-go/internal/contract"
	"github.com/Cookieboty/nomi-ai/apps/desktop-go/internal/core/shellhandlers"
	"github.com/Cookieboty/nomi-ai/apps/desktop-go/internal/procs"
)

func TestAgents26Handlers(t *testing.T) {
	dir := t.TempDir()
	r := contract.NewRouter()
	shellhandlers.Install(shellhandlers.Deps{
		UserData:    dir,
		Router:      r,
		SystemLangs: []string{"zh-CN"},
	})
	procs.Install(r)

	ch := make(chan contract.ServerFrame, 32)
	s := r.NewSession(context.Background(), contract.Caller{Surface: "chat"}, func(f contract.ServerFrame) { ch <- f })
	defer s.Close()

	res := callRouter(t, s, ch, `{"t":"req","id":"1","kind":"call","name":"customAgents.templates"}`)
	if res.T != "res" {
		t.Fatalf("customAgents.templates failed: %+v", res)
	}

	res = callRouter(t, s, ch, `{"t":"req","id":"2","kind":"call","name":"customAgents.save","input":{"id":"reviewer","name":"Reviewer","source":"user","enabled":true,"systemPrompt":"Review {{target}}.","outputStyle":"concise","model":{"providerId":"openai","modelId":"gpt-4o","temperature":0.2},"tools":{"memoryPolicy":"shared"},"appearance":{},"updatedAt":0}}`)
	if res.T != "res" {
		t.Fatalf("customAgents.save failed: %+v", res)
	}

	res = callRouter(t, s, ch, `{"t":"req","id":"3","kind":"call","name":"customAgents.renderPrompt","input":{"id":"reviewer","variables":{"target":"diff"}}}`)
	if res.T != "res" {
		t.Fatalf("customAgents.renderPrompt failed: %+v", res)
	}
	rawRendered, _ := json.Marshal(res.Output)
	var rendered struct {
		RenderedPrompt string `json:"renderedPrompt"`
	}
	if err := json.Unmarshal(rawRendered, &rendered); err != nil || !strings.Contains(rendered.RenderedPrompt, "Review diff.") {
		t.Fatalf("unexpected renderPrompt output: err=%v body=%s", err, string(rawRendered))
	}

	res = callRouter(t, s, ch, `{"t":"req","id":"4","kind":"call","name":"extAgents.save","input":{"id":"my-go","name":"Go CLI","source":"user","enabled":true,"protocol":"exec","command":"go","args":["version"],"allowLoopback":false,"timeoutMs":5000,"updatedAt":0}}`)
	if res.T != "res" {
		t.Fatalf("extAgents.save failed: %+v", res)
	}

	res = callRouter(t, s, ch, `{"t":"req","id":"5","kind":"call","name":"extAgents.probe","input":{"id":"my-go"}}`)
	if res.T != "res" {
		t.Fatalf("extAgents.probe failed: %+v", res)
	}
	rawProbe, _ := json.Marshal(res.Output)
	var probe struct {
		Available bool `json:"available"`
	}
	if err := json.Unmarshal(rawProbe, &probe); err != nil || !probe.Available {
		t.Fatalf("expected go CLI driver probe available, got err=%v body=%s", err, string(rawProbe))
	}

	res = callRouter(t, s, ch, `{"t":"req","id":"6","kind":"call","name":"customAgents.delete","input":{"id":"reviewer"}}`)
	if res.T != "res" {
		t.Fatalf("customAgents.delete failed: %+v", res)
	}
	res = callRouter(t, s, ch, `{"t":"req","id":"7","kind":"call","name":"extAgents.delete","input":{"id":"my-go"}}`)
	if res.T != "res" {
		t.Fatalf("extAgents.delete failed: %+v", res)
	}
}
