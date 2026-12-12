package projects

import (
	"bytes"
	"context"
	"encoding/json"
	"io"
	"net/http"
	"os"
	"path/filepath"
	"reflect"
	"sort"
	"strings"
	"sync"
	"testing"

	"github.com/backyardbit/claudesaurus/go/internal/protocol"
)

// The files of testdata were written by the TypeScript: cases.gen.mjs runs the cases of
// src/main/projects/api.test.ts and stream.test.ts, and others at the edges of what the
// servers may send, through src/main/projects and records what comes out. Each test here puts
// the same cases through this package and expects the same.

func cases[T any](t *testing.T, name string) []T {
	t.Helper()
	content, err := os.ReadFile(filepath.Join("testdata", name))
	if err != nil {
		t.Fatal(err)
	}
	var read []T
	for _, line := range strings.Split(strings.TrimSpace(string(content)), "\n") {
		var one T
		if err := json.Unmarshal([]byte(line), &one); err != nil {
			t.Fatalf("%s: %v in %s", name, err, line)
		}
		read = append(read, one)
	}
	return read
}

// same reports whether a value encodes to the JSON the TypeScript wrote, key order aside.
func same(t *testing.T, got any, want json.RawMessage) bool {
	t.Helper()
	encoded, err := protocol.Marshal(got)
	if err != nil {
		t.Fatal(err)
	}
	var a, b any
	if json.Unmarshal(encoded, &a) != nil || json.Unmarshal(want, &b) != nil {
		t.Fatalf("not JSON: %s or %s", encoded, want)
	}
	return reflect.DeepEqual(a, b)
}

func shorten(text []byte) string {
	if len(text) > 1500 {
		return string(text[:1500]) + "…"
	}
	return string(text)
}

func expect(t *testing.T, what string, got any, want json.RawMessage) {
	t.Helper()
	if !same(t, got, want) {
		encoded, _ := protocol.Marshal(got)
		t.Errorf("%s\n got %s\nwant %s", what, shorten(encoded), shorten(want))
	}
}

type recordedRequest struct {
	URL           string          `json:"url"`
	Method        string          `json:"method"`
	Authorization *string         `json:"authorization"`
	Organization  *string         `json:"organization"`
	Version       *string         `json:"version"`
	Beta          *string         `json:"beta"`
	ContentType   *string         `json:"contentType"`
	Body          json.RawMessage `json:"body"`
	Answer        int             `json:"answer"`
}

type recordedAnswer struct {
	Status int             `json:"status"`
	Body   json.RawMessage `json:"body"`
	Raw    *string         `json:"raw"`
}

// replay is the servers of a recorded case: it answers each request as the request to the same
// address was answered when the TypeScript made it, and notes what was asked.
type replay struct {
	t       *testing.T
	answers []recordedAnswer
	asked   []recordedRequest

	mu   sync.Mutex
	made []recordedRequest
	used map[int]bool
}

func header(request *http.Request, name string) *string {
	if values := request.Header.Values(name); len(values) > 0 {
		joined := strings.Join(values, ", ")
		return &joined
	}
	return nil
}

func (r *replay) Do(request *http.Request) (*http.Response, error) {
	r.mu.Lock()
	defer r.mu.Unlock()
	made := recordedRequest{
		URL: request.URL.String(), Method: request.Method,
		Authorization: header(request, "Authorization"), Organization: header(request, "x-organization-uuid"),
		Version: header(request, "anthropic-version"), Beta: header(request, "anthropic-beta"),
		ContentType: header(request, "Content-Type"), Body: json.RawMessage("null"),
	}
	if request.Body != nil {
		if sent, _ := io.ReadAll(request.Body); len(sent) > 0 {
			made.Body = sent
		}
	}
	// Two requests of one call may be made at once; the address says which is which.
	index := -1
	for i, recorded := range r.asked {
		if !r.used[i] && recorded.URL == made.URL && recorded.Method == made.Method {
			index = i
			break
		}
	}
	answer := recordedAnswer{}
	if index >= 0 {
		r.used[index] = true
		made.Answer = r.asked[index].Answer
		if made.Answer < len(r.answers) {
			answer = r.answers[made.Answer]
		}
	} else {
		made.Answer = -1
	}
	r.made = append(r.made, made)
	status := answer.Status
	if status == 0 {
		status = 200
	}
	text := string(answer.Body)
	if answer.Raw != nil {
		text = *answer.Raw
	}
	return &http.Response{StatusCode: status, Header: http.Header{}, Body: io.NopCloser(strings.NewReader(text))}, nil
}

