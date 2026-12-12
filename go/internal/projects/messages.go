// Package projects is the main process's side of the Claude Projects view: the port of
// src/main/projects. It reads the user's Claude Code Projects (claude.ai/code) from Claude's
// servers with Claude Code's own sign-in, through an API that is not documented, and gives the
// page what src/shared/projects.ts describes.
//
// What the servers send is read leniently, as the TypeScript's zod schemas read it: a field of
// the wrong kind counts as missing, and an entry of a list that cannot be read is left out.
package projects

import (
	"encoding/json"
	"math"
	"strings"

	"github.com/backyardbit/claudesaurus/go/internal/jsfmt"
	"github.com/backyardbit/claudesaurus/go/internal/protocol"
)

// src/main/projects/messages.ts: a message of a project, and the notices among them.

type object = jsfmt.Object

func asObject(raw json.RawMessage) (object, bool) {
	if len(raw) == 0 {
		return nil, false
	}
	return jsfmt.AsObject(raw)
}

// textOf reads a field as text: a string that is not empty, and nil for anything else.
func textOf(raw json.RawMessage) *string {
	if value, ok := jsfmt.AsString(raw); ok && value != "" {
		return &value
	}
	return nil
}

// stringOf reads a field that must be a string.
func stringOf(raw json.RawMessage) (string, bool) {
	if len(raw) == 0 {
		return "", false
	}
	return jsfmt.AsString(raw)
}

// printed is JavaScript's String(value) for a JSON value.
func printed(raw json.RawMessage) string {
	if text, ok := jsfmt.AsString(raw); ok {
		return text
	}
	if items, ok := jsfmt.AsArray(raw); ok {
		parts := make([]string, len(items))
		for i, item := range items {
			if !jsfmt.IsNull(item) {
				parts[i] = printed(item)
			}
		}
		return strings.Join(parts, ",")
	}
	if number, ok := jsfmt.AsNumber(raw); ok {
		return jsfmt.Number(number)
	}
	if flag, ok := jsfmt.AsBool(raw); ok {
		if flag {
			return "true"
		}
		return "false"
	}
	if jsfmt.IsNull(raw) {
		return "null"
	}
	return "[object Object]"
}

// coerced is JavaScript's Number(value) for a JSON value, and false for what it makes NaN or
// infinite of.
func coerced(raw json.RawMessage) (float64, bool) {
	number := math.NaN()
	switch {
	case len(raw) == 0:
	case jsfmt.IsNull(raw):
		number = 0
	default:
		if value, ok := jsfmt.AsNumber(raw); ok {
			number = value
		} else if flag, ok := jsfmt.AsBool(raw); ok {
			if flag {
				number = 1
			} else {
				number = 0
			}
		} else if _, isObject := jsfmt.AsObject(raw); !isObject {
			number = jsfmt.ParseNumber(printed(raw))
		}
	}
	return number, !math.IsNaN(number) && !math.IsInf(number, 0)
}

// countOf reads a field as a number, as z.coerce.number() does, and nil for a field that is
// missing, null or no number.
func countOf(raw json.RawMessage) *float64 {
	if len(raw) == 0 || jsfmt.IsNull(raw) {
		return nil
	}
	if number, ok := coerced(raw); ok {
		return &number
	}
	return nil
}

// flagOf reads a field as true or false: only true is true.
func flagOf(raw json.RawMessage) bool {
	flag, ok := jsfmt.AsBool(raw)
	return ok && flag
}

// listOf reads a field as a list, leaving out the entries that are null or that item cannot
// read. Anything but a list is an empty one.
func listOf[T any](raw json.RawMessage, item func(json.RawMessage) (T, bool)) []T {
	list := []T{}
	entries, _ := jsfmt.AsArray(raw)
	for _, entry := range entries {
		if jsfmt.IsNull(entry) {
			continue
		}
		if read, ok := item(entry); ok {
			list = append(list, read)
		}
	}
	return list
}

func anyString(raw json.RawMessage) (string, bool) { return stringOf(raw) }

