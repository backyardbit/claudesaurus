package agent

import (
	"encoding/json"
	"fmt"
	"strings"

	"github.com/backyardbit/claudesaurus/go/internal/jsfmt"
	"github.com/backyardbit/claudesaurus/go/internal/protocol"
)

// Grok and Cursor each have a method of their own for asking the user questions. The chat shows
// both as the form it shows for ACP's elicitation, and turns the form's answer back into the
// reply each agent expects.

type questionChoice struct {
	value       string
	label       string
	description *string
	preview     *string
}

type questionPrompt struct {
	text     string
	header   *string
	multiple bool
	typed    bool
	choices  []questionChoice
}

const previewKey = "_claude/askUserQuestionOption"

func pickKey(i int) string  { return fmt.Sprintf("question_%d", i) }
func typedKey(i int) string { return fmt.Sprintf("question_%d_custom", i) }

// askForm builds the form for a list of questions: a pick per question, each followed by an
// "Other" box when the agent takes typed answers. The page shows the fields in this order.
func askForm(prompts []questionPrompt, toolCallID, title *string) protocol.Ask {
	single := len(prompts) == 1
	properties := protocol.Object{}
	for i, prompt := range prompts {
		oneOf := []protocol.Object{}
		for _, c := range prompt.choices {
			var meta any
			if c.preview != nil {
				meta = protocol.Object{{Key: previewKey, Value: protocol.Object{{Key: "preview", Value: *c.preview}}}}
			}
			oneOf = append(oneOf, protocol.Object{
				{Key: "const", Value: c.value},
				{Key: "title", Value: c.label},
				{Key: "description", Value: c.description},
				{Key: "_meta", Value: meta},
			})
		}
		var description *string
		if !single {
			description = &prompt.text
		}
		pick := protocol.Object{{Key: "title", Value: prompt.header}, {Key: "description", Value: description}}
		if prompt.multiple {
			pick = append(pick,
				protocol.Member{Key: "type", Value: "array"},
				protocol.Member{Key: "items", Value: protocol.Object{{Key: "anyOf", Value: oneOf}}})
		} else {
			pick = append(pick, protocol.Member{Key: "type", Value: "string"}, protocol.Member{Key: "oneOf", Value: oneOf})
		}
		properties = append(properties, protocol.Member{Key: pickKey(i), Value: pick})
		if prompt.typed {
			hint := "Type your own answer, or add a note to the option you chose above (optional)."
			if prompt.multiple {
				hint = "Type your own answer to add to your selection above (optional)."
			}
			properties = append(properties, protocol.Member{Key: typedKey(i), Value: protocol.Object{
				{Key: "type", Value: "string"},
				{Key: "title", Value: "Other"},
				{Key: "description", Value: hint},
			}})
		}
	}
	message := "Please answer these questions."
	if title != nil {
		message = *title
	} else if single {
		message = prompts[0].text
	}
	form, err := protocol.Marshal(protocol.Object{{Key: "type", Value: "object"}, {Key: "properties", Value: properties}})
	if err != nil {
		panic(err)
	}
	return protocol.Ask{Kind: protocol.AskForm, ToolCallID: toolCallID, Message: message, Form: protocol.QuestionForm(form)}
}

// answerValues reads one field of an accepted form as a list of answers, trimmed, without the
// empty ones.
func answerValues(answer protocol.QuestionAnswer, key string) []string {
	values := []string{}
	for _, value := range answer.Values(key) {
		if trimmed := jsfmt.Trim(value); trimmed != "" {
			values = append(values, trimmed)
		}
	}
	return values
}

// set gives a key of an object a value, where the key already is or else at the end.
func set(object protocol.Object, key string, value any) protocol.Object {
	for i := range object {
		if object[i].Key == key {
			object[i].Value = value
			return object
		}
	}
	return append(object, protocol.Member{Key: key, Value: value})
}

// The readers below take params only when they are exactly as the agents' schemas say.

func strict[T any](raw json.RawMessage, read func([]byte) (T, bool)) (T, error) {
	value, ok := read(raw)
	if !ok {
		return value, fmt.Errorf("a field has the wrong type")
	}
	return value, nil
}

