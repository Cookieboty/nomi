package harness

import (
	"os"
	"path/filepath"
	"runtime"
	"strings"

	"github.com/Cookieboty/nomi-ai/apps/desktop-go/internal/clisdk"
	"github.com/Cookieboty/nomi-ai/apps/desktop-go/internal/core/i18n"
	"github.com/Cookieboty/nomi-ai/apps/desktop-go/internal/core/foundation/sshremote"
	"github.com/Cookieboty/nomi-ai/apps/desktop-go/internal/jsutil"
)

// ───────────────────────── 模块级小函数 ─────────────────────────

func samePath(a, b string) bool {
	key := func(p string) string {
		r := realDir(p)
		if runtime.GOOS == "windows" || runtime.GOOS == "darwin" {
			return strings.ToLower(r)
		}
		return r
	}
	return key(a) == key(b)
}

func validDir(cwd string) string {
	if isSSHDir(cwd) {
		return sshremote.CleanURI(cwd)
	}
	abs, _ := filepath.Abs(cwd)
	if st, err := os.Stat(abs); err != nil || !st.IsDir() {
		throw(i18n.T("electron.common.invalid-working-directory"))
	}
	return abs
}

// sanitizeLongContext = sanitizeLongContext(v)（nil = null）。
func sanitizeLongContext(v any) any {
	ob, ok := v.(*util.Obj)
	if !ok {
		return nil
	}
	m, mok := ob.Get("model").(string)
	on, ook := ob.Get("on").(bool)
	if mok && m != "" && ook {
		out := util.NewObj("model", m, "on", on)
		if t, tok := ob.Get("tokens").(float64); tok && t > 0 {
			out.Set("tokens", t)
		}
		return out
	}
	return nil
}

// withModel = withModel(model)：非空字符串才给。
func withModel(dst *util.Obj, model any) {
	if s, ok := model.(string); ok && util.JSTrim(s) != "" {
		dst.Set("model", clisdk.Slice0(util.JSTrim(s), 200))
	}
}

// reportedModel = reportedModel(events)（"" = undefined）。
func reportedModel(events []*util.Obj) string {
	for i := len(events) - 1; i >= 0; i-- {
		e := events[i]
		typ := e.Get("type")
		if typ == "context" || typ == "done" {
			if m, ok := e.Get("model").(string); ok && m != "" {
				return m
			}
		}
	}
	return ""
}

func isTurnContent(ev *util.Obj) bool {
	switch ev.Get("type") {
	case "text-delta", "text", "tool", "thinking", "permission", "agent", "agent-text", "agent-input":
		return true
	}
	return false
}
