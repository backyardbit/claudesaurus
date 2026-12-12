package projects

import (
	"errors"
	"io"
	"net/http"
	"os"
	"path/filepath"
	"reflect"
	"sort"
	"sync"
	"testing"
	"time"

	"encoding/binary"
	"encoding/json"
)

// The cases of "watching a project" in src/main/projects/stream.test.ts, on a clock moved by
// hand and connections the test plays the servers' end of.

const stream = API + "/v1/code/channels/chan_01abc/messages/stream"

// plan is how the servers answer one dial: "open" (a connection the test writes to), "offline"
// (no connection), or a refusal with a status and perhaps a Retry-After.
type plan struct {
	kind       string
	status     int
	retryAfter string
}

var (
	open    = plan{kind: "open"}
	offline = plan{kind: "offline"}
)

type dial struct {
	url     string
	headers http.Header
	writer  *io.PipeWriter
	mu      sync.Mutex
	aborted bool
}

func (d *dial) push(text string) { d.writer.Write([]byte(text)) }
func (d *dial) end()             { d.writer.Close() }
func (d *dial) wasAborted() bool {
	d.mu.Lock()
	defer d.mu.Unlock()
	return d.aborted
}

type timer struct {
	at  int64
	run func()
}

// watching is a watch on a project with its clock, its connections and what it told.
type watching struct {
	t      *testing.T
	watch  *Watch
	mu     sync.Mutex
	now    int64
	next   int
	timers map[int]timer
	plans  []plan
	dials  []*dial
	events []Event
}

func (h *watching) Now() int64 {
	h.mu.Lock()
	defer h.mu.Unlock()
	return h.now
}

func (h *watching) Random() float64 { return 1 }

func (h *watching) After(wait time.Duration, run func()) func() {
	h.mu.Lock()
	defer h.mu.Unlock()
	h.next++
	id := h.next
	h.timers[id] = timer{at: h.now + wait.Milliseconds(), run: run}
	return func() {
		h.mu.Lock()
		defer h.mu.Unlock()
		delete(h.timers, id)
	}
}

func (h *watching) Do(request *http.Request) (*http.Response, error) {
	h.mu.Lock()
	answer := open
	if len(h.plans) > 0 {
		answer, h.plans = h.plans[0], h.plans[1:]
	}
	reader, writer := io.Pipe()
	made := &dial{url: request.URL.String(), headers: request.Header, writer: writer}
	h.dials = append(h.dials, made)
	h.mu.Unlock()
	go func() {
		<-request.Context().Done()
		made.mu.Lock()
		made.aborted = true
		made.mu.Unlock()
		writer.CloseWithError(errors.New("aborted"))
	}()
	switch answer.kind {
	case "offline":
		return nil, errors.New("offline")
	case "open":
		return &http.Response{StatusCode: 200, Header: http.Header{}, Body: reader}, nil
	case "silent":
		<-request.Context().Done()
		return nil, request.Context().Err()
	}
	headers := http.Header{}
	if answer.retryAfter != "" {
		headers.Set("Retry-After", answer.retryAfter)
	}
	return &http.Response{StatusCode: answer.status, Header: headers, Body: io.NopCloser(reader)}, nil
}

func harness(t *testing.T, plans ...plan) *watching {
	t.Helper()
	h := &watching{t: t, timers: map[int]timer{}, plans: plans}
	watch, err := WatchProject(WatchOptions{
		ProjectID: "chan_01abc",
		SignIn:    signedIn,
		OnEvent: func(event Event) {
			h.mu.Lock()
			defer h.mu.Unlock()
			h.events = append(h.events, event)
		},
		HTTP:  h,
		Clock: h,
	})
	if err != nil {
		t.Fatal(err)
	}
	h.watch = watch
	t.Cleanup(watch.Stop)
	return h
}

// until waits for the watch, which works on goroutines of its own, to get somewhere.
func (h *watching) until(what string, reached func() bool) {
	h.t.Helper()
	deadline := time.Now().Add(5 * time.Second)
	for !reached() {
		if time.Now().After(deadline) {
			h.t.Fatalf("timed out waiting for %s; dials %d, events %s, waits %v", what, len(h.dialled()), h.told(), h.waits())
		}
		time.Sleep(time.Millisecond)
	}
}

// settle gives the watch a moment, for checking that something did not happen.
func (h *watching) settle() { time.Sleep(30 * time.Millisecond) }

