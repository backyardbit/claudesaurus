// Package subagents runs the subagents of a chat: the port of src/main/subagents.ts and
// src/shared/subagents.ts. A subagent is another Claudesaurus chat in its own Rex pane, in a
// Rex session named after the chat that started it. The package starts them, follows what their
// panes report, tells the chat's agent when one finishes, asks or blocks, and remembers them
// with the chat's session.
package subagents

import (
	"os"
	"path/filepath"
	"strings"
	"time"

	"github.com/backyardbit/claudesaurus/go/internal/jsfmt"
	"github.com/backyardbit/claudesaurus/go/internal/protocol"
	"github.com/backyardbit/claudesaurus/go/internal/rex"
	"github.com/backyardbit/claudesaurus/go/internal/worktree"
)

// The tags that wrap messages the chat sends its agent.
const (
	UpdateTag     = protocol.UpdateTag
	ParentTag     = protocol.ParentTag
	BackgroundTag = protocol.BackgroundTag
)

// ParentMessage wraps a message from the agent that started a subagent.
func ParentMessage(text string) string {
	return ParentTag + "\n" + text + "\n</parent-message>"
}

// Status is where a subagent stands.
type Status string

// The statuses of a subagent. The first four are live ones.
const (
	Starting  Status = "starting"
	Working   Status = "working"
	Blocked   Status = "blocked"
	Asking    Status = "asking"
	Done      Status = "done"
	Failed    Status = "failed"
	Cancelled Status = "cancelled"
	Closed    Status = "closed"
)

func (s Status) known() bool {
	switch s {
	case Starting, Working, Blocked, Asking, Done, Failed, Cancelled, Closed:
		return true
	}
	return false
}

// Live reports whether a subagent in this status is still at work.
func (s Status) Live() bool {
	return s == Starting || s == Working || s == Blocked || s == Asking
}

// Subagent is one subagent of a chat, as it is kept in memory and stored with the session.
// A value is never changed in place: every change makes a new one.
type Subagent struct {
	// ID is the block of the pane the subagent was started in.
	ID        string `json:"id"`
	AgentID   string `json:"agentId"`
	AgentName string `json:"agentName"`
	Title     string `json:"title"`
	Status    Status `json:"status"`
	// Activity is what the subagent is doing or, once done, the first line of its reply.
	Activity  *string `json:"activity"`
	StartedAt int64   `json:"startedAt"`
	EndedAt   *int64  `json:"endedAt"`
	// ResultFile is where the subagent writes its last reply; <ResultFile>.session holds the
	// id of its session, for reopening it.
	ResultFile string `json:"resultFile"`
	// SeenWork tells that the subagent has started a turn, so that an idle pane means done.
	SeenWork bool               `json:"seenWork"`
	Worktree *worktree.Worktree `json:"worktree"`
	// Question is what the subagent asked its parent and has no answer to yet.
	Question *string `json:"question"`
	// Pane is the block the subagent is in now, which differs from ID once it was reopened.
	Pane *string `json:"pane"`
	// Cwd is the folder the subagent works in: a path here, or for one on another machine the
	// path there, relative to the home folder unless it is absolute.
	Cwd *string `json:"cwd"`
	// Host is the machine the subagent runs on, by its label in Rex. Nil is this one.
	Host *string `json:"host"`
	// Link names the pair of sockets Rex forwards between the chat and a subagent on another
	// machine. Nil for one on this machine.
	Link *string `json:"link"`
}

// host is the machine the subagent runs on, "" for this one.
func (s Subagent) host() string {
	if s.Host == nil {
		return ""
	}
	return *s.Host
}

// IsLive reports whether the subagent is still at work.
func (s Subagent) IsLive() bool { return s.Status.Live() }

func (s Subagent) pane() string {
	if s.Pane != nil {
		return *s.Pane
	}
	return s.ID
}

func ended(subagent Subagent, status Status, now int64) Subagent {
	subagent.Status = status
	subagent.EndedAt = &now
	return subagent
}

// ApplyPaneStatus is the subagent after its pane reported a state. changed is false when the
// report changes nothing and the same subagent comes back.
func ApplyPaneStatus(subagent Subagent, state string, message *string, now int64) (next Subagent, changed bool) {
	switch state {
	case "working", "blocked":
		subagent.Status = Status(state)
		subagent.SeenWork = true
		if message != nil {
			subagent.Activity = message
		}
		subagent.EndedAt = nil
		return subagent, true
	case "done":
		if !subagent.IsLive() {
			return subagent, false
		}
		subagent.SeenWork = true
		if subagent.Question != nil {
			subagent.Status = Asking
			return subagent, true
		}
		return ended(subagent, Done, now), true
	case "idle":
		if !subagent.SeenWork || !subagent.IsLive() {
			return subagent, false
		}
		if subagent.Question != nil {
			subagent.Status = Asking
			return subagent, true
		}
		return ended(subagent, Done, now), true
	case "error":
		subagent = ended(subagent, Failed, now)
		if message != nil {
			subagent.Activity = message
		}
		return subagent, true
	}
	return subagent, false
}

// ApplyPaneClosed is the subagent after its pane closed: a live one ends as closed, a
// finished one stays as it is.
func ApplyPaneClosed(subagent Subagent, now int64) (next Subagent, changed bool) {
	if !subagent.IsLive() {
		return subagent, false
	}
	return ended(subagent, Closed, now), true
}

