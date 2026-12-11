package connectors

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"slices"
	"strconv"
	"strings"
	"time"

	"github.com/Cookieboty/nomi-ai/apps/desktop-go/internal/core/intelligence/bots"
	"github.com/Cookieboty/nomi-ai/apps/desktop-go/internal/core/intelligence/connections"
	gatewaynet "github.com/Cookieboty/nomi-ai/apps/desktop-go/internal/gateway/net"
)

func resolveGitHubAPIBase(ctx context.Context, cfg ConnectorConfig, hasCustomHTTPDo bool, guardLookup gatewaynet.LookupAll) (string, error) {
	b := strSetting(cfg.Settings, "apiBaseUrl")
	if b == "" {
		return "https://api.github.com", nil
	}
	b = strings.TrimRight(b, "/")
	u, err := url.Parse(b)
	if err != nil || u.Host == "" {
		return "", fmt.Errorf("%w: invalid github apiBaseUrl %q", ErrBadConfig, b)
	}
	if u.User != nil {
		return "", fmt.Errorf("%w: credentials not allowed in apiBaseUrl", ErrBadConfig)
	}
	if strings.ToLower(u.Scheme) != "https" && !(allowInsecureTransportForTest && strings.ToLower(u.Scheme) == "http") {
		return "", fmt.Errorf("%w: github apiBaseUrl must use https", ErrInsecureTransport)
	}
	if !hasCustomHTTPDo && !allowInsecureTransportForTest {
		if _, _, err := gatewaynet.ResolveUpstreamAddresses(ctx, b, gatewaynet.GuardOpts{
			LookupAll: guardLookup,
		}); err != nil {
			return "", err
		}
	}
	return b, nil
}

func githubAllowedRepo(cfg ConnectorConfig, repo string) bool {
	raw, ok := cfg.Settings["repos"].([]any)
	if !ok || len(raw) == 0 {
		single := strSetting(cfg.Settings, "repo")
		return single == "" || strings.EqualFold(single, repo)
	}
	for _, x := range raw {
		if strings.EqualFold(fmt.Sprint(x), repo) {
			return true
		}
	}
	return false
}

// ExecuteGitHubAction handles github.read / comment / label / issue.create / pr.create
// while strictly blocking connections.NeverCapabilities.
func ExecuteGitHubAction(
	ctx context.Context,
	cfg ConnectorConfig,
	token string,
	req bots.ConnectorRequest,
	httpDo HTTPDo,
) (bots.ConnectorResponse, error) {
	return ExecuteGitHubActionGuarded(ctx, cfg, token, req, httpDo, nil, 0)
}

