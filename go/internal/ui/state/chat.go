package state

import (
	"cmp"
	"fmt"
	"math/rand/v2"
	"strings"

	p "github.com/backyardbit/claudesaurus/go/internal/protocol"
)

const NotifyIntervalMS = 80

// Chat owns widget-local interaction state. Feed Apply in bridge order and
// call View on paint. A renderer may coalesce paints at the React cadence.
type Chat struct {
	*State
	Layout                       PanelLayout
	Runs                         SwarmList
	Composer                     Composer
	Effort                       Effort
	Open                         Expansion
	Forms                        map[string]*Form
	Feedback                     map[string]string
	copied                       map[string]int64
	Popover, DismissedConnectors string
	Scroll                       Scroll
	Word                         int
}

func NewChat(send func(p.UiMessage)) *Chat {
	return &Chat{State: New(send), Open: Expansion{}, Forms: map[string]*Form{}, Feedback: map[string]string{}}
}

var words = strings.Fields("Stomping Roaring Hatching Fossilizing Excavating Foraging Grazing Lumbering Stampeding Basking Nesting Chomping Thundering Prowling Unearthing Evolving Migrating Rumbling Tromping Fern-munching Swamp-wading Tail-swishing Bone-digging Meteor-dodging Egg-sitting Paleontologizing")

func (c *Chat) Apply(m p.MainMessage) {
	running := c.Running
	session := c.Session
	m = messageValue(m)
	c.State.apply(m)
	if !running && c.Running {
		c.Word = rand.IntN(len(words))
		// A tool update can arrive before the first frame of this turn.
		// Remember the send while the user message is still last.
		if n := len(c.Items); n > 0 && c.Items[n-1].Kind == "user" {
			c.Scroll.pending = c.Items[n-1].ID
		}
	}
	if c.Session != session {
		c.Scroll = Scroll{}
		clear(c.Open)
		clear(c.Forms)
		clear(c.Feedback)
		clear(c.copied)
		c.Runs = SwarmList{}
		c.Effort = Effort{}
		c.Popover = ""
	}
	switch x := m.(type) {
	case p.MainQuestion:
		c.Forms[x.Question.RequestID] = c.Form(x.Question)
	case p.MainQuestionClosed:
		delete(c.Forms, x.RequestID)
	case p.MainPermissionClosed:
		delete(c.Feedback, x.RequestID)
	}
	c.Composer.Sync(c.State)
}

func (c *Chat) Handle(e Key) bool {
	if (e.Meta || e.Ctrl) && !e.Shift && !e.Alt && e.Key == "." && c.SidePanel().CanOpen {
		c.ToggleSidePanel()
		return true
	}
	if e.Key == "Escape" && c.SidePanelOpen && !e.Meta && !e.Ctrl && !e.Alt {
		if _, overlay := c.Layout.measure(c.SidePanel().EffectiveTab); overlay {
			c.CloseSidePanel()
			return true
		}
	}
	if e.Key == "Escape" && c.Popover != "" {
		c.Popover = ""
		return true
	}
	return c.Composer.Handle(c.State, e)
}

type ChatView struct {
	Phase, Agent, AgentID, Folder, Account, Detail, Fatal, Failure, AuthTitle, AuthStatus, Toast, Update, Working, Elapsed, Popover string
	Welcome, Reserve, TopCorner, Latest                                                                                             bool
	Celebration                                                                                                                     *Celebration
	Auth                                                                                                                            *p.AuthRequest
	Plan                                                                                                                            []PlanEntry
	CurrentPlan, PlanCount                                                                                                          string
	Rows                                                                                                                            []Row
	Questions                                                                                                                       []*Form
	Composer                                                                                                                        ComposerView
	Config                                                                                                                          ConfigView
	Connectors                                                                                                                      ConnectorView
	Panel                                                                                                                           PanelView
}

func (c *Chat) Tick() {
	c.State.Tick()
	c.Effort.Tick(c.State)
	for key, until := range c.copied {
		if c.Now() >= until {
			delete(c.copied, key)
		}
	}
}

