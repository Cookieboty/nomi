package connections

// 对外动作的副作用日志：共享类型已下沉至 core/foundation/extjournal，此处保留类型别名与转发以兼容现有引用方。

import (
	"github.com/Cookieboty/nomi-ai/apps/desktop-go/internal/core/foundation/extjournal"
	u "github.com/Cookieboty/nomi-ai/apps/desktop-go/internal/jsutil"
)

type ExternalAction = extjournal.ExternalAction
type ExternalJournal = extjournal.ExternalJournal
type ExternalNotAppliedError = extjournal.ExternalNotAppliedError
type ExternalCheckpointError = extjournal.ExternalCheckpointError

func MarkerOf(key string) string { return extjournal.MarkerOf(key) }

func ContentHash(action string, target *u.Obj, payload any) string {
	return extjournal.ContentHash(action, target, payload)
}
