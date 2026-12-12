package state

import (
	"cmp"
	"fmt"
	"slices"
	"strings"
	"unicode"

	p "github.com/backyardbit/claudesaurus/go/internal/protocol"
)

type Composer struct {
	Draft
	Selected  int
	Dismissed bool
	picker    string
}

type Key struct {
	Key, Selection                    string
	Ctrl, Shift, Meta, Alt, Composing bool
}

type MenuEntry struct {
	Key, Name, Detail                        string
	Logo                                     *p.ProjectChoice
	Current, Typed, Mono, Complete, Selected bool
}

type ComposerView struct {
	Draft
	Menu, Title, Placeholder, Button, ConfigID string
	Entries                                    []MenuEntry
	Queue                                      []string
	Active                                     int
	CanSend, Open, Stop                        bool
}

var locals = []Command{
	{Name: "new", Description: "Start a new chat"},
	{Name: "clear", Description: "Start a new chat, as /new does"},
	{Name: "resume", Description: "Open a past chat from this folder"},
	{Name: "restart", Description: "Restart Claudesaurus and resume this chat"},
	{Name: "agent", Description: "Switch to another agent, such as Codex, Grok or Cursor"},
	{Name: "model", Description: "Choose the model"},
	{Name: "project", Description: "Open one of your Claude Code Projects"},
	{Name: "patches", Description: "Draw only the areas that change: much less data to send"},
	{Name: "tiles", Description: "Draw in tiles, PixelGUI's usual way in Rex"},
	{Name: "quit", Description: "Close Claudesaurus"},
}

func matches(s, q string) bool {
	s = strings.ToLower(s)
	for _, w := range strings.Fields(strings.ToLower(q)) {
		if !strings.Contains(s, w) {
			return false
		}
	}
	return true
}

func matchNamed[T any](a []T, q string, fields func(T) (string, string)) []T {
	var named, described []T
	for _, v := range a {
		name, d := fields(v)
		if matches(name, q) {
			named = append(named, v)
		} else if matches(name+" "+d, q) {
			described = append(described, v)
		}
	}
	return append(named, described...)
}

func MatchAgents(a []p.AgentChoice, q string) []p.AgentChoice {
	return matchNamed(a, q, func(v p.AgentChoice) (string, string) { return v.Name + " " + v.ID, value(v.Description) })
}

func MatchModels(a []p.ConfigChoice, q string) []p.ConfigChoice {
	return matchNamed(a, q, func(v p.ConfigChoice) (string, string) { return v.Name + " " + v.Value, value(v.Description) })
}

func MatchSessions(a []p.PastSession, q, current string) []p.PastSession {
	var out []p.PastSession
	for _, v := range a {
		if v.SessionID != current && matches(value(v.Title)+" "+v.SessionID, q) {
			out = append(out, v)
			if len(out) == 10 {
				break
			}
		}
	}
	return out
}

func (s *State) model() *p.SessionConfigOption {
	for _, o := range s.ConfigOptions {
		if o.CategoryText() == "model" && o.Type == "select" {
			return &o
		}
	}
	return nil
}

func (s *State) allowed(name string) bool {
	switch name {
	case "model":
		return s.model() != nil
	case "project":
		return value(s.Agent).ID == "claude-acp"
	case "resume":
		return value(s.Session).Features.Resume
	}
	return true
}

func (s *State) MatchCommands(text string) []Command {
	if !strings.HasPrefix(text, "/") || strings.IndexFunc(text, unicode.IsSpace) >= 0 {
		return nil
	}
	query := strings.ToLower(text[1:])
	var all, prefix, rest []Command
	for _, c := range locals {
		if !s.allowed(c.Name) {
			continue
		}
		if c.Name == "restart" && s.UpdateVersion != "" {
			c.Description = "Apply update v" + s.UpdateVersion + " and resume this chat"
			all = append([]Command{c}, all...)
		} else {
			all = append(all, c)
		}
	}
	for _, c := range s.Commands {
		if !slices.ContainsFunc(locals, func(v Command) bool { return v.Name == c.Name }) {
			all = append(all, c)
		}
	}
	for _, c := range all {
		name := strings.ToLower(c.Name)
		if strings.HasPrefix(name, query) {
			prefix = append(prefix, c)
		} else if strings.Contains(name, query) {
			rest = append(rest, c)
		}
	}
	a := append(prefix, rest...)
	return a[:min(10, len(a))]
}

func MoveInGrid(i int, key string, n, cols int) int {
	if n == 0 {
		return i
	}
	switch key {
	case "ArrowRight":
		return (i + 1) % n
	case "ArrowLeft":
		return (i + n - 1) % n
	case "ArrowUp":
		if i >= cols {
			return i - cols
		}
	case "ArrowDown":
		if i+cols < n {
			return i + cols
		}
	}
	return i
}

var pickerPattern = rx(`(?s)^/(agent|model|project|resume)\s+(.*)$`)
var uuid = rx(`(?i)^[0-9a-f]{8}-[0-9a-f]{4}-[0-9a-f]{4}-[0-9a-f]{4}-[0-9a-f]{12}$`)

