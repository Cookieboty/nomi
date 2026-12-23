package mainchat

import (
	"context"
	"errors"
	"log"
	"runtime/debug"
	"sync"
	"sync/atomic"
	"time"

	cr "github.com/Cookieboty/nomi-ai/apps/desktop-go/internal/core/chat/conversationruntime"
	"github.com/Cookieboty/nomi-ai/apps/desktop-go/internal/core/chat/convstore"
)

var (
	closeWaitTimeout  = 1500 * time.Millisecond
	lastFreeOSMemUnix atomic.Int64
)

func freeOSMemoryThrottled() {
	now := time.Now().Unix()
	last := lastFreeOSMemUnix.Load()
	if now-last < 60 {
		return
	}
	if lastFreeOSMemUnix.CompareAndSwap(last, now) {
		debug.FreeOSMemory()
	}
}

func releaseHooksParallel(id string, hooks []func(string)) {
	if len(hooks) == 0 {
		return
	}
	if len(hooks) == 1 {
		hooks[0](id)
		return
	}
	var wg sync.WaitGroup
	wg.Add(len(hooks))
	for _, release := range hooks {
		fn := release
		go func() {
			defer wg.Done()
			fn(id)
		}()
	}
	wg.Wait()
}

func (r *Registry) Release(id string) error {
	return r.release(id, nil, time.Time{}, "")
}

func (r *Registry) release(id string, expected *actor, cutoff time.Time, reason string) error {
	if reason == "" {
		reason = "application owner released; no automatic replay"
	}
	for {
		r.mu.Lock()
		if expected != nil && (r.actors[id] != expected || (!cutoff.IsZero() && r.lastActive[id].After(cutoff)) || r.closed) {
			r.mu.Unlock()
			return cr.ErrBusy
		}
		if done := r.releasing[id]; done != nil {
			r.mu.Unlock()
			<-done
			return nil
		}
		if wait := r.loading[id]; wait != nil {
			r.mu.Unlock()
			<-wait
			continue
		}
		a := r.actors[id]
		if a == nil {
			r.mu.Unlock()
			return nil
		}
		done := make(chan struct{})
		r.releasing[id] = done
		delete(r.actors, id)
		delete(r.autoTitles, id)
		delete(r.titleGens, id)
		delete(r.liveModes, id)
		delete(r.lastActive, id)
		lookupEntry, hasLookup := r.titleLookups[id]
		if hasLookup {
			delete(r.titleLookups, id)
		}
		hooks := []func(string){}
		for _, release := range r.releases {
			if release != nil {
				hooks = append(hooks, release)
			}
		}
		r.mu.Unlock()
		if hasLookup && lookupEntry.cancel != nil {
			lookupEntry.cancel()
		}
		if a != nil {
			a.session.Interrupt(reason)
			a.cancel()
			_ = a.lease.Close()
		}
		releaseHooksParallel(id, hooks)
		r.mu.Lock()
		delete(r.releasing, id)
		close(done)
		r.mu.Unlock()
		return nil
	}
}

func isActorIdle(st cr.SessionState) bool {
	switch st.Phase {
	case cr.PhaseIdle, cr.PhaseCompleted, cr.PhaseFailed, cr.PhaseCanceled:
	default:
		return false
	}
	if st.Queued > 0 || len(st.Approvals) > 0 {
		return false
	}
	w := st.Work
	return !w.Running && w.Queued == 0 && w.PendingApprovals == 0 && w.Background == 0 && w.Subagents == 0
}

// ReclaimIdle 回收超过 maxIdle 未活跃且当前完全空闲的主会话 actor 与其绑定的 CLI 常驻子进程。
func (r *Registry) ReclaimIdle(maxIdle time.Duration) []string {
	if r == nil || maxIdle <= 0 {
		return nil
	}
	now := r.nowTime()
	r.mu.Lock()
	if r.closed {
		r.mu.Unlock()
		return nil
	}
	type cand struct {
		id    string
		actor *actor
	}
	var cands []cand
	var checks []func(string) bool
	for _, check := range r.warmChecks {
		if check != nil {
			checks = append(checks, check)
		}
	}
	for id, a := range r.actors {
		if a == nil {
			continue
		}
		last := r.lastActive[id]
		if !last.IsZero() && now.Sub(last) < maxIdle {
			continue
		}
		cands = append(cands, cand{id: id, actor: a})
	}
	r.mu.Unlock()

	var released []string
	for _, c := range cands {
		if !c.actor.admission.TryLock() {
			continue
		}
		idle := isActorIdle(c.actor.session.State())
		for _, check := range checks {
			if !idle || check(c.id) {
				idle = false
				break
			}
		}
		if idle && r.release(c.id, c.actor, now.Add(-maxIdle), "") == nil {
			released = append(released, c.id)
		}
		c.actor.admission.Unlock()
	}
	if len(released) > 0 {
		freeOSMemoryThrottled()
	}
	return released
}

