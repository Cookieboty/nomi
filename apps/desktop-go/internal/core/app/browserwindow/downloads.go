package browserwindow

import (
	"context"
	"path/filepath"
	"strings"
	"time"

	"github.com/Cookieboty/nomi-ai/apps/desktop-go/internal/core/workspace/desktop"
	"github.com/Cookieboty/nomi-ai/apps/desktop-go/internal/shell"
)

const (
	maxDownloadsPerWindow  = 32
	downloadDetectWindow   = 350 * time.Millisecond
	downloadPollInterval   = 50 * time.Millisecond
	defaultDownloadMaxWait = 4 * time.Second
)

func (m *Manager) browserEvents(id string) shell.BrowserEvents {
	return shell.BrowserEvents{
		Loaded:          func(u string, ok bool, message string) { m.loaded(id, u, ok, message) },
		Closed:          func() { m.closed(id) },
		DownloadStarted: func(path, name string) { m.RecordDownloadStarted(id, path, name) },
		Downloaded:      func(path, name string, size int64, ok bool, message string) { m.RecordDownloaded(id, path, name, size, ok, message) },
	}
}

// RecordDownloadStarted tracks the start of a native browser download.
func (m *Manager) RecordDownloadStarted(id, path, name string) {
	path = strings.TrimSpace(path)
	if name == "" && path != "" {
		name = filepath.Base(path)
	}
	now := time.Now().UnixMilli()
	m.mu.Lock()
	defer m.mu.Unlock()
	st := m.open[id]
	if st == nil {
		return
	}
	updateDownloadLocked(st, desktop.BrowserDownload{
		Path:      path,
		Name:      name,
		Status:    "downloading",
		StartedAt: now,
		UpdatedAt: now,
	})
}

// RecordDownloaded updates a tracked download record to completed or failed.
func (m *Manager) RecordDownloaded(id, path, name string, size int64, ok bool, message string) {
	path = strings.TrimSpace(path)
	if name == "" && path != "" {
		name = filepath.Base(path)
	}
	status := "completed"
	if !ok {
		status = "failed"
	}
	now := time.Now().UnixMilli()
	m.mu.Lock()
	defer m.mu.Unlock()
	st := m.open[id]
	if st == nil {
		return
	}
	updateDownloadLocked(st, desktop.BrowserDownload{
		Path:      path,
		Name:      name,
		Size:      size,
		Status:    status,
		Error:     strings.TrimSpace(message),
		StartedAt: now,
		UpdatedAt: now,
	})
}

func updateDownloadLocked(st *state, rec desktop.BrowserDownload) {
	for i := len(st.downloads) - 1; i >= 0; i-- {
		cur := &st.downloads[i]
		samePath := rec.Path != "" && cur.Path == rec.Path
		sameNamePending := rec.Path == "" && cur.Status == "downloading" && rec.Name != "" && cur.Name == rec.Name
		if samePath || sameNamePending {
			if cur.StartedAt > 0 {
				rec.StartedAt = cur.StartedAt
			}
			if rec.Path == "" {
				rec.Path = cur.Path
			}
			if rec.Name == "" {
				rec.Name = cur.Name
			}
			*cur = rec
			return
		}
	}
	st.downloads = append(st.downloads, rec)
	if len(st.downloads) > maxDownloadsPerWindow {
		st.downloads = append([]desktop.BrowserDownload(nil), st.downloads[len(st.downloads)-maxDownloadsPerWindow:]...)
	}
}

// BrowserDownloads returns a snapshot copy of tracked downloads for a browser window.
func (m *Manager) BrowserDownloads(id string) []desktop.BrowserDownload {
	m.mu.Lock()
	defer m.mu.Unlock()
	st := m.open[id]
	if st == nil || len(st.downloads) == 0 {
		return nil
	}
	out := make([]desktop.BrowserDownload, len(st.downloads))
	copy(out, st.downloads)
	return out
}

// WaitBrowserDownloads briefly checks whether a click/submit initiated a download
// after sinceUnixMs, and if any download is active, waits up to maxWait for completion.
func (m *Manager) WaitBrowserDownloads(ctx context.Context, id string, sinceUnixMs int64, maxWait time.Duration) []desktop.BrowserDownload {
	if maxWait <= 0 {
		maxWait = defaultDownloadMaxWait
	}
	detectDeadline := time.Now().Add(downloadDetectWindow)
	waitDeadline := time.Now().Add(maxWait)
	for {
		recs := m.BrowserDownloads(id)
		active := false
		recent := false
		for _, r := range recs {
			if r.Status == "downloading" {
				active = true
			}
			if r.UpdatedAt >= sinceUnixMs || r.StartedAt >= sinceUnixMs {
				recent = true
			}
		}
		now := time.Now()
		if !active && (recent || !now.Before(detectDeadline)) {
			return recs
		}
		if active && !now.Before(waitDeadline) {
			return recs
		}
		select {
		case <-ctx.Done():
			return recs
		case <-time.After(downloadPollInterval):
		}
	}
}
