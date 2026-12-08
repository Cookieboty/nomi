package shellhandlers_test

import (
	"context"
	"encoding/json"
	"strings"
	"testing"
	"time"

	"github.com/Cookieboty/nomi-ai/apps/desktop-go/internal/ai/providers"
	"github.com/Cookieboty/nomi-ai/apps/desktop-go/internal/ai/runtime/aisdk"
	"github.com/Cookieboty/nomi-ai/apps/desktop-go/internal/contract"
	"github.com/Cookieboty/nomi-ai/apps/desktop-go/internal/core/shellhandlers"
	"github.com/Cookieboty/nomi-ai/apps/desktop-go/internal/procs"
)

func TestProvidersHandlersReplaceStub(t *testing.T) {
	r := contract.NewRouter()
	svc := shellhandlers.NewProviderService(nil, map[string]string{"OPENAI_API_KEY": "sk-test"}, nil)
	shellhandlers.InstallProviders(r, svc)
	procs.Install(r)
	ch := make(chan contract.ServerFrame, 16)
	s := r.NewSession(context.Background(), contract.Caller{Surface: "chat"}, func(f contract.ServerFrame) { ch <- f })
	defer s.Close()
	call := func(id, name, input string) contract.ServerFrame {
		s.Handle([]byte(`{"t":"req","id":"` + id + `","kind":"call","name":"` + name + `","input":` + input + `}`))
		for {
			select {
			case f := <-ch:
				if f.ID == id {
					return f
				}
			case <-time.After(2 * time.Second):
				t.Fatal("timeout " + name)
			}
		}
	}
	for i, n := range []string{"providers.presets", "providers.meta", "providers.state"} {
		f := call(string(rune('a'+i)), n, "null")
		if f.T != "res" {
			t.Fatalf("%s: %+v %+v", n, f, f.Error)
		}
	}
	b, _ := json.Marshal(call("s", "providers.state", "null").Output)
	if !strings.Contains(string(b), "（环境变量）") {
		t.Fatalf("env provider missing: %s", b)
	}
	f := call("x", "providers.setActive", `{"id":"nope-sk-ABCDEFGHIJKLMNOP"}`)
	if f.T != "err" || f.Error == nil || strings.Contains(f.Error.Message, "ABCDEFGHIJKLMNOP") {
		t.Fatalf("want redacted err: %+v %+v", f, f.Error)
	}
}

// Route failure details and attachment option injection must survive the shared runtime builder.
func TestProviderRuntimeWithReasonPreservesConfiguration(t *testing.T) {
	var configured []string
	_, registry := shellhandlers.NewProviderRuntimeWithReason(nil,
		map[string]string{"OPENAI_API_KEY": "sk-test"}, nil,
		func(role string) (*providers.GatewayResolution, string) {
			if role == "missing" {
				return nil, "missing configured route"
			}
			return &providers.GatewayResolution{
				BaseURL: "http://127.0.0.1:1/v1", Token: "test-token",
				Model: "test-model", Protocol: "openai",
			}, ""
		},
		func(opts *aisdk.Options) {
			configured = append(configured, opts.ID)
			opts.ImageCapability = func(string) *bool { vision := true; return &vision }
		})
	defer registry.Dispose()
	initialCount := len(configured)
	if initialCount == 0 || configured[0] != "openai" {
		t.Fatalf("environment provider configuration: %v", configured)
	}
	if resolved, reason := registry.ResolveProviderWithReason("missing"); resolved != nil || reason != "missing configured route" {
		t.Fatalf("route failure fell back or lost reason: %+v %q", resolved, reason)
	}
	if resolved, reason := registry.ResolveProviderWithReason("chat"); resolved == nil || reason != "" {
		t.Fatalf("gateway resolution: %+v %q", resolved, reason)
	}
	if len(configured) != initialCount+1 || configured[initialCount] != providers.GatewayProviderID {
		t.Fatalf("gateway provider skipped attachment configuration: %v", configured)
	}
}