func signedIn() (SignIn, error) { return SignIn{AccessToken: "token", OrganizationID: "org-1"}, nil }

func TestTheClientAsksAndAnswersAsTheTypeScriptClientDoes(t *testing.T) {
	recorded := cases[struct {
		Name    string            `json:"name"`
		Method  string            `json:"method"`
		Input   json.RawMessage   `json:"input"`
		Answers []recordedAnswer  `json:"answers"`
		Asked   []recordedRequest `json:"asked"`
		Result  json.RawMessage   `json:"result"`
		Error   *string           `json:"error"`
	}](t, "api.jsonl")
	if len(recorded) < 60 {
		t.Fatalf("only %d cases", len(recorded))
	}
	for _, c := range recorded {
		servers := &replay{t: t, answers: c.Answers, asked: c.Asked, used: map[int]bool{}}
		client := &Client{SignIn: signedIn, HTTP: servers}
		result, err := client.Call(context.Background(), c.Method, c.Input)
		switch {
		case c.Error != nil:
			if err == nil || err.Error() != *c.Error {
				t.Errorf("%s: err = %v, want %q", c.Name, err, *c.Error)
			}
		case err != nil:
			t.Errorf("%s: %v", c.Name, err)
		default:
			want := c.Result
			if want == nil {
				want = json.RawMessage("null")
			}
			expect(t, c.Name, result, want)
		}
		// What was asked, in whatever order two requests made at once went out.
		order := func(requests []recordedRequest) []recordedRequest {
			sorted := append([]recordedRequest(nil), requests...)
			sort.SliceStable(sorted, func(a, b int) bool {
				if sorted[a].Answer != sorted[b].Answer {
					return sorted[a].Answer < sorted[b].Answer
				}
				return sorted[a].URL < sorted[b].URL
			})
			return sorted
		}
		made, want := order(servers.made), order(c.Asked)
		if len(made) != len(want) {
			t.Errorf("%s: asked %d times, want %d: %+v", c.Name, len(made), len(want), made)
			continue
		}
		for i := range want {
			body := want[i].Body
			if body == nil {
				body = json.RawMessage("null")
			}
			sameBody := same(t, made[i].Body, body)
			made[i].Body, want[i].Body = nil, nil
			if !reflect.DeepEqual(made[i], want[i]) || !sameBody {
				a, _ := json.Marshal(made[i])
				b, _ := json.Marshal(want[i])
				t.Errorf("%s: request %d (bodies alike: %v)\n got %s\nwant %s", c.Name, i, sameBody, a, b)
			}
		}
	}
}

func TestAFileThatIsTooLongIsCut(t *testing.T) {
	long := strings.Repeat("x", 400_001)
	body, _ := json.Marshal(map[string]string{"type": "text", "content": long})
	servers := &replay{t: t, used: map[int]bool{}, answers: []recordedAnswer{{Body: body}},
		asked: []recordedRequest{{URL: API + "/v1/code/channels/chan_01abc/files:open", Method: "POST"}}}
	client := &Client{SignIn: signedIn, HTTP: servers}
	preview, err := client.OpenFile(context.Background(), "chan_01abc", "out/big.log")
	if err != nil {
		t.Fatal(err)
	}
	encoded, _ := protocol.Marshal(preview)
	var read struct {
		Filename, Kind, Content string
		Truncated               bool
	}
	json.Unmarshal(encoded, &read)
	if read.Filename != "big.log" || read.Kind != "text" || !read.Truncated || len(read.Content) != 400_000 {
		t.Errorf("preview: %s %s %v %d", read.Filename, read.Kind, read.Truncated, len(read.Content))
	}
}