func (c *Chat) View() ChatView {
	s := c.State
	c.Tick()
	v := ChatView{
		Phase:       s.Phase,
		Agent:       cmp.Or(value(s.Agent).Name, "The agent"),
		AgentID:     value(s.Agent).ID,
		Folder:      ShortPath(value(s.Session).Cwd),
		Account:     value(s.Account).Label,
		Welcome:     len(s.Items) == 0 && s.Phase != "failed",
		Toast:       s.Toast,
		Celebration: s.Celebration,
		Reserve:     s.Running && len(s.Items) > 0,
		Latest:      c.Scroll.Away,
		Rows:        s.Timeline(c.Open),
		Composer:    c.Composer.View(s),
		Config:      s.Config(&c.Effort),
		Panel:       s.SidePanel(),
		Popover:     c.Popover,
	}
	c.decorate(v.Rows)
	v.Panel.Width, v.Panel.Overlay = c.Layout.measure(v.Panel.EffectiveTab)
	v.Panel.Dragging = c.Layout.Dragging
	c.Runs.Populate(&v.Panel, s.Now())
	if !v.Composer.Open || v.Composer.Menu == "agent" {
		v.Connectors = s.ConnectorUpdates(v.Composer.Menu == "agent", c.DismissedConnectors)
	}
	if !s.UpdateDismissed && s.UpdateVersion != "" {
		v.Update = "v" + s.UpdateVersion + " ready"
	}
	v.TopCorner = v.Update != "" || !s.SidePanelOpen && (len(s.Subagents)+len(v.Panel.LiveBackground)+len(s.OpenPRs) > 0)
	switch s.Phase {
	case "connecting":
		v.Detail = value(s.ConnectingDetail)
	case "auth":
		v.Auth = s.Auth
		v.AuthTitle = "Sign in to " + v.Agent
		v.AuthStatus = value(first(s.Auth.Status, p.Ptr(v.Agent+" needs you to sign in before it can start. Pick how:")))
	case "failed":
		v.Fatal = v.Agent + " stopped"
		v.Failure = s.Failure
	}
	for _, q := range s.Questions {
		f := c.Forms[q.RequestID]
		if f == nil {
			f = s.Form(q)
			c.Forms[q.RequestID] = f
		}
		v.Questions = append(v.Questions, f)
	}
	if s.Running && s.TurnStartedAt != nil {
		sec := max(0, s.Now()-*s.TurnStartedAt) / 1000
		v.Working = words[(c.Word+int(sec/12))%len(words)] + "…"
		v.Elapsed = FormatDuration(sec*1000) + " · esc to stop"
	}
	done, current, pending := 0, -1, -1
	for i, x := range s.Plan {
		switch x.Status {
		case "completed":
			done++
		case "in_progress":
			if current < 0 {
				current = i
			}
		case "pending":
			if pending < 0 {
				pending = i
			}
		}
	}
	if done < len(s.Plan) {
		if current < 0 {
			current = pending
		}
		if current < 0 {
			current = len(s.Plan) - 1
		}
		v.Plan = s.Plan
		v.CurrentPlan = s.Plan[current].Content
		v.PlanCount = fmt.Sprintf("%d/%d", done, len(s.Plan))
	}
	return v
}

type Scroll struct {
	Away          bool
	sent, pending string
}

func (v *Scroll) Scrolled(top, height, end int) { v.Away = end > top+height+24 }
func (v *Scroll) Follow(s *State, top, height, end, userTop int) int {
	id := v.pending
	v.pending = ""
	n := len(s.Items)
	lastUser := n > 0 && s.Items[n-1].Kind == "user"
	if lastUser {
		id = s.Items[n-1].ID
	}
	if id != "" && id != v.sent {
		v.sent = id
		if s.Running {
			v.Away = false
			if userTop >= 0 {
				top = max(0, userTop-16)
			}
			if lastUser {
				return top
			}
		}
	}
	if v.Away {
		return top
	}
	return max(top, end-height+24)
}

func (c *Chat) decorate(rows []Row) {
	for _, row := range rows {
		for i := range row.Permissions {
			v := &row.Permissions[i]
			v.Feedback = c.Feedback[v.RequestID]
		}
		for i := range row.Blocks {
			b := &row.Blocks[i]
			_, b.Copied = c.copied[b.Key]
		}
		c.decorate(row.Children)
	}
}

func (c *Chat) CopyBlock(block CodeBlock) {
	c.Copy(block.Source, "")
	if c.copied == nil {
		c.copied = map[string]int64{}
	}
	c.copied[block.Key] = c.Now() + 1500
}

func (c *Chat) FeedbackKey(v PermissionView, k Key) bool {
	text := c.Feedback[v.RequestID]
	if k.Key != "Enter" || k.Composing || v.FeedbackHint == "" || strings.TrimSpace(text) == "" {
		return false
	}
	v.Choose(c.State, v.RejectID, text)
	return true
}

func (c *Chat) TogglePopover(id string) {
	if c.Popover == id {
		id = ""
	}
	c.Popover = id
}

// WindowKey handles input away from text fields. Focus indicates that the
// widget should direct the pending character to the composer.
func (c *Chat) WindowKey(k Key) (consumed, focus bool) {
	if k.Key == "Escape" && !k.Ctrl && !k.Meta && !k.Alt || k.Key == "." && (k.Ctrl || k.Meta) {
		return c.Handle(k), false
	}
	if k.Ctrl && !k.Meta && !k.Alt && strings.EqualFold(k.Key, "c") {
		if k.Selection != "" {
			c.Copy(k.Selection, "")
		} else {
			c.Cancel()
		}
		return true, false
	}
	return false, !k.Ctrl && !k.Meta && !k.Alt && len([]rune(k.Key)) == 1 && []rune(k.Key)[0] <= 0xffff
}
