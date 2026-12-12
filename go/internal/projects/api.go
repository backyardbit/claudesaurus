package projects

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"math"
	"net/http"
	"regexp"
	"strconv"
	"strings"
	"sync"
	"time"

	"github.com/backyardbit/claudesaurus/go/internal/jsfmt"
	"github.com/backyardbit/claudesaurus/go/internal/protocol"
)

// src/main/projects/api.ts: the client of Claude's servers.

// API is where Claude's servers are.
const API = "https://api.anthropic.com"

const (
	page              = 40
	rootsPage         = 200
	rootsPages        = 5
	filesPage         = 500
	filesPages        = 4
	previewCharacters = 400_000
	readTimeout       = 20 * time.Second
	writeTimeout      = 30 * time.Second
)

var (
	projectID = regexp.MustCompile(`^chan_[A-Za-z0-9_-]{1,120}$`)
	messageID = regexp.MustCompile(`^cmsg_[A-Za-z0-9_-]{1,160}$`)
	outputID  = regexp.MustCompile(`^cmsg_[A-Za-z0-9_-]{1,160}\.\d{1,6}$`)
	actionID  = regexp.MustCompile(`^[A-Za-z0-9_-]{1,40}$`)
	pressID   = regexp.MustCompile(`^[A-Za-z0-9_-]{16,64}$`)
)

// RequestError is a request that was refused: by this client, before it reached the servers, or
// by them. Its text is for the user.
type RequestError struct{ Message string }

func (e *RequestError) Error() string { return e.Message }

func refused(format string, args ...any) error {
	return &RequestError{Message: fmt.Sprintf(format, args...)}
}

var errUnreadable = &RequestError{Message: "Claude's servers answered in a form this viewer cannot read."}

func checkedID(id string, pattern *regexp.Regexp, what string) (string, error) {
	if !pattern.MatchString(id) || strings.ContainsAny(id, "\n") {
		return "", refused("That is not a %s id.", what)
	}
	return id, nil
}

// ProjectPath is the path of a project on the servers, and an error for an id that is not a
// project's: no id reaches a URL unchecked.
func ProjectPath(id string) (string, error) {
	checked, err := checkedID(id, projectID, "project")
	if err != nil {
		return "", err
	}
	return "/v1/code/channels/" + checked, nil
}

