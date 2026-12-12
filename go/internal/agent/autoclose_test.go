package agent

import "testing"

// The cases of src/main/autoClose.test.ts.

type paneHarness struct {
	clock  *fakeClock
	auto   *AutoClose
	closed int
}

func pane(busy func() bool) *paneHarness {
	if busy == nil {
		busy = func() bool { return false }
	}
	h := &paneHarness{clock: newFakeClock()}
	h.auto = NewAutoClose(busy, func() { h.closed++ }, h.clock)
	return h
}

func TestASubagentsPaneClosesAfterItsTurnEndsUnlessAnotherTurnStartsFirst(t *testing.T) {
	h := pane(nil)
	h.auto.TurnStarted()
	h.auto.TurnEnded("end_turn")
	h.clock.Advance(1000)
	h.auto.TurnStarted()
	h.clock.RunAll()
	equal(t, h.closed, 0)
	h.auto.TurnEnded("end_turn")
	h.clock.RunAll()
	equal(t, h.closed, 1)
}

func TestAPaneTheUserIsUsingStaysOpenForAMinuteAfterTheirLastInputOrUntilTheyLeave(t *testing.T) {
	h := pane(nil)
	h.auto.TurnEnded("end_turn")
	h.auto.Looked()
	h.clock.Advance(50_000)
	h.auto.Looked()
	h.clock.Advance(50_000)
	equal(t, h.closed, 0)
	h.auto.Focus(false)
	h.clock.Advance(4000)
	equal(t, h.closed, 1)
}

func TestFocusAloneDoesNotCountAsLookingSinceRexFocusesAPaneInASessionNoOneViews(t *testing.T) {
	h := pane(nil)
	h.auto.Focus(true)
	h.auto.TurnEnded("end_turn")
	h.clock.Advance(4000)
	equal(t, h.closed, 1)
}

func TestAPaneReopenedToReadStaysAMinuteThenCloses(t *testing.T) {
	h := pane(nil)
	h.auto.HistoryLoaded()
	h.clock.Advance(30_000)
	equal(t, h.closed, 0)
	h.clock.Advance(30_000)
	equal(t, h.closed, 1)
}

func TestAPaneStaysOpenAfterAFailedTurnOrOnceTheUserHasWrittenInIt(t *testing.T) {
	failed := pane(nil)
	failed.auto.TurnEnded("error")
	joined := pane(nil)
	joined.auto.UserWrote()
	joined.auto.TurnEnded("end_turn")
	failed.clock.RunAll()
	joined.clock.RunAll()
	equal(t, failed.closed, 0)
	equal(t, joined.closed, 0)
}

func TestAPaneStaysOpenWhileItsAgentWaitsForAnAnswerOrItsOwnBackgroundWork(t *testing.T) {
	busy := true
	h := pane(func() bool { return busy })
	h.auto.Asked()
	h.auto.TurnEnded("end_turn")
	h.clock.RunAll()
	h.auto.Answered()
	h.auto.Consider()
	h.clock.RunAll()
	equal(t, h.closed, 0)
	busy = false
	h.auto.Consider()
	h.clock.RunAll()
	equal(t, h.closed, 1)
}