func TestACallThatIsNotOneOfTheMethodsIsRefused(t *testing.T) {
	client := &Client{SignIn: signedIn, HTTP: &replay{t: t, used: map[int]bool{}}}
	if _, err := client.Call(context.Background(), "erase", json.RawMessage(`{}`)); err == nil || !strings.HasPrefix(err.Error(), `Invalid option: expected one of "list"|"timeline"|`) {
		t.Errorf("err = %v", err)
	}
	if len(Methods) != 16 || !Writes["send"] || Writes["list"] || len(Writes) != 5 {
		t.Errorf("methods %q, writes %v", Methods, Writes)
	}
}

func TestARequestThatIsNotInAMethodsFormIsRefusedBeforeAnythingIsAsked(t *testing.T) {
	recorded := cases[struct {
		Method string          `json:"method"`
		Input  json.RawMessage `json:"input"`
		OK     bool            `json:"ok"`
	}](t, "inputs.jsonl")
	for _, c := range recorded {
		servers := &replay{t: t, used: map[int]bool{}}
		client := &Client{SignIn: signedIn, HTTP: servers}
		_, err := client.Call(context.Background(), c.Method, c.Input)
		refusedAsInput := err != nil && err.Error() == "That is not a request "+c.Method+" takes."
		if refusedAsInput == c.OK {
			t.Errorf("%s %s: taken %v, want %v (%v)", c.Method, c.Input, !refusedAsInput, c.OK, err)
		}
		if refusedAsInput && len(servers.made) != 0 {
			t.Errorf("%s %s: asked the servers all the same", c.Method, c.Input)
		}
	}
}

func TestANoticeIsReadAsTheTypeScriptReadsIt(t *testing.T) {
	recorded := cases[struct {
		Body     string          `json:"body"`
		Decision json.RawMessage `json:"decision"`
		Card     json.RawMessage `json:"card"`
		Notice   json.RawMessage `json:"notice"`
	}](t, "notices.jsonl")
	if len(recorded) < 50 {
		t.Fatalf("only %d cases", len(recorded))
	}
	for _, c := range recorded {
		expect(t, "the notice of "+c.Body+" with "+string(c.Decision)+" and "+string(c.Card), NoticeOf(c.Body, c.Decision, c.Card), c.Notice)
	}
}

func TestAMessageIsReadAsTheTypeScriptReadsIt(t *testing.T) {
	recorded := cases[struct {
		Raw     json.RawMessage `json:"raw"`
		Message json.RawMessage `json:"message"`
	}](t, "messages.jsonl")
	for _, c := range recorded {
		message, ok := MessageOf(c.Raw)
		if isMessage := !bytes.Equal(c.Message, []byte("null")); ok != isMessage {
			t.Errorf("%s: read %v, want %v", c.Raw, ok, isMessage)
			continue
		}
		if ok {
			expect(t, "the message of "+string(c.Raw), message, c.Message)
		}
	}
}

