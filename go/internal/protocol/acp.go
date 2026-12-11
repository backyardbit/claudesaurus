package protocol

import (
	"encoding/json"
	"fmt"
)

// The ACP objects below travel from the agent to the page unchanged. Each keeps the JSON it was
// decoded from and encodes back to exactly that, so fields this code does not know about survive.
// Its exported fields are a read-only view of the parts the main process looks at; changing them
// after decoding does not change what is encoded. A value built in Go (with no JSON behind it)
// encodes from its fields instead.

// SessionUpdate is the update of an ACP session/update notification.
type SessionUpdate struct {
	raw json.RawMessage

	// SessionUpdate names the variant: "agent_message_chunk", "tool_call", "usage_update", …
	SessionUpdate string
	ToolCallID    string
	Title         *string
	Kind          *string
	Status        *string
	// Content is a tool call's list of content, or a chunk's content block.
	Content   json.RawMessage
	RawInput  json.RawMessage
	RawOutput json.RawMessage
	Used      *float64
	Size      *float64
	// Cost is a usage update's cost object.
	Cost      json.RawMessage
	MessageID *string
	Meta      json.RawMessage
}

// ParseSessionUpdate decodes an update from JSON text, for tests and recorded messages.
func ParseSessionUpdate(text string) (SessionUpdate, error) {
	var update SessionUpdate
	err := update.UnmarshalJSON([]byte(text))
	return update, err
}

// MustSessionUpdate is ParseSessionUpdate for text known to be good.
func MustSessionUpdate(text string) SessionUpdate {
	update, err := ParseSessionUpdate(text)
	if err != nil {
		panic(err)
	}
	return update
}

func (u *SessionUpdate) UnmarshalJSON(data []byte) error {
	members, ok := ObjectMembers(data)
	if !ok {
		return fmt.Errorf("protocol: a session update is an object")
	}
	next := SessionUpdate{raw: clone(data)}
	for _, member := range members {
		switch member.Key {
		case "sessionUpdate":
			kind, ok := AsString(member.Value)
			if !ok {
				return fmt.Errorf("protocol: a session update names its kind")
			}
			next.SessionUpdate = kind
		case "toolCallId":
			next.ToolCallID, _ = AsString(member.Value)
		case "title":
			next.Title = OptionalString(member.Value)
		case "kind":
			next.Kind = OptionalString(member.Value)
		case "status":
			next.Status = OptionalString(member.Value)
		case "content":
			next.Content = present(member.Value)
		case "rawInput":
			next.RawInput = member.Value
		case "rawOutput":
			next.RawOutput = member.Value
		case "used":
			next.Used = OptionalNumber(member.Value)
		case "size":
			next.Size = OptionalNumber(member.Value)
		case "cost":
			next.Cost = present(member.Value)
		case "messageId":
			next.MessageID = OptionalString(member.Value)
		case "_meta":
			next.Meta = present(member.Value)
		}
	}
	if next.SessionUpdate == "" {
		return fmt.Errorf("protocol: a session update names its kind")
	}
	*u = next
	return nil
}

func (u SessionUpdate) MarshalJSON() ([]byte, error) {
	if u.raw != nil {
		return u.raw, nil
	}
	fields := Object{{"sessionUpdate", u.SessionUpdate}}
	add := func(key string, value any, has bool) {
		if has {
			fields = append(fields, Member{key, value})
		}
	}
	add("toolCallId", u.ToolCallID, u.ToolCallID != "")
	add("title", u.Title, u.Title != nil)
	add("kind", u.Kind, u.Kind != nil)
	add("status", u.Status, u.Status != nil)
	add("content", u.Content, u.Content != nil)
	add("rawInput", u.RawInput, u.RawInput != nil)
	add("rawOutput", u.RawOutput, u.RawOutput != nil)
	add("used", u.Used, u.Used != nil)
	add("size", u.Size, u.Size != nil)
	add("cost", u.Cost, u.Cost != nil)
	add("messageId", u.MessageID, u.MessageID != nil)
	add("_meta", u.Meta, u.Meta != nil)
	return Marshal(fields)
}

// IsToolCall reports whether the update starts or changes a tool call.
func (u SessionUpdate) IsToolCall() bool {
	return u.SessionUpdate == "tool_call" || u.SessionUpdate == "tool_call_update"
}

// TitleText is the update's title, or "" when it has none.
func (u SessionUpdate) TitleText() string {
	if u.Title == nil {
		return ""
	}
	return *u.Title
}

// ContentTexts lists the text of a tool call's content entries, leaving out diffs, terminals
// and content that is not text.
func (u SessionUpdate) ContentTexts() []string {
	texts := []string{}
	items, _ := AsArray(u.Content)
	for _, item := range items {
		if kind, _ := AsString(Field(item, "type")); kind != "content" {
			continue
		}
		block := Field(item, "content")
		if kind, _ := AsString(Field(block, "type")); kind != "text" {
			continue
		}
		if text, ok := AsString(Field(block, "text")); ok {
			texts = append(texts, text)
		}
	}
	return texts
}

