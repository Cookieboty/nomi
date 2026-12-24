package tasks

import (
	"context"

	"github.com/Cookieboty/nomi-ai/apps/desktop-go/internal/core/foundation/taskmodel"
)

func WithRunTask(ctx context.Context, taskID string) context.Context {
	return taskmodel.WithRunTask(ctx, taskID)
}

func RunTaskFrom(ctx context.Context) string { return taskmodel.RunTaskFrom(ctx) }

// LastSummary 返回任务最近一次带非空 Summary 的尝试结果摘要。
func (s *Service) LastSummary(id string) string {
	if s == nil || s.Runtime == nil {
		return ""
	}
	rec := s.Runtime.Get(id)
	if rec == nil {
		return ""
	}
	for i := len(rec.Attempts) - 1; i >= 0; i-- {
		if r := rec.Attempts[i].Result; r != nil && r.Summary != "" {
			return r.Summary
		}
	}
	return ""
}
