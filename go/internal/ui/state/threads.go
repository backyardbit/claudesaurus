package state

import (
	"cmp"
	"fmt"
	"math"
	"path/filepath"
	"slices"
	"strings"
	"time"

	"github.com/backyardbit/claudesaurus/go/internal/jsfmt"
	"github.com/backyardbit/claudesaurus/go/internal/projects"
	p "github.com/backyardbit/claudesaurus/go/internal/protocol"
)

var sections = []ThreadGroup{{ID: "review", Heading: "Ready for review", FirstRows: 5}, {ID: "needs", Heading: "Waiting on you", FirstRows: 5}, {ID: "running", Heading: "Working", FirstRows: 5}, {ID: "idle", Heading: "Idle", FirstRows: 5}, {ID: "later", Heading: "Reminder set", FirstRows: 5}, {ID: "done", Heading: "Resolved", FirstRows: 20}}

type ThreadGroup struct {
	Count             int
	Collapsed         bool
	More              string
	ID, Heading       string
	FirstRows, Hidden int
	Threads           []ThreadRow
}

type ThreadRow struct {
	projects.Message
	Title, Summary, Section, Age string
	Activity                     int64
	PullRequests                 []projects.PullRequest
}

func millis(iso string) int64 {
	d, e := time.Parse(time.RFC3339Nano, iso)
	if e != nil {
		d, e = time.Parse(time.DateOnly, iso)
		if e != nil {
			return 0
		}
	}
	return d.UnixMilli()
}

func ThreadSection(m projects.Message, now int64) string {
	if m.ResolvedAt != nil {
		return "done"
	}
	var primary string
	working, blocked := false, false
	for i, s := range m.Sessions {
		b := value(s.Bucket)
		if i == 0 {
			primary = b
		}
		working = working || b == "working"
		blocked = blocked || b == "blocked"
	}
	status := value(m.ThreadStatus)
	section := "idle"
	switch {
	case primary == "failed" || len(m.Sessions) == 0 && m.StartFailed:
		section = "needs"
	case working || status == "working":
		section = "running"
	case status == "needs_input" || status == "failed" || blocked:
		section = "needs"
	case status == "resolved" || status == "archived":
		return "done"
	case primary == "review_ready":
		section = "review"
	}
	if m.RemindAt != nil && millis(*m.RemindAt) > now {
		return "later"
	}
	return section
}

var plainLink = rx(`!?\[([^\]]*)\]\([^)]*\)`)
var marks = rx("[*_`~#>]+")

func ThreadTitle(m projects.Message) string {
	if v := value(m.DisplayName); v != "" {
		return v
	}
	if len(m.Sessions) > 0 && value(m.Sessions[0].Title) != "" {
		return *m.Sessions[0].Title
	}
	for l := range strings.SplitSeq(m.Body, "\n") {
		if jsfmt.Trim(l) == "" {
			continue
		}
		s := jsfmt.Trim(jsfmt.CollapseSpace(marks.ReplaceAllString(plainLink.ReplaceAllString(l, "$1"), "")))
		if jsfmt.Len(s) > 80 {
			return jsfmt.Slice(s, 79) + "…"
		}
		return cmp.Or(s, "Untitled thread")
	}
	return "Untitled thread"
}

func ThreadSummary(m projects.Message, section string) string {
	if section == "running" && len(m.Sessions) > 0 {
		a := m.Sessions[0]
		if step := value(a.CurrentStep); step != "" {
			if a.StepsCompleted != nil && a.StepsTotal != nil {
				return fmt.Sprintf("Step %g of %g: %s", min(*a.StepsCompleted+1, *a.StepsTotal), *a.StepsTotal, step)
			}
			return step
		}
	}
	if m.Preview != nil {
		return *m.Preview
	}
	if section == "needs" {
		return "Needs attention"
	}
	for _, g := range sections {
		if section == g.ID {
			return g.Heading
		}
	}
	return ""
}

func GroupThreads(a []projects.Message, now int64, q string) []ThreadGroup {
	q = strings.ToLower(strings.TrimSpace(q))
	by := map[string][]ThreadRow{}
	for _, m := range a {
		if !m.IsThread || m.Notice != nil {
			continue
		}
		title := ThreadTitle(m)
		if !strings.Contains(strings.ToLower(title), q) && !strings.Contains(strings.ToLower(m.Body), q) {
			continue
		}
		k := ThreadSection(m, now)
		at := max(millis(m.CreatedAt), millis(value(m.LastReplyAt)))
		by[k] = append(by[k], ThreadRow{Message: m, Title: title, Summary: ThreadSummary(m, k), Section: k, Activity: at, Age: FormatAge(time.UnixMilli(at).UTC().Format(time.RFC3339Nano), now)})
	}
	var out []ThreadGroup
	for _, g := range sections {
		g.Threads = by[g.ID]
		if len(g.Threads) == 0 {
			continue
		}
		slices.SortStableFunc(g.Threads, func(a, b ThreadRow) int { return cmp.Compare(b.Activity, a.Activity) })
		out = append(out, g)
	}
	return out
}

