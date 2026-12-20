package wailsshell

import (
	"context"
	"crypto/rand"
	"encoding/hex"
	"errors"
	"net/url"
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

type nativeURLView interface {
	currentURL() string
}

func (w *Wails) BrowserURL(id string) string {
	w.mu.Lock()
	b := w.browsers[id]
	var view browserView
	if b != nil {
		view = b.view
	}
	w.mu.Unlock()
	if view == nil {
		return ""
	}
	if u, ok := view.(nativeURLView); ok {
		if raw := strings.TrimSpace(u.currentURL()); raw != "" {
			return raw
		}
	}
	if v, ok := w.browserReplies.lastURL.Load(browserName(id)); ok {
		if raw, ok := v.(string); ok {
			return raw
		}
	}
	return ""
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
type browserReplies struct {
	pending sync.Map
	lastURL sync.Map
}

func (r *browserReplies) recordTopOrigin(name string, origin *application.OriginInfo) {
	if origin == nil || name == "" {
		return
	}
	raw := strings.TrimSpace(origin.TopOrigin)
	if raw == "" {
		raw = strings.TrimSpace(origin.Origin)
	}
	if u, err := url.Parse(raw); err == nil && (u.Scheme == "http" || u.Scheme == "https") && u.Host != "" {
		r.lastURL.Store(name, u.String())
	}
}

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
 let result="";try{result=(` + script + `);}catch(e){result="";}
 send.postMessage("` + replyPrefix + key + `:"+result);})()`)
	select {
	case raw := <-ch:
		if raw == "" || len(raw) > maxBrowserReply {
			return "", errBrowserUnavailable
		}
		return raw, nil
	case <-ctx.Done():
		return "", ctx.Err()
	}
}
func (r *browserReplies) receive(name, msg string) {
	if !strings.HasPrefix(msg, replyPrefix) {
		return
	}
	key, data, ok := strings.Cut(msg[len(replyPrefix):], ":")
	if !ok || len(key) != 32 {
		return
	}
	if len(msg) > maxBrowserReply {
		data = ""
	}
	if v, ok := r.pending.LoadAndDelete(name + key); ok {
		v.(chan string) <- data
	}
}

func sameURLOrigin(a, b string) bool {
	if a == "" || b == "" {
		return false
	}
	if a == b {
		return true
	}
	ua, ea := url.Parse(a)
	ub, eb := url.Parse(b)
	if ea != nil || eb != nil || ua.Host == "" || ub.Host == "" {
		return false
	}
	return strings.EqualFold(ua.Scheme, ub.Scheme) && strings.EqualFold(ua.Host, ub.Host)
}

// Windows reports the sender and top document URLs, but does not set IsMainFrame.
// Linux can omit frame metadata. The per-window one-shot nonce is still required.
func browserReplyOrigin(origin *application.OriginInfo) bool {
	if runtime.GOOS == "windows" {
		return origin != nil && sameURLOrigin(origin.Origin, origin.TopOrigin)
	}
	return runtime.GOOS == "linux" && (origin == nil || origin.IsMainFrame || origin.TopOrigin == "" || sameURLOrigin(origin.Origin, origin.TopOrigin))
}
