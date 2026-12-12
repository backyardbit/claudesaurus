package agent

import (
	"time"

	"github.com/backyardbit/claudesaurus/go/internal/protocol"
)

const (
	closeDelayMs = 4000
	lookingMs    = 60_000
)

// AutoClose closes a subagent's pane once its work is over and nobody is using it: four seconds
// after its turn ends, or a minute after the user last did something in it.
//
// Like the TypeScript it ports it is written for one thread. Hold one lock around every call
// into it, and give it a SerialClock of that lock (see SerialClock) so its timer takes the same
// lock.
type AutoClose struct {
	busy  func() bool
	close func()
	clock Clock

	over           bool
	hasLooked      bool
	lookedAt       int64
	userWrote      bool
	awaitingAnswer bool
	timer          Timer
}

// NewAutoClose makes the closer of a pane. busy reports whether the pane still has work of its
// own to wait for, and close closes it. A nil clock is the real one.
func NewAutoClose(busy func() bool, close func(), clock Clock) *AutoClose {
	if clock == nil {
		clock = SystemClock()
	}
	return &AutoClose{busy: busy, close: close, clock: clock}
}

func (a *AutoClose) finished() bool {
	return a.over && !a.userWrote && !a.awaitingAnswer && !a.busy()
}

// looking reports whether the user did something in the pane within the last minute.
func (a *AutoClose) looking() bool {
	return a.hasLooked && a.clock.NowMs()-a.lookedAt < lookingMs
}

// Consider decides afresh when to close: call it when what busy reports may have changed.
func (a *AutoClose) Consider() {
	if a.timer != nil {
		a.timer.Stop()
	}
	a.timer = nil
	if !a.finished() {
		return
	}
	delay := int64(closeDelayMs)
	if a.hasLooked {
		delay = max(delay, a.lookedAt+lookingMs-a.clock.NowMs())
	}
	a.timer = a.clock.AfterFunc(time.Duration(delay)*time.Millisecond, func() {
		if !a.finished() {
			return
		}
		if a.looking() {
			a.Consider()
		} else {
			a.close()
		}
	})
}

// HistoryLoaded is for a pane reopened on a finished session: it stays a minute, to be read.
func (a *AutoClose) HistoryLoaded() {
	a.over = true
	a.hasLooked, a.lookedAt = true, a.clock.NowMs()
	a.Consider()
}

func (a *AutoClose) TurnStarted() {
	a.over = false
	a.Consider()
}

// TurnEnded ends the pane's work, unless the turn failed: then the pane stays for the user.
func (a *AutoClose) TurnEnded(stopReason protocol.StopReason) {
	a.over = stopReason != protocol.StopError
	a.Consider()
}

// Looked is for anything the user does in the pane.
func (a *AutoClose) Looked() {
	a.hasLooked, a.lookedAt = true, a.clock.NowMs()
	a.Consider()
}

// Focus is for the pane gaining or losing focus. Losing it ends the minute the user is given;
// gaining it counts for nothing, since Rex focuses a pane in a session no one is viewing.
func (a *AutoClose) Focus(isFocused bool) {
	if isFocused {
		return
	}
	a.hasLooked = false
	a.Consider()
}

// UserWrote is for the user sending the subagent a message: the pane is theirs from then on.
func (a *AutoClose) UserWrote() { a.userWrote = true }

// Asked and Answered are for the subagent asking its parent a question and getting the answer.
func (a *AutoClose) Asked()    { a.awaitingAnswer = true }
func (a *AutoClose) Answered() { a.awaitingAnswer = false }
