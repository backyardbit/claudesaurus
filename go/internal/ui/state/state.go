package state

import (
	"cmp"
	"fmt"
	"reflect"
	"slices"
	"strings"
	"time"

	p "github.com/backyardbit/claudesaurus/go/internal/protocol"
)

// State belongs to one UI loop. Treat input messages and returned views as
// read-only. Call Tick on clock frames, and Apply for each page message.
type State struct {
	send                          func(p.UiMessage)
	Now                           func() int64
	seq                           int
	afterTurn                     *Draft
	toastUntil, nextLook          int64
	Phase, Failure                string
	Agent                         *p.AgentIdentity
	ConnectingDetail              *string
	Auth                          *p.AuthRequest
	Session                       *p.SessionInfo
	Account                       *p.AccountInfo
	ConfigOptions                 []p.SessionConfigOption
	Items                         []Item
	Turns                         map[string]*TurnTime
	Running, Switching, Replaying bool
	TurnStartedAt                 *int64
	Queue                         []Draft
	Plan                          []PlanEntry
	Permissions                   []p.MainPermissionRequest
	Questions                     []p.Question
	Suggestion                    string
	Usage                         *Usage
	Commands                      []Command
	PastSessions                  []p.PastSession
	Agents                        []p.AgentChoice
	Connectors                    p.ConnectorState
	Projects                      []p.ProjectChoice
	ProjectsProblem, IconFont     *string
	UpdateVersion                 string
	UpdateDismissed               bool
	Draft                         *string
	Toast                         string
	Celebration                   *Celebration
	Subagents                     []p.SubagentInfo
	Background                    []p.BackgroundCommand
	Workflows                     map[string]Workflow
	Panel
}

type Draft = p.UiPrompt
type TurnTime struct {
	StartedAt int64
	EndedAt   *int64
	Stopped   bool
}

type Celebration struct {
	ID int64
	PR *int
}

type Usage struct{ Used, Size float64 }
type PlanEntry struct{ Content, Priority, Status string }
type Command struct {
	Name, Description string
	Input             *struct{ Hint string }
}

func New(send func(p.UiMessage)) *State {
	if send == nil {
		send = func(p.UiMessage) {}
	}
	s := &State{send: send, Now: func() int64 { return time.Now().UnixMilli() }}
	s.reset()
	send(p.UiReady{})
	return s
}

func (s *State) reset() {
	*s = State{
		send:      s.send,
		Now:       s.Now,
		seq:       s.seq,
		nextLook:  s.nextLook,
		Phase:     "connecting",
		Turns:     map[string]*TurnTime{},
		Workflows: map[string]Workflow{},
		Panel: Panel{SidePanelTab: "activity",
			PRStates: map[string]string{}},
		Connectors:      s.Connectors,
		Queue:           s.Queue,
		UpdateVersion:   s.UpdateVersion,
		UpdateDismissed: s.UpdateDismissed,
		IconFont:        s.IconFont,
	}
}

func (s *State) id(kind string) string { s.seq++; return fmt.Sprintf("%s-%d", kind, s.seq) }
func (s *State) end(now int64, stopped bool) {
	for i := len(s.Items) - 1; i >= 0; i-- {
		item := s.Items[i]
		if item.Kind != "user" {
			continue
		}
		if turn := s.Turns[item.ID]; turn != nil && turn.EndedAt == nil {
			turn.EndedAt = &now
			turn.Stopped = stopped
		}
		return
	}
}

func messageValue(m p.MainMessage) p.MainMessage {
	v := reflect.ValueOf(m)
	if v.Kind() == reflect.Pointer {
		if v.IsNil() {
			return nil
		}
		return v.Elem().Interface().(p.MainMessage)
	}
	return m
}

func (s *State) Apply(message p.MainMessage) {
	s.apply(messageValue(message))
}