func (c Composer) query(s *State) (string, string) {
	if m := pickerPattern.FindStringSubmatch(c.Text); m != nil && s.allowed(m[1]) {
		return m[1], m[2]
	}
	return "", ""
}

// Sync consumes external drafts and sends one list request upon entering a picker.
func (c *Composer) Sync(s *State) {
	if d := s.TakeDraft(); d != nil {
		c.Text = strings.TrimRightFunc(c.Text, unicode.IsSpace)
		if c.Text != "" {
			c.Text += "\n\n"
		}
		c.Text += *d
	}
	k, _ := c.query(s)
	if k == c.picker {
		return
	}
	c.picker = k
	switch k {
	case "resume":
		s.ListSessions()
	case "agent":
		s.ListAgents()
	case "project":
		s.ListProjects()
	}
}

func (c *Composer) Edit(s *State, text string) {
	c.Text = text
	c.Selected = 0
	c.Dismissed = false
	c.Sync(s)
}

func (c Composer) View(s *State) ComposerView {
	v := ComposerView{Draft: c.Draft, Active: -1, CanSend: s.Phase == "ready" && (strings.TrimSpace(c.Text) != "" || len(c.Images) > 0), Button: "Send"}
	if s.Running {
		v.Button = "Queue message (ctrl+enter sends now)"
		if !v.CanSend {
			v.Stop = true
			v.Button = "Stop (esc)"
		}
	}
	for _, d := range s.Queue {
		v.Queue = append(v.Queue, cmp.Or(d.Text, "Image"))
	}
	name := cmp.Or(value(s.Agent).Name, "the agent")
	switch {
	case s.Phase == "connecting":
		v.Placeholder = "Starting " + name + "…"
	case s.Phase == "auth":
		v.Placeholder = "Sign in to " + name + " above, or /agent to switch"
	case !s.Running && s.Suggestion != "":
		v.Placeholder = s.Suggestion + "   (Tab to use)"
	default:
		v.Placeholder = "Ask " + name + " anything"
	}
	if c.Dismissed {
		return v
	}
	k, q := c.query(s)
	v.Menu = k
	add := func(e MenuEntry) {
		if k != "" {
			e.Typed = true
		}
		v.Entries = append(v.Entries, e)
	}
	switch k {
	case "project":
		for _, a := range s.Projects {
			if !matches(a.Name, q) {
				continue
			}
			detail := FormatAge(value(a.LastActivityAt), s.Now())
			if a.WaitingCount > 0 {
				detail = fmt.Sprintf("%g waiting on you", a.WaitingCount)
			}
			add(MenuEntry{Key: a.ID, Name: a.Name, Detail: detail, Logo: &a})
			if len(v.Entries) == 10 {
				break
			}
		}
		switch {
		case s.Projects == nil:
			v.Title = "Listing your projects…"
		case s.ProjectsProblem != nil:
			v.Title = *s.ProjectsProblem
		case len(v.Entries) > 0:
			v.Title = "Open a project"
		case strings.TrimSpace(q) != "":
			v.Title = "No projects match"
		default:
			v.Title = "You have no Claude Code Projects yet"
		}
	case "agent":
		for _, a := range MatchAgents(s.Agents, q) {
			add(MenuEntry{Key: a.ID, Name: a.Name, Current: a.ID == value(s.Agent).ID})
		}
		switch {
		case s.Agents == nil:
			v.Title = "Listing agents…"
		case len(v.Entries) > 0:
			v.Title = "Switch agent: a new chat starts on the one you pick"
		default:
			v.Title = "No agents match"
		}
	case "model":
		o := s.model()
		v.ConfigID = o.ID
		for _, a := range MatchModels(o.Choices(), q) {
			add(MenuEntry{Key: a.Value, Name: a.Name, Detail: value(a.Description), Current: a.Value == o.CurrentValue.Text})
		}
		v.Title = "Choose a model"
		if len(v.Entries) == 0 {
			v.Title = "No models match"
		}
	case "resume":
		for _, a := range MatchSessions(s.PastSessions, q, s.Session.SessionID) {
			add(MenuEntry{Key: a.SessionID, Name: value(first(a.Title, p.Ptr("Untitled chat"))), Detail: FormatAge(value(a.UpdatedAt), s.Now())})
		}
		switch {
		case s.PastSessions == nil:
			v.Title = "Listing chats…"
		case len(v.Entries) > 0:
			v.Title = "Resume a chat"
		case strings.TrimSpace(q) != "":
			v.Title = "No chats match"
		default:
			v.Title = "No other chats in this folder"
		}
	default:
		for _, a := range s.MatchCommands(c.Text) {
			add(MenuEntry{Key: a.Name, Name: "/" + a.Name, Detail: a.Description, Mono: true, Typed: strings.HasPrefix(strings.ToLower("/"+a.Name), strings.ToLower(c.Text)), Complete: a.Input != nil})
		}
	}
	v.Open = len(v.Entries) > 0 || k != ""
	v.Active = min(max(0, c.Selected), len(v.Entries)-1)
	if v.Active >= 0 {
		v.Entries[v.Active].Selected = true
	}
	return v
}