func ExecuteGitHubActionGuarded(
	ctx context.Context,
	cfg ConnectorConfig,
	token string,
	req bots.ConnectorRequest,
	httpDo HTTPDo,
	guardLookup gatewaynet.LookupAll,
	selfPort int,
) (bots.ConnectorResponse, error) {
	normAction := strings.ToLower(strings.TrimSpace(req.Action))
	for _, nev := range connections.NeverCapabilities {
		if strings.EqualFold(nev, normAction) {
			return bots.ConnectorResponse{}, fmt.Errorf("%w: %s", bots.ErrNeverCapability, req.Action)
		}
	}
	hasCustomHTTP := httpDo != nil
	base, err := resolveGitHubAPIBase(ctx, cfg, hasCustomHTTP, guardLookup)
	if err != nil {
		return bots.ConnectorResponse{}, err
	}
	if httpDo == nil {
		if allowInsecureTransportForTest {
			cli := &http.Client{
				Timeout:       20 * time.Second,
				CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse },
			}
			httpDo = cli.Do
		} else {
			fetch := gatewaynet.CreateUpstreamFetch(gatewaynet.FetchOptions{
				GetGuard: func() gatewaynet.GuardOpts {
					return gatewaynet.GuardOpts{LookupAll: guardLookup, SelfPort: selfPort}
				},
			})
			httpDo = HTTPDo(fetch)
		}
	}

	repo, _ := req.Params["repo"].(string)
	if repo == "" {
		repo = strSetting(cfg.Settings, "repo")
	}
	if repo == "" {
		if rawRepos, ok := cfg.Settings["repos"].([]any); ok && len(rawRepos) > 0 {
			repo = strings.TrimSpace(fmt.Sprint(rawRepos[0]))
		}
	}
	if !connections.IsRepo(repo) {
		return bots.ConnectorResponse{}, fmt.Errorf("%w: invalid github repo %q", ErrBadConfig, repo)
	}
	if !githubAllowedRepo(cfg, repo) {
		return bots.ConnectorResponse{}, fmt.Errorf("%w: repo %s not in connector scope", bots.ErrActionDenied, repo)
	}

	idempKey := req.RunID + ":" + req.NodeID
	marker := "\n\n" + connections.MarkerOf(idempKey)

	var method, endpoint string
	var bodyObj any

	switch normAction {
	case "github.read":
		method = http.MethodGet
		ep, _ := req.Params["endpoint"].(string)
		switch ep {
		case "", "issues":
			endpoint = fmt.Sprintf("/repos/%s/issues?per_page=20", repo)
		case "pulls":
			endpoint = fmt.Sprintf("/repos/%s/pulls?per_page=20", repo)
		case "workflow_runs":
			endpoint = fmt.Sprintf("/repos/%s/actions/runs?per_page=20", repo)
		case "releases":
			endpoint = fmt.Sprintf("/repos/%s/releases?per_page=10", repo)
		case "commits":
			endpoint = fmt.Sprintf("/repos/%s/commits?per_page=20", repo)
		default:
			return bots.ConnectorResponse{}, fmt.Errorf("%w: unsupported github endpoint %q", ErrBadConfig, ep)
		}
	case "github.comment":
		num := paramInt(req.Params, "number")
		if num <= 0 {
			return bots.ConnectorResponse{}, fmt.Errorf("%w: issue/pr number required", ErrBadConfig)
		}
		text, _ := req.Params["body"].(string)
		method = http.MethodPost
		endpoint = fmt.Sprintf("/repos/%s/issues/%d/comments", repo, num)
		bodyObj = map[string]any{"body": text + marker}
	case "github.label":
		num := paramInt(req.Params, "number")
		if num <= 0 {
			return bots.ConnectorResponse{}, fmt.Errorf("%w: issue/pr number required", ErrBadConfig)
		}
		method = http.MethodPost
		endpoint = fmt.Sprintf("/repos/%s/issues/%d/labels", repo, num)
		bodyObj = map[string]any{"labels": req.Params["labels"]}
	case "github.issue.create":
		title, _ := req.Params["title"].(string)
		if strings.TrimSpace(title) == "" {
			return bots.ConnectorResponse{}, fmt.Errorf("%w: issue title required", ErrBadConfig)
		}
		text, _ := req.Params["body"].(string)
		method = http.MethodPost
		endpoint = fmt.Sprintf("/repos/%s/issues", repo)
		bodyObj = map[string]any{"title": title, "body": text + marker}
	case "github.pr.create":
		title, _ := req.Params["title"].(string)
		text, _ := req.Params["body"].(string)
		head, _ := req.Params["head"].(string)
		baseBranch, _ := req.Params["base"].(string)
		if strings.TrimSpace(title) == "" || strings.TrimSpace(head) == "" || strings.TrimSpace(baseBranch) == "" {
			return bots.ConnectorResponse{}, fmt.Errorf("%w: pr title, head, and base are required", ErrBadConfig)
		}
		method = http.MethodPost
		endpoint = fmt.Sprintf("/repos/%s/pulls", repo)
		bodyObj = map[string]any{"title": title, "body": text + marker, "head": head, "base": baseBranch, "draft": true}
	default:
		return bots.ConnectorResponse{}, fmt.Errorf("%w: unsupported github action %q", ErrBadConfig, req.Action)
	}

	var bodyReader io.Reader
	if bodyObj != nil {
		b, _ := json.Marshal(bodyObj)
		bodyReader = bytes.NewReader(b)
	}
	httpReq, err := http.NewRequestWithContext(ctx, method, base+endpoint, bodyReader)
	if err != nil {
		return bots.ConnectorResponse{}, err
	}
	httpReq.Header.Set("Accept", "application/vnd.github+json")
	if token != "" {
		httpReq.Header.Set("Authorization", "Bearer "+token)
	}
	if etag, _ := req.Params["ifNoneMatch"].(string); etag != "" {
		httpReq.Header.Set("If-None-Match", etag)
	}
	if bodyObj != nil {
		httpReq.Header.Set("Content-Type", "application/json")
	}

	resp, err := httpDo(httpReq)
	if err != nil {
		return bots.ConnectorResponse{}, err
	}
	defer resp.Body.Close()
	if resp.StatusCode == http.StatusNotModified {
		return bots.ConnectorResponse{
			Output: map[string]any{"notModified": true, "etag": resp.Header.Get("ETag")},
		}, nil
	}
	raw, _ := io.ReadAll(io.LimitReader(resp.Body, 512<<10))
	if resp.StatusCode == http.StatusTooManyRequests || (resp.StatusCode == http.StatusForbidden && resp.Header.Get("X-RateLimit-Remaining") == "0") {
		retryAfter := resp.Header.Get("Retry-After")
		if retryAfter == "" {
			retryAfter = resp.Header.Get("X-RateLimit-Reset")
		}
		return bots.ConnectorResponse{}, fmt.Errorf("github api rate limited status=%d retryAfter=%s", resp.StatusCode, retryAfter)
	}
	if resp.StatusCode >= 300 && resp.StatusCode < 400 {
		return bots.ConnectorResponse{}, &connections.ExternalNotAppliedError{
			Msg: fmt.Sprintf("github api redirect blocked status=%d", resp.StatusCode),
		}
	}
	if resp.StatusCode >= 400 {
		msg := string(raw)
		if len(msg) > 512 {
			msg = msg[:512]
		}
		errMsg := fmt.Sprintf("github api error status=%d body=%s", resp.StatusCode, msg)
		if resp.StatusCode < 500 && resp.StatusCode != 408 && resp.StatusCode != 429 {
			return bots.ConnectorResponse{}, &connections.ExternalNotAppliedError{Msg: errMsg}
		}
		return bots.ConnectorResponse{}, fmt.Errorf("%s", errMsg)
	}
	var decoded any
	_ = json.Unmarshal(raw, &decoded)
	if incMeta, _ := req.Params["_includeMeta"].(bool); incMeta {
		return bots.ConnectorResponse{
			Output:  map[string]any{"items": decoded, "etag": resp.Header.Get("ETag")},
			Tainted: normAction == "github.read",
		}, nil
	}
	return bots.ConnectorResponse{Output: decoded, Tainted: normAction == "github.read"}, nil
}