func (s *State) apply(message p.MainMessage) {
	if s.Now == nil {
		*s = *New(nil)
	}
	now := s.Now()
	switch m := message.(type) {
	case p.MainConnecting:
		if s.Phase != "connecting" || s.Agent == nil || s.Agent.ID != m.Agent.ID {
			toast, until, feedback := s.Toast, s.toastUntil, s.afterTurn
			s.reset()
			s.Toast, s.toastUntil, s.afterTurn = toast, until, feedback
		}
		s.Agent = &m.Agent
		s.ConnectingDetail = m.Detail
		s.Switching = false
	case p.MainAuth:
		s.Phase = "auth"
		s.Auth = &m.Auth
	case p.MainAgents:
		s.Agents = loaded(m.Agents)
	case p.MainConnectors:
		s.Connectors = m.State
	case p.MainProjects:
		s.Projects = loaded(m.Projects)
		s.ProjectsProblem = m.Problem
		if m.IconFont != nil {
			s.IconFont = m.IconFont
		}
	case p.MainSession:
		account, commands, draft := s.Account, s.Commands, s.Draft
		s.reset()
		s.Account, s.Commands, s.Draft = account, commands, draft
		s.Session = &m.Session
		s.Agent = &m.Session.Agent
		s.ConfigOptions = slices.Clone(m.Session.ConfigOptions)
		s.Phase = "ready"
		s.Replaying = m.Session.LoadingHistory
	case p.MainHistoryLoaded:
		s.Replaying = false
	case p.MainUpdateReady:
		if s.UpdateVersion != m.Version {
			s.UpdateVersion = m.Version
			s.UpdateDismissed = false
		}
	case p.MainDraft:
		s.Draft = &m.Text
	case p.MainCelebrate:
		s.Celebration = &Celebration{now, m.PR}
	case p.MainSubagents:
		s.Subagents = m.Subagents
		s.SidePanelOpen = s.SidePanelOpen && s.SidePanel().CanOpen
	case p.MainBackground:
		s.Background = m.Commands
		s.SidePanelOpen = s.SidePanelOpen && s.SidePanel().CanOpen
	case p.MainSessions:
		s.PastSessions = loaded(m.Sessions)
	case p.MainAccount:
		s.Account = &m.Account
	case p.MainConfigOptions:
		s.ConfigOptions = slices.Clone(m.ConfigOptions)
	case p.MainUserMessage:
		s.end(now, false)
		id := s.id("user")
		s.Turns[id] = &TurnTime{StartedAt: now}
		appendItem(&s.Items, Item{Kind: "user", ID: id, Text: m.Text, Images: m.Images}, now)
	case p.MainUpdate:
		s.update(m.Update, now)
	case p.MainPermissionRequest:
		s.Permissions = append(s.Permissions, m)
	case p.MainPermissionClosed:
		for i, r := range s.Permissions {
			if r.RequestID == m.RequestID {
				s.Permissions = slices.Delete(s.Permissions, i, i+1)
				if t := FindTool(s.Items, r.ToolCall.ToolCallID); t != nil && t.EndedAt == nil {
					t.StartedAt = now
				}
				break
			}
		}
	case p.MainQuestion:
		s.Questions = append(s.Questions, m.Question)
	case p.MainQuestionClosed:
		s.Questions = slices.DeleteFunc(s.Questions, func(q p.Question) bool { return q.RequestID == m.RequestID })
	case p.MainTurnStarted:
		if s.Session == nil || m.SessionID != s.Session.SessionID {
			return
		}
		if !s.Running {
			s.TurnStartedAt = &now
		}
		s.Running = true
		s.Suggestion = ""
	case p.MainTurnEnded:
		if s.Session == nil || m.SessionID != s.Session.SessionID {
			return
		}
		running := s.Running
		s.Running = false
		s.TurnStartedAt = nil
		stopped := m.StopReason == p.StopCancelled
		s.end(now, stopped)
		bg := map[string]bool{}
		for _, c := range s.Background {
			bg[c.ID] = true
		}
		settle(s.Items, now, bg)
		if !running {
			return
		}
		if d := s.afterTurn; d != nil {
			s.afterTurn = nil
			if !s.Switching {
				s.send(*d)
			}
		} else if !stopped && !s.Switching && len(s.Queue) > 0 {
			s.SendQueuedNow(0)
		}
	case p.MainError:
		s.Switching = false
		if m.Fatal {
			s.Phase = "failed"
			s.Failure = m.Message
			s.Running = false
			s.TurnStartedAt = nil
		} else {
			appendItem(&s.Items, Item{Kind: "error", ID: s.id("error"), Message: m.Message}, now)
		}
	case p.MainWorkflowRun:
		s.Workflows[m.ToolCallID] = s.Workflows[m.ToolCallID].Report(m.Report)
	case p.MainToast:
		s.toast(m.Text)
	case p.MainBackgroundTask, p.MainBackgroundTaskEnded, p.MainSelfTurnEnded: // main-only events
	}
}

func loaded[T any](a []T) []T {
	if a == nil {
		return []T{}
	}
	return a
}

