package agent

import (
	"fmt"
	"os"
	"path/filepath"
	"testing"
)

// The cases of src/main/sessionStore.test.ts.

func temporaryFile(t *testing.T) string {
	return filepath.Join(t.TempDir(), "state", "sessions.json")
}

func stored(t *testing.T, store *SessionStore, id string) StoredSession {
	t.Helper()
	session, ok := store.Get(id)
	if !ok {
		t.Fatalf("the store knows nothing of %q", id)
	}
	return session
}

func TestASessionsAgentTitleAndUsageSurviveARestart(t *testing.T) {
	file := temporaryFile(t)
	first := NewSessionStore(file, nil)
	first.Update("a", SessionChange{Agent: ptr("codex-acp"), Title: ptr("Fix the build")})
	first.Update("a", SessionChange{Used: ptr(10.0), Size: ptr(100.0)})
	got := stored(t, first, "a")
	equal(t, []any{*got.Agent, *got.Title, *got.Used}, []any{"codex-acp", "Fix the build", 10.0})
	first.Flush()
	later := stored(t, NewSessionStore(file, nil), "a")
	equal(t, []any{*later.Agent, *later.Title, *later.Used, *later.Size}, []any{"codex-acp", "Fix the build", 10.0, 100.0})
	if _, ok := NewSessionStore(file, nil).Get("unknown"); ok {
		t.Error("the store knows of a session nobody saved")
	}
}

func TestTwoRunningCopiesKeepEachOthersSessions(t *testing.T) {
	file := temporaryFile(t)
	one := NewSessionStore(file, nil)
	two := NewSessionStore(file, nil)
	one.Update("a", SessionChange{Agent: ptr("claude-acp")})
	two.Update("b", SessionChange{Agent: ptr("grok-build")})
	one.Flush()
	two.Flush()
	later := NewSessionStore(file, nil)
	equal(t, *stored(t, later, "a").Agent, "claude-acp")
	equal(t, *stored(t, later, "b").Agent, "grok-build")
}

func TestAnUpdateKeepsWhatAnotherCopySavedAboutTheSession(t *testing.T) {
	file := temporaryFile(t)
	one := NewSessionStore(file, nil)
	one.Update("a", SessionChange{Agent: ptr("claude-acp"), Title: ptr("Plan the release")})
	one.Flush()
	two := NewSessionStore(file, nil)
	two.Update("a", SessionChange{Used: ptr(5.0), Size: ptr(100.0)})
	two.Flush()
	got := stored(t, NewSessionStore(file, nil), "a")
	equal(t, []any{*got.Agent, *got.Title, *got.Used}, []any{"claude-acp", "Plan the release", 5.0})
}

// Beyond the TypeScript cases: the file's bytes, its limits, and the delayed save.

func TestWritesTheSessionsFileAsTheTypeScriptDoes(t *testing.T) {
	file := temporaryFile(t)
	clock := newFakeClock()
	clock.now = 1000
	store := NewSessionStore(file, clock)
	store.Update("old", SessionChange{Agent: ptr("claude-acp")})
	clock.Advance(100)
	store.Update("new", SessionChange{Agent: ptr("codex-acp"), Title: ptr("a <b> & c")})
	clock.Advance(100)
	// The time keeps the place it was first written in, and the new keys follow it, as in
	// { ...stored, ...change, updatedAt }.
	store.Update("new", SessionChange{Used: ptr(12.0), Size: ptr(200000.0)})
	clock.Advance(799)
	if _, err := os.Stat(file); err == nil {
		t.Fatal("saved before the delay was over")
	}
	clock.Advance(1)
	written, _ := os.ReadFile(file)
	equal(t, string(written), `{"new":{"agent":"codex-acp","title":"a <b> & c","updatedAt":1200,"used":12,"size":200000},"old":{"agent":"claude-acp","updatedAt":1000}}`)

	// Read back, an entry's keys are in the schema's order.
	clock.now = 5000
	again := NewSessionStore(file, clock)
	again.Update("new", SessionChange{Title: ptr("Renamed")})
	again.Flush()
	written, _ = os.ReadFile(file)
	equal(t, string(written), `{"new":{"agent":"codex-acp","title":"Renamed","used":12,"size":200000,"updatedAt":5000},"old":{"agent":"claude-acp","updatedAt":1000}}`)
	again.Flush()
}

func TestKeepsOnlyTheNewestSessionsAndReadsAMalformedFileAsEmpty(t *testing.T) {
	file := temporaryFile(t)
	clock := newFakeClock()
	store := NewSessionStore(file, clock)
	for i := range 510 {
		clock.now = int64(1000 + i)
		store.Update(fmt.Sprintf("s%d", i), SessionChange{Agent: ptr("claude-acp")})
	}
	store.Flush()
	later := NewSessionStore(file, clock)
	if _, ok := later.Get("s9"); ok {
		t.Error("kept more than the 500 newest sessions")
	}
	if _, ok := later.Get("s10"); !ok {
		t.Error("dropped one of the 500 newest sessions")
	}
	for _, text := range []string{`not json`, `[]`, `{"a":{"agent":"x"}}`, `{"a":{"agent":7,"updatedAt":1}}`, `{"a":{"title":null,"updatedAt":1}}`} {
		os.WriteFile(file, []byte(text), 0o644)
		if _, ok := NewSessionStore(file, clock).Get("a"); ok {
			t.Errorf("read a session from %s", text)
		}
	}
	os.WriteFile(file, []byte(`{"a":{"updatedAt":1,"extra":true}}`), 0o644)
	if got, ok := NewSessionStore(file, clock).Get("a"); !ok || got.UpdatedAt != 1 {
		t.Errorf("got %+v %v", got, ok)
	}
}
