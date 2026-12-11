package agent

import (
	"encoding/json"
	"math"
	"reflect"
	"sort"
	"sync"
	"testing"
	"time"

	"github.com/backyardbit/claudesaurus/go/internal/protocol"
)

func ptr[T any](value T) *T { return &value }

func equal(t *testing.T, got, want any) {
	t.Helper()
	if !reflect.DeepEqual(got, want) {
		t.Errorf("got  %#v\nwant %#v", got, want)
	}
}

// sameJSON compares a value's JSON with the JSON a TypeScript test expects, by value.
func sameJSON(t *testing.T, got any, want string) {
	t.Helper()
	encoded, err := protocol.Marshal(got)
	if err != nil {
		t.Fatal(err)
	}
	var a, b any
	if err := json.Unmarshal(encoded, &a); err != nil {
		t.Fatalf("%s: %v", encoded, err)
	}
	if err := json.Unmarshal([]byte(want), &b); err != nil {
		t.Fatalf("%s: %v", want, err)
	}
	if !reflect.DeepEqual(a, b) {
		t.Errorf("got  %s\nwant %s", encoded, want)
	}
}

// seeded is the random number generator of invariants.test.ts. JavaScript's numbers are float64
// and its % is fmod, so the same arithmetic gives the same sequence here.
func seeded(seed int) func(below int) int {
	state := float64(seed)
	return func(below int) int {
		state = math.Mod(state*1103515245+12345, 2147483648)
		return int(math.Floor(state / 2147483648 * float64(below)))
	}
}

// fakeClock is a clock that tests move by hand, like vitest's fake timers.
type fakeClock struct {
	mu     sync.Mutex
	now    int64
	next   int
	timers []*fakeTimer
}

type fakeTimer struct {
	clock *fakeClock
	at    int64
	order int
	call  func()
	done  bool
}

func (t *fakeTimer) Stop() {
	t.clock.mu.Lock()
	defer t.clock.mu.Unlock()
	t.done = true
}

func newFakeClock() *fakeClock { return &fakeClock{now: 1_800_000_000_000} }

func (c *fakeClock) NowMs() int64 {
	c.mu.Lock()
	defer c.mu.Unlock()
	return c.now
}

func (c *fakeClock) AfterFunc(d time.Duration, f func()) Timer {
	c.mu.Lock()
	defer c.mu.Unlock()
	if d < 0 {
		d = 0
	}
	timer := &fakeTimer{clock: c, at: c.now + d.Milliseconds(), order: c.next, call: f}
	c.next++
	c.timers = append(c.timers, timer)
	return timer
}

// due takes the next timer to fire at or before limit off the list.
func (c *fakeClock) due(limit int64) *fakeTimer {
	c.mu.Lock()
	defer c.mu.Unlock()
	live := c.timers[:0]
	for _, timer := range c.timers {
		if !timer.done {
			live = append(live, timer)
		}
	}
	c.timers = live
	sort.SliceStable(c.timers, func(a, b int) bool {
		if c.timers[a].at != c.timers[b].at {
			return c.timers[a].at < c.timers[b].at
		}
		return c.timers[a].order < c.timers[b].order
	})
	if len(c.timers) == 0 || c.timers[0].at > limit {
		return nil
	}
	timer := c.timers[0]
	c.timers = c.timers[1:]
	timer.done = true
	if timer.at > c.now {
		c.now = timer.at
	}
	return timer
}

// Advance is vi.advanceTimersByTime: it moves time on, firing each timer that comes due.
func (c *fakeClock) Advance(ms int64) {
	c.mu.Lock()
	limit := c.now + ms
	c.mu.Unlock()
	for timer := c.due(limit); timer != nil; timer = c.due(limit) {
		timer.call()
	}
	c.mu.Lock()
	c.now = limit
	c.mu.Unlock()
}

// RunAll is vi.runAllTimers: it fires timers, moving time to each, until none is left.
func (c *fakeClock) RunAll() {
	for range 10_000 {
		timer := c.due(math.MaxInt64)
		if timer == nil {
			return
		}
		timer.call()
	}
	panic("timers keep setting timers")
}