type Step struct{ State, Text string }
type Checklist struct {
	Title, At string
	Steps     []Step
	Done      int
	Open      bool
}

type ActivityItem struct{ Tool, Text, Detail, ThreadID string }
type Decision struct {
	Question, Reason string
	Recommended      *int
	Options          []struct{ Label, Consequence string }
}

type CardBlock struct {
	Type, Text, Label string
	Value, Max, Share float64
	Headers           []string
	Rows              [][]string
	Fields            []struct{ Label, Value, Tone string }
	Buttons           []struct{ ID, Label, Style string }
}

type ProjectRow struct {
	ID, Kind, At, Age, Author, ThreadID, Text, Title, DecisionThreadID string
	Failed, Open, Mine, Coordinator                                    bool
	Message                                                            *projects.Message
	RoutedTo, MessageIDs                                               []string
	Items                                                              []ActivityItem
	Decision                                                           Decision
	Outcome                                                            *string
	Blocks                                                             []CardBlock
	Steps                                                              []Step
}

type Conversation struct {
	Rows                                     []ProjectRow
	Checklist                                *Checklist
	Pending                                  []Pending
	Working, Loaded, HasMore, LoadingEarlier bool
	Error, Placeholder, Empty                string
}

func MergeMessages(lists ...[]projects.Message) []projects.Message {
	seen := map[string]bool{}
	var a []projects.Message
	for _, list := range lists {
		for _, m := range list {
			if !seen[m.ID] {
				seen[m.ID] = true
				a = append(a, m)
			}
		}
	}
	slices.SortStableFunc(a, func(x, y projects.Message) int { return cmp.Compare(x.CreatedAt, y.CreatedAt) })
	return a
}

func BuildRows(a []projects.Message) Conversation {
	var c Conversation
	routed := map[string][]string{}
	for _, m := range a {
		if m.Notice == nil {
			c.Rows = append(c.Rows, ProjectRow{Kind: "message", ID: m.ID, At: m.CreatedAt, Message: &m})
			continue
		}
		raw, _ := p.Marshal(m.Notice)
		r := decode[ProjectRow](raw)
		r.ID = m.ID
		r.At = m.CreatedAt
		switch r.Kind {
		case "routed":
			if r.ThreadID != "" {
				for _, id := range r.MessageIDs {
					routed[id] = append(routed[id], r.ThreadID)
				}
			}
			continue
		case "status":
			c.Checklist = &Checklist{Title: r.Title, At: r.At, Steps: r.Steps}
			for _, s := range r.Steps {
				if s.State == "done" {
					c.Checklist.Done++
				}
			}
			continue
		case "activity":
			x := decode[ActivityItem](raw)
			if n := len(c.Rows); n > 0 && c.Rows[n-1].Kind == "activity" {
				last := &c.Rows[n-1]
				last.Items = append(last.Items, x)
				continue
			}
			r.Items = []ActivityItem{x}
		case "thread-started":
		case "decision":
			r.ThreadID = m.ThreadID
			r.Open = r.Outcome == nil
		case "card":
			for i, b := range r.Blocks {
				if b.Max > 0 {
					r.Blocks[i].Share = min(100, b.Value/b.Max*100)
				}
			}
		case "text", "error":
			r.Failed = r.Kind == "error"
			r.Kind = "note"
		default:
			continue
		}
		c.Rows = append(c.Rows, r)
	}
	for i, r := range c.Rows {
		if r.Message != nil {
			c.Rows[i].RoutedTo = routed[r.ID]
		}
	}
	return c
}

func FormatSize(bytes float64) string {
	if bytes >= 1e6 {
		return fixed(bytes/1e6) + " MB"
	}
	return fmt.Sprintf("%.0f kB", max(1, math.Round(bytes/1000)))
}

func FileIcon(path string) string {
	switch strings.ToLower(filepath.Ext(path)) {
	case ".csv", ".tsv", ".xls", ".xlsx":
		return "FileSpreadsheet"
	case ".png", ".jpg", ".jpeg", ".gif", ".svg", ".webp":
		return "FileImage"
	case ".json", ".yaml", ".yml", ".py", ".ts", ".tsx", ".js", ".sh", ".sql", ".html", ".css":
		return "FileCode"
	case ".md", ".txt", ".log", ".pdf", ".doc", ".docx":
		return "FileText"
	}
	return "File"
}

func ThreadLink(project, thread string) string {
	return "https://claude.ai/code/project/" + project + "?thread=" + thread
}