func value[T any](a *T) T {
	var zero T
	if a == nil {
		return zero
	}
	return *a
}

func first[T any](a ...*T) *T {
	for _, v := range a {
		if v != nil {
			return v
		}
	}
	return nil
}

func (s *State) Tick() {
	if s.Now() >= s.toastUntil {
		s.Toast = ""
	}
}

func (s *State) toast(label string) { s.Toast = label; s.toastUntil = s.Now() + 1800 }
func (s *State) Looked() {
	if now := s.Now(); now >= s.nextLook {
		s.nextLook = now + 5000
		s.send(p.UiLooked{})
	}
}

func (s *State) Send(d Draft, now bool) {
	if s.Phase != "ready" {
		return
	}
	if s.Switching || s.Running && !now {
		s.Queue = append(s.Queue, d)
		return
	}
	s.sendNow(d)
}

func (s *State) sendNow(d Draft) {
	if !s.Running {
		s.send(d)
		return
	}
	if s.Session != nil && s.Session.Features.Steer {
		s.send(p.UiSteer(d))
		return
	}
	s.Queue = append([]Draft{d}, s.Queue...)
	s.toast(cmp.Or(value(s.Agent).Name, "The agent") + " takes it after this turn")
}

func (s *State) Unqueue(i int) {
	if i >= 0 && i < len(s.Queue) {
		s.Queue = slices.Delete(s.Queue, i, i+1)
	}
}

func (s *State) SendQueuedNow(i int) {
	if !s.Switching && i >= 0 && i < len(s.Queue) {
		d := s.Queue[i]
		s.Unqueue(i)
		s.sendNow(d)
	}
}

func (s *State) Cancel() {
	if s.Running {
		s.send(p.UiCancel{})
	}
}

func (s *State) AnswerPermission(id string, option *string, feedback string) {
	if t := strings.TrimSpace(feedback); t != "" {
		s.afterTurn = &Draft{Text: t}
	}
	s.send(p.UiPermission{RequestID: id, OptionID: option})
}

func (s *State) AnswerQuestion(id string, a p.QuestionAnswer) {
	s.send(p.UiAnswer{RequestID: id, Answer: a})
}

func (s *State) SetConfig(id string, v p.ConfigValue) { s.send(p.UiSetConfig{ConfigID: id, Value: v}) }
func (s *State) SetDrawing(d p.Drawing) {
	s.send(p.UiSetDrawing{Drawing: d})
	if d == "patches" {
		s.toast("Drawing changed areas only")
	} else {
		s.toast("Drawing in tiles")
	}
}

func (s *State) switchTo(m p.UiMessage)    { s.Cancel(); s.Switching = true; s.send(m) }
func (s *State) NewSession()               { s.switchTo(p.UiNewSession{}) }
func (s *State) Resume(id string)          { s.switchTo(p.UiResume{SessionID: id}) }
func (s *State) SwitchAgent(id string)     { s.switchTo(p.UiSwitchAgent{AgentID: id}) }
func (s *State) ListSessions()             { s.PastSessions = nil; s.send(p.UiListSessions{}) }
func (s *State) ListAgents()               { s.Agents = nil; s.send(p.UiListAgents{}) }
func (s *State) ListProjects()             { s.Projects = nil; s.ProjectsProblem = nil; s.send(p.UiListProjects{}) }
func (s *State) OpenProject(id string)     { s.send(p.UiOpenProject{ProjectID: id}) }
func (s *State) CheckConnectors()          { s.send(p.UiCheckConnectors{}) }
func (s *State) UpdateConnector(id string) { s.send(p.UiUpdateConnector{AgentID: id}) }
func (s *State) Authenticate(id string)    { s.send(p.UiAuthenticate{MethodID: id}) }
func (s *State) RetryAuth()                { s.send(p.UiRetryAuth{}) }
func (s *State) Copy(text, label string) {
	s.send(p.UiCopy{Text: text})
	s.toast(cmp.Or(label, "Copied"))
}

func (s *State) FocusSubagent(id string) { s.send(p.UiFocusSubagent{ID: id}) }
func (s *State) TakeDraft() *string      { d := s.Draft; s.Draft = nil; return d }
func (s *State) Restart()                { s.Cancel(); s.send(p.UiRestart{}) }
func (s *State) DismissUpdate()          { s.UpdateDismissed = true }
func (s *State) EndCelebration()         { s.Celebration = nil }
func (s *State) Quit()                   { s.send(p.UiQuit{}) }
