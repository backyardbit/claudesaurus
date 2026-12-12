package state

import (
	"cmp"
	"encoding/json"
	"math"
	"slices"
	"strings"

	"github.com/backyardbit/claudesaurus/go/internal/jsfmt"
	p "github.com/backyardbit/claudesaurus/go/internal/protocol"
)

type PermissionView struct {
	p.MainPermissionRequest
	Title, Proposal, FeedbackHint, Feedback, RejectID string
	Primary                                           []bool
}

func ProposalText(r p.MainPermissionRequest) string {
	raw, _ := r.ToolCall.MarshalJSON()
	if value(p.OptionalString(p.Field(raw, "kind"))) != "switch_mode" {
		return ""
	}
	t := Tool{Content: decode[[]ToolContent](p.Field(raw, "content"))}
	return strings.TrimSpace(strings.Join(t.Texts(), "\n\n"))
}

func (s *State) Permission(r p.MainPermissionRequest) PermissionView {
	name := cmp.Or(value(s.Agent).Name, "The agent")
	v := PermissionView{MainPermissionRequest: r, Title: value(first(r.ToolCall.Title, p.Ptr(name+" wants to use a tool"))), Proposal: ProposalText(r)}
	for _, o := range r.Options {
		reject := o.Kind == "reject_once" || o.Kind == "reject_always"
		v.Primary = append(v.Primary, !reject)
		if reject && v.RejectID == "" {
			v.RejectID = o.OptionID
		}
	}
	if v.Proposal != "" && v.RejectID != "" {
		v.FeedbackHint = "Or tell " + name + " what to change, and press Enter"
	}
	return v
}

func (v PermissionView) Choose(s *State, id, feedback string) {
	if id != v.RejectID {
		feedback = ""
	}
	s.AnswerPermission(v.RequestID, &id, feedback)
}

type Choice struct {
	Value, Title, Description, Preview string
	Selected                           bool
}

type Field struct {
	Key, Title, Description, Kind, Preview string
	Multiple, Secret, Integer, Required    bool
	Choices                                []Choice
	Values                                 []string
}

type schemaChoice struct {
	Const       *string
	Title       *string
	Description string
	Meta        struct {
		Option struct{ Preview string } `json:"_claude/askUserQuestionOption"`
	} `json:"_meta"`
}

type schema struct {
	Type, Title, Description string
	Enum                     []string
	OneOf                    []schemaChoice
	Items                    struct {
		Enum  []string
		AnyOf []schemaChoice
	}
	Default json.RawMessage
	Meta    struct{ Codex struct{ IsSecret bool } } `json:"_meta"`
}

func FormFields(form p.QuestionForm) []Field {
	required := decode[[]string](p.Field(form, "required"))
	var fields []Field
properties:
	for _, m := range form.Properties() {
		var a schema
		if json.Unmarshal(m.Value, &a) != nil {
			continue
		}
		f := Field{Key: m.Key, Title: a.Title, Description: a.Description, Required: slices.Contains(required, m.Key)}
		opts, plain := a.OneOf, a.Enum
		switch a.Type {
		case "string":
			if opts != nil || plain != nil {
				f.Kind = "choice"
			} else {
				f.Kind = "text"
				f.Secret = a.Meta.Codex.IsSecret
			}
		case "array":
			f.Kind = "choice"
			f.Multiple = true
			opts, plain = a.Items.AnyOf, a.Items.Enum
		case "integer", "number":
			f.Kind = "number"
			f.Integer = a.Type == "integer"
		case "boolean":
			f.Kind = "boolean"
		default:
			continue
		}
		if f.Kind == "choice" {
			if opts != nil {
				for _, o := range opts {
					if o.Const == nil {
						continue properties
					}
					f.Choices = append(f.Choices, Choice{Value: *o.Const, Title: value(first(o.Title, o.Const)), Description: o.Description, Preview: o.Meta.Option.Preview})
				}
			} else {
				for _, x := range plain {
					f.Choices = append(f.Choices, Choice{Value: x, Title: x})
				}
			}
		}
		switch d := decode[any](a.Default).(type) {
		case string:
			f.Values = []string{d}
		case float64:
			f.Values = []string{jsfmt.Number(d)}
		case bool:
			if d {
				f.Values = []string{"on"}
			}
		case []any:
			var vs []string
			if json.Unmarshal(a.Default, &vs) == nil {
				f.Values = vs
			}
		}
		f.Set(f.Values...)
		fields = append(fields, f)
	}
	return fields
}

func (f *Field) Set(v ...string) {
	f.Values = v
	f.Preview = ""
	found := false
	for i := range f.Choices {
		c := &f.Choices[i]
		c.Selected = slices.Contains(v, c.Value)
		if c.Selected && !found {
			f.Preview = c.Preview
			found = true
		}
	}
}

func (f *Field) Toggle(v string) {
	if f.Kind == "boolean" {
		if len(f.Values) > 0 {
			f.Set()
		} else {
			f.Set("on")
		}
		return
	}
	if slices.Contains(f.Values, v) {
		f.Set(slices.DeleteFunc(f.Values, func(x string) bool { return x == v })...)
	} else if f.Multiple {
		f.Set(append(f.Values, v)...)
	} else {
		f.Set(v)
	}
}

func (f Field) answer() any {
	text := jsfmt.Trim(strings.Join(f.Values, ""))
	switch f.Kind {
	case "boolean":
		return len(f.Values) > 0
	case "choice":
		if len(f.Values) > 0 {
			if f.Multiple {
				return f.Values
			}
			return f.Values[0]
		}
	case "text":
		if text != "" {
			return text
		}
	case "number":
		n := jsfmt.ParseNumber(text)
		if text != "" && !math.IsNaN(n) && !math.IsInf(n, 0) {
			if f.Integer {
				return math.Trunc(n)
			}
			return n
		}
	}
	return nil
}

type Form struct {
	ID, Title, URL string
	Fields         []Field
	Link, Opened   bool
}

func (s *State) Form(q p.Question) *Form {
	f := &Form{ID: q.RequestID, Title: q.Message, URL: q.URL, Link: q.Kind == "link", Fields: FormFields(q.Form)}
	if f.Title == "" {
		f.Title = cmp.Or(value(s.Agent).Name, "The agent")
		if f.Link {
			f.Title += " asks you to open a link"
		} else {
			f.Title += " has a question"
		}
	}
	return f
}

func (f Form) Blocked() bool {
	for _, field := range f.Fields {
		if field.Required && field.answer() == nil {
			return true
		}
	}
	return false
}

func (f Form) Content() json.RawMessage {
	var out p.Object
	for _, field := range f.Fields {
		if a := field.answer(); a != nil {
			out = append(out, p.Member{Key: field.Key, Value: a})
		}
	}
	raw, _ := p.Marshal(out)
	return raw
}

func (f *Form) Respond(s *State, action string) {
	a := p.QuestionAnswer{Action: action}
	if action == "accept" {
		if f.Blocked() {
			return
		}
		if f.Link {
			f.Opened = true
		} else {
			a.Content = f.Content()
		}
	}
	s.AnswerQuestion(f.ID, a)
}
