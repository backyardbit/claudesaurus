package state

import (
	"testing"

	p "github.com/backyardbit/claudesaurus/go/internal/protocol"
)

var ask = p.QuestionForm("{\"properties\":{\"question_0\":{\"type\":\"string\",\"title\":\"Database\",\"description\":\"Which database?\",\"oneOf\":[{\"const\":\"Postgres\",\"description\":\"Relational\"},{\"const\":\"SQLite\",\"_meta\":{\"_claude/askUserQuestionOption\":{\"preview\":\"`file.db`\"}}}]},\"question_0_custom\":{\"type\":\"string\"},\"question_1\":{\"type\":\"array\",\"items\":{\"anyOf\":[{\"const\":\"Redis\"},{\"const\":\"Kafka\"}]}},\"question_1_custom\":{\"type\":\"string\"}}}")

func TestQuestion(t *testing.T) {
	t.Run("reads AskUserQuestion's form as a choice and an Other box per question", func(t *testing.T) {
		a := FormFields(ask)
		eq(t, len(a), 4)
		eq(t, a[0].Title, "Database")
		eq(t, a[0].Description, "Which database?")
		eq(t, a[0].Multiple, false)
		eq(t, a[0].Choices[0].Description, "Relational")
		eq(t, a[0].Choices[1].Preview, "`file.db`")
		eq(t, a[1].Kind, "text")
		eq(t, a[2].Multiple, true)
		eq(t, a[2].Choices[1].Value, "Kafka")
		eq(t, a[3].Key, "question_1_custom")
	})
	t.Run("answers with the picks and typed text, leaving blanks out", func(t *testing.T) {
		f := Form{Fields: FormFields(ask)}
		f.Fields[0].Toggle("SQLite")
		f.Fields[1].Set("  in memory  ")
		f.Fields[3].Set("")
		eq(t, string(f.Content()), `{"question_0":"SQLite","question_0_custom":"in memory"}`)
	})
	t.Run("reads Codex's secret answers as hidden text", func(t *testing.T) {
		a := FormFields(p.QuestionForm(`{"properties":{"token":{"type":"string","_meta":{"codex":{"isSecret":true}}},"name":{"type":"string"}}}`))
		eq(t, a[0].Secret, true)
		eq(t, a[1].Secret, false)
	})
	t.Run("reads plain enums, numbers and booleans, with their defaults", func(t *testing.T) {
		f := Form{Fields: FormFields(p.QuestionForm(`{"properties":{"size":{"type":"string","enum":["small","large"],"default":"small"},"count":{"type":"integer","default":3},"ratio":{"type":"number"},"confirm":{"type":"boolean","default":false},"tags":{"type":"array","items":{"enum":["a","b"]},"default":["b"]},"future":{"type":"_custom"}},"required":["ratio"]}`))}
		eq(t, len(f.Fields), 5)
		eq(t, f.Blocked(), true)
		eq(t, f.Fields[1].Values, []string{"3"})
		f.Fields[1].Set("4.7")
		f.Fields[2].Set("0.5")
		eq(t, f.Blocked(), false)
		eq(t, string(f.Content()), `{"size":"small","count":4,"ratio":0.5,"confirm":false,"tags":["b"]}`)
	})
}