// ThreadStatus is where a thread stands.
type ThreadStatus string

var threadStatuses = map[string]bool{
	"needs_input": true, "failed": true, "working": true, "idle": true, "resolved": true, "archived": true,
}

// Session is a session bound to a thread.
type Session struct {
	ID             string   `json:"id"`
	Title          *string  `json:"title"`
	Bucket         *string  `json:"bucket"`
	CurrentStep    *string  `json:"currentStep"`
	StepsCompleted *float64 `json:"stepsCompleted"`
	StepsTotal     *float64 `json:"stepsTotal"`
}

func sessionOf(raw json.RawMessage) (Session, bool) {
	fields, isObject := asObject(raw)
	id, ok := stringOf(fields["id"])
	if !isObject || !ok {
		return Session{}, false
	}
	return Session{
		ID: id, Title: textOf(fields["title"]), Bucket: textOf(fields["status_bucket"]),
		CurrentStep: textOf(fields["current_step"]), StepsCompleted: countOf(fields["steps_completed"]),
		StepsTotal: countOf(fields["steps_total"]),
	}, true
}

// File is a file a thread produced.
type File struct {
	ID        string   `json:"id"`
	Filename  string   `json:"filename"`
	Path      *string  `json:"path"`
	SizeBytes *float64 `json:"sizeBytes"`
}

func fileOf(raw json.RawMessage) (File, bool) {
	fields, isObject := asObject(raw)
	id, okID := stringOf(fields["id"])
	filename, okName := stringOf(fields["filename"])
	if !isObject || !okID || !okName {
		return File{}, false
	}
	return File{ID: id, Filename: filename, Path: textOf(fields["path"]), SizeBytes: countOf(fields["size_bytes"])}, true
}

// Attachment is a file attached to a message.
type Attachment struct {
	ID       string  `json:"id"`
	Filename string  `json:"filename"`
	MimeType *string `json:"mimeType"`
}

func attachmentOf(raw json.RawMessage) (Attachment, bool) {
	fields, isObject := asObject(raw)
	filename, ok := stringOf(fields["filename"])
	id := textOf(fields["file_id"])
	if id == nil {
		id = textOf(fields["id"])
	}
	if !isObject || !ok || id == nil {
		return Attachment{}, false
	}
	return Attachment{ID: *id, Filename: filename, MimeType: textOf(fields["mime_type"])}, true
}

// Reaction is an emoji people answered a message with.
type Reaction struct {
	Emoji string  `json:"emoji"`
	Count float64 `json:"count"`
	Mine  bool    `json:"mine"`
}

func reactionOf(raw json.RawMessage) (Reaction, bool) {
	fields, isObject := asObject(raw)
	emoji := textOf(fields["glyph"])
	if emoji == nil {
		emoji = textOf(fields["emoji"])
	}
	if !isObject || emoji == nil {
		return Reaction{}, false
	}
	reaction := Reaction{Emoji: *emoji, Mine: flagOf(fields["viewer_reacted"])}
	if count := countOf(fields["count"]); count != nil {
		reaction.Count = *count
	}
	return reaction, true
}

// rich reads the text of a card, which is a string, a link (written as Markdown) or a time
// (written as it came). It is nil for anything else, and for what comes out empty.
func rich(raw json.RawMessage) *string {
	if text, ok := jsfmt.AsString(raw); ok {
		if text == "" {
			return nil
		}
		return &text
	}
	fields, isObject := asObject(raw)
	if !isObject {
		return nil
	}
	switch kind, _ := stringOf(fields["type"]); kind {
	case "link":
		text, okText := stringOf(fields["text"])
		url, okURL := stringOf(fields["url"])
		if okText && okURL {
			link := "[" + text + "](" + url + ")"
			return &link
		}
	case "time":
		if at, ok := stringOf(fields["at"]); ok && at != "" {
			return &at
		}
	}
	return nil
}

func richLine(raw json.RawMessage) string {
	if text := rich(raw); text != nil {
		return *text
	}
	return ""
}

func nullable(text *string) any {
	if text == nil {
		return nil
	}
	return *text
}