func strictNullish[T any](raw json.RawMessage, read func([]byte) (T, bool)) (*T, error) {
	value, ok := nullish(raw, read)
	if !ok {
		return nil, fmt.Errorf("a field has the wrong type")
	}
	return value, nil
}

// GrokQuestionMethod is the request Grok asks the user questions with.
const GrokQuestionMethod = "_x.ai/ask_user_question"

type GrokOption struct {
	Label       string
	Description *string
	Preview     *string
}

type GrokQuestionItem struct {
	Question    string
	Header      *string
	MultiSelect bool
	Options     []GrokOption
}

// GrokQuestion is the params of Grok's ask_user_question.
type GrokQuestion struct {
	ToolCallID *string
	Questions  []GrokQuestionItem
}

func (q *GrokQuestion) UnmarshalJSON(data []byte) (err error) {
	next := GrokQuestion{Questions: []GrokQuestionItem{}}
	fail := func(e error) {
		if err == nil {
			err = e
		}
	}
	var e error
	next.ToolCallID, e = strictNullish(protocol.Field(data, "toolCallId"), protocol.AsString)
	fail(e)
	questions, e := strict(protocol.Field(data, "questions"), protocol.AsArray)
	fail(e)
	for _, raw := range questions {
		item := GrokQuestionItem{Options: []GrokOption{}}
		item.Question, e = strict(protocol.Field(raw, "question"), protocol.AsString)
		fail(e)
		item.Header, e = strictNullish(protocol.Field(raw, "header"), protocol.AsString)
		fail(e)
		multi, e := strictNullish(protocol.Field(raw, "multiSelect"), protocol.AsBool)
		fail(e)
		item.MultiSelect = multi != nil && *multi
		options, e := strict(protocol.Field(raw, "options"), protocol.AsArray)
		fail(e)
		for _, rawOption := range options {
			var option GrokOption
			option.Label, e = strict(protocol.Field(rawOption, "label"), protocol.AsString)
			fail(e)
			option.Description, e = strictNullish(protocol.Field(rawOption, "description"), protocol.AsString)
			fail(e)
			option.Preview, e = strictNullish(protocol.Field(rawOption, "preview"), protocol.AsString)
			fail(e)
			item.Options = append(item.Options, option)
		}
		next.Questions = append(next.Questions, item)
	}
	if err == nil {
		*q = next
	}
	return err
}

// GrokAsk is Grok's questions as one form, each with an "Other" box for a typed answer.
func GrokAsk(params GrokQuestion) protocol.Ask {
	prompts := []questionPrompt{}
	for _, q := range params.Questions {
		prompt := questionPrompt{text: q.Question, header: q.Header, multiple: q.MultiSelect, typed: true}
		for _, o := range q.Options {
			prompt.choices = append(prompt.choices, questionChoice{value: o.Label, label: o.Label, description: o.Description, preview: o.Preview})
		}
		prompts = append(prompts, prompt)
	}
	return askForm(prompts, params.ToolCallID, nil)
}

// GrokReply is the form's answer as Grok expects it: the answers keyed by question, with what
// was typed beside a pick as a note on it. A form skipped, or accepted with nothing in it, ends
// the interview, and one stopped is cancelled.
func GrokReply(params GrokQuestion, answer protocol.QuestionAnswer) any {
	if answer.Action == protocol.AnswerCancel {
		return protocol.Object{{Key: "outcome", Value: "cancelled"}}
	}
	skipped := protocol.Object{{Key: "outcome", Value: "skip_interview"}}
	if answer.Action != protocol.AnswerAccept {
		return skipped
	}
	answers, annotations := protocol.Object{}, protocol.Object{}
	for i, q := range params.Questions {
		chosen := answerValues(answer, pickKey(i))
		text := strings.Join(answerValues(answer, typedKey(i)), " ")
		switch {
		case q.MultiSelect:
			if text != "" {
				chosen = append(chosen, text)
			}
			if len(chosen) > 0 {
				answers = set(answers, q.Question, strings.Join(chosen, ", "))
			}
		case len(chosen) > 0:
			answers = set(answers, q.Question, chosen[0])
			if text != "" {
				annotations = set(annotations, q.Question, protocol.Object{{Key: "notes", Value: text}})
			}
		case text != "":
			answers = set(answers, q.Question, text)
		}
	}
	if len(answers) == 0 {
		return skipped
	}
	return protocol.Object{{Key: "outcome", Value: "accepted"}, {Key: "answers", Value: answers}, {Key: "annotations", Value: annotations}}
}

