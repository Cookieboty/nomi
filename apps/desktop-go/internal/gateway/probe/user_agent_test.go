package probe

import (
	"net/http"
	"strings"
	"sync"
	"testing"

	"github.com/Cookieboty/nomi-ai/apps/desktop-go/internal/hostports"
	u "github.com/Cookieboty/nomi-ai/apps/desktop-go/internal/jsutil"
)

func TestProbeUserAgent(t *testing.T) {
	orig := hostports.AppVersion
	t.Cleanup(func() { hostports.AppVersion = orig })
	hostports.AppVersion = "2.5.12"

	var mu sync.Mutex
	seen := map[string]string{}
	fetch := func(req *http.Request) (*http.Response, error) {
		mu.Lock()
		seen[req.Method+" "+req.URL.Path] = req.Header.Get("User-Agent")
		mu.Unlock()
		if req.Method == "GET" && strings.HasSuffix(req.URL.Path, "/models") {
			return probeTestResp(req, 200, `{"data":[{"id":"gpt-5.4"}]}`), nil
		}
		return probeTestResp(req, 200, minimalInferenceBody(req.URL.Path)), nil
	}

	bases := u.NewObj(
		"chat", "https://relay.example.test/v1",
		"responses", "https://relay.example.test/v1",
		"messages", "https://relay.example.test",
		"gemini", "https://relay.example.test/v1beta",
	)
	r := Detect(Options{
		Bases:     bases,
		Keys:      []Key{{ID: "k", Value: "sk-test"}},
		FetchImpl: fetch,
		LookupAll: probeTestLookup,
	})
	wires := r.Get("wires").(*u.Obj)
	for _, w := range []string{"chat", "responses", "messages", "gemini"} {
		ln := wires.Get(w).(*u.Obj)
		if ln.Get("ok") != true {
			t.Fatalf("%s probe failed: %s", w, u.Stringify(ln))
		}
	}
	if len(seen) < 5 {
		t.Fatalf("expected GET /models + 4 wire probes, got %v", seen)
	}
	for k, ua := range seen {
		if ua != "nomi/2.5.12" {
			t.Fatalf("probe %s User-Agent = %q, want nomi/2.5.12", k, ua)
		}
	}
}

func TestProbeCustomHeadersUserAgentSlugAndPagination(t *testing.T) {
	var mu sync.Mutex
	var seenQueries []string
	var seenHeaders []http.Header

	fetch := func(req *http.Request) (*http.Response, error) {
		mu.Lock()
		seenQueries = append(seenQueries, req.Method+" "+req.URL.RequestURI())
		seenHeaders = append(seenHeaders, req.Header.Clone())
		mu.Unlock()
		if req.Method == "GET" && strings.HasSuffix(req.URL.Path, "/models") {
			after := req.URL.Query().Get("after")
			if after == "" {
				return probeTestResp(req, 200, `{"data":[{"slug":"gpt-6.1-sol","context_window":272000}],"has_more":true,"last_id":"gpt-6.1-sol"}`), nil
			}
			if after == "gpt-6.1-sol" {
				return probeTestResp(req, 200, `{"data":[{"id":"gpt-6.2-sol","context_window":1050000}],"has_more":false}`), nil
			}
		}
		return probeTestResp(req, 200, minimalInferenceBody(req.URL.Path)), nil
	}

	bases := u.NewObj(
		"chat", "https://relay.example.test/v1",
		"responses", "https://relay.example.test/v1",
	)
	r := Detect(Options{
		Bases:     bases,
		Keys:      []Key{{ID: "k", Value: "sk-test"}},
		UserAgent: "custom-client/1.2",
		Headers: map[string]string{
			"X-Custom-Header": "allow",
			"Authorization":   "Bearer hijacked",
		},
		FetchImpl: fetch,
		LookupAll: probeTestLookup,
	})
	models, _ := r.Get("models").([]any)
	if len(models) != 2 || models[0] != "gpt-6.1-sol" || models[1] != "gpt-6.2-sol" {
		t.Fatalf("unexpected paginated/slug models: %s", u.Stringify(r))
	}
	if len(seenHeaders) < 4 {
		t.Fatalf("expected >= 4 requests (2 paginated /models + 2 wires), got %d", len(seenHeaders))
	}
	for i, h := range seenHeaders {
		if h.Get("User-Agent") != "custom-client/1.2" {
			t.Fatalf("req[%d] User-Agent = %q, want custom-client/1.2", i, h.Get("User-Agent"))
		}
		if h.Get("X-Custom-Header") != "allow" {
			t.Fatalf("req[%d] X-Custom-Header = %q, want allow", i, h.Get("X-Custom-Header"))
		}
		if h.Get("Authorization") != "Bearer sk-test" {
			t.Fatalf("req[%d] Authorization = %q, want Bearer sk-test", i, h.Get("Authorization"))
		}
	}
	if seenQueries[0] != "GET /v1/models" || seenQueries[1] != "GET /v1/models?after=gpt-6.1-sol" {
		t.Fatalf("unexpected paginated query sequence: %v", seenQueries[:2])
	}
}