func TestTheStreamsFramesAreReadAsTheTypeScriptReadsThem(t *testing.T) {
	recorded := cases[struct {
		Before string `json:"before"`
		Chunk  string `json:"chunk"`
		Frames []struct {
			ID    *string `json:"id"`
			Event string  `json:"event"`
			Data  string  `json:"data"`
		} `json:"frames"`
		Rest string `json:"rest"`
	}](t, "frames.jsonl")
	if len(recorded) < 150 {
		t.Fatalf("only %d cases", len(recorded))
	}
	for _, c := range recorded {
		frames, rest := ReadFrames(c.Before, c.Chunk)
		if rest != c.Rest {
			t.Errorf("%q + %q: left %q, want %q", c.Before, c.Chunk, rest, c.Rest)
		}
		if len(frames) != len(c.Frames) {
			t.Errorf("%q + %q: %d frames, want %d", c.Before, c.Chunk, len(frames), len(c.Frames))
			continue
		}
		for j, want := range c.Frames {
			got := frames[j]
			if !reflect.DeepEqual(got.ID, want.ID) || got.Event != want.Event || got.Data != want.Data {
				t.Errorf("%q + %q: frame %d = %+v, want %+v", c.Before, c.Chunk, j, got, want)
			}
		}
	}
}

func TestAnEventIsReadAsTheTypeScriptReadsIt(t *testing.T) {
	recorded := cases[struct {
		Frame struct {
			ID    *string `json:"id"`
			Event string  `json:"event"`
			Data  string  `json:"data"`
		} `json:"frame"`
		Event json.RawMessage `json:"event"`
	}](t, "events.jsonl")
	for _, c := range recorded {
		event, ok := EventOf("chan_01abc", Frame{ID: c.Frame.ID, Event: c.Frame.Event, Data: c.Frame.Data})
		if means := !bytes.Equal(c.Event, []byte("null")); ok != means {
			t.Errorf("%s %s: an event %v, want %v", c.Frame.Event, c.Frame.Data, ok, means)
			continue
		}
		if ok {
			expect(t, "the event of "+c.Frame.Event+" "+c.Frame.Data, event, c.Event)
		}
	}
}

func TestClaudeCodesSignInIsReadAsTheTypeScriptReadsIt(t *testing.T) {
	recorded := cases[struct {
		Credentials string `json:"credentials"`
		Account     string `json:"account"`
		Now         int64  `json:"now"`
		SignIn      *struct {
			AccessToken    string `json:"accessToken"`
			OrganizationID string `json:"organizationId"`
		} `json:"signIn"`
		Error *string `json:"error"`
	}](t, "signin.jsonl")
	for _, c := range recorded {
		signIn, err := ParseSignIn(c.Credentials, c.Account, c.Now)
		if c.Error != nil {
			var refused *SignInError
			if err == nil || err.Error() != *c.Error || !asSignInError(err, &refused) {
				t.Errorf("%s / %s: err = %v, want %q", c.Credentials, c.Account, err, *c.Error)
			}
			continue
		}
		if err != nil || signIn.AccessToken != c.SignIn.AccessToken || signIn.OrganizationID != c.SignIn.OrganizationID {
			t.Errorf("%s / %s: %+v, %v", c.Credentials, c.Account, signIn, err)
		}
	}
}

func asSignInError(err error, target **SignInError) bool {
	refused, ok := err.(*SignInError)
	*target = refused
	return ok
}

func TestTheWaitBeforeDiallingAgainIsTheTypeScripts(t *testing.T) {
	for _, c := range cases[struct {
		Attempt int     `json:"attempt"`
		Random  float64 `json:"random"`
		Delay   float64 `json:"delay"`
	}](t, "delays.jsonl") {
		if got := RedialDelay(c.Attempt, c.Random); got != c.Delay {
			t.Errorf("RedialDelay(%d, %v) = %v, want %v", c.Attempt, c.Random, got, c.Delay)
		}
	}
}

func TestWhereAProjectLinkOpens(t *testing.T) {
	for _, c := range cases[struct {
		URL   string `json:"url"`
		Opens bool   `json:"opens"`
	}](t, "links.jsonl") {
		if got := OpensInTerminalBrowser(c.URL); got != c.Opens {
			t.Errorf("OpensInTerminalBrowser(%q) = %v, want %v", c.URL, got, c.Opens)
		}
	}
}
