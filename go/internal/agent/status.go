package agent

import (
	"encoding/base64"
	"regexp"
	"strings"

	"github.com/backyardbit/claudesaurus/go/internal/jsfmt"
	"github.com/backyardbit/claudesaurus/go/internal/protocol"
)

const claudeApp = "claude-code"

// agentApps maps an agent's registry id to the program name Rex knows the agent by.
var agentApps = map[string]string{
	"claude-acp":      claudeApp,
	"codex-acp":       "codex",
	"grok-build":      "grok-build",
	"antigravity-acp": "agy",
	"gemini":          "gemini",
	"cursor":          "cursor-agent",
	"opencode":        "opencode",
}

var (
	appPattern   = regexp.MustCompile(`^[A-Za-z0-9_.+-]{1,32}$`)
	controlChars = regexp.MustCompile(`\p{Cc}+`)
)

const (
	maxStatusText      = 200
	activityIntervalMs = 2000
)

// ClearStatus is the sequence that removes a pane's status.
const ClearStatus = "\x1b]7501;state=clear\x1b\\"

// StatusReport is a pane's state as Rex shows it. State is "idle", "working", "blocked", "done"
// or "error", and Message says what it is working on, blocked by or done with, when there is
// something to say.
type StatusReport struct {
	State   string
	Message string
}

// StatusApp is the program name an agent's status is reported under.
func StatusApp(agentID string) string {
	if app, ok := agentApps[agentID]; ok {
		return app
	}
	if appPattern.MatchString(agentID) {
		return agentID
	}
	return claudeApp
}

// oneLine makes text safe to put in a sequence: on one line, without control characters, and no
// longer than Rex takes.
func oneLine(text string) string {
	return jsfmt.Clip(jsfmt.Trim(jsfmt.CollapseSpace(controlChars.ReplaceAllString(text, " "))), maxStatusText)
}

// EncodeStatus is the OSC 7501 sequence that reports a status. An empty app is Claude Code.
func EncodeStatus(report StatusReport, app string) string {
	if app == "" {
		app = claudeApp
	}
	pairs := []string{"state=" + report.State, "app=" + app}
	if report.State == "blocked" {
		pairs = append(pairs, "kind=permission")
	}
	if report.Message != "" {
		pairs = append(pairs, "msg="+base64.StdEncoding.EncodeToString([]byte(oneLine(report.Message))))
	}
	return "\x1b]7501;" + strings.Join(pairs, ":") + "\x1b\\"
}

// EncodeNotification is the OSC 777 sequence that raises a desktop notification.
func EncodeNotification(title, body string) string {
	field := func(text string) string { return strings.ReplaceAll(oneLine(text), ";", ",") }
	return "\x1b]777;notify;" + field(title) + ";" + field(body) + "\x1b\\"
}

// StatusReporter tells the terminal what the chat is doing, from the messages it is shown. It is
// not safe for concurrent use.
type StatusReporter struct {
	write func(sequence string)
	now   func() int64

	focused            *bool
	running            bool
	title              string
	agentName          string
	app                string
	activity           string
	activityReported   bool
	activityReportedAt int64
	lastSequence       string
	lastState          string
	sessionID          string
	hasSession         bool
	waitingIDs         []string
	waiting            map[string]string
	held               *string
}

// NewStatusReporter makes a reporter that writes its sequences with write. now gives the time in
// milliseconds; nil is the real time.
func NewStatusReporter(write func(sequence string), now func() int64) *StatusReporter {
	if now == nil {
		now = SystemClock().NowMs
	}
	return &StatusReporter{write: write, now: now, agentName: "Claude", app: claudeApp, waiting: map[string]string{}}
}

func (s *StatusReporter) report(status StatusReport) {
	sequence := EncodeStatus(status, s.app)
	if sequence == s.lastSequence {
		return
	}
	s.lastSequence = sequence
	s.lastState = status.State
	s.write(sequence)
}

func (s *StatusReporter) notify(body string) {
	if s.focused != nil && !*s.focused {
		title := s.title
		if title == "" {
			title = "Claudesaurus"
		}
		s.write(EncodeNotification(title, body))
	}
}

func (s *StatusReporter) clearWaiting() {
	s.waitingIDs = nil
	s.waiting = map[string]string{}
}

func (s *StatusReporter) reportProgress() {
	switch {
	case len(s.waitingIDs) > 0:
		s.report(StatusReport{State: "blocked", Message: s.waiting[s.waitingIDs[0]]})
	case s.running:
		message := s.activity
		if message == "" {
			message = s.title
		}
		s.report(StatusReport{State: "working", Message: message})
	case s.lastState == "blocked":
		s.report(StatusReport{State: "idle"})
	}
}