// StartIdleReclaim 启动周期性的空闲主会话回收协程（幂等，Registry.Close 时停止）。
func (r *Registry) StartIdleReclaim(interval, maxIdle time.Duration) {
	if r == nil || interval <= 0 || maxIdle <= 0 {
		return
	}
	r.mu.Lock()
	if r.closed || r.stopReclaim != nil {
		r.mu.Unlock()
		return
	}
	stop := make(chan struct{})
	r.stopReclaim = stop
	r.mu.Unlock()

	go func() {
		t := time.NewTicker(interval)
		defer t.Stop()
		for {
			select {
			case <-stop:
				return
			case <-t.C:
				r.ReclaimIdle(maxIdle)
			}
		}
	}()
}
func (r *Registry) Delete(id string) error {
	a, err := r.get(id)
	if err != nil {
		if errors.Is(err, convstore.ErrDeleted) || errors.Is(err, convstore.ErrNotFound) || errors.Is(err, convstore.ErrManagedCorrupt) {
			r.mu.Lock()
			delete(r.autoTitles, id)
			delete(r.titleGens, id)
			delete(r.configs, id)
			r.mu.Unlock()
			r.cancelTitleLookup(id)
			return r.Release(id)
		}
		return err
	}
	// Permanent deletion cancels the actor instead of requiring an idle conversation.
	a.cancel()
	a.session.Interrupt("conversation permanently deleted")
	r.mu.Lock()
	delete(r.autoTitles, id)
	delete(r.titleGens, id)
	delete(r.configs, id)
	r.mu.Unlock()
	r.cancelTitleLookup(id)
	return r.Release(id)
}

func (r *Registry) Close() {
	r.mu.Lock()
	if r.closed {
		r.mu.Unlock()
		return
	}
	r.closed = true
	stopReclaim := r.stopReclaim
	r.stopReclaim = nil
	ids := make([]string, 0, len(r.actors)+len(r.releasing))
	seenIDs := make(map[string]struct{}, len(r.actors)+len(r.releasing))
	for id := range r.actors {
		if _, ok := seenIDs[id]; !ok {
			seenIDs[id] = struct{}{}
			ids = append(ids, id)
		}
	}
	for id := range r.releasing {
		if _, ok := seenIDs[id]; !ok {
			seenIDs[id] = struct{}{}
			ids = append(ids, id)
		}
	}
	var loadingWaits []chan struct{}
	for _, wait := range r.loading {
		if wait != nil {
			loadingWaits = append(loadingWaits, wait)
		}
	}
	var pendingCancels []context.CancelFunc
	for id, entry := range r.titleLookups {
		if entry.cancel != nil {
			pendingCancels = append(pendingCancels, entry.cancel)
		}
		delete(r.titleLookups, id)
	}
	r.pendingExternal = nil
	r.mu.Unlock()
	if stopReclaim != nil {
		close(stopReclaim)
	}
	for _, cancel := range pendingCancels {
		cancel()
	}

	var releaseDone chan struct{}
	if len(ids) > 0 {
		releaseDone = make(chan struct{})
		var releaseWg sync.WaitGroup
		releaseWg.Add(len(ids))
		for _, id := range ids {
			convID := id
			go func() {
				defer releaseWg.Done()
				_ = r.Release(convID)
			}()
		}
		go func() {
			releaseWg.Wait()
			close(releaseDone)
		}()
	}

	var loadDone chan struct{}
	var stopLoadWait chan struct{}
	if len(loadingWaits) > 0 {
		loadDone = make(chan struct{})
		stopLoadWait = make(chan struct{})
		var waitWg sync.WaitGroup
		waitWg.Add(len(loadingWaits))
		for _, wait := range loadingWaits {
			ch := wait
			go func() {
				defer waitWg.Done()
				select {
				case <-ch:
				case <-stopLoadWait:
				}
			}()
		}
		go func() {
			waitWg.Wait()
			close(loadDone)
		}()
	}

	timeout := closeWaitTimeout
	if timeout <= 0 {
		if releaseDone != nil {
			<-releaseDone
		}
		if loadDone != nil {
			<-loadDone
		}
		return
	}

	timer := time.NewTimer(timeout)
	defer timer.Stop()
	relDone, ldDone := releaseDone, loadDone
	for relDone != nil || ldDone != nil {
		select {
		case <-relDone:
			relDone = nil
		case <-ldDone:
			ldDone = nil
		case <-timer.C:
			if stopLoadWait != nil {
				close(stopLoadWait)
			}
			if ldDone != nil {
				log.Printf("[mainchat] close timed out after %v waiting for %d loading actors", timeout, len(loadingWaits))
			}
			if relDone != nil {
				log.Printf("[mainchat] close timed out after %v with %d actors", timeout, len(ids))
			}
			return
		}
	}
}
