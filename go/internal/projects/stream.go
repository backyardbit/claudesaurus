package projects

import (
	"context"
	"math"
	"math/rand/v2"
	"net/http"
	"regexp"
	"strings"
	"sync"
	"time"

	"github.com/backyardbit/claudesaurus/go/internal/jsfmt"
	"github.com/backyardbit/claudesaurus/go/internal/protocol"
)

// src/main/projects/stream.ts: following a project as it changes, over the servers' stream of
// events.

const (
	quietLimit        = 35_000 * time.Millisecond
	settledAfter      = 35_000
	firstDelay        = 2_000.0
	longestDelay      = 30_000.0
	longestRetryAfter = 300_000.0
	refusalsAllowed   = 3
)

var streamRefusals = map[int]bool{401: true, 403: true, 404: true, 410: true}

var threadEvents = map[string]bool{
	"channel_message_updated":   true,
	"channel_message_reactions": true,
	"channel_message_deleted":   true,
	"thread_deleted":            true,
	"thread_resolved":           true,
	"thread_session_bound":      true,
}

// Frame is one event of the stream as it is written: its id, if it has one, its name and its
// data.
type Frame struct {
	ID    *string
	Event string
	Data  string
}

var lineEnd = regexp.MustCompile(`\r\n?`)

// ReadFrames takes the next chunk of the stream, after what an earlier chunk left unfinished,
// and returns the events that are complete now and what is left for the next chunk.
func ReadFrames(pending, chunk string) (frames []Frame, rest string) {
	joined := pending + chunk
	// A carriage return at the very end may be half of a line end.
	held := ""
	if strings.HasSuffix(joined, "\r") {
		held = "\r"
	}
	blocks := strings.Split(lineEnd.ReplaceAllString(joined[:len(joined)-len(held)], "\n"), "\n\n")
	rest = blocks[len(blocks)-1]
	frames = []Frame{}
	for _, block := range blocks[:len(blocks)-1] {
		var id, event *string
		var data []string
		for _, line := range strings.Split(block, "\n") {
			colon := strings.Index(line, ":")
			if colon == 0 || line == "" {
				continue
			}
			field, value := line, ""
			if colon > 0 {
				field, value = line[:colon], strings.TrimPrefix(line[colon+1:], " ")
			}
			switch field {
			case "id":
				id = &value
			case "event":
				event = &value
			case "data":
				data = append(data, value)
			}
		}
		if id == nil && event == nil && data == nil {
			continue
		}
		frame := Frame{ID: id, Event: "message", Data: strings.Join(data, "\n")}
		if event != nil {
			frame.Event = *event
		}
		frames = append(frames, frame)
	}
	return frames, rest + held
}

// Event is something that happened in a project, as the page is told: a new message, a change
// to a thread (or to something unnamed), a session starting or stopping work, or the watch
// itself going live or dropping.
type Event struct {
	ProjectID string
	// Type is "message", "changed", "activity" or "live".
	Type      string
	Message   *Message
	ThreadID  *string
	SessionID string
	Working   bool
	Live      bool
}

// MarshalJSON writes the event as src/shared/projects.ts describes it.
func (e Event) MarshalJSON() ([]byte, error) {
	event := protocol.Object{{Key: "projectId", Value: e.ProjectID}, {Key: "type", Value: e.Type}}
	switch e.Type {
	case "message":
		event = append(event, member{Key: "message", Value: e.Message})
	case "changed":
		event = append(event, member{Key: "threadId", Value: nullable(e.ThreadID)})
	case "activity":
		event = append(event,
			member{Key: "sessionId", Value: e.SessionID},
			member{Key: "threadId", Value: nullable(e.ThreadID)},
			member{Key: "working", Value: e.Working})
	case "live":
		event = append(event, member{Key: "live", Value: e.Live})
	}
	return protocol.Marshal(event)
}