// CursorQuestionMethod is the request Cursor asks the user questions with.
const CursorQuestionMethod = "cursor/ask_question"

type CursorOption struct {
	ID    string
	Label string
}

type CursorQuestionItem struct {
	ID            string
	Prompt        string
	AllowMultiple bool
	Options       []CursorOption
}

// CursorQuestion is the params of Cursor's ask_question.
type CursorQuestion struct {
	ToolCallID *string
	Title      *string
	Questions  []CursorQuestionItem
}

func (q *CursorQuestion) UnmarshalJSON(data []byte) (err error) {
	next := CursorQuestion{Questions: []CursorQuestionItem{}}
	fail := func(e error) {
		if err == nil {
			err = e
		}
	}
	var e error
	next.ToolCallID, e = strictNullish(protocol.Field(data, "toolCallId"), protocol.AsString)
	fail(e)
	next.Title, e = strictNullish(protocol.Field(data, "title"), protocol.AsString)
	fail(e)
	questions, e := strict(protocol.Field(data, "questions"), protocol.AsArray)
	fail(e)
	for _, raw := range questions {
		item := CursorQuestionItem{Options: []CursorOption{}}
		item.ID, e = strict(protocol.Field(raw, "id"), protocol.AsString)
		fail(e)
		item.Prompt, e = strict(protocol.Field(raw, "prompt"), protocol.AsString)
		fail(e)
		multiple, e := strictNullish(protocol.Field(raw, "allowMultiple"), protocol.AsBool)
		fail(e)
		item.AllowMultiple = multiple != nil && *multiple
		options, e := strict(protocol.Field(raw, "options"), protocol.AsArray)
		fail(e)
		for _, rawOption := range options {
			var option CursorOption
			option.ID, e = strict(protocol.Field(rawOption, "id"), protocol.AsString)
			fail(e)
			option.Label, e = strict(protocol.Field(rawOption, "label"), protocol.AsString)
			fail(e)
			item.Options = append(item.Options, option)
		}
		next.Questions = append(next.Questions, item)
	}
	if err == nil {
		*q = next
	}
	return err
}

// CursorAsk is Cursor's questions as one form, picked by option id, with no "Other" box.
func CursorAsk(params CursorQuestion) protocol.Ask {
	prompts := []questionPrompt{}
	for _, q := range params.Questions {
		prompt := questionPrompt{text: q.Prompt, multiple: q.AllowMultiple}
		for _, o := range q.Options {
			prompt.choices = append(prompt.choices, questionChoice{value: o.ID, label: o.Label})
		}
		prompts = append(prompts, prompt)
	}
	return askForm(prompts, params.ToolCallID, params.Title)
}

// CursorReply is the form's answer as Cursor expects it: the option ids chosen for each
// question that got an answer.
func CursorReply(params CursorQuestion, answer protocol.QuestionAnswer) any {
	outcome := func(fields protocol.Object) any { return protocol.Object{{Key: "outcome", Value: fields}} }
	if answer.Action == protocol.AnswerCancel {
		return outcome(protocol.Object{{Key: "outcome", Value: "cancelled"}})
	}
	answers := []protocol.Object{}
	if answer.Action == protocol.AnswerAccept {
		for i, q := range params.Questions {
			if selected := answerValues(answer, pickKey(i)); len(selected) > 0 {
				answers = append(answers, protocol.Object{{Key: "questionId", Value: q.ID}, {Key: "selectedOptionIds", Value: selected}})
			}
		}
	}
	if len(answers) == 0 {
		return outcome(protocol.Object{{Key: "outcome", Value: "skipped"}})
	}
	return outcome(protocol.Object{{Key: "outcome", Value: "answered"}, {Key: "answers", Value: answers}})
}
