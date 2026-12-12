package state

import (
	"encoding/json"
	"strings"
	"unicode"

	p "github.com/backyardbit/claudesaurus/go/internal/protocol"
)

type Item struct {
	Kind, ID, Text                                                string
	MessageID                                                     *string
	Images                                                        []p.PromptImage
	StartedAt                                                     int64
	EndedAt                                                       *int64
	Timed                                                         bool
	Tool                                                          *Tool
	Severity, Title, Description, Status, Summary, Error, Message string
}

type Tool struct {
	diff                              *toolDiff
	ID, Title, ToolName, Kind, Status string
	Content                           []ToolContent
	Locations                         []struct {
		Path string
		Line *int
	}
	RawInput  json.RawMessage
	Input     p.ToolInput
	Output    *string
	Response  *p.ToolResponse
	StartedAt int64
	EndedAt   *int64
	Timed     bool
	Children  []Item
}

type ToolContent struct {
	Type, Path, NewText, TerminalID string
	OldText                         *string
	Content                         Block
}

type Block struct {
	Type, Text, Name, URI, Data, MimeType string
	Title                                 *string
}

func (b Block) String() string {
	switch b.Type {
	case "text":
		return b.Text
	case "resource_link":
		return "[" + value(first(b.Title, &b.Name)) + "](" + b.URI + ")"
	}
	return ""
}

func blocks(bs []Block) string {
	var b strings.Builder
	for _, v := range bs {
		b.WriteString(v.String())
	}
	return b.String()
}

func appendItem(list *[]Item, it Item, now int64) {
	if n := len(*list); n > 0 {
		last := &(*list)[n-1]
		if last.Kind == "thought" && last.EndedAt == nil {
			last.EndedAt = &now
		}
	}
	*list = append(*list, it)
}

func RootOf(items []Item, id string) string {
	for _, it := range items {
		if t := it.Tool; t != nil && (t.ID == id || FindTool(t.Children, id) != nil) {
			return t.ID
		}
	}
	return ""
}

func FindTool(items []Item, id string) *Tool {
	for _, it := range items {
		if t := it.Tool; t != nil {
			if t.ID == id {
				return t
			}
			if nested := FindTool(t.Children, id); nested != nil {
				return nested
			}
		}
	}
	return nil
}

func (t *Tool) Settled() bool { return t.Status == "failed" || t.Status == "completed" }
func settle(items []Item, now int64, bg map[string]bool) {
	for i := range items {
		it := &items[i]
		if it.Kind == "thought" && it.EndedAt == nil {
			it.EndedAt = &now
		}
		if t := it.Tool; t != nil {
			settle(t.Children, now, bg)
			if !t.Settled() && !bg[t.ID] && !t.IsWorkflow() {
				t.Status = "failed"
				t.EndedAt = &now
			}
		}
	}
}

func (t *Tool) Texts() []string {
	var a []string
	for _, c := range t.Content {
		if c.Type == "content" && c.Content.Type == "text" {
			a = append(a, c.Content.Text)
		}
	}
	return a
}

func decode[T any](b []byte) T { var v T; _ = json.Unmarshal(b, &v); return v }
func (t *Tool) merge(u p.SessionUpdate, meta p.ClaudeCodeMeta, now int64) {
	raw, _ := u.MarshalJSON()
	term := p.ParseTerminalMeta(u.Meta)
	t.Title = value(first(u.Title, &t.Title))
	t.ToolName = value(first(meta.ToolName, p.OptionalString(p.Field(raw, "name")), &t.ToolName))
	t.Kind = value(first(u.Kind, &t.Kind))
	t.Status = value(first(u.Status, &t.Status))
	if term.Exit != nil && value(term.Exit.ExitCode) != 0 {
		t.Status = "failed"
	}
	if len(u.RawInput) > 0 && !p.IsNull(u.RawInput) {
		t.RawInput = u.RawInput
		t.Input = p.ParseToolInput(t.RawInput)
	}
	if u.Content != nil && !p.IsNull(u.Content) {
		t.diff = nil
		t.Content = decode[[]ToolContent](u.Content)
	}
	if v := p.Field(raw, "locations"); v != nil && !p.IsNull(v) {
		_ = json.Unmarshal(v, &t.Locations)
	}
	if out := p.ParseToolOutput(u.RawOutput); out != nil {
		t.Output = out
	} else if printed := first(term.Output, term.OutputDelta); printed != nil {
		t.Output = p.Ptr(value(t.Output) + *printed)
	}
	if meta.ToolResponse != nil {
		t.diff = nil
	}
	t.Response = first(meta.ToolResponse, t.Response)
	if t.Settled() && t.EndedAt == nil {
		t.EndedAt = &now
	}
}

