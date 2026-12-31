package updates

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net"
	"net/http"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"sync/atomic"
	"time"

	"github.com/Cookieboty/nomi-ai/apps/desktop-go/internal/core/foundation/downloadmirror"
	gwnet "github.com/Cookieboty/nomi-ai/apps/desktop-go/internal/gateway/net"
)

const (
	defaultManifestTimeout   = 30 * time.Second
	defaultNotesTimeout      = 20 * time.Second
	defaultReadIdleTimeout   = 25 * time.Second
	defaultRetryBaseDelay    = time.Second
	defaultMaxRetryDelay     = 8 * time.Second
	defaultMaxStalledRetries = 5
	defaultMaxTotalRetries   = 20
	defaultManifestAttempts  = 3
	defaultNotesAttempts     = 2
	partMetaSuffix           = ".part.json"
)

type partMeta struct {
	Sha256 string `json:"sha256"`
	Size   int64  `json:"size,omitempty"`
	ETag   string `json:"etag,omitempty"`
	URL    string `json:"url,omitempty"`
}

// newUpdateTransport builds an HTTP/1.1 transport that respects process env and
// OS system proxy fallback, avoiding HTTP/2 stream resets on large downloads.
func newUpdateTransport() *http.Transport {
	return &http.Transport{
		Proxy: gwnet.ProxyFromEnvOrFallback,
		DialContext: (&net.Dialer{
			Timeout:   15 * time.Second,
			KeepAlive: 15 * time.Second,
		}).DialContext,
		TLSHandshakeTimeout:   15 * time.Second,
		ResponseHeaderTimeout: 30 * time.Second,
		ExpectContinueTimeout: time.Second,
		IdleConnTimeout:       60 * time.Second,
		ForceAttemptHTTP2:     false,
	}
}

func newUpdateHTTPClient(timeout time.Duration) *http.Client {
	return &http.Client{
		Timeout:   timeout,
		Transport: newUpdateTransport(),
	}
}

func (g *GitHubUpdater) readIdleTimeout() time.Duration {
	if g.ReadIdleTimeout > 0 {
		return g.ReadIdleTimeout
	}
	return defaultReadIdleTimeout
}

func (g *GitHubUpdater) retryBaseDelay() time.Duration {
	if g.RetryBaseDelay > 0 {
		return g.RetryBaseDelay
	}
	return defaultRetryBaseDelay
}

func (g *GitHubUpdater) maxStalledRetries() int {
	if g.MaxStalledRetries > 0 {
		return g.MaxStalledRetries
	}
	return defaultMaxStalledRetries
}

func (g *GitHubUpdater) maxTotalRetries() int {
	if g.MaxTotalRetries > 0 {
		return g.MaxTotalRetries
	}
	return defaultMaxTotalRetries
}

func (g *GitHubUpdater) downloadClient() (*http.Client, bool) {
	if g.Client != nil {
		return g.Client, false
	}
	return newUpdateHTTPClient(0), true
}

func retryBackoff(base time.Duration, attempt int) time.Duration {
	if attempt <= 0 {
		return base
	}
	d := base
	for i := 0; i < attempt; i++ {
		if d >= defaultMaxRetryDelay/2 {
			return defaultMaxRetryDelay
		}
		d *= 2
	}
	if d > defaultMaxRetryDelay {
		return defaultMaxRetryDelay
	}
	return d
}

func sleepWithContext(ctx context.Context, d time.Duration) bool {
	if d <= 0 {
		return ctx.Err() == nil
	}
	t := time.NewTimer(d)
	defer t.Stop()
	select {
	case <-ctx.Done():
		return false
	case <-t.C:
		return true
	}
}

func isRetryableStatus(code int) bool {
	return code == http.StatusRequestTimeout || code == http.StatusTooManyRequests || code >= 500
}

func readPartMeta(path string) (partMeta, bool) {
	b, err := os.ReadFile(path)
	if err != nil {
		return partMeta{}, false
	}
	var m partMeta
	if json.Unmarshal(b, &m) != nil || m.Sha256 == "" {
		return partMeta{}, false
	}
	return m, true
}

func writePartMeta(path string, m partMeta) {
	b, err := json.Marshal(m)
	if err != nil {
		return
	}
	tmp := path + ".tmp"
	if os.WriteFile(tmp, b, 0o600) == nil {
		_ = os.Rename(tmp, path)
	}
}

func removePartFiles(tmp, metaPath string) {
	_ = os.Remove(tmp)
	_ = os.Remove(metaPath)
}