func (s *StatusReporter) finish(stopReason protocol.StopReason) {
	s.running = false
	s.clearWaiting()
	failed := stopReason == protocol.StopError
	switch {
	case s.held != nil && !failed:
		s.report(StatusReport{State: "working", Message: *s.held})
	case stopReason == protocol.StopCancelled || (!failed && s.focused != nil && *s.focused):
		s.report(StatusReport{State: "idle"})
	case failed:
		s.report(StatusReport{State: "error", Message: "The turn failed"})
		s.notify("The turn failed")
	default:
		message := s.title
		if message == "" {
			message = s.agentName + " finished"
		}
		s.report(StatusReport{State: "done", Message: message})
		s.notify(s.agentName + " finished")
	}
}

func (s *StatusReporter) wait(requestID, text string) {
	if _, ok := s.waiting[requestID]; !ok {
		s.waitingIDs = append(s.waitingIDs, requestID)
	}
	s.waiting[requestID] = text
}

func (s *StatusReporter) closed(requestID string) {
	if _, ok := s.waiting[requestID]; !ok {
		return
	}
	delete(s.waiting, requestID)
	for i, id := range s.waitingIDs {
		if id == requestID {
			s.waitingIDs = append(s.waitingIDs[:i:i], s.waitingIDs[i+1:]...)
			break
		}
	}
	s.reportProgress()
}

// Observe takes a message on its way to the page and reports what it changes.
func (s *StatusReporter) Observe(message protocol.MainMessage) {
	switch m := message.(type) {
	case protocol.MainConnecting:
		s.agentName = m.Agent.Name
		s.app = StatusApp(m.Agent.ID)
		s.running = false
		s.clearWaiting()
		s.report(StatusReport{State: "idle"})
	case protocol.MainSession:
		s.sessionID, s.hasSession = m.Session.SessionID, true
		s.agentName = m.Session.Agent.Name
		s.running = false
		s.clearWaiting()
		s.title = ""
		s.report(StatusReport{State: "idle"})
	case protocol.MainTurnStarted:
		if s.hasSession && m.SessionID != s.sessionID {
			break
		}
		s.running = true
		s.activity = ""
		s.reportProgress()
	case protocol.MainUpdate:
		update := m.Update
		title := update.TitleText()
		if update.SessionUpdate == "session_info_update" && title != "" {
			s.title = title
		}
		if !s.running || !update.IsToolCall() || title == "" ||
			(s.activityReported && s.now()-s.activityReportedAt < activityIntervalMs) {
			break
		}
		s.activity = title
		if label, detail, ok := GuardianReview(update); ok {
			s.activity = label + " " + detail
		}
		s.activityReported, s.activityReportedAt = true, s.now()
		s.reportProgress()
	case protocol.MainPermissionRequest:
		text := s.agentName + " needs permission"
		if m.ToolCall.Title != nil {
			text = *m.ToolCall.Title
		}
		s.wait(m.RequestID, text)
		s.reportProgress()
		s.notify("Needs permission: " + text)
	case protocol.MainQuestion:
		s.wait(m.Question.RequestID, m.Question.Message)
		s.reportProgress()
		s.notify("Asks: " + m.Question.Message)
	case protocol.MainPermissionClosed:
		s.closed(m.RequestID)
	case protocol.MainQuestionClosed:
		s.closed(m.RequestID)
	case protocol.MainTurnEnded:
		if !s.hasSession || m.SessionID == s.sessionID {
			s.finish(m.StopReason)
		}
	case protocol.MainError:
		if !m.Fatal {
			break
		}
		s.running = false
		s.clearWaiting()
		first, _, _ := strings.Cut(m.Message, "\n")
		s.report(StatusReport{State: "error", Message: first})
		s.notify(s.agentName + " stopped")
	}
}

// Hold keeps the pane reported as working after its turn ends, under a label saying what it is
// waiting on. A nil label lets go.
func (s *StatusReporter) Hold(label *string) {
	before := s.held
	s.held = label
	same := (label == nil && before == nil) || (label != nil && before != nil && *label == *before)
	if s.running || same {
		return
	}
	if label != nil {
		s.report(StatusReport{State: "working", Message: *label})
	} else {
		s.finish(protocol.StopEndTurn)
	}
}

// Focus tells the reporter whether the user is looking at the pane. A finished turn they come
// back to is seen, and no longer reported as done.
func (s *StatusReporter) Focus(isFocused bool) {
	s.focused = &isFocused
	if isFocused && s.lastState == "done" {
		s.report(StatusReport{State: "idle"})
	}
}

// Clear removes the pane's status.
func (s *StatusReporter) Clear() {
	s.write(ClearStatus)
}