func (c *Composer) Pick(s *State, i int, fill bool) {
	v := c.View(s)
	if i < 0 || i >= len(v.Entries) {
		return
	}
	e := v.Entries[i]
	switch v.Menu {
	case "agent":
		s.SwitchAgent(e.Key)
	case "resume":
		s.Resume(e.Key)
	case "model":
		s.SetConfig(v.ConfigID, p.TextValue(e.Key))
	case "project":
		s.OpenProject(e.Key)
	default:
		if fill || e.Complete {
			c.Edit(s, e.Name+" ")
		} else {
			c.submit(s, e.Name, false)
		}
		return
	}
	c.Edit(s, "")
}

func (c *Composer) Submit(s *State, now bool) { c.submit(s, c.Text, now) }
func (c *Composer) submit(s *State, text string, now bool) {
	cmd := strings.TrimSpace(text)
	k, q := c.query(s)
	switch {
	case cmd == "/agent":
		c.Edit(s, "/agent ")
		return
	case k == "agent":
		return
	case cmd == "/restart":
		s.Restart()
		c.Edit(s, "")
		return
	case cmd == "/quit" || cmd == "/exit":
		s.Quit()
		return
	case s.Phase != "ready" || cmd == "" && len(c.Images) == 0:
		return
	case (cmd == "/model" || cmd == "/resume" || cmd == "/project") && s.allowed(cmd[1:]):
		c.Edit(s, cmd+" ")
		return
	case k == "model" || k == "project":
		return
	case k == "resume":
		if id := strings.TrimSpace(q); uuid.MatchString(id) {
			s.Resume(id)
			c.Edit(s, "")
		}
		return
	case cmd == "/new" || cmd == "/clear":
		s.NewSession()
	case cmd == "/patches" || cmd == "/tiles":
		s.SetDrawing(p.Drawing(cmd[1:]))
	default:
		s.Send(Draft{Text: cmd, Images: c.Images}, now)
	}
	c.Images = nil
	c.Edit(s, "")
}

// Handle returns true when the widget must consume the key (including text insertion).
func (c *Composer) Handle(s *State, e Key) bool {
	key := e.Key
	if c.Text == "" && len(key) == 1 && key[0] >= '1' && key[0] <= '9' {
		i := int(key[0] - '1')
		if s.Phase == "auth" && s.Auth != nil && i < len(s.Auth.Methods) {
			s.Authenticate(s.Auth.Methods[i].ID)
			return true
		}
		if len(s.Permissions) > 0 {
			r := s.Permissions[0]
			if i < len(r.Options) {
				s.AnswerPermission(r.RequestID, &r.Options[i].OptionID, "")
				return true
			}
		}
	}
	if !s.Running && s.Suggestion != "" && c.Text == "" && key == "Tab" && !e.Shift {
		c.Edit(s, s.Suggestion)
		return true
	}
	v := c.View(s)
	n := len(v.Entries)
	if v.Open {
		switch {
		case n > 0 && v.Menu == "agent" && strings.HasPrefix(key, "Arrow"):
			c.Selected = MoveInGrid(c.Selected, key, n, 3)
			return true
		case n > 0 && (key == "ArrowDown" || key == "ArrowUp"):
			step := 1
			if key == "ArrowUp" {
				step = -1
			}
			c.Selected = (c.Selected + step + n) % n
			return true
		case key == "Tab" && n > 0:
			c.Pick(s, v.Active, true)
			return true
		case key == "Enter" && !e.Shift && n > 0 && (v.Entries[v.Active].Typed || c.Selected > 0):
			c.Pick(s, v.Active, false)
			return true
		case key == "Escape":
			c.Dismissed = true
			return true
		}
	}
	switch {
	case key == "Enter" && !e.Composing && e.Ctrl:
		if v.CanSend {
			c.Submit(s, true)
		} else {
			s.SendQueuedNow(0)
		}
	case key == "Enter" && !e.Composing && !e.Shift:
		c.Submit(s, false)
	case key == "Escape":
		s.Cancel()
	case e.Ctrl && key == "c":
		if e.Selection != "" {
			s.Copy(e.Selection, "")
		} else if s.Running {
			s.Cancel()
		} else {
			c.Edit(s, "")
		}
	case e.Ctrl && key == "d" && c.Text == "":
		s.Quit()
	default:
		return false
	}
	return true
}

func (c *Composer) Paste(files []p.PromptImage) bool {
	n := len(c.Images)
	for _, file := range files {
		if strings.HasPrefix(file.MimeType, "image/") {
			c.Images = append(c.Images, file)
		}
	}
	return len(c.Images) > n
}

func (c *Composer) RemoveImage(i int) {
	if i >= 0 && i < len(c.Images) {
		c.Images = slices.Delete(c.Images, i, i+1)
	}
}
