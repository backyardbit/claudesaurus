package state

import (
	"strings"
	"testing"

	"github.com/backyardbit/claudesaurus/go/internal/jsfmt"
	"github.com/backyardbit/claudesaurus/go/internal/projects"
	p "github.com/backyardbit/claudesaurus/go/internal/protocol"
)

func thread(bucket string) projects.Message {
	return projects.Message{ID: "busy", IsThread: true, Sessions: []projects.Session{{Bucket: &bucket}}}
}

func notice(id, kind string, args Input) projects.Message {
	o := p.Object{{Key: "kind", Value: kind}}
	for k, v := range args {
		o = append(o, p.Member{Key: k, Value: v})
	}
	return projects.Message{ID: id, IsThread: true, Notice: o, CreatedAt: id}
}

func TestLogic(t *testing.T) {
	t.Run("puts a resolved thread under Resolved whatever its session is doing", func(t *testing.T) {
		m := thread("working")
		m.ResolvedAt = p.Ptr("2026-12-10")
		eq(t, ThreadSection(m, 0), "done")
	})
	t.Run("follows the session and the thread status, in the desktop app's order", func(t *testing.T) {
		for bucket, w := range map[string]string{"failed": "needs", "working": "running", "blocked": "needs", "review_ready": "review", "completed": "idle"} {
			eq(t, ThreadSection(thread(bucket), 0), w)
		}
		eq(t, ThreadSection(projects.Message{StartFailed: true}, 0), "needs")
		for status, w := range map[projects.ThreadStatus]string{"working": "running", "needs_input": "needs"} {
			eq(t, ThreadSection(projects.Message{ThreadStatus: &status}, 0), w)
		}
	})
	t.Run("holds an open thread under Reminder set until its reminder passes", func(t *testing.T) {
		now := millis("2026-12-11")
		m := projects.Message{RemindAt: p.Ptr("2026-12-12T00:00:00Z")}
		eq(t, ThreadSection(m, now), "later")
		m.ResolvedAt = p.Ptr("2026-12-10")
		eq(t, ThreadSection(m, now), "done")
		m.ResolvedAt = nil
		m.RemindAt = p.Ptr("2026-12-10T00:00:00Z")
		eq(t, ThreadSection(m, now), "idle")
	})
	t.Run("titles a thread by its name, then its session, then its first line", func(t *testing.T) {
		m := thread("idle")
		m.Body = "\n**Fix** the [login](https://x.test) page\nmore"
		eq(t, ThreadTitle(m), "Fix the login page")
		m.Sessions[0].Title = p.Ptr("Login fix")
		eq(t, ThreadTitle(m), "Login fix")
		m.DisplayName = p.Ptr("Renamed")
		eq(t, ThreadTitle(m), "Renamed")
		eq(t, ThreadTitle(projects.Message{}), "Untitled thread")
		eq(t, jsfmt.Len(ThreadTitle(projects.Message{Body: strings.Repeat("x", 200)})), 80)
	})
	t.Run("summarises a working thread by its current step", func(t *testing.T) {
		m := thread("working")
		a := &m.Sessions[0]
		a.CurrentStep = p.Ptr("Draft")
		a.StepsCompleted = p.Ptr(2.)
		a.StepsTotal = p.Ptr(5.)
		eq(t, ThreadSummary(m, "running"), "Step 3 of 5: Draft")
		eq(t, ThreadSummary(m, "idle"), "Idle")
		m.Preview = p.Ptr("All done")
		eq(t, ThreadSummary(m, "idle"), "All done")
	})
	t.Run("groups threads in section order, newest activity first, and searches them", func(t *testing.T) {
		a := []projects.Message{{ID: "old", IsThread: true, CreatedAt: "2026-12-01"}, {ID: "new", IsThread: true, CreatedAt: "2026-12-02", Body: "Ship the invoice export"}, {ID: "bumped", IsThread: true, LastReplyAt: p.Ptr("2026-12-03")}, thread("working"), {ID: "closed", IsThread: true, ResolvedAt: p.Ptr("2026-12-01")}, {ID: "plain"}, notice("card", "text", nil)}
		g := GroupThreads(a, 0, "")
		eq(t, len(g), 3)
		eq(t, g[0].Heading, "Working")
		eq(t, g[1].Heading, "Idle")
		eq(t, g[2].Heading, "Resolved")
		for i, id := range []string{"bumped", "new", "old"} {
			eq(t, g[1].Threads[i].ID, id)
		}
		eq(t, GroupThreads(a, 0, " invoice ")[0].Threads[0].Message, a[1])
	})
	t.Run("hides routing notices and marks the messages they routed", func(t *testing.T) {
		v := BuildRows([]projects.Message{{ID: "m1"}, notice("n1", "routed", Input{"threadId": "t1", "messageIds": []string{"m1"}}), notice("n2", "hidden", nil)})
		eq(t, len(v.Rows), 1)
		eq(t, v.Rows[0].RoutedTo, []string{"t1"})
	})
	t.Run("keeps only the newest status, as the checklist", func(t *testing.T) {
		v := BuildRows([]projects.Message{notice("s1", "status", Input{"title": "Plan", "steps": []Step{{"pending", "one"}}}), notice("later", "status", Input{"title": "Plan", "steps": []Step{{"pending", "one"}, {"pending", "two"}}})})
		eq(t, len(v.Rows), 0)
		eq(t, v.Checklist.At, "later")
		eq(t, len(v.Checklist.Steps), 2)
	})
	t.Run("folds consecutive activity notices into one row", func(t *testing.T) {
		a := notice("a", "activity", Input{"tool": "send_message", "text": "From coordinator"})
		v := BuildRows([]projects.Message{a, a, {ID: "m1"}, a})
		eq(t, len(v.Rows[0].Items), 2)
		eq(t, v.Rows[1].Kind, "message")
		eq(t, len(v.Rows[2].Items), 1)
	})
	t.Run("turns decisions, cards, thread starts and errors into their own rows", func(t *testing.T) {
		var a []projects.Message
		for _, k := range []string{"decision", "card", "thread-started", "error", "text"} {
			a = append(a, notice(k, k, nil))
		}
		v := BuildRows(a)
		for i, k := range []string{"decision", "card", "thread-started", "note", "note"} {
			eq(t, v.Rows[i].Kind, k)
			eq(t, v.Rows[i].Failed, i == 3)
		}
	})
	t.Run("merges lists oldest first, keeping the first copy of a message", func(t *testing.T) {
		a := projects.Message{ID: "a", Body: "fetched", CreatedAt: "2026-12-11T10:00:02Z"}
		b := a
		b.Body = "arrived"
		c := projects.Message{ID: "b", CreatedAt: "2026-12-11T10:00:01Z"}
		eq(t, MergeMessages([]projects.Message{a}, []projects.Message{b, c}), []projects.Message{c, a})
	})
}

