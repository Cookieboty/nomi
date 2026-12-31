package host

import (
	"context"
	"encoding/json"
	"fmt"
	"strings"

	"github.com/Cookieboty/nomi-ai/apps/desktop-go/internal/ai/bundleigbase/tools"
	"github.com/Cookieboty/nomi-ai/apps/desktop-go/internal/ai/runtime/igtools"
	"github.com/Cookieboty/nomi-ai/apps/desktop-go/internal/core/chat/convstore"
)

func ConvStoreGetter(userData string, sharedConv *convstore.Store) func() *convstore.Store {
	return func() *convstore.Store {
		if sharedConv != nil {
			return sharedConv
		}
		return convstore.New(userData)
	}
}

func ResolveContextScope(ctx context.Context, conv func() *convstore.Store, fallbackParent func(tabID string) string) (convID, projectID string, err error) {
	scope := tools.ConversationFrom(ctx)
	if strings.HasPrefix(scope, "cli-tab:mainchat:") {
		convID = strings.TrimPrefix(scope, "cli-tab:mainchat:")
	} else if strings.HasPrefix(scope, "cli-tab:") {
		tabID := strings.TrimPrefix(scope, "cli-tab:")
		convID, err = conv().ConversationForTab(tabID)
		if err != nil && fallbackParent != nil {
			if parent := fallbackParent(tabID); parent != "" {
				convID = parent
				err = nil
			}
		}
		if err != nil {
			return "", "", err
		}
	} else {
		return "", "", fmt.Errorf("scope unavailable for this tool")
	}
	cleanID := strings.TrimPrefix(strings.TrimSpace(convID), "nomi:")
	if cleanID == "" {
		return "", "", fmt.Errorf("conversation scope unavailable")
	}
	if raw, ok, metaErr := conv().ConversationMeta(cleanID); metaErr == nil && ok {
		var meta struct {
			ProjectID string `json:"projectId"`
		}
		if json.Unmarshal(raw, &meta) == nil {
			projectID = strings.TrimSpace(meta.ProjectID)
		}
	}
	return cleanID, projectID, nil
}

func WrapContextScopedTools(defs []tools.Definition, conv func() *convstore.Store, fallbackParent func(tabID string) string) []tools.Definition {
	out := make([]tools.Definition, 0, len(defs))
	for _, def := range defs {
		def := def
		inner := def.Execute
		if inner != nil {
			def.Execute = func(ctx context.Context, in any, ec tools.ExecContext) (any, error) {
				convID, projectID, err := ResolveContextScope(ctx, conv, fallbackParent)
				if err != nil {
					return nil, err
				}
				ec.ConversationID = convID
				ec.ProjectID = projectID
				if req := igtools.RequesterOf(ctx); req != "" {
					ec.Provider = &tools.ToolCallProvider{ID: "cli:" + req}
				}
				ctx = tools.WithConversation(ctx, convID)
				return inner(ctx, in, ec)
			}
		}
		out = append(out, def)
	}
	return out
}