func (h *watching) dialled() []*dial {
	h.mu.Lock()
	defer h.mu.Unlock()
	return append([]*dial(nil), h.dials...)
}

func (h *watching) dial(index int) *dial {
	h.t.Helper()
	h.until("a dial", func() bool { return len(h.dialled()) > index })
	return h.dialled()[index]
}

// told is the events so far, as the page would get them.
func (h *watching) told() string {
	h.mu.Lock()
	defer h.mu.Unlock()
	encoded, _ := json.Marshal(h.events)
	if h.events == nil {
		return "[]"
	}
	return string(encoded)
}

func (h *watching) tells(what string, want string) {
	h.t.Helper()
	h.until(what, func() bool { return h.told() == want })
}

// waits is how long each pending timer has left, shortest first.
func (h *watching) waits() []int64 {
	h.mu.Lock()
	defer h.mu.Unlock()
	left := []int64{}
	for _, pending := range h.timers {
		left = append(left, pending.at-h.now)
	}
	sort.Slice(left, func(a, b int) bool { return left[a] < left[b] })
	return left
}

func (h *watching) waiting(what string, want ...int64) {
	h.t.Helper()
	h.until(what, func() bool { return reflect.DeepEqual(h.waits(), append([]int64{}, want...)) })
}

// advance moves the clock on and runs the timers that came due.
func (h *watching) advance(milliseconds int64) {
	h.mu.Lock()
	h.now += milliseconds
	var due []func()
	for id, pending := range h.timers {
		if pending.at <= h.now {
			delete(h.timers, id)
			due = append(due, pending.run)
		}
	}
	h.mu.Unlock()
	for _, run := range due {
		run()
	}
}

const (
	liveNow = `{"projectId":"chan_01abc","type":"live","live":true}`
	dropped = `{"projectId":"chan_01abc","type":"live","live":false}`
)

func TestOpensAtTheTailSaysItIsLiveAndForwardsEvents(t *testing.T) {
	h := harness(t)
	first := h.dial(0)
	if first.url != stream+"?caught_up=true&from=tail" {
		t.Errorf("dialled %s", first.url)
	}
	if first.headers.Get("Accept") != "text/event-stream" || first.headers.Get("Authorization") != "Bearer token" || first.headers.Get("x-organization-uuid") != "org-1" {
		t.Errorf("headers %v", first.headers)
	}
	h.tells("the watch to be live", "["+liveNow+"]")
	first.push(":keepalive\n\nevent: thread_resolved\ndata: {\"thread_root_id\":\"cmsg_01abcROOT\"}\n")
	h.settle()
	if h.told() != "["+liveNow+"]" {
		t.Errorf("told of an event that is not whole: %s", h.told())
	}
	first.push("\n")
	h.tells("the event", "["+liveNow+`,{"projectId":"chan_01abc","type":"changed","threadId":"cmsg_01abcROOT"}]`)
}

func TestSaysWhenTheConnectionDropsThenResumesAfterTheLastEventItSaw(t *testing.T) {
	h := harness(t)
	first := h.dial(0)
	first.push("id: 17\nevent: caught_up\ndata: {}\n\nid: 18\nevent: session_activity\ndata: {\"session_id\":\"cse_1\",\"working\":true}\n\n")
	activity := `{"projectId":"chan_01abc","type":"activity","sessionId":"cse_1","threadId":null,"working":true}`
	h.tells("the activity", "["+liveNow+","+activity+"]")
	first.end()
	h.tells("the drop", "["+liveNow+","+activity+","+dropped+"]")
	h.waiting("the wait before the next dial", 2000)
	if len(h.dialled()) != 1 {
		t.Errorf("dialled %d times", len(h.dialled()))
	}
	h.advance(2000)
	if second := h.dial(1); second.url != stream+"?caught_up=true&from_id=18" {
		t.Errorf("dialled %s", second.url)
	}
	h.tells("the watch to be live again", "["+liveNow+","+activity+","+dropped+","+liveNow+"]")
}

func TestResumesFromTheIdTheServerNamesWhenItClosesTheStream(t *testing.T) {
	h := harness(t)
	first := h.dial(0)
	first.push("id: 3\nevent: caught_up\ndata: {}\n\nevent: stream_closing\ndata: {\"last_event_id\":\"8\",\"reason\":\"owner_changed\"}\n\n")
	first.end()
	h.waiting("the wait before the next dial", 2000)
	h.advance(2000)
	if second := h.dial(1); second.url != stream+"?caught_up=true&from_id=8" {
		t.Errorf("dialled %s", second.url)
	}
}

