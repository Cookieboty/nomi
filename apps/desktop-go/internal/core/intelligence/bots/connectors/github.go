package connectors

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"slices"
	"strconv"
	"strings"

	"github.com/Cookieboty/nomi-ai/apps/desktop-go/internal/core/intelligence/bots"
	"github.com/Cookieboty/nomi-ai/apps/desktop-go/internal/core/intelligence/connections"
)

func githubAPIBase(cfg ConnectorConfig) string {
	if b := strSetting(cfg.Settings, "apiBaseUrl"); b != "" {
		return strings.TrimRight(b, "/")
	}
	return "https://api.github.com"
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
	if slices.Contains(connections.NeverCapabilities, req.Action) {
		return bots.ConnectorResponse{}, fmt.Errorf("%w: %s", bots.ErrNeverCapability, req.Action)
	}
	if httpDo == nil {
		httpDo = http.DefaultClient.Do
	}
	repo, _ := req.Params["repo"].(string)
	if repo == "" {
		repo = strSetting(cfg.Settings, "repo")
	}
	if !connections.IsRepo(repo) {
		return bots.ConnectorResponse{}, fmt.Errorf("%w: invalid github repo %q", ErrBadConfig, repo)
	}
	if !githubAllowedRepo(cfg, repo) {
		return bots.ConnectorResponse{}, fmt.Errorf("%w: repo %s not in connector scope", bots.ErrActionDenied, repo)
	}

	base := githubAPIBase(cfg)
	idempKey := req.RunID + ":" + req.NodeID
	marker := "\n\n" + connections.MarkerOf(idempKey)

	var method, endpoint string
	var bodyObj any

	switch req.Action {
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
		text, _ := req.Params["body"].(string)
		method = http.MethodPost
		endpoint = fmt.Sprintf("/repos/%s/issues", repo)
		bodyObj = map[string]any{"title": title, "body": text + marker}
	case "github.pr.create":
		title, _ := req.Params["title"].(string)
		text, _ := req.Params["body"].(string)
		head, _ := req.Params["head"].(string)
		baseBranch, _ := req.Params["base"].(string)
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
	if bodyObj != nil {
		httpReq.Header.Set("Content-Type", "application/json")
	}

	resp, err := httpDo(httpReq)
	if err != nil {
		return bots.ConnectorResponse{}, err
	}
	defer resp.Body.Close()
	raw, _ := io.ReadAll(io.LimitReader(resp.Body, 512<<10))
	if resp.StatusCode >= 400 {
		return bots.ConnectorResponse{}, fmt.Errorf("github api error status=%d body=%s", resp.StatusCode, string(raw))
	}
	var decoded any
	_ = json.Unmarshal(raw, &decoded)
	return bots.ConnectorResponse{Output: decoded, Tainted: req.Action == "github.read"}, nil
}

// PollGitHub checks new issues/releases/runs for a GitHub connector using baseline priming.
func PollGitHub(
	ctx context.Context,
	store *Store,
	cfg ConnectorConfig,
	token string,
	httpDo HTTPDo,
) ([]bots.TriggerEvent, error) {
	endpoint := strSetting(cfg.Settings, "watch")
	if endpoint == "" {
		endpoint = "issues"
	}
	resp, err := ExecuteGitHubAction(ctx, cfg, token, bots.ConnectorRequest{
		Action: "github.read",
		Params: map[string]any{"endpoint": endpoint},
	}, httpDo)
	if err != nil {
		return nil, err
	}
	items, _ := resp.Output.([]any)
	if rawMap, ok := resp.Output.(map[string]any); ok {
		if runs, ok2 := rawMap["workflow_runs"].([]any); ok2 {
			items = runs
		}
	}

	cursorKey := "gh:" + endpoint
	prevCursor, primed, _ := store.GetCursor(cfg.ID, cursorKey)
	seen := map[string]bool{}
	if prevCursor != "" {
		var arr []string
		_ = json.Unmarshal([]byte(prevCursor), &arr)
		for _, id := range arr {
			seen[id] = true
		}
	}

	var nextSeen []string
	var events []bots.TriggerEvent
	targetBot := strSetting(cfg.Settings, "targetBotId")

	for _, raw := range items {
		m, ok := raw.(map[string]any)
		if !ok {
			continue
		}
		itemID := fmt.Sprint(m["id"])
		if itemID == "" || itemID == "<nil>" {
			continue
		}
		nextSeen = append(nextSeen, itemID)
		if !primed || seen[itemID] {
			continue
		}
		events = append(events, bots.TriggerEvent{
			BotID:               targetBot,
			TriggerKind:         "github",
			TaintedFromExternal: true,
			Payload: map[string]any{
				"connectorId": cfg.ID,
				"watch":       endpoint,
				"item":        m,
			},
		})
	}
	if len(nextSeen) > 200 {
		nextSeen = nextSeen[:200]
	}
	b, _ := json.Marshal(nextSeen)
	_ = store.SetCursor(cfg.ID, cursorKey, string(b), true)
	return events, nil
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