type githubPollCursor struct {
	SeenIDs []string `json:"seenIds"`
	ETag    string   `json:"etag,omitempty"`
}

func githubPollRepos(cfg ConnectorConfig) []string {
	var repos []string
	if single := strSetting(cfg.Settings, "repo"); single != "" {
		repos = append(repos, single)
	}
	if raw, ok := cfg.Settings["repos"].([]any); ok {
		for _, x := range raw {
			s := strings.TrimSpace(fmt.Sprint(x))
			if s != "" && !slices.Contains(repos, s) {
				repos = append(repos, s)
			}
		}
	}
	return repos
}

// PollGitHub checks new issues/releases/runs/commits for a GitHub connector using baseline priming.
func PollGitHub(
	ctx context.Context,
	store *Store,
	cfg ConnectorConfig,
	token string,
	httpDo HTTPDo,
) ([]bots.TriggerEvent, error) {
	return PollGitHubGuarded(ctx, store, cfg, token, httpDo, nil, 0)
}

func PollGitHubGuarded(
	ctx context.Context,
	store *Store,
	cfg ConnectorConfig,
	token string,
	httpDo HTTPDo,
	guardLookup gatewaynet.LookupAll,
	selfPort int,
) ([]bots.TriggerEvent, error) {
	return PollGitHubWithDeliver(ctx, store, cfg, token, httpDo, guardLookup, selfPort, nil)
}

