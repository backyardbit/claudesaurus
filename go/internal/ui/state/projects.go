package state

import (
	"cmp"
	"fmt"
	"slices"
	"strings"
	"time"

	"github.com/backyardbit/claudesaurus/go/internal/projects"
	p "github.com/backyardbit/claudesaurus/go/internal/protocol"
)

type Pending struct{ ID, ThreadID, Body, CreatedAt, Problem string }
type ProjectStatus struct {
	State   string  `json:"state"`
	Message *string `json:"message"`
}

type ProjectView struct {
	Dashboard                                DashboardView
	Sheet                                    SheetView
	Project                                  *projects.Summary
	Rail                                     []projects.Summary
	ShowChat, ShowPane                       bool
	Chat, Thread                             Conversation
	Groups                                   []ThreadGroup
	Threads                                  []projects.Message
	Root                                     *projects.Message
	ThreadTitle, ThreadSection, ThreadsLabel string
	Waiting                                  int
	Busy                                     bool
	Status                                   ProjectStatus
}

type ProjectPage struct {
	PageBridge
	Now                func() int64
	Width              int
	Focused            bool
	Selected, IconFont string
	List               []projects.Summary
	Listing            RequestState
	nextPoll           int64
	*ProjectData
}

type ProjectData struct {
	OutputName                                  string
	Collapsed                                   map[string]bool
	Project                                     projects.Summary
	Pane, Tab, ThreadID, Query, Overlay, Target string
	Live                                        bool
	Working                                     map[string]bool
	Shown                                       map[string]int
	Requests                                    map[string]*RequestState
	Latest, Earlier, Arrived, Thread, Roots     []projects.Message
	Cursor                                      *string
	Paged, Truncated                            bool
	Pending                                     []Pending
	PullRequests                                []projects.PullRequest
	Files                                       projects.FileListing
	Artifacts                                   []projects.Artifact
	Routines                                    []projects.Routine
	Settings                                    projects.Settings
	Preview                                     ProjectPreview
	refetch                                     int64
	lastReport, lastChat, lastThread            string
}

func NewProjects(b PageBridge, width int) *ProjectPage {
	s := &ProjectPage{PageBridge: b, Width: width, Now: func() int64 { return time.Now().UnixMilli() }}
	s.Refresh()
	b.invoke(func(v any, err error) {
		if err != nil {
			return
		}
		start := result[struct{ ProjectID, IconFont string }](v)
		s.IconFont = start.IconFont
		if s.Selected == "" {
			s.Select(start.ProjectID)
		}
	}, "start")
	return s
}

func (s *ProjectPage) Refresh() {
	s.nextPoll = s.Now() + 60000
	if s.ProjectData != nil {
		s.refreshData()
		s.dashboard()
	}
	s.Listing.load(s.PageBridge, func(v any) { s.List = result[[]projects.Summary](v); s.Select(s.Selected) }, "call", "list", Input{})
}

func (s *ProjectPage) Select(id string) {
	s.Selected = id
	var selected, open *projects.Summary
	for _, x := range s.List {
		if x.ID == id {
			selected = &x
		}
		if !x.Closed && open == nil {
			open = &x
		}
	}
	if selected == nil {
		selected = open
	}
	if selected == nil && len(s.List) > 0 {
		selected = &s.List[0]
	}
	if s.ProjectData != nil {
		if selected != nil && selected.ID == s.Project.ID {
			s.Project = *selected
			s.effects()
			return
		}
		s.emit("watch", nil)
		s.ProjectData = nil
	}
	if selected == nil {
		return
	}
	s.ProjectData = &ProjectData{Project: *selected, Working: map[string]bool{}, Shown: map[string]int{}, Requests: map[string]*RequestState{}, Pane: "closed", Tab: "threads"}
	if s.Width >= 600 {
		s.Pane = "dashboard"
	}
	s.emit("watch", selected.ID)
	s.refreshData()
	s.dashboard()
	s.effects()
}