// ChunkText is the text of a message or thought chunk, and false when its content is not text.
func (u SessionUpdate) ChunkText() (string, bool) {
	if kind, _ := AsString(Field(u.Content, "type")); kind != "text" {
		return "", false
	}
	return AsString(Field(u.Content, "text"))
}

// CostAmount is a usage update's cost, and false when it reports none.
func (u SessionUpdate) CostAmount() (float64, bool) {
	return AsNumber(Field(u.Cost, "amount"))
}

// ToolCallUpdate is the tool call of a permission request.
type ToolCallUpdate struct {
	raw json.RawMessage

	ToolCallID string
	Title      *string
	Meta       json.RawMessage
}

func (t *ToolCallUpdate) UnmarshalJSON(data []byte) error {
	if !IsObject(data) {
		return fmt.Errorf("protocol: a tool call is an object")
	}
	id, ok := AsString(Field(data, "toolCallId"))
	if !ok {
		return fmt.Errorf("protocol: a tool call has an id")
	}
	*t = ToolCallUpdate{
		raw:        clone(data),
		ToolCallID: id,
		Title:      OptionalString(Field(data, "title")),
		Meta:       present(Field(data, "_meta")),
	}
	return nil
}

func (t ToolCallUpdate) MarshalJSON() ([]byte, error) {
	if t.raw != nil {
		return t.raw, nil
	}
	fields := Object{{"toolCallId", t.ToolCallID}}
	if t.Title != nil {
		fields = append(fields, Member{"title", t.Title})
	}
	if t.Meta != nil {
		fields = append(fields, Member{"_meta", t.Meta})
	}
	return Marshal(fields)
}

// PermissionOption is one answer a permission request offers.
type PermissionOption struct {
	raw json.RawMessage

	OptionID string
	Name     string
	// Kind is "allow_once", "allow_always", "reject_once" or "reject_always".
	Kind string
}

func (p *PermissionOption) UnmarshalJSON(data []byte) error {
	var fields struct {
		OptionID *string `json:"optionId"`
		Name     *string `json:"name"`
		Kind     *string `json:"kind"`
	}
	if err := json.Unmarshal(data, &fields); err != nil {
		return err
	}
	if fields.OptionID == nil || fields.Name == nil || fields.Kind == nil {
		return fmt.Errorf("protocol: a permission option has an id, a name and a kind")
	}
	*p = PermissionOption{raw: clone(data), OptionID: *fields.OptionID, Name: *fields.Name, Kind: *fields.Kind}
	return nil
}

func (p PermissionOption) MarshalJSON() ([]byte, error) {
	if p.raw != nil {
		return p.raw, nil
	}
	return Marshal(Object{{"optionId", p.OptionID}, {"name", p.Name}, {"kind", p.Kind}})
}

// ConfigChoice is one value a select option can take.
type ConfigChoice struct {
	Value       string
	Name        string
	Description *string
	Meta        json.RawMessage
}

func (c ConfigChoice) MarshalJSON() ([]byte, error) {
	fields := Object{{"value", c.Value}, {"name", c.Name}}
	if c.Description != nil {
		fields = append(fields, Member{"description", c.Description})
	}
	if c.Meta != nil {
		fields = append(fields, Member{"_meta", c.Meta})
	}
	return Marshal(fields)
}

func (c *ConfigChoice) UnmarshalJSON(data []byte) error {
	var fields struct {
		Value       *string         `json:"value"`
		Name        *string         `json:"name"`
		Description json.RawMessage `json:"description"`
		Meta        json.RawMessage `json:"_meta"`
	}
	if err := json.Unmarshal(data, &fields); err != nil {
		return err
	}
	if fields.Value == nil || fields.Name == nil {
		return fmt.Errorf("protocol: a config choice has a value and a name")
	}
	*c = ConfigChoice{
		Value:       *fields.Value,
		Name:        *fields.Name,
		Description: OptionalString(fields.Description),
		Meta:        present(fields.Meta),
	}
	return nil
}

// ConfigEntry is one entry of a select option's list: a choice, or a named group of choices.
type ConfigEntry struct {
	ConfigChoice
	// IsGroup is set for a group, whose Group is its id, whose Name is its heading and whose
	// Options are its choices.
	IsGroup bool
	Group   string
	Options []ConfigChoice
}

func (e ConfigEntry) MarshalJSON() ([]byte, error) {
	if !e.IsGroup {
		return e.ConfigChoice.MarshalJSON()
	}
	options := e.Options
	if options == nil {
		options = []ConfigChoice{}
	}
	fields := Object{{"group", e.Group}, {"name", e.Name}, {"options", options}}
	if e.Meta != nil {
		fields = append(fields, Member{"_meta", e.Meta})
	}
	return Marshal(fields)
}

