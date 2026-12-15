package handler

import (
	"sync"
	"time"
)

// backgroundTasks counts work started after a response (emails), so shutdown can
// wait for it while the database is still open. Once wait is called, start
// reports false and the caller runs the work inline instead.
type backgroundTasks struct {
	mu     sync.Mutex
	wg     sync.WaitGroup
	closed bool
}

func (b *backgroundTasks) start() bool {
	b.mu.Lock()
	defer b.mu.Unlock()
	if b.closed {
		return false
	}
	b.wg.Add(1)
	return true
}

func (b *backgroundTasks) done() { b.wg.Done() }

// wait stops new background work and waits for the running work, up to timeout.
// It reports whether everything finished.
func (b *backgroundTasks) wait(timeout time.Duration) bool {
	b.mu.Lock()
	b.closed = true
	b.mu.Unlock()

	finished := make(chan struct{})
	go func() {
		b.wg.Wait()
		close(finished)
	}()

	timer := time.NewTimer(timeout)
	defer timer.Stop()
	select {
	case <-finished:
		return true
	case <-timer.C:
		return false
	}
}