func TestProjectEventsAndStaleResponses(t *testing.T) {
	var replies []func(any, error)
	s := NewProjects(PageBridge{Invoke: func(f func(any, error), args ...any) { replies = append(replies, f) }}, 640)
	replies[0]([]projects.Summary{{ID: "a"}, {ID: "b", Name: "Parser"}}, nil)
	old := replies[2]
	replies[1](p.Object{{Key: "projectId", Value: "b"}}, nil)
	old(projects.Timeline{Messages: []projects.Message{{ID: "stale", InTimeline: true}}}, nil)
	eq(t, s.Project.ID, "b")
	eq(t, len(s.View().Chat.Rows), 0)
	s.SendMessage("", "  Hello  ")
	eq(t, s.View().Chat.Pending[0].Body, "Hello")
	id := s.Pending[0].ID
	s.Apply(projects.Event{Type: "message", ProjectID: "b", Message: &projects.Message{ID: "m", ThreadID: "m", ClientMessageID: &id, InTimeline: true, Body: "Hello"}})
	eq(t, len(s.View().Chat.Pending), 0)
	eq(t, s.View().Chat.Rows[0].Message.Body, "Hello")
	s.Apply(projects.Event{Type: "activity", ProjectID: "b", SessionID: "agent", Working: true})
	eq(t, s.View().Status.State, "working")
}

func TestProjectDashboardAndOverlay(t *testing.T) {
	s := NewProjects(PageBridge{}, 1000)
	s.List = []projects.Summary{{ID: "p", Name: "Editor"}}
	s.Select("p")
	s.ShowPane("dashboard", "library", "")
	s.Files.Entries = []projects.FileEntry{{Path: "lib", IsDirectory: true}, {Path: "lib/a.js", SizeBytes: p.Ptr(1200.)}}
	d := s.View().Dashboard
	eq(t, d.FileCount, 1)
	eq(t, d.Files[1].Icon, "FileCode")
	eq(t, d.Files[1].Detail, "1 kB")
	s.OpenOutput("a", "results.log")
	eq(t, s.View().Sheet.Title, "results.log")
	s.OpenOverlay("settings", "")
	s.Requests["overlay"] = &RequestState{Loaded: true}
	eq(t, s.View().Sheet.Model, "Default")
	s.ShowPane("dashboard", "threads", "")
	for i := range 7 {
		m := thread("working")
		m.ID = string(rune('a' + i))
		s.Roots = append(s.Roots, m)
	}
	g := s.View().Groups[0]
	eq(t, g.More, "Show more")
	s.ShowMore(g)
	eq(t, s.View().Groups[0].More, "Show less")
	s.ToggleGroup(g.ID)
	eq(t, len(s.View().Groups[0].Threads), 0)
}