func (s *ProjectPage) load(key, method string, in Input, done func(any)) {
	d := s.ProjectData
	r := d.Requests[key]
	if r == nil {
		r = &RequestState{}
		d.Requests[key] = r
	}
	in["projectId"] = d.Project.ID
	r.load(s.PageBridge, func(v any) {
		if d == s.ProjectData && d.Requests[key] == r {
			done(v)
			s.effects()
		}
	}, "call", method, in)
}

func (s *ProjectPage) refreshData() {
	s.load("timeline", "timeline", Input{"cursor": nil}, func(v any) {
		a := result[projects.Timeline](v)
		s.Latest = a.Messages
		if !s.Paged {
			s.Cursor = a.NextCursor
		}
	})
	s.load("roots", "threadRoots", Input{}, func(v any) { a := result[projects.ThreadRoots](v); s.Roots = a.Threads; s.Truncated = a.Truncated })
	if s.ThreadID != "" {
		s.load("thread", "thread", Input{"threadId": s.ThreadID}, func(v any) { s.Thread = result[[]projects.Message](v) })
	}
}

func (s *ProjectPage) LoadEarlier() {
	if s.Cursor == nil || value(s.Requests["earlier"]).Loading {
		return
	}
	s.load("earlier", "timeline", Input{"cursor": *s.Cursor}, func(v any) {
		a := result[projects.Timeline](v)
		s.Earlier = append(s.Earlier, a.Messages...)
		s.Cursor = a.NextCursor
		s.Paged = true
	})
}

func (s *ProjectPage) dashboard() {
	if s.Pane != "dashboard" {
		return
	}
	s.load("prs", "pullRequests", Input{}, func(v any) { s.PullRequests = result[[]projects.PullRequest](v) })
	switch s.Tab {
	case "library":
		s.load("artifacts", "artifacts", Input{}, func(v any) { s.Artifacts = result[[]projects.Artifact](v) })
		s.load("files", "files", Input{}, func(v any) {
			s.Files = result[projects.FileListing](v)
			s.Files.Entries = slices.Clone(s.Files.Entries)
			slices.SortStableFunc(s.Files.Entries, func(a, b projects.FileEntry) int { return cmp.Compare(a.Path, b.Path) })
		})
	case "routines":
		s.load("routines", "routines", Input{}, func(v any) { s.Routines = result[[]projects.Routine](v) })
	}
}

func (s *ProjectPage) OpenOverlay(kind, target string) {
	s.Overlay, s.Target = kind, target
	s.OutputName = ""
	s.Preview = ProjectPreview{}
	delete(s.Requests, "overlay")
	switch kind {
	case "settings":
		s.load("overlay", "settings", Input{}, func(v any) { s.Settings = result[projects.Settings](v) })
	case "file", "output":
		method, key := "openFile", "path"
		if kind == "output" {
			method, key = "openOutput", "outputId"
		}
		s.load("overlay", method, Input{key: target}, func(v any) { s.Preview = result[ProjectPreview](v) })
	}
}

func (s *ProjectPage) ShowPane(pane, tab, thread string) {
	s.Pane = pane
	if tab != "" {
		s.Tab = tab
	}
	if pane != "thread" {
		thread = ""
	}
	if thread != s.ThreadID {
		s.ThreadID = thread
		s.Thread = nil
		delete(s.Requests, "thread")
		s.lastThread = ""
		if thread != "" {
			s.load("thread", "thread", Input{"threadId": thread}, func(v any) { s.Thread = result[[]projects.Message](v) })
		}
	}
	s.Query = ""
	clear(s.Shown)
	clear(s.Collapsed)
	s.dashboard()
	s.effects()
}

