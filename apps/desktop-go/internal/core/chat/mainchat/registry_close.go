package mainchat

import (
	"log"
	"sync"
	"time"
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

func closeActorsBounded(ids []string, release func(string) error) {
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
	timeout := closeWaitTimeout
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
