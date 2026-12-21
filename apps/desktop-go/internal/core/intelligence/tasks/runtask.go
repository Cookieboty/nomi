package tasks

import (
	"context"

	"github.com/Cookieboty/nomi-ai/apps/desktop-go/internal/core/foundation/taskmodel"
)

func WithRunTask(ctx context.Context, taskID string) context.Context {
	return taskmodel.WithRunTask(ctx, taskID)
}

func RunTaskFrom(ctx context.Context) string { return taskmodel.RunTaskFrom(ctx) }