func parseContentRangeStart(header string) (start, total int64, ok bool) {
	s := strings.TrimSpace(header)
	if !strings.HasPrefix(strings.ToLower(s), "bytes ") {
		return 0, 0, false
	}
	spec := strings.TrimSpace(s[len("bytes "):])
	rng, totalStr, hasSlash := strings.Cut(spec, "/")
	if !hasSlash {
		return 0, 0, false
	}
	startStr, _, hasDash := strings.Cut(rng, "-")
	if !hasDash {
		return 0, 0, false
	}
	st, err := strconv.ParseInt(strings.TrimSpace(startStr), 10, 64)
	if err != nil || st < 0 {
		return 0, 0, false
	}
	tot := int64(0)
	if ts := strings.TrimSpace(totalStr); ts != "*" && ts != "" {
		if v, err := strconv.ParseInt(ts, 10, 64); err == nil && v > 0 {
			tot = v
		}
	}
	return st, tot, true
}

func getWithRetry(ctx context.Context, client *http.Client, rawURL string, maxAttempts int, baseDelay time.Duration) (*http.Response, error) {
	var lastErr error
	for attempt := 0; attempt < maxAttempts; attempt++ {
		if err := ctx.Err(); err != nil {
			return nil, err
		}
		req, err := http.NewRequestWithContext(ctx, http.MethodGet, rawURL, nil)
		if err != nil {
			return nil, err
		}
		res, err := client.Do(req)
		if err == nil {
			if !isRetryableStatus(res.StatusCode) || attempt == maxAttempts-1 {
				return res, nil
			}
			lastErr = fmt.Errorf("HttpError: %d %s", res.StatusCode, http.StatusText(res.StatusCode))
			_ = res.Body.Close()
		} else {
			if ctx.Err() != nil {
				return nil, ctx.Err()
			}
			lastErr = err
			if attempt == maxAttempts-1 {
				return nil, lastErr
			}
		}
		client.CloseIdleConnections()
		if !sleepWithContext(ctx, retryBackoff(baseDelay, attempt)) {
			return nil, ctx.Err()
		}
	}
	return nil, lastErr
}

func (g *GitHubUpdater) logWarn(msg string, kv ...any) {
	g.mu.Lock()
	log := g.log
	g.mu.Unlock()
	if log != nil {
		log.Warn(msg, kv...)
	}
}