func number(value *float64) any {
	if value == nil {
		return nil
	}
	return *value
}

type member = protocol.Member

// button reads a card's button, as the page gets it.
func button(raw json.RawMessage) (protocol.Object, bool) {
	fields, isObject := asObject(raw)
	kind, _ := stringOf(fields["type"])
	id, _ := stringOf(fields["id"])
	if !isObject || kind != "button" || id == "" {
		return nil, false
	}
	label := richLine(fields["label"])
	if label == "" {
		label = id
	}
	style, _ := stringOf(fields["style"])
	if style != "primary" && style != "danger" && style != "default" {
		style = "default"
	}
	return protocol.Object{{Key: "id", Value: id}, {Key: "label", Value: label}, {Key: "style", Value: style}}, true
}

func cell(raw json.RawMessage) (protocol.Object, bool) {
	fields, isObject := asObject(raw)
	if !isObject {
		return nil, false
	}
	return protocol.Object{
		{Key: "label", Value: nullable(rich(fields["label"]))},
		{Key: "value", Value: richLine(fields["value"])},
		{Key: "tone", Value: nullable(textOf(fields["tone"]))},
	}, true
}

func line(raw json.RawMessage) (string, bool) { return richLine(raw), true }

func row(raw json.RawMessage) ([]string, bool) { return listOf(raw, line), true }

// cardBlocks is what the page draws of one block of a card: nothing for a kind it does not
// know, and an accessory of a header or a section as a block of its own after it.
func cardBlocks(raw json.RawMessage) ([]protocol.Object, bool) {
	fields, isObject := asObject(raw)
	kind, ok := stringOf(fields["type"])
	if !isObject || !ok {
		return nil, false
	}
	text, label := richLine(fields["text"]), rich(fields["label"])
	var after []protocol.Object
	if pressed, isButton := button(fields["accessory"]); isButton {
		after = append(after, protocol.Object{{Key: "type", Value: "actions"}, {Key: "buttons", Value: []protocol.Object{pressed}}})
	} else if badge, isBadge := asObject(fields["accessory"]); isBadge {
		if kind, _ := stringOf(badge["type"]); kind == "badge" {
			if said := richLine(badge["text"]); said != "" {
				after = append(after, protocol.Object{{Key: "type", Value: "context"}, {Key: "text", Value: said}})
			}
		}
	}
	one := func(block protocol.Object) []protocol.Object { return []protocol.Object{block} }
	switch kind {
	case "header":
		if text == "" {
			return after, true
		}
		return append(one(protocol.Object{{Key: "type", Value: "header"}, {Key: "text", Value: text}}), after...), true
	case "section":
		if text == "" && label == nil {
			return after, true
		}
		return append(one(protocol.Object{{Key: "type", Value: "section"}, {Key: "text", Value: text}, {Key: "label", Value: nullable(label)}}), after...), true
	case "context":
		if text != "" {
			return one(protocol.Object{{Key: "type", Value: "context"}, {Key: "text", Value: text}}), true
		}
	case "fields", "columns":
		if cells := listOf(fields[kind], cell); len(cells) > 0 {
			return one(protocol.Object{{Key: "type", Value: "fields"}, {Key: "fields", Value: cells}}), true
		}
	case "table":
		headers, rows := listOf(fields["headers"], line), listOf(fields["rows"], row)
		if len(headers) > 0 || len(rows) > 0 {
			return one(protocol.Object{{Key: "type", Value: "table"}, {Key: "headers", Value: headers}, {Key: "rows", Value: rows}}), true
		}
	case "progress":
		value, max := countOf(fields["value"]), countOf(fields["max"])
		if value != nil && max != nil {
			return one(protocol.Object{{Key: "type", Value: "progress"}, {Key: "value", Value: *value}, {Key: "max", Value: *max}, {Key: "label", Value: nullable(label)}}), true
		}
	case "divider":
		return one(protocol.Object{{Key: "type", Value: "divider"}}), true
	case "actions":
		if buttons := listOf(fields["elements"], button); len(buttons) > 0 {
			return one(protocol.Object{{Key: "type", Value: "actions"}, {Key: "buttons", Value: buttons}}), true
		}
	}
	return nil, true
}

