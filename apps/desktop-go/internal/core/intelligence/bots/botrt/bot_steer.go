package botrt

import (
	"strings"

	"github.com/Cookieboty/nomi-ai/apps/desktop-go/internal/core/intelligence/bots"
)

type botSteerEntry struct {
	id int64
	fn func(text string) bool
}

func (a *Runtime) registerSteerer(runID string, fn func(text string) bool) func() {
	if a == nil || strings.TrimSpace(runID) == "" || fn == nil {
		return func() {}
	}
	a.steerMu.Lock()
	if a.activeSteerers == nil {
		a.activeSteerers = map[string]*botSteerEntry{}
	}
	a.steerSeq++
	entry := &botSteerEntry{id: a.steerSeq, fn: fn}
	a.activeSteerers[runID] = entry
	a.steerMu.Unlock()
	return func() {
		a.steerMu.Lock()
		if cur := a.activeSteerers[runID]; cur != nil && cur.id == entry.id {
			delete(a.activeSteerers, runID)
		}
		a.steerMu.Unlock()
	}
}

// SteerActiveRun injects text into an active manual Bot run (or its currently
// running delegated task/CLI tab). Returns false if no active run accepts it.
func (a *Runtime) SteerActiveRun(runID, text string) bool {
	if a == nil || strings.TrimSpace(runID) == "" || strings.TrimSpace(text) == "" {
		return false
	}
	a.steerMu.Lock()
	entry := a.activeSteerers[runID]
	a.steerMu.Unlock()
	if entry == nil || entry.fn == nil {
		return false
	}
	return entry.fn(strings.TrimSpace(text))
}

func (a *Runtime) steerDelegation(ref bots.DelegatedSessionRef, text string) bool {
	if a == nil || strings.TrimSpace(text) == "" {
		return false
	}
	if ref.TaskID != "" && a.tasksSvc != nil {
		if a.tasksSvc.Steer(ref.TaskID, text) {
			return true
		}
	}
	if ref.TabID != "" && a.harnessOrchFn != nil {
		if o := a.harnessOrchFn(); o != nil {
			if ok, err := o.SteerTab(ref.TabID, text).Wait(); err == nil && ok {
				return true
			}
		}
	}
	return false
}

func (w *botWork) latestRunningDelegation() (bots.DelegatedSessionRef, bool) {
	if w == nil {
		return bots.DelegatedSessionRef{}, false
	}
	w.mpMu.Lock()
	defer w.mpMu.Unlock()
	for i := len(w.state.DelegatedSessions) - 1; i >= 0; i-- {
		ref := w.state.DelegatedSessions[i]
		if ref.Status == "running" {
			return ref, true
		}
	}
	return bots.DelegatedSessionRef{}, false
}
