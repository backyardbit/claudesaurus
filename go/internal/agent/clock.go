package agent

import (
	"sync"
	"time"
)

// Timer is a pending call that can be called off.
type Timer interface {
	// Stop calls the timer off. It is harmless on one that has fired.
	Stop()
}

// Clock tells the time and runs calls later. The pieces that wait (AutoClose, BackgroundWork,
// SessionStore) take one so that tests can move time by hand.
type Clock interface {
	// NowMs is the time in milliseconds since 1970, JavaScript's Date.now().
	NowMs() int64
	// AfterFunc calls f once, d from now.
	AfterFunc(d time.Duration, f func()) Timer
}

type systemClock struct{ lock sync.Locker }

type systemTimer struct{ timer *time.Timer }

func (t systemTimer) Stop() { t.timer.Stop() }

func (c systemClock) NowMs() int64 { return time.Now().UnixMilli() }

func (c systemClock) AfterFunc(d time.Duration, f func()) Timer {
	if d < 0 {
		d = 0
	}
	if c.lock == nil {
		return systemTimer{time.AfterFunc(d, f)}
	}
	var mu sync.Mutex
	stopped := false
	timer := time.AfterFunc(d, func() {
		c.lock.Lock()
		defer c.lock.Unlock()
		mu.Lock()
		gone := stopped
		mu.Unlock()
		if !gone {
			f()
		}
	})
	return lockedTimer{timer: timer, mu: &mu, stopped: &stopped}
}

type lockedTimer struct {
	timer   *time.Timer
	mu      *sync.Mutex
	stopped *bool
}

func (t lockedTimer) Stop() {
	t.mu.Lock()
	*t.stopped = true
	t.mu.Unlock()
	t.timer.Stop()
}

// SystemClock is the real clock. Its timers each fire on a goroutine of their own.
func SystemClock() Clock { return systemClock{} }

// SerialClock is the real clock with every timer's call made while holding lock. AutoClose and
// BackgroundWork are, like the TypeScript they port, written for one thread: give them a
// SerialClock and hold the same lock around every call into them, and their timers take their
// turn with everything else. A timer stopped while its call waits for the lock does not run.
func SerialClock(lock sync.Locker) Clock { return systemClock{lock: lock} }