type option struct {
	label       string
	consequence *string
}

type decision struct {
	question    string
	options     []option
	recommended *float64
	reason      *string
}

func (d decision) json() protocol.Object {
	options := make([]protocol.Object, len(d.options))
	for i, choice := range d.options {
		options[i] = protocol.Object{{Key: "label", Value: choice.label}, {Key: "consequence", Value: nullable(choice.consequence)}}
	}
	return protocol.Object{
		{Key: "question", Value: d.question},
		{Key: "options", Value: options},
		{Key: "recommended", Value: number(d.recommended)},
		{Key: "reason", Value: nullable(d.reason)},
	}
}

const maxSafeInteger = 1<<53 - 1

// decisionOf reads a question put to the user. Unlike the lists around it, its options are
// read strictly: one that cannot be read makes the whole question unreadable.
func decisionOf(raw json.RawMessage) *decision {
	fields, isObject := asObject(raw)
	question, _ := stringOf(fields["question"])
	entries, isList := jsfmt.AsArray(fields["options"])
	if !isObject || question == "" || !isList || len(entries) == 0 {
		return nil
	}
	read := decision{question: question, reason: textOf(fields["reason"])}
	for _, entry := range entries {
		choice, isChoice := asObject(entry)
		label, ok := stringOf(choice["label"])
		if !isChoice || !ok {
			return nil
		}
		read.options = append(read.options, option{label: label, consequence: textOf(choice["consequence"])})
	}
	if recommended, ok := jsfmt.AsNumber(fields["recommended"]); ok && len(fields["recommended"]) > 0 &&
		recommended == math.Trunc(recommended) && math.Abs(recommended) <= maxSafeInteger {
		read.recommended = &recommended
	}
	return &read
}

// noticeState is what a message says became of the question or the card its notice shows.
type noticeState struct {
	decision object
	card     object
}

func stateOf(raw json.RawMessage) object {
	fields, isObject := asObject(raw)
	if !isObject {
		return nil
	}
	return fields
}

var hiddenTools = map[string]bool{"decide": true, "resolve_project_proposal": true, "resolve_project_setup": true}

var hiddenKinds = map[string]bool{
	"attached_outputs_updated": true, "recap": true, "thread_progress": true, "browser_window": true, "queued": true,
}

var stepMarks = map[rune]string{
	'✓': "done", '✔': "done", '✅': "done", '✱': "active", '○': "pending", '◯': "pending", '•': "pending",
}

func statusOf(body string) protocol.Object {
	title, rest, _ := strings.Cut(body, "\n")
	steps := []protocol.Object{}
	if rest != "" || strings.Contains(body, "\n") {
		for _, each := range strings.Split(rest, "\n") {
			trimmed := jsfmt.Trim(each)
			if trimmed == "" {
				continue
			}
			mark := []rune(trimmed)[0]
			state, marked := stepMarks[mark]
			if !marked {
				steps = append(steps, protocol.Object{{Key: "state", Value: "pending"}, {Key: "text", Value: trimmed}})
				continue
			}
			// The mark may come with a variation selector that makes it an emoji.
			text := strings.TrimPrefix(trimmed[len(string(mark)):], "️")
			steps = append(steps, protocol.Object{{Key: "state", Value: state}, {Key: "text", Value: jsfmt.Trim(text)}})
		}
	}
	return protocol.Object{{Key: "kind", Value: "status"}, {Key: "title", Value: jsfmt.Trim(title)}, {Key: "steps", Value: steps}}
}

func outcomeOf(state object, options []option) any {
	if state == nil {
		return nil
	}
	kind := textOf(state["type"])
	switch {
	case kind != nil && *kind == "open":
		return nil
	case kind != nil && *kind == "closed":
		if reason := textOf(state["reason"]); reason != nil {
			return *reason
		}
		return "closed"
	case kind != nil && *kind == "chosen":
		if index := countOf(state["option_index"]); index != nil && *index == math.Trunc(*index) && *index >= 0 && int(*index) < len(options) {
			return options[int(*index)].label
		}
		return "answered"
	}
	return "closed"
}

