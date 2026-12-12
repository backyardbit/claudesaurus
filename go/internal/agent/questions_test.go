package agent

import (
	"encoding/json"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"sync"
	"testing"

	"github.com/backyardbit/claudesaurus/go/internal/protocol"
)

// The cases of src/main/agentQuestions.test.ts.

func grokQuestion(t *testing.T, text string) GrokQuestion {
	t.Helper()
	var question GrokQuestion
	if err := json.Unmarshal([]byte(text), &question); err != nil {
		t.Fatal(err)
	}
	return question
}

func cursorQuestion(t *testing.T, text string) CursorQuestion {
	t.Helper()
	var question CursorQuestion
	if err := json.Unmarshal([]byte(text), &question); err != nil {
		t.Fatal(err)
	}
	return question
}

const grokJSON = `{
	"toolCallId": "g",
	"questions": [
		{
			"question": "Which database?",
			"header": "Database",
			"multiSelect": null,
			"options": [
				{"label": "Postgres", "description": "Relational"},
				{"label": "SQLite", "preview": "` + "`file.db`" + `"}
			]
		},
		{
			"question": "Which extras?",
			"multiSelect": true,
			"options": [{"label": "Redis"}, {"label": "Kafka"}]
		}
	]
}`

func accept(content string) protocol.QuestionAnswer {
	return protocol.QuestionAnswer{Action: protocol.AnswerAccept, Content: json.RawMessage(content)}
}

func property(t *testing.T, asked protocol.Ask, key string) json.RawMessage {
	t.Helper()
	for _, member := range asked.Form.Properties() {
		if member.Key == key {
			return member.Value
		}
	}
	t.Fatalf("the form has no %s", key)
	return nil
}

func TestAsksGroksQuestionsAsOneFormEachWithAnOtherBox(t *testing.T) {
	asked := GrokAsk(grokQuestion(t, grokJSON))
	equal(t, *asked.ToolCallID, "g")
	equal(t, asked.Message, "Please answer these questions.")
	equal(t, asked.Form.PropertyKeys(), []string{"question_0", "question_0_custom", "question_1", "question_1_custom"})
	sameJSON(t, property(t, asked, "question_0"), `{
		"type": "string",
		"title": "Database",
		"description": "Which database?",
		"oneOf": [
			{"const": "Postgres", "title": "Postgres", "description": "Relational", "_meta": null},
			{"const": "SQLite", "title": "SQLite", "description": null, "_meta": {"_claude/askUserQuestionOption": {"preview": "`+"`file.db`"+`"}}}
		]
	}`)
	sameJSON(t, property(t, asked, "question_1"), `{
		"type": "array",
		"title": null,
		"description": "Which extras?",
		"items": {
			"anyOf": [
				{"const": "Redis", "title": "Redis", "description": null, "_meta": null},
				{"const": "Kafka", "title": "Kafka", "description": null, "_meta": null}
			]
		}
	}`)
	for _, key := range []string{"question_0_custom", "question_1_custom"} {
		other := property(t, asked, key)
		kind, _ := protocol.AsString(protocol.Field(other, "type"))
		title, _ := protocol.AsString(protocol.Field(other, "title"))
		equal(t, []string{kind, title}, []string{"string", "Other"})
	}
}

func TestOneQuestionIsTheFormsMessage(t *testing.T) {
	asked := GrokAsk(grokQuestion(t, `{"questions": [{"question": "Red or blue?", "options": [{"label": "Red"}]}]}`))
	equal(t, asked.Message, "Red or blue?")
	pick := property(t, asked, "question_0")
	equal(t, string(protocol.Field(pick, "title")), "null")
	equal(t, string(protocol.Field(pick, "description")), "null")
}

