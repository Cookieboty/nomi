package mainchat

import (
	"encoding/json"

	"github.com/Cookieboty/nomi-ai/apps/desktop-go/internal/core/chat/convstore"
)

func cloneRuntimeConfig(cfg RuntimeConfig) RuntimeConfig {
	if cfg.LongContext != nil {
		v := *cfg.LongContext
		cfg.LongContext = &v
	}
	if cfg.ContextLimit != nil {
		v := *cfg.ContextLimit
		cfg.ContextLimit = &v
	}
	return cfg
}

// restoreLongContext 从会话 meta 的 longContext（与模型绑定）还原长上下文设置。
// 值要与 host 侧拼 LaunchFingerprint 的 lcTag（default / on / off[:limit]）对齐，
// 否则重启后目标身份与持久化的绑定对不上，发送与重试会被 fail-closed 拒绝。
// 只在 meta 里记录的模型与当前还原的模型一致时生效；模型已经换过就按新模型的默认值。
func restoreLongContext(cfg *RuntimeConfig, store *convstore.Store, id, model string) {
	raw, ok, err := store.ConversationMeta(id)
	if err != nil || !ok || len(raw) == 0 {
		return
	}
	var meta struct {
		LongContext *struct {
			Model  string   `json:"model"`
			On     bool     `json:"on"`
			Tokens *float64 `json:"tokens"`
		} `json:"longContext"`
	}
	if json.Unmarshal(raw, &meta) != nil || meta.LongContext == nil || meta.LongContext.Model != model {
		return
	}
	on := meta.LongContext.On
	cfg.LongContext = &on
	if meta.LongContext.Tokens != nil && *meta.LongContext.Tokens > 0 {
		v := *meta.LongContext.Tokens
		cfg.ContextLimit = &v
	}
}