func checkedPath(path string) (string, error) {
	inside := path != "" && !strings.HasPrefix(path, "/") && !strings.Contains(path, `\`)
	for _, segment := range strings.Split(path, "/") {
		inside = inside && segment != ".."
	}
	if !inside {
		return "", refused("That is not a path inside the project's files.")
	}
	return path, nil
}

// SignInHeaders are the headers that carry a sign-in.
func SignInHeaders(signIn SignIn) http.Header {
	headers := http.Header{}
	headers.Set("Authorization", "Bearer "+signIn.AccessToken)
	headers.Set("anthropic-version", "2023-06-01")
	headers.Set("x-organization-uuid", signIn.OrganizationID)
	return headers
}

// Summary is a project as the list of projects shows it.
type Summary struct {
	ID                   string  `json:"id"`
	Name                 string  `json:"name"`
	Topic                *string `json:"topic"`
	Icon                 *string `json:"icon"`
	Color                *string `json:"color"`
	CoordinatorSessionID *string `json:"coordinatorSessionId"`
	ViewerAccountID      *string `json:"viewerAccountId"`
	LastActivityAt       *string `json:"lastActivityAt"`
	HasUnread            bool    `json:"hasUnread"`
	WaitingCount         float64 `json:"waitingCount"`
	Closed               bool    `json:"closed"`
}

func first(texts ...*string) *string {
	for _, text := range texts {
		if text != nil {
			return text
		}
	}
	return nil
}

func summaryOf(raw json.RawMessage) (Summary, bool) {
	fields, isObject := asObject(raw)
	id, okID := stringOf(fields["id"])
	name, okName := stringOf(fields["name"])
	if !isObject || !okID || !okName {
		return Summary{}, false
	}
	summary := Summary{
		ID: id, Name: name, Topic: textOf(fields["topic"]), Icon: textOf(fields["icon"]), Color: textOf(fields["color"]),
		CoordinatorSessionID: first(textOf(fields["channel_session_id"]), textOf(fields["overview_session_id"])),
		LastActivityAt:       first(textOf(fields["last_activity_at"]), textOf(fields["last_message_at"])),
		HasUnread:            flagOf(fields["has_unread"]),
		Closed:               textOf(fields["archived_at"]) != nil || textOf(fields["disabled_at"]) != nil,
	}
	if membership, isMember := asObject(fields["membership"]); isMember {
		summary.ViewerAccountID = textOf(membership["account_id"])
	}
	if waiting := countOf(fields["needs_attention_thread_count"]); waiting != nil {
		summary.WaitingCount = *waiting
	}
	return summary, true
}

// PullRequest is a pull request a project's threads opened.
type PullRequest struct {
	URL        string   `json:"url"`
	Title      string   `json:"title"`
	Repository string   `json:"repository"`
	Number     float64  `json:"number"`
	State      string   `json:"state"`
	Additions  *float64 `json:"additions"`
	Deletions  *float64 `json:"deletions"`
	ThreadID   *string  `json:"threadId"`
	UpdatedAt  *string  `json:"updatedAt"`
}

func pullRequestOf(raw json.RawMessage) (PullRequest, bool) {
	fields, isObject := asObject(raw)
	url, okURL := stringOf(fields["url"])
	number, okNumber := coerced(fields["number"])
	if !isObject || !okURL || !okNumber {
		return PullRequest{}, false
	}
	pull := PullRequest{
		URL: url, Title: "#" + jsfmt.Number(number), Number: number, State: "unknown",
		Additions: countOf(fields["additions"]), Deletions: countOf(fields["deletions"]),
		ThreadID: textOf(fields["thread_root_id"]), UpdatedAt: textOf(fields["updated_at"]),
	}
	if title := textOf(fields["title"]); title != nil {
		pull.Title = *title
	}
	if repository := textOf(fields["repo"]); repository != nil {
		pull.Repository = *repository
	}
	if state := textOf(fields["state"]); state != nil {
		pull.State = *state
	}
	return pull, true
}

// Artifact is a page a project's threads published.
type Artifact struct {
	ID        string   `json:"id"`
	Title     string   `json:"title"`
	URL       string   `json:"url"`
	UpdatedAt *string  `json:"updatedAt"`
	ThreadIDs []string `json:"threadIds"`
}

func artifactOf(raw json.RawMessage) (Artifact, bool) {
	fields, isObject := asObject(raw)
	slug, okSlug := stringOf(fields["slug"])
	url, okURL := stringOf(fields["url"])
	if !isObject || !okSlug || !okURL {
		return Artifact{}, false
	}
	artifact := Artifact{
		ID: slug, Title: "Untitled", URL: url, UpdatedAt: textOf(fields["updated_at"]),
		ThreadIDs: listOf(fields["thread_ids"], anyString),
	}
	if title := textOf(fields["title"]); title != nil {
		artifact.Title = *title
	}
	return artifact, true
}

// FileEntry is a file or a folder of a project.
type FileEntry struct {
	Path        string   `json:"path"`
	IsDirectory bool     `json:"isDirectory"`
	SizeBytes   *float64 `json:"sizeBytes"`
	CreatedAt   *string  `json:"createdAt"`
}

func fileEntryOf(raw json.RawMessage) (FileEntry, bool) {
	fields, isObject := asObject(raw)
	path, ok := stringOf(fields["path"])
	if !isObject || !ok {
		return FileEntry{}, false
	}
	return FileEntry{
		Path: path, IsDirectory: flagOf(fields["is_directory"]), SizeBytes: countOf(fields["size_bytes"]),
		CreatedAt: textOf(fields["created_at"]),
	}, true
}

// Routine is something a project does on a schedule.
type Routine struct {
	ID        string  `json:"id"`
	Name      string  `json:"name"`
	Schedule  string  `json:"schedule"`
	Enabled   bool    `json:"enabled"`
	NextRunAt *string `json:"nextRunAt"`
	LastRunAt *string `json:"lastRunAt"`
}

// placedRoutine is a routine with the project it belongs to, when the servers say.
type placedRoutine struct {
	projectID *string
	routine   Routine
}

func routineOf(raw json.RawMessage) (placedRoutine, bool) {
	fields, isObject := asObject(raw)
	id, _ := stringOf(fields["id"])
	name, _ := stringOf(fields["name"])
	if !isObject || id == "" || name == "" {
		return placedRoutine{}, false
	}
	routine := Routine{
		ID: id, Name: name, Enabled: flagOf(fields["enabled"]),
		NextRunAt: textOf(fields["next_run_at"]), LastRunAt: textOf(fields["last_fired_at"]),
	}
	if schedule := textOf(fields["cron_expression"]); schedule != nil {
		routine.Schedule = *schedule
	}
	return placedRoutine{projectID: textOf(fields["hearth_channel_id"]), routine: routine}, true
}

// Settings are a project's settings.
type Settings struct {
	Instructions  *string  `json:"instructions"`
	Model         *string  `json:"model"`
	Repositories  []string `json:"repositories"`
	MemoryEnabled bool     `json:"memoryEnabled"`
}

// Timeline is a page of a project's chat, newest first, and the cursor of the next.
type Timeline struct {
	Messages   []Message `json:"messages"`
	NextCursor *string   `json:"nextCursor"`
}

// ThreadRoots are the first messages of a project's threads. Truncated says there are more
// than were read.
type ThreadRoots struct {
	Threads   []Message `json:"threads"`
	Truncated bool      `json:"truncated"`
}

// FileListing is a project's files. Truncated says there are more than were read.
type FileListing struct {
	Entries   []FileEntry `json:"entries"`
	Truncated bool        `json:"truncated"`
}

// Sent is a message the servers took.
type Sent struct {
	MessageID string  `json:"messageId"`
	ThreadID  *string `json:"threadId"`
	CreatedAt *string `json:"createdAt"`
	Blocked   *string `json:"blocked"`
}

// Chosen is the answer to a decision the user made.
type Chosen struct {
	AlreadyDecided bool `json:"alreadyDecided"`
}

// preview is a file opened to be read: its text, cut when it is too long, or word that it is
// not one the viewer shows.
func preview(body json.RawMessage, fallback string) (protocol.Object, error) {
	fields, isObject := asObject(body)
	if !isObject {
		return nil, errUnreadable
	}
	filename := fallback
	if named := textOf(fields["filename"]); named != nil {
		filename = *named
	}
	kind := textOf(fields["type"])
	content, isText := stringOf(fields["content"])
	if kind == nil || *kind != "text" || !isText {
		return protocol.Object{{Key: "filename", Value: filename}, {Key: "kind", Value: "unsupported"}}, nil
	}
	shown := content
	truncated := jsfmt.Len(content) > previewCharacters
	if truncated {
		shown = jsfmt.Slice(content, previewCharacters)
	}
	return protocol.Object{
		{Key: "filename", Value: filename}, {Key: "kind", Value: "text"},
		{Key: "content", Value: shown}, {Key: "truncated", Value: truncated},
	}, nil
}

// Doer sends an HTTP request. *http.Client is one.
type Doer interface {
	Do(request *http.Request) (*http.Response, error)
}

// Client asks Claude's servers about the user's projects.
type Client struct {
	// SignIn gives Claude Code's sign-in, read afresh for every request since Claude Code
	// renews it. ReadClaudeSignIn unless set.
	SignIn func() (SignIn, error)
	// HTTP sends the requests; http.DefaultClient unless set.
	HTTP Doer
}

type call struct {
	method string
	body   any
	beta   string
}

// formEncode writes a query value as URLSearchParams does.
func formEncode(value string) string {
	var b strings.Builder
	for _, c := range []byte(value) {
		switch {
		case c >= 'a' && c <= 'z', c >= 'A' && c <= 'Z', c >= '0' && c <= '9', c == '*', c == '-', c == '.', c == '_':
			b.WriteByte(c)
		case c == ' ':
			b.WriteByte('+')
		default:
			fmt.Fprintf(&b, "%%%02X", c)
		}
	}
	return b.String()
}

// query writes name, value pairs as a query string, in the order given.
func query(pairs ...string) string {
	parts := make([]string, 0, len(pairs)/2)
	for i := 0; i+1 < len(pairs); i += 2 {
		parts = append(parts, formEncode(pairs[i])+"="+formEncode(pairs[i+1]))
	}
	return strings.Join(parts, "&")
}

var finalStop = regexp.MustCompile(`\.$`)

// ask sends one request and returns the body of the answer, nil for an empty one or one that is
// not JSON. A refusal by the servers is a RequestError with their reason.
func (c *Client) ask(ctx context.Context, path string, how call) (json.RawMessage, error) {
	read := c.SignIn
	if read == nil {
		read = ReadClaudeSignIn
	}
	signIn, err := read()
	if err != nil {
		return nil, err
	}
	method, timeout := "GET", readTimeout
	if how.method != "" {
		method, timeout = how.method, writeTimeout
	}
	ctx, cancel := context.WithTimeout(ctx, timeout)
	defer cancel()
	var sent io.Reader
	if how.body != nil {
		encoded, err := protocol.Marshal(how.body)
		if err != nil {
			return nil, err
		}
		sent = strings.NewReader(string(encoded))
	}
	request, err := http.NewRequestWithContext(ctx, method, API+path, sent)
	if err != nil {
		return nil, err
	}
	request.Header = SignInHeaders(signIn)
	if how.beta != "" {
		request.Header.Set("anthropic-beta", how.beta)
	}
	if how.body != nil {
		request.Header.Set("Content-Type", "application/json")
	}
	client := c.HTTP
	if client == nil {
		client = http.DefaultClient
	}
	response, err := client.Do(request)
	if err != nil {
		if errors.Is(err, context.DeadlineExceeded) {
			return nil, errors.New("Claude's servers took too long to answer.")
		}
		return nil, err
	}
	defer response.Body.Close()
	raw, _ := io.ReadAll(response.Body)
	var body json.RawMessage
	if jsfmt.Trim(string(raw)) != "" && json.Valid(raw) {
		body = raw
	}
	if response.StatusCode < 200 || response.StatusCode > 299 {
		if response.StatusCode == 401 {
			return nil, refused("Claude Code's sign-in was refused. Start `claude` once so it renews it, then refresh.")
		}
		reason := "status " + strconv.Itoa(response.StatusCode)
		if failure, isObject := asObject(body); isObject {
			if said, isFailure := asObject(failure["error"]); isFailure {
				if told := first(textOf(said["message"]), textOf(said["reason"])); told != nil {
					reason = *told
				}
			}
		}
		return nil, refused("Claude's servers refused the request: %s.", finalStop.ReplaceAllString(reason, ""))
	}
	return body, nil
}

// answer is ask for an answer that has to be an object.
func (c *Client) answer(ctx context.Context, path string, how call) (object, error) {
	body, err := c.ask(ctx, path, how)
	if err != nil {
		return nil, err
	}
	fields, isObject := asObject(body)
	if !isObject {
		return nil, errUnreadable
	}
	return fields, nil
}

// strictList reads a list every entry of which must be readable.
func strictList[T any](raw json.RawMessage, item func(json.RawMessage) (T, bool)) ([]T, error) {
	entries, isList := jsfmt.AsArray(raw)
	if !isList || len(raw) == 0 {
		return nil, errUnreadable
	}
	list := make([]T, 0, len(entries))
	for _, entry := range entries {
		read, ok := item(entry)
		if !ok {
			return nil, errUnreadable
		}
		list = append(list, read)
	}
	return list, nil
}

// List is the projects the user has joined.
func (c *Client) List(ctx context.Context) ([]Summary, error) {
	fields, err := c.answer(ctx, "/v1/code/channels?"+query("scope", "joined", "limit", "100", "include_needs_attention_thread_count", "true"), call{})
	if err != nil {
		return nil, err
	}
	return strictList(fields["data"], summaryOf)
}

func (c *Client) timelinePage(ctx context.Context, path string) ([]Message, *string, error) {
	fields, err := c.answer(ctx, path, call{})
	if err != nil {
		return nil, nil, err
	}
	messages, err := strictList(fields["data"], MessageOf)
	return messages, textOf(fields["next_cursor"]), err
}

// Timeline is a page of a project's chat: the newest, or the one a cursor names.
func (c *Client) Timeline(ctx context.Context, project string, cursor *string) (Timeline, error) {
	path, err := ProjectPath(project)
	if err != nil {
		return Timeline{}, err
	}
	pairs := []string{"limit", strconv.Itoa(page)}
	if cursor != nil {
		pairs = append(pairs, "cursor", *cursor)
	}
	messages, next, err := c.timelinePage(ctx, path+"/timeline?"+query(pairs...))
	return Timeline{Messages: messages, NextCursor: next}, err
}

// ThreadRoots gathers the first messages of a project's threads, up to five pages of them.
func (c *Client) ThreadRoots(ctx context.Context, project string) (ThreadRoots, error) {
	path, err := ProjectPath(project)
	if err != nil {
		return ThreadRoots{}, err
	}
	threads := []Message{}
	var cursor *string
	for range rootsPages {
		pairs := []string{"limit", strconv.Itoa(rootsPage), "thread_roots_only", "true"}
		if cursor != nil {
			pairs = append(pairs, "cursor", *cursor)
		}
		messages, next, err := c.timelinePage(ctx, path+"/timeline?"+query(pairs...))
		if err != nil {
			return ThreadRoots{}, err
		}
		threads = append(threads, messages...)
		if next == nil || (cursor != nil && *next == *cursor) {
			return ThreadRoots{Threads: threads}, nil
		}
		cursor = next
	}
	return ThreadRoots{Threads: threads, Truncated: true}, nil
}

func threadPath(project, thread string) (string, error) {
	path, err := ProjectPath(project)
	if err != nil {
		return "", err
	}
	checked, err := checkedID(thread, messageID, "thread")
	if err != nil {
		return "", err
	}
	return path + "/threads/" + checked, nil
}

func (c *Client) threadAt(ctx context.Context, path string) ([]Message, error) {
	fields, err := c.answer(ctx, path, call{})
	if err != nil {
		return nil, err
	}
	return strictList(fields["data"], MessageOf)
}

// Thread is the messages of one thread, oldest first.
func (c *Client) Thread(ctx context.Context, project, thread string) ([]Message, error) {
	path, err := threadPath(project, thread)
	if err != nil {
		return nil, err
	}
	return c.threadAt(ctx, path)
}

// PullRequests are the pull requests a project's threads opened.
func (c *Client) PullRequests(ctx context.Context, project string) ([]PullRequest, error) {
	path, err := ProjectPath(project)
	if err != nil {
		return nil, err
	}
	fields, err := c.answer(ctx, path+"/pull_requests?limit=50", call{})
	if err != nil {
		return nil, err
	}
	return listOf(fields["data"], pullRequestOf), nil
}

// Artifacts are the pages a project's threads published.
func (c *Client) Artifacts(ctx context.Context, project string) ([]Artifact, error) {
	path, err := ProjectPath(project)
	if err != nil {
		return nil, err
	}
	fields, err := c.answer(ctx, path+"/artifacts?limit=50", call{})
	if err != nil {
		return nil, err
	}
	return listOf(fields["data"], artifactOf), nil
}

// Files lists every file of a project, up to four pages of them.
func (c *Client) Files(ctx context.Context, project string) (FileListing, error) {
	path, err := ProjectPath(project)
	if err != nil {
		return FileListing{}, err
	}
	entries := []FileEntry{}
	var cursor *string
	for range filesPages {
		body := protocol.Object{{Key: "recursive", Value: true}, {Key: "limit", Value: filesPage}}
		if cursor != nil {
			body = append(body, member{Key: "cursor", Value: *cursor})
		}
		fields, err := c.answer(ctx, path+"/files:list", call{method: "POST", body: body})
		if err != nil {
			return FileListing{}, err
		}
		entries = append(entries, listOf(fields["entries"], fileEntryOf)...)
		next := textOf(fields["cursor"])
		if next == nil || (cursor != nil && *next == *cursor) {
			return FileListing{Entries: entries}, nil
		}
		cursor = next
	}
	return FileListing{Entries: entries, Truncated: true}, nil
}

// OpenFile opens one of a project's files to be read.
func (c *Client) OpenFile(ctx context.Context, project, file string) (protocol.Object, error) {
	path, err := ProjectPath(project)
	if err != nil {
		return nil, err
	}
	checked, err := checkedPath(file)
	if err != nil {
		return nil, err
	}
	body, err := c.ask(ctx, path+"/files:open", call{method: "POST", body: protocol.Object{{Key: "path", Value: checked}}})
	if err != nil {
		return nil, err
	}
	segments := strings.Split(file, "/")
	return preview(body, segments[len(segments)-1])
}

// OpenOutput opens a file a thread produced, by its id.
func (c *Client) OpenOutput(ctx context.Context, project, output string) (protocol.Object, error) {
	path, err := ProjectPath(project)
	if err != nil {
		return nil, err
	}
	id, err := checkedID(output, outputID, "file")
	if err != nil {
		return nil, err
	}
	body, err := c.ask(ctx, path+"/attached_outputs/"+id, call{})
	if err != nil {
		return nil, err
	}
	return preview(body, id)
}

// Routines are what a project does on a schedule: its own routines, joined with those of the
// account's triggers that name it. One of the two sources failing is not a failure.
func (c *Client) Routines(ctx context.Context, project string) ([]Routine, error) {
	path, err := ProjectPath(project)
	if err != nil {
		return nil, err
	}
	var own, all object
	var ownErr, allErr error
	var both sync.WaitGroup
	both.Add(2)
	go func() {
		defer both.Done()
		own, ownErr = c.answer(ctx, path+"/routines", call{})
	}()
	go func() {
		defer both.Done()
		all, allErr = c.answer(ctx, "/v1/code/triggers?limit=100&exclude_session_bound_one_shots=true", call{beta: "ccr-triggers-2026-01-30"})
	}()
	both.Wait()
	if ownErr != nil && allErr != nil {
		return nil, ownErr
	}
	routines := []Routine{}
	known := map[string]bool{}
	if ownErr == nil {
		for _, placed := range listOf(own["routines"], routineOf) {
			if !known[placed.routine.ID] {
				known[placed.routine.ID] = true
				routines = append(routines, placed.routine)
				continue
			}
			for i := range routines {
				if routines[i].ID == placed.routine.ID {
					routines[i] = placed.routine
				}
			}
		}
	}
	if allErr == nil {
		for _, trigger := range listOf(all["data"], routineOf) {
			if trigger.projectID == nil || *trigger.projectID != project || known[trigger.routine.ID] {
				continue
			}
			known[trigger.routine.ID] = true
			routines = append(routines, trigger.routine)
		}
	}
	return routines, nil
}

// Settings are a project's settings.
func (c *Client) Settings(ctx context.Context, project string) (Settings, error) {
	path, err := ProjectPath(project)
	if err != nil {
		return Settings{}, err
	}
	fields, err := c.answer(ctx, path+"/config", call{})
	if err != nil {
		return Settings{}, err
	}
	config, isObject := asObject(fields["config"])
	if !isObject {
		return Settings{}, errUnreadable
	}
	return Settings{
		Instructions:  textOf(config["system_prompt_addendum"]),
		Model:         textOf(config["default_model"]),
		Repositories:  listOf(config["default_source_urls"], anyString),
		MemoryEnabled: flagOf(config["memory_enabled"]),
	}, nil
}

// Send posts a message to a project's chat, or with a thread a reply into it. clientMessageID
// names the message for the servers, so that sending it twice posts it once.
func (c *Client) Send(ctx context.Context, project string, thread *string, body, clientMessageID string) (Sent, error) {
	path, err := ProjectPath(project)
	if err != nil {
		return Sent{}, err
	}
	message := protocol.Object{{Key: "body", Value: body}, {Key: "client_message_id", Value: clientMessageID}}
	if thread != nil {
		checked, err := checkedID(*thread, messageID, "thread")
		if err != nil {
			return Sent{}, err
		}
		message = append(message, member{Key: "reply_to_message_id", Value: checked})
	}
	fields, err := c.answer(ctx, path+"/messages", call{method: "POST", body: message})
	if err != nil {
		return Sent{}, err
	}
	id, _ := stringOf(fields["message_id"])
	if id == "" {
		return Sent{}, errUnreadable
	}
	return Sent{
		MessageID: id, ThreadID: textOf(fields["thread_root_id"]), CreatedAt: textOf(fields["created_at"]),
		Blocked: textOf(fields["delivery_blocked_reason"]),
	}, nil
}

// Choose answers a decision with one of its options, or with a nil option skips it.
func (c *Client) Choose(ctx context.Context, project, decision string, option *int) (Chosen, error) {
	path, err := ProjectPath(project)
	if err != nil {
		return Chosen{}, err
	}
	id, err := checkedID(decision, messageID, "decision")
	if err != nil {
		return Chosen{}, err
	}
	choice := protocol.Object{{Key: "skip", Value: true}}
	if option != nil {
		choice = protocol.Object{{Key: "option_index", Value: *option}}
	}
	body, err := c.ask(ctx, path+"/decisions/"+id+"/choose", call{method: "POST", body: choice})
	if err != nil {
		return Chosen{}, err
	}
	if body == nil || jsfmt.IsNull(body) {
		return Chosen{}, nil
	}
	fields, isObject := asObject(body)
	if !isObject {
		return Chosen{}, errUnreadable
	}
	return Chosen{AlreadyDecided: flagOf(fields["already_decided"])}, nil
}

// Press presses a button of a card. pressID names the press for the servers, so that pressing
// twice counts once.
func (c *Client) Press(ctx context.Context, project, message, action, press string) error {
	path, err := ProjectPath(project)
	if err != nil {
		return err
	}
	if message, err = checkedID(message, messageID, "message"); err != nil {
		return err
	}
	if action, err = checkedID(action, actionID, "button"); err != nil {
		return err
	}
	if press, err = checkedID(press, pressID, "press"); err != nil {
		return err
	}
	_, err = c.ask(ctx, path+"/messages/"+message+"/actions/"+action+"/press", call{method: "POST", body: protocol.Object{
		{Key: "channel_id", Value: project}, {Key: "message_id", Value: message},
		{Key: "action_id", Value: action}, {Key: "press_id", Value: press},
	}})
	return err
}

// UpdateThread resolves or reopens a thread, renames it, or both: a nil field is left as it is.
// It returns the thread's first message as it is afterwards.
func (c *Client) UpdateThread(ctx context.Context, project, thread string, resolved *bool, displayName *string) (Message, error) {
	path, err := threadPath(project, thread)
	if err != nil {
		return Message{}, err
	}
	change := protocol.Object{}
	if resolved != nil {
		change = append(change, member{Key: "resolved", Value: *resolved})
	}
	if displayName != nil {
		change = append(change, member{Key: "display_name", Value: *displayName})
	}
	body, err := c.ask(ctx, path, call{method: "PATCH", body: change})
	if err != nil {
		return Message{}, err
	}
	if body != nil && !jsfmt.IsNull(body) {
		fields, isObject := asObject(body)
		if !isObject {
			return Message{}, errUnreadable
		}
		if updated, ok := MessageOf(fields["message"]); ok {
			return updated, nil
		}
	}
	messages, err := c.threadAt(ctx, path)
	if err != nil {
		return Message{}, err
	}
	for _, message := range messages {
		if message.ID == thread {
			return message, nil
		}
	}
	return Message{}, refused("The thread was updated, but Claude's servers did not send it back. Refresh to see it.")
}

// MarkRead marks a project's chat read, or with a thread that thread, up to a message if one is
// named. unread lets the mark move back, which is how a thread is marked unread again.
func (c *Client) MarkRead(ctx context.Context, project string, thread, lastRead *string, unread bool) error {
	path, err := ProjectPath(project)
	if err != nil {
		return err
	}
	mark := protocol.Object{}
	if thread != nil {
		checked, err := checkedID(*thread, messageID, "thread")
		if err != nil {
			return err
		}
		mark = append(mark, member{Key: "thread_id", Value: checked})
	}
	if lastRead != nil {
		checked, err := checkedID(*lastRead, messageID, "message")
		if err != nil {
			return err
		}
		mark = append(mark, member{Key: "last_read_message_id", Value: checked})
	}
	if unread {
		mark = append(mark, member{Key: "allow_rewind", Value: true})
	}
	_, err = c.ask(ctx, path+"/mark_read", call{method: "POST", body: mark})
	return err
}

// Methods are the calls the page may make, in the order src/shared/projects.ts lists them.
var Methods = []string{
	"list", "timeline", "threadRoots", "thread", "pullRequests", "artifacts", "files", "openFile",
	"openOutput", "routines", "settings", "send", "choose", "press", "updateThread", "markRead",
}

// Writes are the methods that change something.
var Writes = map[string]bool{"send": true, "choose": true, "press": true, "updateThread": true, "markRead": true}

// input reads what the page sends with a call, as strictly as src/main/projects/inputs.ts.
type input struct {
	fields object
	ok     bool
}

func (i *input) text(key string) string {
	value, ok := stringOf(i.fields[key])
	i.ok = i.ok && ok
	return value
}

// nullableText is a string, or null; the key must be there.
func (i *input) nullableText(key string) *string {
	raw, present := i.fields[key]
	if present && jsfmt.IsNull(raw) {
		return nil
	}
	value, ok := stringOf(raw)
	i.ok = i.ok && present && ok
	return &value
}

// optionalText is a string of 1 to max characters, or missing.
func (i *input) optionalText(key string, max int) *string {
	raw, present := i.fields[key]
	if !present {
		return nil
	}
	value, ok := stringOf(raw)
	i.ok = i.ok && ok && value != "" && jsfmt.Len(value) <= max
	return &value
}

func (i *input) flag(key string) bool {
	value, ok := jsfmt.AsBool(i.fields[key])
	i.ok = i.ok && ok && len(i.fields[key]) > 0
	return value
}

func (i *input) optionalFlag(key string) *bool {
	raw, present := i.fields[key]
	if !present {
		return nil
	}
	value, ok := jsfmt.AsBool(raw)
	i.ok = i.ok && ok
	return &value
}

// Call makes one of Methods with the input the page sent, and returns what to send back. An
// input that is not in the method's form is refused before anything is asked of the servers.
func (c *Client) Call(ctx context.Context, method string, raw json.RawMessage) (any, error) {
	fields, isObject := asObject(raw)
	in := &input{fields: fields, ok: isObject}
	notTaken := refused("That is not a request %s takes.", method)
	project := ""
	if method != "list" {
		project = in.text("projectId")
	}
	switch method {
	case "list":
		if !in.ok {
			return nil, notTaken
		}
		return c.List(ctx)
	case "timeline":
		cursor := in.nullableText("cursor")
		if !in.ok {
			return nil, notTaken
		}
		return c.Timeline(ctx, project, cursor)
	case "threadRoots":
		if !in.ok {
			return nil, notTaken
		}
		return c.ThreadRoots(ctx, project)
	case "thread":
		thread := in.text("threadId")
		if !in.ok {
			return nil, notTaken
		}
		return c.Thread(ctx, project, thread)
	case "pullRequests":
		if !in.ok {
			return nil, notTaken
		}
		return c.PullRequests(ctx, project)
	case "artifacts":
		if !in.ok {
			return nil, notTaken
		}
		return c.Artifacts(ctx, project)
	case "files":
		if !in.ok {
			return nil, notTaken
		}
		return c.Files(ctx, project)
	case "openFile":
		path := in.text("path")
		if !in.ok {
			return nil, notTaken
		}
		return c.OpenFile(ctx, project, path)
	case "openOutput":
		output := in.text("outputId")
		if !in.ok {
			return nil, notTaken
		}
		return c.OpenOutput(ctx, project, output)
	case "routines":
		if !in.ok {
			return nil, notTaken
		}
		return c.Routines(ctx, project)
	case "settings":
		if !in.ok {
			return nil, notTaken
		}
		return c.Settings(ctx, project)
	case "send":
		thread, body, clientID := in.nullableText("threadId"), in.text("body"), in.text("clientMessageId")
		if !in.ok || body == "" || clientID == "" || jsfmt.Len(clientID) > 128 {
			return nil, notTaken
		}
		return c.Send(ctx, project, thread, body, clientID)
	case "choose":
		decision := in.text("decisionId")
		choice, isChoice := asObject(in.fields["choice"])
		var option *int
		index, isNumber := jsfmt.AsNumber(choice["optionIndex"])
		skip, isFlag := jsfmt.AsBool(choice["skip"])
		switch {
		case isNumber && len(choice["optionIndex"]) > 0 && index == math.Trunc(index) && index >= 0 && index <= maxSafeInteger:
			whole := int(index)
			option = &whole
		case isFlag && skip:
		default:
			isChoice = false
		}
		if !in.ok || !isChoice {
			return nil, notTaken
		}
		return c.Choose(ctx, project, decision, option)
	case "press":
		message, action, press := in.text("messageId"), in.text("actionId"), in.text("pressId")
		if !in.ok {
			return nil, notTaken
		}
		return nil, c.Press(ctx, project, message, action, press)
	case "updateThread":
		thread, resolved, name := in.text("threadId"), in.optionalFlag("resolved"), in.optionalText("displayName", 200)
		if !in.ok {
			return nil, notTaken
		}
		return c.UpdateThread(ctx, project, thread, resolved, name)
	case "markRead":
		thread, lastRead, unread := in.nullableText("threadId"), in.nullableText("lastReadMessageId"), in.flag("unread")
		if !in.ok {
			return nil, notTaken
		}
		return nil, c.MarkRead(ctx, project, thread, lastRead, unread)
	}
	return nil, fmt.Errorf("Invalid option: expected one of %s", `"`+strings.Join(Methods, `"|"`)+`"`)
}
