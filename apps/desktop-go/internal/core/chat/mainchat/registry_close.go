package mainchat

import (
	"context"
	"errors"
	"log"
	"sync"
	"time"

	"github.com/Cookieboty/nomi-ai/apps/desktop-go/internal/core/chat/convstore"
)

var closeWaitTimeout = 1500 * time.Millisecond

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

func closeActorsBounded(ids []string, timeout time.Duration, release func(string) error) {
	if len(ids) == 0 {
		return
	}
	var wg sync.WaitGroup
	wg.Add(len(ids))
	for _, id := range ids {
		convID := id
		go func() {
			defer wg.Done()
			_ = release(convID)
		}()
	}
	done := make(chan struct{})
	go func() {
		wg.Wait()
		close(done)
	}()
	if timeout <= 0 {
		<-done
		return
	}
	select {
	case <-done:
	case <-time.After(timeout):
		log.Printf("[mainchat] close timed out after %v with %d actors", timeout, len(ids))
	}
}

func (r *Registry) Release(id string) error {
	for {
		r.mu.Lock()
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
			a.cancel()
			a.session.Interrupt("application owner released; no automatic replay")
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
	ids := []string{}
	for id := range r.actors {
		ids = append(ids, id)
	}
	for id := range r.releasing {
		ids = append(ids, id)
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
	r.mu.Unlock()
	for _, cancel := range pendingCancels {
		cancel()
	}
	timeout := closeWaitTimeout
	if len(loadingWaits) > 0 {
		if timeout <= 0 {
			for _, wait := range loadingWaits {
				<-wait
			}
		} else {
			deadline := time.Now().Add(timeout)
			var waitWg sync.WaitGroup
			waitWg.Add(len(loadingWaits))
			for _, wait := range loadingWaits {
				ch := wait
				go func() {
					defer waitWg.Done()
					<-ch
				}()
			}
			loadingDone := make(chan struct{})
			go func() {
				waitWg.Wait()
				close(loadingDone)
			}()
			select {
			case <-loadingDone:
			case <-time.After(time.Until(deadline)):
				log.Printf("[mainchat] close timed out after %v waiting for %d loading actors", timeout, len(loadingWaits))
				return
			}
			timeout = time.Until(deadline)
			if timeout < time.Millisecond {
				timeout = time.Millisecond
			}
		}
	}
	closeActorsBounded(ids, timeout, r.Release)
}