func (e *ConfigEntry) UnmarshalJSON(data []byte) error {
	options := Field(data, "options")
	if options == nil {
		*e = ConfigEntry{}
		return e.ConfigChoice.UnmarshalJSON(data)
	}
	name, ok := AsString(Field(data, "name"))
	if !ok {
		return fmt.Errorf("protocol: a config group has a name")
	}
	group, _ := AsString(Field(data, "group"))
	next := ConfigEntry{IsGroup: true, Group: group, Options: []ConfigChoice{}}
	next.Name = name
	next.Meta = present(Field(data, "_meta"))
	items, _ := AsArray(options)
	for _, item := range items {
		var choice ConfigChoice
		if choice.UnmarshalJSON(item) == nil {
			next.Options = append(next.Options, choice)
		}
	}
	*e = next
	return nil
}

const (
	ConfigSelect  = "select"
	ConfigBoolean = "boolean"
)

// SessionConfigOption is a setting of a session: its model, mode, effort and the like.
type SessionConfigOption struct {
	raw json.RawMessage

	ID          string
	Name        string
	Description *string
	// Category is "mode", "model", "thought_level" or one of the agent's own, when it has one.
	Category *string
	// Type is ConfigSelect or ConfigBoolean.
	Type         string
	CurrentValue ConfigValue
	// Options are a select option's entries.
	Options []ConfigEntry
	Meta    json.RawMessage
}

func (o *SessionConfigOption) UnmarshalJSON(data []byte) error {
	var fields struct {
		ID           *string         `json:"id"`
		Name         *string         `json:"name"`
		Description  json.RawMessage `json:"description"`
		Category     json.RawMessage `json:"category"`
		Type         string          `json:"type"`
		CurrentValue ConfigValue     `json:"currentValue"`
		Options      json.RawMessage `json:"options"`
		Meta         json.RawMessage `json:"_meta"`
	}
	if err := json.Unmarshal(data, &fields); err != nil {
		return err
	}
	if fields.ID == nil || fields.Name == nil {
		return fmt.Errorf("protocol: a config option has an id and a name")
	}
	next := SessionConfigOption{
		raw:          clone(data),
		ID:           *fields.ID,
		Name:         *fields.Name,
		Description:  OptionalString(fields.Description),
		Category:     OptionalString(fields.Category),
		Type:         fields.Type,
		CurrentValue: fields.CurrentValue,
		Meta:         present(fields.Meta),
	}
	switch fields.Type {
	case ConfigSelect:
		if next.CurrentValue.IsBool {
			return fmt.Errorf("protocol: a select option's value is a string")
		}
		items, ok := AsArray(fields.Options)
		if !ok {
			return fmt.Errorf("protocol: a select option lists its choices")
		}
		next.Options = make([]ConfigEntry, 0, len(items))
		for _, item := range items {
			var entry ConfigEntry
			if err := entry.UnmarshalJSON(item); err != nil {
				return err
			}
			next.Options = append(next.Options, entry)
		}
	case ConfigBoolean:
		if !next.CurrentValue.IsBool {
			return fmt.Errorf("protocol: a boolean option's value is a boolean")
		}
	default:
		return fmt.Errorf("protocol: a config option of unknown type %q", fields.Type)
	}
	*o = next
	return nil
}

func (o SessionConfigOption) MarshalJSON() ([]byte, error) {
	if o.raw != nil {
		return o.raw, nil
	}
	fields := Object{{"id", o.ID}, {"name", o.Name}}
	if o.Description != nil {
		fields = append(fields, Member{"description", o.Description})
	}
	if o.Category != nil {
		fields = append(fields, Member{"category", o.Category})
	}
	fields = append(fields, Member{"type", o.Type}, Member{"currentValue", o.CurrentValue})
	if o.Type == ConfigSelect {
		options := o.Options
		if options == nil {
			options = []ConfigEntry{}
		}
		fields = append(fields, Member{"options", options})
	}
	if o.Meta != nil {
		fields = append(fields, Member{"_meta", o.Meta})
	}
	return Marshal(fields)
}

// Choices lists every value a select option can take, groups flattened. A boolean option has
// none.
func (o SessionConfigOption) Choices() []ConfigChoice {
	choices := []ConfigChoice{}
	if o.Type != ConfigSelect {
		return choices
	}
	for _, entry := range o.Options {
		if entry.IsGroup {
			choices = append(choices, entry.Options...)
		} else {
			choices = append(choices, entry.ConfigChoice)
		}
	}
	return choices
}

// CategoryText is the option's category, or "" when it has none.
func (o SessionConfigOption) CategoryText() string {
	if o.Category == nil {
		return ""
	}
	return *o.Category
}

// present keeps a value that is there and not null.
func present(data json.RawMessage) json.RawMessage {
	if IsNull(data) {
		return nil
	}
	return data
}
