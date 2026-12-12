package app

import (
	"context"
	"encoding/json"
	"errors"
	"io"
	"net/http"
	"reflect"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/backyardbit/claudesaurus/go/internal/agent"
	"github.com/backyardbit/claudesaurus/go/internal/launcher"
	"github.com/backyardbit/claudesaurus/go/internal/page"
	"github.com/backyardbit/claudesaurus/go/internal/projects"
	"github.com/backyardbit/claudesaurus/go/internal/protocol"
	"github.com/backyardbit/claudesaurus/go/internal/rex"
	"github.com/backyardbit/claudesaurus/go/internal/rex/rextest"
)

// fakePage is a page that only notes what the main process does with it.
type fakePage struct {
	mu      sync.Mutex
	did     []string
	stopped bool
}

func (p *fakePage) note(what string) {
	p.mu.Lock()
	defer p.mu.Unlock()
	p.did = append(p.did, what)
}

func (p *fakePage) Post(channel string, value any) {
	encoded, _ := protocol.Marshal(value)
	p.note("post " + channel + " " + string(encoded))
}
func (p *fakePage) SetTitle(title string)               { p.note("title " + title) }
func (p *fakePage) SetClipboard(text string)            { p.note("clipboard " + text) }
func (p *fakePage) SetDrawing(drawing protocol.Drawing) { p.note("drawing " + string(drawing)) }
func (p *fakePage) Theme() *agent.TerminalTheme         { return nil }
func (p *fakePage) Run(context.Context, page.Handler) error {
	return nil
}
func (p *fakePage) Stop() {
	p.mu.Lock()
	defer p.mu.Unlock()
	p.stopped = true
	p.did = append(p.did, "stop")
}

func (p *fakePage) take() []string {
	p.mu.Lock()
	defer p.mu.Unlock()
	did := p.did
	p.did = nil
	return did
}

type fakeWatch struct {
	project string
	options projects.WatchOptions
	viewer  *viewerBench
}

func (w *fakeWatch) Stop() { w.viewer.page.note("stopped watching " + w.project) }

// viewerBench is a Projects viewer with a page, a terminal, a Rex and servers that are all
// stand-ins.
type viewerBench struct {
	t       *testing.T
	viewer  *projectsViewer
	page    *fakePage
	rex     *rextest.Fake
	written []string
	watches []*fakeWatch
	// mu guards browser, which links are added to from the goroutines that open them.
	mu      sync.Mutex
	browser []string
	asked   []string
}

func (b *viewerBench) Do(request *http.Request) (*http.Response, error) {
	b.asked = append(b.asked, request.Method+" "+request.URL.Path)
	return &http.Response{StatusCode: 200, Header: http.Header{}, Body: io.NopCloser(strings.NewReader(`{"data":[{"id":"chan_01abc","name":"Reports","has_unread":true,"needs_attention_thread_count":2},{"id":"chan_02","name":"Old","archived_at":"2026-11-01"}]}`))}, nil
}

// browsed is the links opened in the terminal browser so far.
func (b *viewerBench) browsed() []string {
	b.mu.Lock()
	defer b.mu.Unlock()
	return append([]string(nil), b.browser...)
}

func newViewer(t *testing.T, readOnly bool, args ...string) *viewerBench {
	b := &viewerBench{t: t, page: &fakePage{}, rex: &rextest.Fake{}}
	b.viewer = &projectsViewer{
		session: launcher.ProjectsSession{Session: launcher.Session{Args: args}, ReadOnly: readOnly},
		page:    b.page,
		client: &projects.Client{
			HTTP:   b,
			SignIn: func() (projects.SignIn, error) { return projects.SignIn{AccessToken: "t", OrganizationID: "o"}, nil },
		},
		rex:   &rex.Client{Runner: b.rex, Block: "block:me"},
		write: func(sequence string) { b.written = append(b.written, sequence) },
		watchProject: func(options projects.WatchOptions) (stopper, error) {
			if _, err := projects.ProjectPath(options.ProjectID); err != nil {
				return nil, err
			}
			watch := &fakeWatch{project: options.ProjectID, options: options, viewer: b}
			b.watches = append(b.watches, watch)
			return watch, nil
		},
		openInTerm: func(link string) error {
			b.mu.Lock()
			b.browser = append(b.browser, link)
			b.mu.Unlock()
			if strings.Contains(link, "fails") {
				return errors.New("no terminal browser")
			}
			return nil
		},
		iconFont: func() string { return "file:///cache/fonts/anthropicons.woff2" },
	}
	return b
}

func raw(values ...string) []json.RawMessage {
	args := make([]json.RawMessage, len(values))
	for i, value := range values {
		args[i] = json.RawMessage(value)
	}
	return args
}

func (b *viewerBench) invoke(args ...string) (string, error) {
	b.t.Helper()
	result, err := b.viewer.handler().Invoke(context.Background(), page.ChannelProjects, raw(args...))
	if err != nil {
		return "", err
	}
	encoded, _ := protocol.Marshal(result)
	return string(encoded), nil
}