func TestAnswersGrokWithPicksNotesAndTypedAnswersKeyedByQuestion(t *testing.T) {
	grok := grokQuestion(t, grokJSON)
	reply := GrokReply(grok, accept(`{"question_0": "SQLite", "question_0_custom": " in memory ", "question_1": ["Redis"]}`))
	sameJSON(t, reply, `{
		"outcome": "accepted",
		"answers": {"Which database?": "SQLite", "Which extras?": "Redis"},
		"annotations": {"Which database?": {"notes": "in memory"}}
	}`)
	typed := GrokReply(grok, accept(`{"question_0_custom": "DuckDB", "question_1": ["Redis"], "question_1_custom": "NATS"}`))
	sameJSON(t, typed, `{
		"outcome": "accepted",
		"answers": {"Which database?": "DuckDB", "Which extras?": "Redis, NATS"},
		"annotations": {}
	}`)
}

func TestGrokHearsASkipAsTheEndOfTheInterviewAndAStopAsACancel(t *testing.T) {
	grok := grokQuestion(t, grokJSON)
	sameJSON(t, GrokReply(grok, protocol.QuestionAnswer{Action: protocol.AnswerDecline}), `{"outcome": "skip_interview"}`)
	sameJSON(t, GrokReply(grok, accept(`{}`)), `{"outcome": "skip_interview"}`)
	sameJSON(t, GrokReply(grok, protocol.QuestionAnswer{Action: protocol.AnswerCancel}), `{"outcome": "cancelled"}`)
}

const cursorJSON = `{
	"toolCallId": "c",
	"title": "A couple of things",
	"questions": [
		{"id": "db", "prompt": "Which database?", "options": [{"id": "pg", "label": "Postgres"}]},
		{
			"id": "extras",
			"prompt": "Which extras?",
			"allowMultiple": true,
			"options": [{"id": "r", "label": "Redis"}, {"id": "k", "label": "Kafka"}]
		}
	]
}`

func TestAsksCursorsQuestionsByOptionIdWithNoOtherBox(t *testing.T) {
	asked := CursorAsk(cursorQuestion(t, cursorJSON))
	equal(t, asked.Message, "A couple of things")
	equal(t, asked.Form.PropertyKeys(), []string{"question_0", "question_1"})
	extras := property(t, asked, "question_1")
	kind, _ := protocol.AsString(protocol.Field(extras, "type"))
	equal(t, kind, "array")
	choices, _ := protocol.AsArray(protocol.Field(protocol.Field(extras, "items"), "anyOf"))
	got := []string{}
	for _, choice := range choices {
		value, _ := protocol.AsString(protocol.Field(choice, "const"))
		title, _ := protocol.AsString(protocol.Field(choice, "title"))
		got = append(got, value+" "+title)
	}
	equal(t, got, []string{"r Redis", "k Kafka"})
}

func TestAnswersCursorWithTheChosenOptionIds(t *testing.T) {
	cursor := cursorQuestion(t, cursorJSON)
	sameJSON(t, CursorReply(cursor, accept(`{"question_0": "pg", "question_1": ["r", "k"]}`)), `{
		"outcome": {
			"outcome": "answered",
			"answers": [
				{"questionId": "db", "selectedOptionIds": ["pg"]},
				{"questionId": "extras", "selectedOptionIds": ["r", "k"]}
			]
		}
	}`)
	sameJSON(t, CursorReply(cursor, accept(`{}`)), `{"outcome": {"outcome": "skipped"}}`)
	sameJSON(t, CursorReply(cursor, protocol.QuestionAnswer{Action: protocol.AnswerDecline}), `{"outcome": {"outcome": "skipped"}}`)
	sameJSON(t, CursorReply(cursor, protocol.QuestionAnswer{Action: protocol.AnswerCancel}), `{"outcome": {"outcome": "cancelled"}}`)
}