// NoticeOf reads the body of a message the servers wrote themselves, which is JSON, as what the
// page shows for it. A body that is not such JSON is shown as text.
func NoticeOf(body string, decisionState, cardState json.RawMessage) protocol.Object {
	return noticeOf(body, noticeState{decision: stateOf(decisionState), card: stateOf(cardState)})
}

func noticeOf(body string, state noticeState) protocol.Object {
	fields, isObject := object(nil), false
	if json.Valid([]byte(body)) {
		fields, isObject = asObject(json.RawMessage(body))
	}
	kind, hasKind := stringOf(fields["kind"])
	if !isObject || !hasKind {
		return protocol.Object{{Key: "kind", Value: "text"}, {Key: "text", Value: body}}
	}
	text := richLine(fields["text"])
	plain := protocol.Object{{Key: "kind", Value: "hidden"}}
	if text != "" {
		plain = protocol.Object{{Key: "kind", Value: "text"}, {Key: "text", Value: text}}
	}
	tool, thread := textOf(fields["tool"]), textOf(fields["thread_root_id"])
	switch kind {
	case "status":
		return statusOf(text)
	case "activity":
		if tool != nil && hiddenTools[*tool] {
			return protocol.Object{{Key: "kind", Value: "hidden"}}
		}
		if tool != nil && *tool == "ask_decision" {
			asked := decisionOf(fields["decision"])
			if asked == nil {
				return plain
			}
			return protocol.Object{
				{Key: "kind", Value: "decision"},
				{Key: "decision", Value: asked.json()},
				{Key: "outcome", Value: outcomeOf(state.decision, asked.options)},
			}
		}
		pointed := textOf(fields["link_thread_id"])
		if pointed == nil {
			pointed = thread
		}
		return protocol.Object{
			{Key: "kind", Value: "activity"},
			{Key: "tool", Value: nullable(tool)},
			{Key: "text", Value: text},
			{Key: "detail", Value: nullable(textOf(fields["content"]))},
			{Key: "threadId", Value: nullable(pointed)},
		}
	case "message_routed":
		return protocol.Object{
			{Key: "kind", Value: "routed"},
			{Key: "threadId", Value: nullable(thread)},
			{Key: "messageIds", Value: listOf(fields["message_ids"], anyString)},
		}
	case "thread_started":
		if flagOf(fields["retracted"]) {
			return protocol.Object{{Key: "kind", Value: "hidden"}}
		}
		return protocol.Object{{Key: "kind", Value: "thread-started"}, {Key: "threadId", Value: nullable(thread)}}
	case "widget":
		usable := []protocol.Object{}
		if family := textOf(fields["family"]); family != nil && *family == "blocks" {
			if input, hasInput := asObject(fields["input"]); hasInput {
				for _, blocks := range listOf(input["blocks"], cardBlocks) {
					usable = append(usable, blocks...)
				}
			}
		}
		if len(usable) == 0 {
			return plain
		}
		open := true
		if isOpen, known := jsfmt.AsBool(state.card["open"]); known && !isOpen {
			open = false
		}
		return protocol.Object{
			{Key: "kind", Value: "card"},
			{Key: "text", Value: text},
			{Key: "blocks", Value: usable},
			{Key: "open", Value: open},
			{Key: "decisionThreadId", Value: nullable(textOf(state.card["answers_decision_thread_root_id"]))},
		}
	case "error":
		return protocol.Object{{Key: "kind", Value: "error"}, {Key: "text", Value: text}}
	}
	if hiddenKinds[kind] {
		return protocol.Object{{Key: "kind", Value: "hidden"}}
	}
	return plain
}