// InfoOf is the part of a subagent the page shows.
func InfoOf(s Subagent) protocol.SubagentInfo {
	info := protocol.SubagentInfo{
		ID: s.ID, AgentID: s.AgentID, AgentName: s.AgentName, Title: s.Title,
		Status:   protocol.SubagentStatus(s.Status),
		Activity: s.Activity, StartedAt: s.StartedAt, EndedAt: s.EndedAt, Host: s.Host,
	}
	if s.Worktree != nil {
		info.Branch = &s.Worktree.Branch
	}
	return info
}

// parseDate reads a time as JavaScript's Date.parse reads the forms Rex writes.
func parseDate(text *string) (time.Time, bool) {
	if text == nil || *text == "" {
		return time.Time{}, false
	}
	if parsed, err := time.Parse(time.RFC3339Nano, *text); err == nil {
		return parsed, true
	}
	if parsed, err := time.ParseInLocation("2006-01-02T15:04:05.999999999", *text, time.Local); err == nil {
		return parsed, true
	}
	if parsed, err := time.Parse("2006-01-02", *text); err == nil {
		return parsed, true
	}
	return time.Time{}, false
}

// PickStatusRecord chooses, among the status records of a pane, the one that speaks for the
// subagent: the latest of those its agent's app wrote, or the latest of all when none is from
// that app. statusApp names the app an agent reports as. It returns nil for no records.
func PickStatusRecord(records []rex.StatusRecord, agentID string, statusApp func(agentID string) string) *rex.StatusRecord {
	if len(records) == 0 {
		return nil
	}
	expected := statusApp(agentID)
	var matching []rex.StatusRecord
	for _, record := range records {
		app := record.EffectiveApp
		if app == nil {
			app = record.App
		}
		if app != nil && *app == expected {
			matching = append(matching, record)
		}
	}
	pool := records
	if len(matching) > 0 {
		pool = matching
	}
	latest := pool[0]
	for _, candidate := range pool[1:] {
		latestTime, hasLatest := parseDate(latest.UpdatedAt)
		candidateTime, hasCandidate := parseDate(candidate.UpdatedAt)
		if !hasCandidate {
			continue
		}
		if !hasLatest || !candidateTime.Before(latestTime) {
			latest = candidate
		}
	}
	return &latest
}

const (
	maxReplyLength = 6000
	summaryLength  = 120
)

// lastReply is the reply a subagent last wrote to its result file, cut to a length that fits
// a message to the agent. It is "" when there is none.
func lastReply(file string) string {
	raw, err := os.ReadFile(file)
	if err != nil {
		return ""
	}
	text := jsfmt.Trim(strings.ToValidUTF8(string(raw), "�"))
	if jsfmt.Len(text) > maxReplyLength {
		return jsfmt.Slice(text, maxReplyLength) + "…"
	}
	return text
}

// SessionFile is the file that holds the id of a subagent's session, beside its result file.
func SessionFile(resultFile string) string {
	return resultFile + ".session"
}

func outcome(subagent Subagent) string {
	switch subagent.Status {
	case Failed:
		if subagent.Activity != nil && *subagent.Activity != "" {
			return "failed (" + *subagent.Activity + ")"
		}
		return "failed"
	case Closed:
		return "was closed before it finished"
	case Blocked:
		return "is waiting on a permission prompt"
	}
	return "finished"
}

// Update is a subagent the agent is told about, with its last reply.
type Update struct {
	Subagent Subagent
	Reply    string
}

func updatePart(update Update) string {
	subagent, reply := update.Subagent, update.Reply
	who := `Subagent "` + subagent.Title + `" (` + subagent.AgentName + ", " + subagent.ID + ")"
	if subagent.Question != nil {
		return who + " asks:\n\n" + *subagent.Question + "\n\nAnswer it with message_subagent and its id when the answer follows from the task, this conversation or what you know; otherwise ask the user and pass their answer on."
	}
	head := who + " " + outcome(subagent) + "."
	if subagent.Status == Blocked {
		question := ""
		if subagent.Activity != nil && *subagent.Activity != "" {
			question = " It asks: " + *subagent.Activity + "."
		}
		return head + question + ` Only the user can answer it, in the subagent's pane, so tell them that "` + subagent.Title + `" needs them; the chat shows them where, so do not give its id.`
	}
	where := ""
	if subagent.Worktree != nil {
		where = " Its commits are on branch " + subagent.Worktree.Branch + ", not in your checkout. It works in the git worktree " + subagent.Worktree.Path + ", which a later subagent reuses on another branch once nothing there is uncommitted."
	}
	body := " It sent no reply."
	if reply != "" {
		body = " Its last reply:\n\n" + reply
	}
	return head + where + body
}

// UpdateMessage is the message that tells the agent what became of its subagents.
func UpdateMessage(updates []Update) string {
	parts := make([]string, len(updates))
	for i, update := range updates {
		parts[i] = updatePart(update)
	}
	return UpdateTag + "\n" + strings.Join(parts, "\n\n---\n\n") + "\n</subagent-update>"
}

// SessionName is the name of the Rex session a chat's subagents run in: after the chat's
// title, or after its folder while it has none.
func SessionName(chatTitle *string, cwd string) string {
	name := ""
	if chatTitle != nil {
		name = jsfmt.Trim(jsfmt.CollapseSpace(*chatTitle))
	}
	if name == "" {
		name = filepath.Base(cwd)
	}
	return "Subagents · " + jsfmt.Clip(name, 40)
}