// PollGitHubWithDeliver checks new GitHub items and only advances cursors/ETags
// up to events that deliver(ev) accepted without error (C1).
func PollGitHubWithDeliver(
	ctx context.Context,
	store *Store,
	cfg ConnectorConfig,
	token string,
	httpDo HTTPDo,
	guardLookup gatewaynet.LookupAll,
	selfPort int,
	deliver func(bots.TriggerEvent) error,
) ([]bots.TriggerEvent, error) {
	endpoint := strSetting(cfg.Settings, "watch")
	if endpoint == "" {
		endpoint = "issues"
	}
	repos := githubPollRepos(cfg)
	if len(repos) == 0 {
		repos = []string{""}
	}
	var allEvents []bots.TriggerEvent
	targetBot := strSetting(cfg.Settings, "targetBotId")

	for _, repo := range repos {
		cursorKey := "gh:" + endpoint
		if repo != "" {
			cursorKey += ":" + repo
		}
		prevCursor, primed, err := store.GetCursor(cfg.ID, cursorKey)
		if err != nil {
			return allEvents, err
		}
		var cur githubPollCursor
		if prevCursor != "" {
			if err := json.Unmarshal([]byte(prevCursor), &cur); err != nil {
				// Backward compatibility with legacy JSON string array format.
				var legacy []string
				if err2 := json.Unmarshal([]byte(prevCursor), &legacy); err2 == nil {
					cur.SeenIDs = legacy
				}
			}
		}
		params := map[string]any{"endpoint": endpoint, "_includeMeta": true}
		if repo != "" {
			params["repo"] = repo
		}
		if cur.ETag != "" {
			params["ifNoneMatch"] = cur.ETag
		}
		resp, err := ExecuteGitHubActionGuarded(ctx, cfg, token, bots.ConnectorRequest{
			Action: "github.read",
			Params: params,
		}, httpDo, guardLookup, selfPort)
		if err != nil {
			return allEvents, err
		}
		var payloadObj any = resp.Output
		nextETag := cur.ETag
		if m, ok := resp.Output.(map[string]any); ok {
			if nm, _ := m["notModified"].(bool); nm {
				continue
			}
			if etag, _ := m["etag"].(string); etag != "" {
				nextETag = etag
			}
			if inner, hasItems := m["items"]; hasItems {
				payloadObj = inner
			}
		}
		items, _ := payloadObj.([]any)
		if rawMap, ok := payloadObj.(map[string]any); ok {
			if runs, ok2 := rawMap["workflow_runs"].([]any); ok2 {
				items = runs
			}
		}

		seen := map[string]bool{}
		for _, id := range cur.SeenIDs {
			seen[id] = true
		}

		var freshIDs []string
		for _, raw := range items {
			m, ok := raw.(map[string]any)
			if !ok {
				continue
			}
			itemID := fmt.Sprint(m["id"])
			if itemID == "" || itemID == "<nil>" {
				itemID = fmt.Sprint(m["sha"])
			}
			if itemID == "" || itemID == "<nil>" {
				continue
			}
			if seen[itemID] {
				continue
			}
			seen[itemID] = true
			if !primed {
				freshIDs = append(freshIDs, itemID)
				continue
			}
			ev := bots.TriggerEvent{
				BotID:               targetBot,
				TriggerKind:         "github",
				TaintedFromExternal: true,
				Payload: map[string]any{
					"connectorId": cfg.ID,
					"repo":        repo,
					"watch":       endpoint,
					"item":        m,
				},
			}
			if deliver != nil {
				if derr := deliver(ev); derr != nil {
					if len(freshIDs) > 0 {
						merged := append(freshIDs, cur.SeenIDs...)
						if len(merged) > 500 {
							merged = merged[:500]
						}
						partialCur := githubPollCursor{ETag: cur.ETag, SeenIDs: merged}
						b, _ := json.Marshal(partialCur)
						_ = store.SetCursor(cfg.ID, cursorKey, string(b), true)
					}
					return allEvents, derr
				}
			}
			freshIDs = append(freshIDs, itemID)
			allEvents = append(allEvents, ev)
		}
		cur.ETag = nextETag
		merged := append(freshIDs, cur.SeenIDs...)
		if len(merged) > 500 {
			merged = merged[:500]
		}
		cur.SeenIDs = merged
		b, _ := json.Marshal(cur)
		if err := store.SetCursor(cfg.ID, cursorKey, string(b), true); err != nil {
			return allEvents, err
		}
	}
	return allEvents, nil
}

func paramInt(m map[string]any, key string) int {
	if m == nil {
		return 0
	}
	switch v := m[key].(type) {
	case int:
		return v
	case float64:
		return int(v)
	case string:
		n, _ := strconv.Atoi(v)
		return n
	}
	return 0
}