func (b *viewerBench) send(args ...string) {
	b.viewer.handler().Receive(page.ChannelProjects, raw(args...))
}

func TestTheProjectsPageStartsWithTheProjectItWasOpenedOnAndCallsTheClient(t *testing.T) {
	b := newViewer(t, false, "--flag", "chan_01abc", "chan_02")
	if got, err := b.invoke(`"start"`); err != nil || got != `{"projectId":"chan_01abc","iconFont":"file:///cache/fonts/anthropicons.woff2"}` {
		t.Errorf("start = %s, %v", got, err)
	}
	none := newViewer(t, false, "chan_/../x")
	none.viewer.iconFont = func() string { return "" }
	if got, err := none.invoke(`"start"`); err != nil || got != `{"projectId":null,"iconFont":null}` {
		t.Errorf("start = %s, %v", got, err)
	}

	listed, err := b.invoke(`"call"`, `"list"`, `{}`)
	if err != nil || !strings.HasPrefix(listed, `[{"id":"chan_01abc","name":"Reports",`) || !reflect.DeepEqual(b.asked, []string{"GET /v1/code/channels"}) {
		t.Errorf("list = %s, %v; asked %q", listed, err, b.asked)
	}
	for _, refused := range []struct {
		args []string
		want string
	}{
		{[]string{`"erase"`}, "No such request: erase"},
		{[]string{`"call"`, `"timeline"`, `{}`}, "That is not a request timeline takes."},
		{[]string{`"call"`, `"timeline"`}, "That is not a request timeline takes."},
		{[]string{`"call"`, `"drop"`, `{}`}, `Invalid option: expected one of "list"|"timeline"|"threadRoots"|"thread"|"pullRequests"|"artifacts"|"files"|"openFile"|"openOutput"|"routines"|"settings"|"send"|"choose"|"press"|"updateThread"|"markRead"`},
	} {
		if _, err := b.invoke(refused.args...); err == nil || err.Error() != refused.want {
			t.Errorf("%q: err = %v, want %q", refused.args, err, refused.want)
		}
	}
	if _, err := b.viewer.handler().Invoke(context.Background(), page.ChannelPR, raw(`"target"`)); err == nil {
		t.Error("the Projects page was answered on the pull request channel")
	}
}

func TestAPaneOpenedReadOnlySendsNothing(t *testing.T) {
	b := newViewer(t, true)
	for _, method := range []string{"send", "choose", "press", "updateThread", "markRead"} {
		_, err := b.invoke(`"call"`, `"`+method+`"`, `{"projectId":"chan_01abc"}`)
		var refused *projects.RequestError
		if !errors.As(err, &refused) || refused.Message != "This pane was opened read-only, so nothing was sent." {
			t.Errorf("%s: err = %v", method, err)
		}
	}
	if _, err := b.invoke(`"call"`, `"list"`, `{}`); err != nil {
		t.Errorf("reading was refused too: %v", err)
	}
	if len(b.asked) != 1 {
		t.Errorf("the servers were asked %q", b.asked)
	}
}

func TestThePageReportsItsStatusCopiesAndOpensLinks(t *testing.T) {
	b := newViewer(t, false)
	b.send(`"report"`, `{"state":"working","message":"Drafting the summary"}`)
	b.send(`"report"`, `{"state":"working","message":null}`)
	b.send(`"report"`, `{"state":"blocked","message":null}`)
	b.send(`"report"`, `{"state":"blocked","message":"Ship today?"}`)
	b.send(`"report"`, `{"state":"idle","message":"ignored"}`)
	b.send(`"report"`, `{"state":"done","message":null}`)
	b.send(`"report"`, `{"state":"idle"}`)
	b.send(`"report"`, `"idle"`)
	want := []string{
		agent.EncodeStatus(agent.StatusReport{State: "working", Message: "Drafting the summary"}, ""),
		agent.EncodeStatus(agent.StatusReport{State: "working"}, ""),
		agent.EncodeStatus(agent.StatusReport{State: "blocked", Message: "A thread is waiting on you"}, ""),
		agent.EncodeStatus(agent.StatusReport{State: "blocked", Message: "Ship today?"}, ""),
		agent.EncodeStatus(agent.StatusReport{State: "idle"}, ""),
	}
	if !reflect.DeepEqual(b.written, want) {
		t.Errorf("wrote %q\nwant %q", b.written, want)
	}

	b.send(`"copy"`, `"a <b>"`)
	b.send(`"copy"`, `5`)
	b.send(`"copy"`)
	if got := b.page.take(); !reflect.DeepEqual(got, []string{"clipboard a <b>"}) {
		t.Errorf("the page did %q", got)
	}

	// A claude.ai page goes to the terminal browser; anything else, or that when it fails, to
	// the computer the user sits at; and a link that is none is not opened.
	wait := func(what string, reached func() bool) {
		t.Helper()
		for deadline := time.Now().Add(5 * time.Second); !reached(); time.Sleep(time.Millisecond) {
			if time.Now().After(deadline) {
				t.Fatalf("timed out waiting for %s", what)
			}
		}
	}
	b.send(`"open"`, `"https://claude.ai/artifact/a1"`)
	wait("the terminal browser", func() bool { return len(b.browsed()) == 1 })
	b.send(`"open"`, `"https://github.com/acme/site/pull/12"`)
	wait("the user's browser", func() bool { return len(b.rex.Called("open https://github.com/acme/site/pull/12")) == 1 })
	b.send(`"open"`, `"https://claude.ai/fails"`)
	wait("the user's browser", func() bool { return len(b.rex.Called("open https://claude.ai/fails")) == 1 })
	for _, none := range []string{`"http://claude.ai/x"`, `"https://a b"`, `"javascript:alert(1)"`, `7`, `"https://x y"`} {
		b.send(`"open"`, none)
	}
	time.Sleep(20 * time.Millisecond)
	if len(b.browsed()) != 2 || len(b.rex.Calls()) != 2 {
		t.Errorf("opened %q in the terminal browser and %q through Rex", b.browsed(), b.rex.Calls())
	}
	b.rex.Reply = func([]string) ([]byte, error) { return nil, &rex.ExitError{Code: 1, Stderr: "no client"} }
	b.send(`"open"`, `"https://example.com/x"`)
	wait("the link on the clipboard", func() bool {
		return reflect.DeepEqual(b.page.take(), []string{"clipboard https://example.com/x"})
	})
}