// EventOf is what a frame of the stream means for the page, and false for one that means
// nothing to it.
func EventOf(project string, frame Frame) (Event, bool) {
	name := strings.TrimPrefix(frame.Event, "private_")
	data := parsed(frame.Data)
	fields, isObject := asObject(data)
	switch {
	case name == "channel_message":
		if message, ok := MessageOf(data); ok {
			return Event{ProjectID: project, Type: "message", Message: &message}, true
		}
		return Event{ProjectID: project, Type: "changed"}, true
	case threadEvents[name]:
		return Event{ProjectID: project, Type: "changed", ThreadID: textOf(fields["thread_root_id"])}, true
	case name == "session_activity":
		session, _ := stringOf(fields["session_id"])
		if !isObject || session == "" {
			return Event{}, false
		}
		return Event{
			ProjectID: project, Type: "activity", SessionID: session,
			ThreadID: textOf(fields["thread_root_id"]), Working: flagOf(fields["working"]),
		}, true
	}
	return Event{}, false
}

// RedialDelay is how long to wait before dialling again after a number of failures in a row, in
// milliseconds: two seconds doubled each time up to thirty, of which random (from 0 to 1)
// picks between half and the whole.
func RedialDelay(attempt int, random float64) float64 {
	whole := math.Min(firstDelay*math.Pow(2, float64(attempt)), longestDelay)
	return whole/2 + whole/2*random
}

// StreamClock tells the time and runs calls later, so that tests can move time by hand.
type StreamClock interface {
	// Now is the time in milliseconds.
	Now() int64
	// Random is a number from 0 to 1.
	Random() float64
	// After calls run once, after a wait, unless the function it returns is called first.
	After(wait time.Duration, run func()) (cancel func())
}

type systemStreamClock struct{}

func (systemStreamClock) Now() int64      { return time.Now().UnixMilli() }
func (systemStreamClock) Random() float64 { return rand.Float64() }
func (systemStreamClock) After(wait time.Duration, run func()) func() {
	timer := time.AfterFunc(wait, run)
	return func() { timer.Stop() }
}

// WatchOptions say what to watch and who to tell.
type WatchOptions struct {
	ProjectID string
	// SignIn gives the sign-in for each dial; ReadClaudeSignIn unless set.
	SignIn func() (SignIn, error)
	// OnEvent is told each event, in order, from the watch's own goroutines.
	OnEvent func(event Event)
	// HTTP sends the requests; http.DefaultClient unless set.
	HTTP Doer
	// Clock is the clock; the real one unless set.
	Clock StreamClock
}

// Watch is a watch on a project that is under way.
type Watch struct {
	options WatchOptions
	clock   StreamClock
	path    string

	mu          sync.Mutex
	stopped     bool
	lastEventID *string
	attempt     int
	refusals    int
	dialling    context.CancelFunc
	opened      *int64
	waiting     func()
	quiet       func()
}

// WatchProject follows a project: it dials the servers' stream of events, tells OnEvent what
// happens, and dials again whenever the connection ends, waiting longer after each failure. It
// gives up after three refusals in a row. It fails at once for an id that is not a project's.
func WatchProject(options WatchOptions) (*Watch, error) {
	path, err := ProjectPath(options.ProjectID)
	if err != nil {
		return nil, err
	}
	w := &Watch{options: options, clock: options.Clock, path: API + path + "/messages/stream"}
	if w.clock == nil {
		w.clock = systemStreamClock{}
	}
	if w.options.SignIn == nil {
		w.options.SignIn = ReadClaudeSignIn
	}
	if w.options.HTTP == nil {
		w.options.HTTP = http.DefaultClient
	}
	go w.dial()
	return w, nil
}

// expectNewsLocked starts the wait for the connection to say something: one that stays silent
// for 35 seconds is taken for dead and dropped.
func (w *Watch) expectNewsLocked() {
	if w.quiet != nil {
		w.quiet()
	}
	w.quiet = w.clock.After(quietLimit, func() {
		w.mu.Lock()
		dialling := w.dialling
		w.mu.Unlock()
		if dialling != nil {
			dialling()
		}
	})
}

func (w *Watch) tell(event Event) {
	w.mu.Lock()
	stopped := w.stopped
	w.mu.Unlock()
	if !stopped {
		w.options.OnEvent(event)
	}
}