func TestStartsAtTheTailAgainWhenTheServerWillNotResumeFromTheIdItWasGiven(t *testing.T) {
	h := harness(t, open, plan{status: 400})
	first := h.dial(0)
	first.push("id: cmsg_01abcOLD\nevent: caught_up\ndata: {}\n\n")
	first.end()
	h.waiting("the wait before the next dial", 2000)
	h.advance(2000)
	if second := h.dial(1); second.url != stream+"?caught_up=true&from_id=cmsg_01abcOLD" {
		t.Errorf("dialled %s", second.url)
	}
	h.waiting("the wait after the refusal", 4000)
	h.advance(4000)
	if third := h.dial(2); third.url != stream+"?caught_up=true&from=tail" {
		t.Errorf("dialled %s", third.url)
	}
}

func TestRedialsAConnectionThatHasBeenSilentFor35Seconds(t *testing.T) {
	h := harness(t)
	first := h.dial(0)
	h.tells("the watch to be live", "["+liveNow+"]")
	h.advance(34_999)
	h.settle()
	if first.wasAborted() {
		t.Fatal("dropped before 35 seconds of silence")
	}
	first.push(":keepalive\n\n")
	h.waiting("the silence to be counted afresh", 35_000)
	h.advance(34_999)
	h.settle()
	if first.wasAborted() {
		t.Fatal("dropped 35 seconds after it opened, though it spoke since")
	}
	h.advance(1)
	h.until("the connection dropped", first.wasAborted)
	h.tells("the drop", "["+liveNow+","+dropped+"]")
	h.waiting("the wait before the next dial", 2000)
	h.advance(2000)
	h.dial(1)
}

func TestRedialsWhenTheServerNeverAnswersADialWithoutSayingItWasLive(t *testing.T) {
	h := harness(t, plan{kind: "silent"})
	h.dial(0)
	h.waiting("the wait for the connection to speak", 35_000)
	h.advance(35_000)
	h.waiting("the wait before the next dial", 2000)
	if h.told() != "[]" {
		t.Errorf("told %s", h.told())
	}
}

func TestWaitsLongerAfterEachFailureUpTo30SecondsAndStartsOverOnceAConnectionHasHeld(t *testing.T) {
	h := harness(t, offline, offline, offline, offline, offline, offline)
	for failure, want := range []int64{2000, 4000, 8000, 16_000, 30_000, 30_000} {
		h.dial(failure)
		h.waiting("the wait after a failure", want)
		h.advance(want)
	}
	held := h.dial(6)
	h.tells("the watch to be live", "["+liveNow+"]")
	held.end()
	h.waiting("the wait after a connection that did not hold", 30_000)
	h.advance(30_000)
	last := h.dial(7)
	h.until("the connection", func() bool { return len(h.waits()) == 1 && h.waits()[0] == 35_000 })
	last.push(":keepalive\n\n")
	h.settle()
	h.advance(20_000)
	last.push(":keepalive\n\n")
	h.waiting("the silence to be counted afresh", 35_000)
	h.advance(15_000)
	last.end()
	h.waiting("the wait after a connection that held", 2000)
}

func TestWaitsAsLongAsTheServerAsksWhenItIsBusy(t *testing.T) {
	h := harness(t, plan{status: 429, retryAfter: "60"}, plan{status: 503, retryAfter: "900"})
	h.waiting("the wait the server asked for", 60_000)
	h.advance(60_000)
	h.waiting("the longest wait it may ask for", 300_000)
	if h.told() != "[]" {
		t.Errorf("told %s", h.told())
	}
}

func TestStopsRediallingAfterThreeRefusalsInARow(t *testing.T) {
	h := harness(t, plan{status: 404}, plan{status: 403}, plan{status: 500}, plan{status: 401}, plan{status: 410}, plan{status: 404})
	for dials := 1; dials < 6; dials++ {
		h.dial(dials - 1)
		h.until("the wait before the next dial", func() bool { return len(h.waits()) == 1 })
		if len(h.dialled()) != dials {
			t.Fatalf("dialled %d times, want %d", len(h.dialled()), dials)
		}
		h.advance(h.waits()[0])
	}
	h.dial(5)
	h.settle()
	h.waiting("nothing more", []int64{}...)
	if len(h.dialled()) != 6 || h.told() != "[]" {
		t.Errorf("dialled %d times, told %s", len(h.dialled()), h.told())
	}
}