func TestThePageWatchesOneProjectAtATimeAndClosingStopsIt(t *testing.T) {
	b := newViewer(t, false)
	b.send(`"watch"`, `"chan_01abc"`)
	b.send(`"watch"`, `"chan_01abc"`)
	if len(b.watches) != 1 {
		t.Fatalf("watching %d times", len(b.watches))
	}
	// What the watch sees goes to the page.
	b.watches[0].options.OnEvent(projects.Event{ProjectID: "chan_01abc", Type: "live", Live: true})
	if got := b.page.take(); !reflect.DeepEqual(got, []string{`post claudesaurus:projects:event {"projectId":"chan_01abc","type":"live","live":true}`}) {
		t.Errorf("the page did %q", got)
	}
	b.send(`"watch"`, `"chan_02"`)
	b.send(`"watch"`, `"../sessions"`)
	b.send(`"watch"`, `5`)
	b.send(`"watch"`)
	if got := b.page.take(); !reflect.DeepEqual(got, []string{"stopped watching chan_01abc", "stopped watching chan_02"}) || len(b.watches) != 2 {
		t.Errorf("the page did %q, watching %d times", got, len(b.watches))
	}
	b.send(`"watch"`, `"chan_01abc"`)
	b.send(`"watch"`, `null`)
	if got := b.page.take(); !reflect.DeepEqual(got, []string{"stopped watching chan_01abc"}) {
		t.Errorf("the page did %q", got)
	}

	b.viewer.handler().Focus(false)
	b.send(`"watch"`, `"chan_02"`)
	b.send(`"quit"`)
	if got := b.page.take(); !reflect.DeepEqual(got, []string{"post claudesaurus:projects:focus false", "stopped watching chan_02", "stop"}) {
		t.Errorf("the page did %q", got)
	}
	if !reflect.DeepEqual(b.written, []string{agent.ClearStatus}) {
		t.Errorf("wrote %q", b.written)
	}
}

// What the chat's /project menu lists.
func TestTheChatListsTheProjectsThatAreNotClosedOrTheProblem(t *testing.T) {
	b := newViewer(t, false)
	listed := listProjects(context.Background(), b.viewer.client, b.viewer.iconFont)
	encoded, _ := protocol.EncodeMainMessage(listed)
	want := `{"type":"projects","projects":[{"id":"chan_01abc","name":"Reports","icon":null,"color":null,"hasUnread":true,"waitingCount":2,"lastActivityAt":null}],"problem":null,"iconFont":"file:///cache/fonts/anthropicons.woff2"}`
	if string(encoded) != want {
		t.Errorf("listed %s", encoded)
	}
	signedOut := &projects.Client{SignIn: func() (projects.SignIn, error) {
		return projects.SignIn{}, &projects.SignInError{Message: "Claude Code is not signed in to claude.ai. Run `claude` and /login, then reopen this."}
	}}
	encoded, _ = protocol.EncodeMainMessage(listProjects(context.Background(), signedOut, b.viewer.iconFont))
	want = "{\"type\":\"projects\",\"projects\":null,\"problem\":\"Claude Code is not signed in to claude.ai. Run `claude` and /login, then reopen this.\",\"iconFont\":null}"
	if string(encoded) != want {
		t.Errorf("listed %s", encoded)
	}
}