// listen makes one connection and follows it until it ends. It returns how long the servers
// asked to be left alone, in milliseconds, which is 0 unless they refused the connection.
func (w *Watch) listen(ctx context.Context) float64 {
	signIn, err := w.options.SignIn()
	if err != nil {
		return 0
	}
	w.mu.Lock()
	pairs := []string{"caught_up", "true"}
	if w.lastEventID == nil {
		pairs = append(pairs, "from", "tail")
	} else {
		pairs = append(pairs, "from_id", *w.lastEventID)
	}
	w.mu.Unlock()
	request, err := http.NewRequestWithContext(ctx, "GET", w.path+"?"+query(pairs...), nil)
	if err != nil {
		return 0
	}
	request.Header = SignInHeaders(signIn)
	request.Header.Set("Accept", "text/event-stream")
	response, err := w.options.HTTP.Do(request)
	if err != nil {
		return 0
	}
	defer response.Body.Close()
	if response.StatusCode < 200 || response.StatusCode > 299 {
		w.mu.Lock()
		if streamRefusals[response.StatusCode] {
			w.refusals++
		} else {
			w.refusals = 0
		}
		if response.StatusCode == 400 {
			// The servers will not resume from the event they were named.
			w.lastEventID = nil
		}
		w.mu.Unlock()
		asked := jsfmt.ParseNumber(response.Header.Get("retry-after")) * 1000
		if math.IsNaN(asked) || math.IsInf(asked, 0) {
			return 0
		}
		return math.Min(asked, longestRetryAfter)
	}
	w.mu.Lock()
	w.refusals = 0
	opened := w.clock.Now()
	w.opened = &opened
	w.mu.Unlock()
	w.tell(Event{ProjectID: w.options.ProjectID, Type: "live", Live: true})
	pending := ""
	chunk := make([]byte, 32<<10)
	for {
		n, err := response.Body.Read(chunk)
		if n > 0 {
			w.mu.Lock()
			w.expectNewsLocked()
			w.mu.Unlock()
			var frames []Frame
			frames, pending = ReadFrames(pending, string(chunk[:n]))
			for _, frame := range frames {
				w.mu.Lock()
				if frame.ID != nil && *frame.ID != "" {
					w.lastEventID = frame.ID
				}
				if frame.Event == "stream_closing" {
					closing, _ := asObject(parsed(frame.Data))
					if last, ok := stringOf(closing["last_event_id"]); ok && last != "" {
						w.lastEventID = &last
					}
				}
				w.mu.Unlock()
				if event, ok := EventOf(w.options.ProjectID, frame); ok {
					w.tell(event)
				}
			}
		}
		if err != nil {
			return 0
		}
	}
}

// dial makes a connection, follows it to its end, and arranges the next dial.
func (w *Watch) dial() {
	w.mu.Lock()
	w.waiting = nil
	if w.stopped {
		w.mu.Unlock()
		return
	}
	ctx, cancel := context.WithCancel(context.Background())
	w.dialling = cancel
	w.opened = nil
	w.expectNewsLocked()
	w.mu.Unlock()

	asked := w.listen(ctx)
	cancel()

	w.mu.Lock()
	if w.quiet != nil {
		w.quiet()
	}
	w.quiet = nil
	if w.stopped {
		w.mu.Unlock()
		return
	}
	opened := w.opened
	w.mu.Unlock()
	if opened != nil {
		w.tell(Event{ProjectID: w.options.ProjectID, Type: "live", Live: false})
	}
	w.mu.Lock()
	defer w.mu.Unlock()
	if opened != nil && w.clock.Now()-*opened >= settledAfter {
		// A connection that held is the end of the trouble, if there was any.
		w.attempt = 0
	}
	if w.stopped || w.refusals >= refusalsAllowed {
		return
	}
	delay := math.Max(RedialDelay(w.attempt, w.clock.Random()), asked)
	w.attempt++
	w.waiting = w.clock.After(time.Duration(delay*float64(time.Millisecond)), func() { go w.dial() })
}

// Stop ends the watch: the connection is dropped and nothing more is told.
func (w *Watch) Stop() {
	w.mu.Lock()
	defer w.mu.Unlock()
	w.stopped = true
	if w.dialling != nil {
		w.dialling()
	}
	if w.quiet != nil {
		w.quiet()
	}
	if w.waiting != nil {
		w.waiting()
	}
	w.quiet, w.waiting = nil, nil
}