func (g *GitHubUpdater) downloadWithResume(ctx context.Context, e *manifestEntry, info UpdateInfo) error {
	dir := g.CacheDir
	if dir == "" {
		dir = filepath.Join(os.TempDir(), "nomi-updater")
	}
	if err := os.MkdirAll(dir, 0o755); err != nil {
		return err
	}
	dst := filepath.Join(dir, filepath.Base(e.File))
	tmp := dst + ".part"
	metaPath := dst + partMetaSuffix
	wantSHA := strings.ToLower(e.Sha256)

	if fileSHA(dst) == wantSHA {
		removePartFiles(tmp, metaPath)
		return g.done(dst, info)
	}

	var offset int64
	var etag string
	if meta, ok := readPartMeta(metaPath); ok && strings.EqualFold(meta.Sha256, wantSHA) {
		if st, err := os.Stat(tmp); err == nil && st.Size() > 0 {
			if e.Size > 0 && st.Size() == e.Size {
				if fileSHA(tmp) == wantSHA {
					_ = os.Remove(metaPath)
					if err := os.Rename(tmp, dst); err != nil {
						return err
					}
					return g.done(dst, info)
				}
				removePartFiles(tmp, metaPath)
			} else if e.Size <= 0 || st.Size() < e.Size {
				offset = st.Size()
				etag = meta.ETag
			} else {
				removePartFiles(tmp, metaPath)
			}
		}
	} else {
		removePartFiles(tmp, metaPath)
	}

	client, ownsClient := g.downloadClient()
	if ownsClient {
		defer client.CloseIdleConnections()
	}

	idleTimeout := g.readIdleTimeout()
	baseDelay := g.retryBaseDelay()
	maxStalled := g.maxStalledRetries()
	maxTotal := g.maxTotalRetries()

	candidates := downloadmirror.CandidatesWithExtra(e.URL, e.OriginURL)
	if len(candidates) == 0 {
		return fmt.Errorf("missing download url for %s", e.File)
	}
	urlIdx := 0
	sourceStalled := 0
	switchThreshold := min(maxStalled, 2)
	if switchThreshold < 1 {
		switchThreshold = 1
	}

	sessionStart := time.Now()
	var sessionBytes int64
	stalledRetries := 0
	totalRetries := 0
	hadResume := offset > 0
	retriedFullAfterMismatch := false
	var lastErr error
	buf := make([]byte, 256<<10)

	switchMirror := func(reason string) bool {
		if urlIdx+1 >= len(candidates) {
			return false
		}
		prevURL := candidates[urlIdx]
		urlIdx++
		etag = ""
		stalledRetries = 0
		sourceStalled = 0
		client.CloseIdleConnections()
		g.logWarn("switching update download mirror", "from", prevURL, "to", candidates[urlIdx], "offset", offset, "reason", reason)
		return true
	}

	reportRetry := func(err error, wrote int64) bool {
		lastErr = err
		if ctx.Err() != nil {
			return false
		}
		client.CloseIdleConnections()
		if wrote > 0 {
			stalledRetries = 0
			sourceStalled = 0
		} else {
			stalledRetries++
			sourceStalled++
		}
		totalRetries++
		if totalRetries > maxTotal {
			return false
		}
		if wrote == 0 && sourceStalled >= switchThreshold && switchMirror(err.Error()) {
			return sleepWithContext(ctx, baseDelay)
		}
		if stalledRetries > maxStalled {
			return false
		}
		delay := retryBackoff(baseDelay, max(stalledRetries-1, 0))
		g.logWarn("update download interrupted, resuming", "url", candidates[urlIdx], "offset", offset, "retry", totalRetries, "error", err.Error())
		return sleepWithContext(ctx, delay)
	}

	for {
		if err := ctx.Err(); err != nil {
			return err
		}
		currentURL := candidates[urlIdx]
		attemptCtx, attemptCancel := context.WithCancel(ctx)
		var timedOut atomic.Bool
		idleTimer := time.AfterFunc(idleTimeout, func() {
			timedOut.Store(true)
			attemptCancel()
		})
		resetIdle := func() {
			idleTimer.Reset(idleTimeout)
		}

		req, err := http.NewRequestWithContext(attemptCtx, http.MethodGet, currentURL, nil)
		if err != nil {
			idleTimer.Stop()
			attemptCancel()
			if switchMirror(err.Error()) {
				continue
			}
			return err
		}
		if offset > 0 {
			req.Header.Set("Range", fmt.Sprintf("bytes=%d-", offset))
			if etag != "" {
				req.Header.Set("If-Range", etag)
			}
		}

		res, err := client.Do(req)
		if err != nil {
			idleTimer.Stop()
			attemptCancel()
			if ctx.Err() != nil {
				return ctx.Err()
			}
			if timedOut.Load() {
				err = fmt.Errorf("download stalled: no data for %s", idleTimeout)
			}
			if !reportRetry(err, 0) {
				if ctx.Err() != nil {
					return ctx.Err()
				}
				return lastErr
			}
			continue
		}

		resetIdle()
		var openFlag int
		total := e.Size
		switch {
		case offset > 0 && res.StatusCode == http.StatusPartialContent:
			start, rangeTotal, ok := parseContentRangeStart(res.Header.Get("Content-Range"))
			if !ok || start != offset {
				_ = res.Body.Close()
				idleTimer.Stop()
				attemptCancel()
				removePartFiles(tmp, metaPath)
				offset, etag, hadResume = 0, "", false
				continue
			}
			if total <= 0 && rangeTotal > 0 {
				total = rangeTotal
			}
			openFlag = os.O_CREATE | os.O_WRONLY | os.O_APPEND
		case res.StatusCode == http.StatusOK:
			if offset > 0 {
				offset, hadResume = 0, false
			}
			if total <= 0 {
				total = res.ContentLength
			}
			etag = res.Header.Get("ETag")
			openFlag = os.O_CREATE | os.O_WRONLY | os.O_TRUNC
			writePartMeta(metaPath, partMeta{Sha256: wantSHA, Size: total, ETag: etag, URL: currentURL})
		case offset > 0 && res.StatusCode == http.StatusRequestedRangeNotSatisfiable:
			_ = res.Body.Close()
			idleTimer.Stop()
			attemptCancel()
			if fileSHA(tmp) == wantSHA {
				_ = os.Remove(metaPath)
				if err := os.Rename(tmp, dst); err != nil {
					return err
				}
				return g.done(dst, info)
			}
			removePartFiles(tmp, metaPath)
			offset, etag, hadResume = 0, "", false
			continue
		case isRetryableStatus(res.StatusCode):
			httpErr := fmt.Errorf("HttpError: %d %s", res.StatusCode, http.StatusText(res.StatusCode))
			_ = res.Body.Close()
			idleTimer.Stop()
			attemptCancel()
			if !reportRetry(httpErr, 0) {
				if ctx.Err() != nil {
					return ctx.Err()
				}
				return lastErr
			}
			continue
		default:
			httpErr := fmt.Errorf("HttpError: %d %s", res.StatusCode, http.StatusText(res.StatusCode))
			_ = res.Body.Close()
			idleTimer.Stop()
			attemptCancel()
			if switchMirror(httpErr.Error()) {
				continue
			}
			if offset == 0 {
				removePartFiles(tmp, metaPath)
			}
			return httpErr
		}

		f, err := os.OpenFile(tmp, openFlag, 0o644)
		if err != nil {
			_ = res.Body.Close()
			idleTimer.Stop()
			attemptCancel()
			return err
		}
		n := offset
		var attemptWrote int64
		sent := int64(-1)
		lastEmit := time.Time{}
		if offset > 0 {
			lastEmit = time.Now()
			g.progressSession(n, total, sessionBytes, sessionStart)
			sent = n
		}

		var readErr error
		var writeErr error
		for {
			k, rerr := res.Body.Read(buf)
			if k > 0 {
				resetIdle()
				if _, werr := f.Write(buf[:k]); werr != nil {
					writeErr = werr
					break
				}
				n += int64(k)
				attemptWrote += int64(k)
				sessionBytes += int64(k)
				if time.Since(lastEmit) > 500*time.Millisecond {
					lastEmit, sent = time.Now(), n
					g.progressSession(n, total, sessionBytes, sessionStart)
				}
			}
			if rerr != nil {
				if rerr != io.EOF {
					readErr = rerr
				}
				break
			}
		}
		_ = f.Close()
		_ = res.Body.Close()
		idleTimer.Stop()
		attemptCancel()

		if writeErr != nil {
			return writeErr
		}
		if sent != n {
			g.progressSession(n, total, sessionBytes, sessionStart)
		}
		offset = n

		if readErr != nil {
			if ctx.Err() != nil {
				return ctx.Err()
			}
			if timedOut.Load() && !errors.Is(readErr, context.Canceled) {
				readErr = fmt.Errorf("download stalled: no data for %s: %w", idleTimeout, readErr)
			} else if timedOut.Load() {
				readErr = fmt.Errorf("download stalled: no data for %s", idleTimeout)
			}
			if !reportRetry(readErr, attemptWrote) {
				if ctx.Err() != nil {
					return ctx.Err()
				}
				return lastErr
			}
			continue
		}

		// Server or proxy closed cleanly before sending the full expected file.
		if e.Size > 0 && n < e.Size {
			truncErr := fmt.Errorf("unexpected EOF: received %d of %d bytes", n, e.Size)
			if !reportRetry(truncErr, attemptWrote) {
				if ctx.Err() != nil {
					return ctx.Err()
				}
				return lastErr
			}
			continue
		}

		got := fileSHA(tmp)
		if got != wantSHA {
			wasResume := hadResume
			removePartFiles(tmp, metaPath)
			offset, etag, hadResume = 0, "", false
			if switchMirror(fmt.Sprintf("sha256 mismatch: expected %s, got %s", e.Sha256, got)) {
				continue
			}
			if wasResume && !retriedFullAfterMismatch {
				retriedFullAfterMismatch = true
				g.logWarn("resumed update checksum mismatch, restarting full download")
				continue
			}
			return fmt.Errorf("sha256 checksum mismatch, expected %s, got %s", e.Sha256, got)
		}
		_ = os.Remove(metaPath)
		if err := os.Rename(tmp, dst); err != nil {
			return err
		}
		return g.done(dst, info)
	}
}

func (g *GitHubUpdater) progressSession(n, total, sessionBytes int64, sessionStart time.Time) {
	ev := g.events()
	if ev.DownloadProgress == nil {
		return
	}
	pct := 0.0
	if total > 0 {
		pct = float64(n) / float64(total) * 100
		if pct > 100 {
			pct = 100
		}
	}
	bps := float64(sessionBytes) / max(time.Since(sessionStart).Seconds(), 0.001)
	ev.DownloadProgress(ProgressInfo{
		Percent:        pct,
		BytesPerSecond: float64(int64(bps)),
		Transferred:    float64(n),
		Total:          float64(total),
	})
}