func (s *ProjectPage) Handle(e Key, thread, text string) bool {
	switch {
	case e.Ctrl && e.Key == "q":
		s.Quit()
	case s.ProjectData == nil:
		return false
	case e.Key == "Escape" && s.Overlay != "":
		s.OpenOverlay("", "")
	case e.Key == "Escape" && s.Pane == "thread" && text == "":
		s.ShowPane("dashboard", "", "")
	case e.Key == "Enter" && !e.Shift && !e.Composing:
		s.SendMessage(thread, text)
	default:
		return false
	}
	return true
}

func (s *ProjectPage) Open(href string) {
	if id := capture(threadURL, href); id != "" {
		s.ShowPane("thread", "", id)
	} else {
		s.emit("open", href)
	}
}

var threadURL = rx(`^#(cmsg_[A-Za-z0-9_-]+)$`)

func (s *ProjectPage) soon() {
	if s.refetch == 0 {
		s.refetch = s.Now() + 800
	}
}

func (s *ProjectPage) Tick(visible bool) {
	now := s.Now()
	if now >= s.nextPoll {
		if visible {
			s.Refresh()
		} else {
			s.nextPoll = now + 60000
		}
	}
	if s.ProjectData != nil && s.refetch != 0 && now >= s.refetch {
		s.refetch = 0
		s.refreshData()
	}
}

func (s *ProjectPage) Focus(on bool) { s.Focused = on; s.effects() }
func (s *ProjectPage) Apply(e projects.Event) {
	if s.ProjectData == nil || e.ProjectID != s.Project.ID {
		return
	}
	switch e.Type {
	case "live":
		s.Live = e.Live
		if e.Live {
			s.soon()
		}
	case "activity":
		s.Working[e.SessionID] = e.Working
		if e.ThreadID != nil {
			s.Working[*e.ThreadID] = e.Working
		}
	case "message", "changed":
		if e.Message != nil {
			s.Arrived = MergeMessages([]projects.Message{*e.Message}, s.Arrived)
		}
		s.soon()
	}
	s.effects()
}

func (s *ProjectPage) SendMessage(thread, body string) {
	body = strings.TrimSpace(body)
	if body == "" {
		return
	}
	a := Pending{ID: uuid4(), ThreadID: thread, Body: body, CreatedAt: time.UnixMilli(s.Now()).UTC().Format("2006-01-02T15:04:05.000Z")}
	s.Pending = append(s.Pending, a)
	s.Retry(a.ID)
}

func (s *ProjectPage) Discard(id string) {
	s.Pending = slices.DeleteFunc(s.Pending, func(a Pending) bool { return a.ID == id })
}

func (s *ProjectPage) Retry(id string) {
	d := s.ProjectData
	for i, a := range d.Pending {
		if a.ID != id {
			continue
		}
		d.Pending[i].Problem = ""
		s.invoke(func(v any, err error) {
			if d != s.ProjectData {
				return
			}
			problem := reason(err)
			if err == nil {
				if blocked := result[projects.Sent](v).Blocked; blocked != nil {
					problem = "Claude's servers kept the message but did not deliver it (" + strings.ReplaceAll(*blocked, "_", " ") + ")."
				}
				s.soon()
			}
			for j, item := range d.Pending {
				if item.ID == id {
					d.Pending[j].Problem = problem
				}
			}
		}, "call", "send", Input{"projectId": s.Project.ID, "threadId": nullable(a.ThreadID), "clientMessageId": id, "body": a.Body})
		return
	}
}

func (s *ProjectPage) Act(method string, args Input) {
	d := s.ProjectData
	args["projectId"] = d.Project.ID
	if method == "press" {
		args["pressId"] = uuid4()
	}
	r := &RequestState{}
	d.Requests[method] = r
	r.load(s.PageBridge, func(any) {
		if d == s.ProjectData {
			s.soon()
		}
	}, "call", method, args)
}

func (s *ProjectPage) MarkRead(thread, last string, unread bool) {
	s.Act("markRead", Input{"threadId": nullable(thread), "lastReadMessageId": nullable(last), "unread": unread})
}

func (s *ProjectPage) Rename(thread, name string) {
	if name = strings.TrimSpace(name); name != "" {
		s.Act("updateThread", Input{"threadId": thread, "displayName": name})
	}
}