func (s *State) update(u p.SessionUpdate, now int64) {
	kind := u.SessionUpdate
	switch kind {
	case "plan", "plan_update", "plan_removed", "available_commands_update", "config_option_update", "current_mode_update", "prompt_suggestions_update", "usage_update":
		raw, _ := u.MarshalJSON()
		var a struct {
			Entries []PlanEntry
			Plan    struct {
				Type    string
				Entries []PlanEntry
			}
			AvailableCommands []Command
			CurrentModeID     string
			Suggestions       []struct{ Prompt []Block }
		}
		_ = json.Unmarshal(raw, &a)
		switch kind {
		case "plan":
			s.Plan = a.Entries
		case "plan_update":
			if a.Plan.Type == "items" {
				s.Plan = a.Plan.Entries
			}
		case "plan_removed":
			s.Plan = nil
		case "available_commands_update":
			s.Commands = a.AvailableCommands
		case "config_option_update":
			s.ConfigOptions = p.DecodeConfigOptions(p.Field(raw, "configOptions"))
		case "current_mode_update":
			for i, o := range s.ConfigOptions {
				if o.CategoryText() == "mode" && o.Type == "select" {
					s.ConfigOptions[i].CurrentValue = p.TextValue(a.CurrentModeID)
				}
			}
		case "prompt_suggestions_update":
			s.Suggestion = ""
			if len(a.Suggestions) > 0 {
				s.Suggestion = strings.TrimSpace(blocks(a.Suggestions[0].Prompt))
			}
		case "usage_update":
			s.Usage = &Usage{value(u.Used), value(u.Size)}
		}
		return
	}
	meta := p.ParseClaudeCodeMeta(u.Meta)
	list := &s.Items
	if parent := value(meta.ParentToolUseID); parent != "" {
		if t := FindTool(s.Items, parent); t != nil {
			list = &t.Children
		}
	}
	if u.IsToolCall() {
		t := FindTool(s.Items, u.ToolCallID)
		if t == nil {
			t = &Tool{ID: u.ToolCallID, Kind: "other", Status: "pending", StartedAt: now, Timed: !s.Replaying}
			appendItem(list, Item{ID: t.ID, Kind: "tool", Tool: t}, now)
		}
		t.merge(u, meta, now)
		if t.IsWorkflow() {
			s.Workflows[t.ID] = s.Workflows[t.ID].Advance(t, now)
		}
		return
	}
	var last *Item
	if n := len(*list); n > 0 {
		last = &(*list)[n-1]
	}
	b := decode[Block](u.Content)
	text := b.String()
	switch kind {
	case "agent_message_chunk", "agent_thought_chunk", "user_message_chunk":
		k := "assistant"
		id := u.MessageID
		var images []p.PromptImage
		if kind == "agent_thought_chunk" {
			k = "thought"
			id = nil
		}
		if kind == "user_message_chunk" {
			k = "user"
			if b.Type == "image" {
				images = []p.PromptImage{{Data: b.Data, MimeType: b.MimeType}}
			}
		}
		if k != "user" && text == "" {
			return
		}
		if last != nil && last.Kind == k && last.EndedAt == nil && (id == last.MessageID || id != nil && last.MessageID != nil && *id == *last.MessageID) && (k != "user" || id != nil) {
			last.Text += text
			last.Images = append(last.Images, images...)
			return
		}
		if k == "user" {
			text = strings.TrimLeftFunc(text, unicode.IsSpace)
			if text == "" && len(images) == 0 {
				return
			}
		}
		it := Item{ID: s.id(k), Kind: k, Text: text, MessageID: id, Images: images}
		if k == "thought" {
			it.StartedAt = now
			it.Timed = !s.Replaying
		}
		appendItem(list, it, now)
	case "notice", "compaction_update", "compaction_summary_chunk":
		raw, _ := u.MarshalJSON()
		var v struct {
			Severity, Description, CompactionID string
			Summary                             []Block
			Error                               *string
		}
		_ = json.Unmarshal(raw, &v)
		if kind == "notice" {
			appendItem(list, Item{ID: s.id("notice"), Kind: kind, Severity: v.Severity, Title: u.TitleText(), Description: v.Description}, now)
			return
		}
		var mark *Item
		for i := range *list {
			it := &(*list)[i]
			if it.Kind == "compaction" && it.ID == v.CompactionID {
				mark = it
				break
			}
		}
		if mark == nil {
			appendItem(list, Item{ID: v.CompactionID, Kind: "compaction", Status: "in_progress"}, now)
			mark = &(*list)[len(*list)-1]
		}
		if kind == "compaction_summary_chunk" {
			mark.Summary += text
		} else {
			mark.Status = value(u.Status)
			mark.Error = value(first(v.Error, &mark.Error))
			if v.Summary != nil {
				mark.Summary = blocks(v.Summary)
			}
		}
	}
}