// Message is a message of a project: one a person or a session wrote, or a notice.
type Message struct {
	ID              string  `json:"id"`
	ThreadID        string  `json:"threadId"`
	ClientMessageID *string `json:"clientMessageId"`
	AuthorAccountID *string `json:"authorAccountId"`
	SessionID       *string `json:"sessionId"`
	Body            string  `json:"body"`
	// Notice is what to show for a message the servers wrote themselves, and nil for any other.
	Notice       protocol.Object `json:"notice"`
	CreatedAt    string          `json:"createdAt"`
	EditedAt     *string         `json:"editedAt"`
	InTimeline   bool            `json:"inTimeline"`
	InReplyToID  *string         `json:"inReplyToId"`
	IsThread     bool            `json:"isThread"`
	DisplayName  *string         `json:"displayName"`
	Preview      *string         `json:"preview"`
	ReplyCount   float64         `json:"replyCount"`
	LastReplyAt  *string         `json:"lastReplyAt"`
	ThreadStatus *ThreadStatus   `json:"threadStatus"`
	ResolvedAt   *string         `json:"resolvedAt"`
	RemindAt     *string         `json:"remindAt"`
	StartFailed  bool            `json:"startFailed"`
	HasUnread    bool            `json:"hasUnread"`
	Sessions     []Session       `json:"sessions"`
	Files        []File          `json:"files"`
	Attachments  []Attachment    `json:"attachments"`
	Reactions    []Reaction      `json:"reactions"`
}

// MarshalJSON writes a message without a notice with "notice": null.
func (m Message) MarshalJSON() ([]byte, error) {
	type plain Message
	if m.Notice != nil {
		return protocol.Marshal(plain(m))
	}
	type bare struct {
		plain
		Notice any `json:"notice"`
	}
	return protocol.Marshal(bare{plain: plain(m)})
}

// MessageOf reads a message as the servers send it, and reports false for what is not one: it
// has no id or no time.
func MessageOf(raw json.RawMessage) (Message, bool) {
	fields, isObject := asObject(raw)
	id, okID := stringOf(fields["id"])
	created, okCreated := stringOf(fields["created_at"])
	if !isObject || !okID || !okCreated {
		return Message{}, false
	}
	body, _ := stringOf(fields["body"])
	isNotice, isThread := flagOf(fields["server_notice"]), flagOf(fields["has_thread"])
	inTimeline, _ := jsfmt.AsBool(fields["in_timeline"])
	message := Message{
		ID: id, ThreadID: id,
		ClientMessageID: textOf(fields["client_message_id"]),
		AuthorAccountID: textOf(fields["author_account_id"]),
		SessionID:       textOf(fields["author_session_id"]),
		Body:            body,
		CreatedAt:       created,
		EditedAt:        textOf(fields["edited_at"]),
		InTimeline:      inTimeline,
		InReplyToID:     textOf(fields["in_reply_to_message_id"]),
		IsThread:        isThread,
		DisplayName:     textOf(fields["display_name"]),
		Preview:         textOf(fields["thread_preview"]),
		LastReplyAt:     textOf(fields["last_reply_at"]),
		ResolvedAt:      textOf(fields["resolved_at"]),
		RemindAt:        textOf(fields["remind_at"]),
		StartFailed:     textOf(fields["start_failure_code"]) != nil,
		HasUnread:       flagOf(fields["has_unread"]),
		Sessions:        listOf(fields["bound_sessions"], sessionOf),
		Files:           listOf(fields["attached_outputs"], fileOf),
		Attachments:     listOf(fields["attachments"], attachmentOf),
		Reactions:       listOf(fields["reactions"], reactionOf),
	}
	if root := textOf(fields["thread_root_id"]); root != nil {
		message.ThreadID = *root
	}
	if isNotice {
		message.Body = ""
		message.Notice = noticeOf(body, noticeState{decision: stateOf(fields["decision_state"]), card: stateOf(fields["card_state"])})
	}
	if count := countOf(fields["reply_count"]); count != nil {
		message.ReplyCount = *count
	}
	if status, ok := stringOf(fields["thread_status"]); ok && isThread && threadStatuses[status] {
		message.ThreadStatus = (*ThreadStatus)(&status)
	}
	return message, true
}