func (s *ProjectPage) Resolve(thread string, resolved bool) {
	s.Act("updateThread", Input{"threadId": thread, "resolved": resolved})
}

func (s *ProjectPage) effects() {
	if s.ProjectData == nil {
		return
	}
	v := s.View()
	key := v.Status.State + value(v.Status.Message)
	if key != s.lastReport {
		s.lastReport = key
		s.emit("report", v.Status)
	}
	chat, thread := "", ""
	if s.Focused && s.Project.HasUnread {
		if a := s.chatMessages(); len(a) > 0 {
			chat = a[len(a)-1].ID
		}
	}
	if s.Focused && v.Root != nil && v.Root.HasUnread {
		thread = s.ThreadID
	}
	if chat != "" && chat != s.lastChat {
		s.MarkRead("", chat, false)
	}
	if thread != "" && thread != s.lastThread {
		s.MarkRead(thread, "", false)
	}
	s.lastChat, s.lastThread = chat, thread
}

func (s *ProjectPage) chatMessages() []projects.Message {
	var a []projects.Message
	for _, m := range s.Arrived {
		if m.ThreadID == m.ID {
			a = append(a, m)
		}
	}
	return slices.DeleteFunc(MergeMessages(s.Latest, s.Earlier, a), func(m projects.Message) bool { return !m.InTimeline })
}

