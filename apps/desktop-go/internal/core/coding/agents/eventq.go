package agents

import "sync"

// EventQueue 是一个非阻塞有界串行事件队列，用于在锁外有序派发监视回调。
type EventQueue struct {
	ch       chan func()
	done     chan struct{}
	stopOnce sync.Once
	wg       sync.WaitGroup
}

// NewEventQueue 创建并启动容量为 buf 的串行事件队列。
func NewEventQueue(buf int) *EventQueue {
	q := &EventQueue{
		ch:   make(chan func(), buf),
		done: make(chan struct{}),
	}
	q.wg.Add(1)
	go func() {
		defer q.wg.Done()
		for {
			select {
			case <-q.done:
				return
			case fn := <-q.ch:
				if fn != nil {
					fn()
				}
			}
		}
	}()
	return q
}

// Post 非阻塞投递一个回调；队列满或已停止时直接丢弃。
func (q *EventQueue) Post(fn func()) {
	if fn == nil {
		return
	}
	select {
	case <-q.done:
		return
	default:
	}
	select {
	case q.ch <- fn:
	case <-q.done:
	default:
	}
}

// Stop 关闭队列并等待已取出的任务执行完毕。
func (q *EventQueue) Stop() {
	q.stopOnce.Do(func() {
		close(q.done)
		q.wg.Wait()
	})
}