func answerFor(question protocol.Question) protocol.QuestionAnswer {
	if question.Kind == protocol.AskLink {
		return protocol.QuestionAnswer{Action: protocol.AnswerAccept}
	}
	keys := strings.Join(question.Form.PropertyKeys(), " ")
	switch {
	case strings.Contains(keys, "color"):
		return accept(`{"color":"Blue"}`)
	case strings.Contains(keys, "question_0_custom"):
		return accept(`{"question_0":"Blue","question_0_custom":"dark"}`)
	}
	return accept(`{"question_0":"b"}`)
}

// This runs test/fixtures/questionAgent.mjs, the same stand-in for an agent the TypeScript test
// runs, so it needs node.
func TestEveryAgentsWayOfAskingReachesTheChatAndGetsItsAnswerBack(t *testing.T) {
	node, err := exec.LookPath("node")
	if err != nil {
		t.Skip("node is not installed")
	}
	fakeAgent, err := filepath.Abs(filepath.Join("..", "..", "..", "test", "fixtures", "questionAgent.mjs"))
	if err != nil {
		t.Fatal(err)
	}
	if _, err := os.Stat(fakeAgent); err != nil {
		t.Skip("the fixture is gone")
	}
	var mu sync.Mutex
	messages := []protocol.MainMessage{}
	asked := []protocol.Question{}
	opened := []string{}
	var agent *Session
	agent = NewSession(Options{
		Cwd:   t.TempDir(),
		Agent: protocol.AgentIdentity{ID: "fake", Name: "Fake"},
		Prepare: func(func(string)) (Prepared, error) {
			return Prepared{Name: "Fake", Launch: LaunchCommand{Command: node, Args: []string{fakeAgent}}}, nil
		},
		DefaultMode:   ModeDefault,
		OpenTerminal:  func(LaunchCommand, string) (<-chan bool, bool) { return nil, false },
		OpenInBrowser: func(url string) { opened = append(opened, url) },
		Emit: func(message protocol.MainMessage) {
			mu.Lock()
			defer mu.Unlock()
			messages = append(messages, message)
			if question, ok := message.(protocol.MainQuestion); ok {
				asked = append(asked, question.Question)
				go agent.AnswerQuestion(question.Question.RequestID, answerFor(question.Question))
			}
		},
	})
	agent.Start()
	agent.Prompt("go", nil)
	agent.Dispose()
	mu.Lock()
	defer mu.Unlock()

	got := [][]any{}
	for _, question := range asked {
		var toolCallID any
		if question.ToolCallID != nil {
			toolCallID = *question.ToolCallID
		}
		got = append(got, []any{toolCallID, question.Message})
	}
	equal(t, got, [][]any{{nil, "Which color?"}, {"g", "Which color?"}, {"c", "Which color?"}, {nil, "Sign in to Linear"}})
	equal(t, opened, []string{"https://example.com/login"})
	closed, reply := 0, ""
	for _, message := range messages {
		switch m := message.(type) {
		case protocol.MainQuestionClosed:
			closed++
		case protocol.MainUpdate:
			if text, ok := m.Update.ChunkText(); ok && m.Update.SessionUpdate == "agent_message_chunk" {
				reply += text
			}
		}
	}
	equal(t, closed, 4)
	capabilities := protocol.Field([]byte(reply), "capabilities")
	sameJSON(t, protocol.Field(capabilities, "elicitation"), `{"form": {}, "url": {}}`)
	sameJSON(t, protocol.Field(capabilities, "session"), `{"notices": {}, "compaction": {}, "promptSuggestions": {}}`)
	sameJSON(t, protocol.Field([]byte(reply), "replies"), `[
		{"action": "accept", "content": {"color": "Blue"}},
		{
			"outcome": "accepted",
			"answers": {"Which color?": "Blue"},
			"annotations": {"Which color?": {"notes": "dark"}}
		},
		{"outcome": {"outcome": "answered", "answers": [{"questionId": "q", "selectedOptionIds": ["b"]}]}},
		{"action": "cancel"},
		{"action": "accept"}
	]`)
}