func (s *ProjectPage) View() ProjectView {
	v := ProjectView{ThreadsLabel: "Threads", ThreadTitle: "Thread"}
	for _, closed := range []bool{false, true} {
		for _, x := range s.List {
			if x.Closed == closed {
				v.Rail = append(v.Rail, x)
			}
		}
	}
	if s.ProjectData == nil {
		return v
	}
	v.Project = &s.Project
	v.ShowChat = s.Width >= 600 || s.Pane == "closed"
	v.ShowPane = s.Pane != "closed"
	now := s.Now()
	chat := s.chatMessages()
	var arrived []projects.Message
	for _, m := range s.Arrived {
		if m.ThreadID == s.ThreadID && s.ThreadID != "" {
			arrived = append(arrived, m)
		}
	}
	thread := MergeMessages(s.Thread, arrived)
	known := map[string]bool{}
	delivered := map[string]bool{}
	for _, a := range [][]projects.Message{s.Roots, chat, thread} {
		for _, m := range a {
			if m.ID == s.ThreadID && v.Root == nil {
				v.Root = &m
			}
		}
	}
	for _, a := range [][]projects.Message{chat, thread} {
		for _, m := range a {
			if m.ClientMessageID != nil {
				delivered[*m.ClientMessageID] = true
			}
		}
	}
	v.Threads = slices.Clone(s.Roots)
	for _, m := range s.Roots {
		known[m.ID] = true
	}
	for _, m := range chat {
		if m.IsThread && !known[m.ID] {
			v.Threads = append(v.Threads, m)
		}
	}
	for _, m := range v.Threads {
		if !m.IsThread {
			continue
		}
		k := ThreadSection(m, now)
		if k == "needs" && m.Notice == nil {
			v.Waiting++
		}
		if k == "running" {
			v.Busy = true
		}
	}
	if !value(s.Requests["roots"]).Loaded {
		v.Waiting = int(s.Project.WaitingCount)
	}
	for _, working := range s.Working {
		v.Busy = v.Busy || working
	}
	v.Status.State = "idle"
	if v.Waiting > 0 {
		v.ThreadsLabel = fmt.Sprintf("%d thread%s waiting on you", v.Waiting, plural(v.Waiting))
		v.Status = ProjectStatus{"blocked", p.Ptr(v.ThreadsLabel + " in " + s.Project.Name)}
	} else if v.Busy {
		v.Status = ProjectStatus{"working", p.Ptr("Working in " + s.Project.Name)}
	}
	v.Groups = GroupThreads(v.Threads, now, s.Query)
	for i := range v.Groups {
		g := &v.Groups[i]
		n := min(len(g.Threads), max(g.FirstRows, s.Shown[g.ID]))
		g.Hidden = len(g.Threads) - n
		g.Count = len(g.Threads)
		g.Collapsed = s.Collapsed[g.ID]
		if g.Collapsed {
			g.Threads = nil
			continue
		}
		if g.Count > g.FirstRows {
			g.More = "Show more"
			if g.Hidden == 0 {
				g.More = "Show less"
			}
		}
		g.Threads = g.Threads[:n]
		for j := range g.Threads {
			r := &g.Threads[j]
			for _, pr := range s.PullRequests {
				if value(pr.ThreadID) == r.ID {
					r.PullRequests = append(r.PullRequests, pr)
				}
			}
		}
	}
	if s.Pane == "dashboard" {
		v.Dashboard = s.dashboardView(v, now)
	}
	if s.Overlay != "" {
		v.Sheet = s.sheetView()
	}
	v.Chat = BuildRows(chat)
	v.Thread = BuildRows(thread)
	v.Chat.Working = s.Working[value(s.Project.CoordinatorSessionID)]
	v.Thread.Working = s.Working[s.ThreadID]
	v.Chat.Placeholder = "Message " + s.Project.Name
	v.Thread.Placeholder = "Reply in this thread"
	if v.Root != nil {
		v.ThreadTitle = ThreadTitle(*v.Root)
		v.ThreadSection = ThreadSection(*v.Root, now)
		if v.Root.ResolvedAt != nil {
			v.Thread.Placeholder = "Send a message to reopen it."
		} else if v.Thread.Working {
			v.ThreadSection = "running"
		}
	}
	v.Chat.HasMore = s.Cursor != nil
	v.Chat.LoadingEarlier = value(s.Requests["earlier"]).Loading
	v.Chat.Checklist = nil
	if l := v.Thread.Checklist; l != nil {
		l.Open = v.Thread.Working
		if !l.Open {
			for i, x := range l.Steps {
				if x.State == "active" {
					l.Steps[i].State = "pending"
				}
			}
		}
	}
	for i := len(s.Pending) - 1; i >= 0; i-- {
		a := s.Pending[i]
		if delivered[a.ID] {
			continue
		}
		if a.ThreadID == "" {
			v.Chat.Pending = append(v.Chat.Pending, a)
		} else if a.ThreadID == s.ThreadID {
			v.Thread.Pending = append(v.Thread.Pending, a)
		}
	}
	for key, c := range map[string]*Conversation{"timeline": &v.Chat, "thread": &v.Thread} {
		req := value(s.Requests[key])
		c.Loaded = req.Loaded
		c.Error = req.Problem
		if key == "timeline" {
			c.Error = cmp.Or(c.Error, value(s.Requests["earlier"]).Problem)
		}
		if !c.Loaded && c.Error == "" {
			c.Empty = "Loading…"
		} else if c.Loaded && len(c.Rows)+len(c.Pending) == 0 {
			c.Empty = "Nothing in this thread yet."
			if key == "timeline" {
				c.Empty = "No messages yet. Ask for some work and Claude will start a thread for it."
			}
		}
		slices.Reverse(c.Rows)
		for i := range c.Rows {
			r := &c.Rows[i]
			r.Age = FormatAge(r.At, now)
			m := r.Message
			if m == nil {
				continue
			}
			switch {
			case m.AuthorAccountID == nil:
				r.Author = "Claude"
				r.Coordinator = key == "thread" && m.SessionID != nil && *m.SessionID == value(s.Project.CoordinatorSessionID)
			case *m.AuthorAccountID == value(s.Project.ViewerAccountID):
				r.Mine = true
				r.Author = "You"
			default:
				r.Author = "Member"
			}
		}
	}
	return v
}

type ProjectPreview struct {
	Filename, Kind, Content, Text string
	Truncated                     bool
}