func TestClosesTheConnectionAndStaysQuietOnceStopped(t *testing.T) {
	h := harness(t)
	first := h.dial(0)
	h.tells("the watch to be live", "["+liveNow+"]")
	h.watch.Stop()
	h.until("the connection dropped", first.wasAborted)
	h.settle()
	if h.told() != "["+liveNow+"]" || len(h.waits()) != 0 {
		t.Errorf("after stopping: told %s, waits %v", h.told(), h.waits())
	}

	waiting := harness(t, offline)
	waiting.waiting("the wait before the next dial", 2000)
	waiting.watch.Stop()
	if len(waiting.waits()) != 0 || len(waiting.dialled()) != 1 {
		t.Errorf("after stopping: waits %v, dialled %d times", waiting.waits(), len(waiting.dialled()))
	}
}

func TestRefusesToWatchAnIdThatIsNotAProjects(t *testing.T) {
	_, err := WatchProject(WatchOptions{ProjectID: "../sessions", SignIn: signedIn, OnEvent: func(Event) {}})
	if err == nil || err.Error() != "That is not a project id." {
		t.Errorf("err = %v", err)
	}
}

// The case of src/main/projects/links.test.ts that is not in the recorded ones.
func TestOpensATabInTheBrowserBesideItOrSplitsANewOneWhenThatFails(t *testing.T) {
	var asked [][]string
	if err := OpenInTerminalBrowser("https://claude.ai/a", func(args []string) error {
		asked = append(asked, args)
		return nil
	}); err != nil {
		t.Fatal(err)
	}
	if !reflect.DeepEqual(asked, [][]string{{"new-tab", "https://claude.ai/a"}}) {
		t.Errorf("asked %q", asked)
	}
	var retried [][]string
	if err := OpenInTerminalBrowser("https://claude.ai/a", func(args []string) error {
		retried = append(retried, args)
		if args[0] == "new-tab" {
			return errors.New("several browsers are open here")
		}
		return nil
	}); err != nil {
		t.Fatal(err)
	}
	if !reflect.DeepEqual(retried, [][]string{{"new-tab", "https://claude.ai/a"}, {"open", "https://claude.ai/a", "--split", "right"}}) {
		t.Errorf("retried %q", retried)
	}
}

// asar packs files as Electron's archives do: see asar.go for the layout.
func asar(t *testing.T, header string, files ...string) string {
	t.Helper()
	padded := (len(header) + 3) / 4 * 4
	var archive []byte
	word := func(value int) { archive = binary.LittleEndian.AppendUint32(archive, uint32(value)) }
	word(4)
	word(8 + padded)
	word(4 + padded)
	word(len(header))
	archive = append(archive, header...)
	archive = append(archive, make([]byte, padded-len(header))...)
	for _, content := range files {
		archive = append(archive, content...)
	}
	file := filepath.Join(t.TempDir(), "app.asar")
	if err := os.WriteFile(file, archive, 0o644); err != nil {
		t.Fatal(err)
	}
	return file
}

// The Claude app keeps the font for project icons inside its archive, where only Electron can
// read it as a file.
func TestAFileIsReadOutOfAnElectronArchive(t *testing.T) {
	archive := asar(t, `{"files":{"package.json":{"size":2,"offset":"0"},"resources":{"files":{"frame":{"files":{"font.woff2":{"size":5,"offset":"2"},"loose.bin":{"size":9,"unpacked":true}}}}}}}`, "{}", "wOF2!")
	font, err := readFromAsar(archive, []string{"resources", "frame", "font.woff2"})
	if err != nil || string(font) != "wOF2!" {
		t.Errorf("font %q, %v", font, err)
	}
	if manifest, err := readFromAsar(archive, []string{"package.json"}); err != nil || string(manifest) != "{}" {
		t.Errorf("manifest %q, %v", manifest, err)
	}
	for _, missing := range [][]string{{"resources", "nope"}, {"resources"}, {"package.json", "x"}, {"resources", "frame", "loose.bin"}} {
		if _, err := readFromAsar(archive, missing); err == nil {
			t.Errorf("read %q", missing)
		}
	}
	notOne := filepath.Join(t.TempDir(), "app.asar")
	os.WriteFile(notOne, []byte("this is not an archive at all"), 0o644)
	if _, err := readFromAsar(notOne, []string{"package.json"}); err == nil {
		t.Error("read a file out of what is no archive")
	}
}
