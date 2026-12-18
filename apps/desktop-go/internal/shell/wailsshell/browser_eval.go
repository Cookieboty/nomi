package wailsshell

import (
	"context"
	"crypto/rand"
	"encoding/hex"
	"errors"
	"runtime"
	"strings"
	"sync"
	"time"

	"github.com/wailsapp/wails/v3/pkg/application"
)

const maxBrowserReply = 512 << 10
const replyPrefix = "browser-result:"

var errBrowserUnavailable = errors.New("browser view unavailable")

type evaluatingView interface {
	evaluate(context.Context, string) (string, error)
}

func (w *Wails) EvaluateBrowser(ctx context.Context, id, script string) (string, error) {
	w.mu.Lock()
	b := w.browsers[id]
	var v evaluatingView
	if b != nil {
		v, _ = b.view.(evaluatingView)
	}
	w.mu.Unlock()
	if v == nil || ctx.Err() != nil {
		return "", errBrowserUnavailable
	}
	ctx, cancel := context.WithTimeout(ctx, 6*time.Second)
	defer cancel()
	return v.evaluate(ctx, script)
}

// ExecJS is fire-and-forget on Wails. Replies are untrusted data, never commands.
// A random key is scoped to the originating native window and consumed at most once.
type browserReplies struct{ pending sync.Map }

func (r *browserReplies) evaluate(ctx context.Context, name, script string, exec func(string)) (string, error) {
	var nonce [16]byte
	if _, err := rand.Read(nonce[:]); err != nil {
		return "", err
	}
	key := hex.EncodeToString(nonce[:])
	ch := make(chan string, 1)
	r.pending.Store(name+key, ch)
	defer r.pending.Delete(name + key)
	if err := ctx.Err(); err != nil {
		return "", err
	}
	exec(`(()=>{const send=window.chrome?.webview || window.webkit?.messageHandlers?.external;
 if(!send || window!==window.top)return;
 const result=(` + script + `);send.postMessage("` + replyPrefix + key + `:"+result);})()`)
	select {
	case raw := <-ch:
		return raw, nil
	case <-ctx.Done():
		return "", ctx.Err()
	}
}
func (r *browserReplies) receive(name, msg string) {
	if len(msg) > maxBrowserReply || !strings.HasPrefix(msg, replyPrefix) {
		return
	}
	key, data, ok := strings.Cut(msg[len(replyPrefix):], ":")
	if !ok || len(key) != 32 || len(data) == 0 {
		return
	}
	if v, ok := r.pending.LoadAndDelete(name + key); ok {
		v.(chan string) <- data
	}
}

// Windows reports the sender and top document URLs, but does not set IsMainFrame.
// Linux can omit frame metadata. The per-window one-shot nonce is still required.
func browserReplyOrigin(origin *application.OriginInfo) bool {
	if runtime.GOOS == "windows" {
		return origin != nil && origin.Origin != "" && origin.Origin == origin.TopOrigin
	}
	return runtime.GOOS == "linux" && (origin == nil || origin.IsMainFrame || origin.TopOrigin == "" || origin.Origin == origin.TopOrigin)
}
