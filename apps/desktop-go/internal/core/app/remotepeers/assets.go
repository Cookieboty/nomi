package remotepeers

import (
	"context"
	"encoding/base64"
	"encoding/json"
	"fmt"
	"net/http"
	"sync"
	"sync/atomic"
	"time"

	"github.com/Cookieboty/nomi-ai/apps/desktop-go/internal/core/app/mobilecp"
	"github.com/Cookieboty/nomi-ai/apps/desktop-go/internal/core/app/mobilecp/framechunk"
)

const (
	maxAssetCacheBytes = 64 << 20
	assetReqTimeout    = 20 * time.Second
)

type cachedAsset struct {
	contentType string
	body        []byte
	usedAt      time.Time
}

type assetCache struct {
	mu    sync.Mutex
	items map[string]cachedAsset
	bytes int
}

func newAssetCache() *assetCache {
	return &assetCache{items: map[string]cachedAsset{}}
}

func (c *assetCache) get(key string) (cachedAsset, bool) {
	c.mu.Lock()
	defer c.mu.Unlock()
	it, ok := c.items[key]
	if ok {
		it.usedAt = time.Now()
		c.items[key] = it
	}
	return it, ok
}

func (c *assetCache) put(key, contentType string, body []byte) {
	if len(body) == 0 || len(body) > maxAssetCacheBytes/4 {
		return
	}
	c.mu.Lock()
	defer c.mu.Unlock()
	if prev, ok := c.items[key]; ok {
		c.bytes -= len(prev.body)
		delete(c.items, key)
	}
	for c.bytes+len(body) > maxAssetCacheBytes && len(c.items) > 0 {
		var oldestKey string
		var oldestAt time.Time
		for k, v := range c.items {
			if oldestKey == "" || v.usedAt.Before(oldestAt) {
				oldestKey, oldestAt = k, v.usedAt
			}
		}
		c.bytes -= len(c.items[oldestKey].body)
		delete(c.items, oldestKey)
	}
	c.items[key] = cachedAsset{contentType: contentType, body: body, usedAt: time.Now()}
	c.bytes += len(body)
}

var assetSeq atomic.Uint64

// IsRemoteActive reports whether the currently selected host is a remote peer.
func (s *Service) IsRemoteActive() bool {
	peerID, _ := s.ActiveHost()
	return peerID != ""
}

// ServeChatAsset proxies a chat-asset:// request to the active remote peer over framechunk.v1.
// Returns true if the request was handled (including 404/502 when remote is active); false if local mode.
func (s *Service) ServeChatAsset(w http.ResponseWriter, r *http.Request, rawURL string) bool {
	peerID, _ := s.ActiveHost()
	if peerID == "" {
		return false
	}
	cacheKey := peerID + "\x00" + rawURL
	if it, ok := s.assets.get(cacheKey); ok {
		if it.contentType != "" {
			w.Header().Set("Content-Type", it.contentType)
		}
		w.Header().Set("Cache-Control", "private, max-age=300")
		w.WriteHeader(http.StatusOK)
		_, _ = w.Write(it.body)
		return true
	}
	w_ := s.workerFor(peerID)
	if w_ == nil {
		http.Error(w, "remote host offline", http.StatusBadGateway)
		return true
	}
	reqID := fmt.Sprintf("a-%d", assetSeq.Add(1))
	payload, _ := json.Marshal(mobilecp.AssetRequest{ID: reqID, URL: rawURL})
	ctx, cancel := context.WithTimeout(r.Context(), assetReqTimeout)
	defer cancel()
	resp, err := w_.fetchAsset(ctx, reqID, payload)
	if err != nil {
		http.Error(w, "remote asset unavailable", http.StatusBadGateway)
		return true
	}
	status := resp.Status
	if status <= 0 {
		status = http.StatusOK
	}
	if status == http.StatusOK && resp.BodyB64 != "" {
		body, decErr := base64.StdEncoding.DecodeString(resp.BodyB64)
		if decErr == nil {
			s.assets.put(cacheKey, resp.ContentType, body)
			if resp.ContentType != "" {
				w.Header().Set("Content-Type", resp.ContentType)
			}
			w.Header().Set("Cache-Control", "private, max-age=300")
			w.WriteHeader(http.StatusOK)
			_, _ = w.Write(body)
			return true
		}
	}
	if resp.ContentType != "" {
		w.Header().Set("Content-Type", resp.ContentType)
	}
	w.WriteHeader(status)
	if resp.Error != "" {
		_, _ = w.Write([]byte(resp.Error))
	}
	return true
}

func (w *peerWorker) fetchAsset(ctx context.Context, reqID string, payload []byte) (mobilecp.AssetResponse, error) {
	ch := make(chan mobilecp.AssetResponse, 1)
	w.mu.Lock()
	link := w.link
	if link == nil {
		w.mu.Unlock()
		return mobilecp.AssetResponse{}, errOffline
	}
	w.assetWaiters[reqID] = ch
	w.mu.Unlock()
	defer func() {
		w.mu.Lock()
		delete(w.assetWaiters, reqID)
		w.mu.Unlock()
	}()
	if err := link.sendChunk(ctx, framechunk.KindAssetReq, payload); err != nil {
		return mobilecp.AssetResponse{}, err
	}
	select {
	case resp := <-ch:
		return resp, nil
	case <-ctx.Done():
		return mobilecp.AssetResponse{}, ctx.Err()
	}
}
