package subagents

import (
	"context"
	"errors"
	"os"
	"path/filepath"
	"reflect"
	"slices"
	"strings"
	"testing"

	"github.com/backyardbit/claudesaurus/go/internal/chatsocket"
	"github.com/backyardbit/claudesaurus/go/internal/hosts"
)

// Subagents on another of the user's machines. The TypeScript has no test of the manager for
// them; these pin down what the port does, call for call, against the fake Rex.

// remote is what a remoteBench stands in for of another machine: the preparer, and the links.
type remote struct {
	b *bench

	prepared []string
	rexNote  string
	appNote  string
	rexErr   error
	appErr   error
	linkErr  error
	links    []hosts.LinkOptions
	closed   []string
}

func (r *remote) Rex(_ context.Context, host string) (string, error) {
	r.b.mu.Lock()
	defer r.b.mu.Unlock()
	r.prepared = append(r.prepared, "rex "+host)
	return r.rexNote, r.rexErr
}

func (r *remote) Claudesaurus(_ context.Context, host, session string) (string, error) {
	r.b.mu.Lock()
	defer r.b.mu.Unlock()
	r.prepared = append(r.prepared, "claudesaurus "+host+" "+session)
	return r.appNote, r.appErr
}

// remoteBench is a bench whose chat can run subagents on other machines: its fake Rex answers
// for every machine alike, its home folder is /w, and its links are only recorded.
func remoteBench(t *testing.T) (*bench, *remote) {
	b := newBench(t)
	r := &remote{b: b}
	answer := b.fake.Reply
	b.fake.Reply = func(args []string) ([]byte, error) {
		if len(args) > 2 && args[0] == "-S" {
			args = args[2:]
		}
		return answer(args)
	}
	b.manager.options.Hosts = r
	b.manager.options.Home = "/w"
	b.manager.options.ChatSocket = func() string { return "/tmp/chat-me/chat.sock" }
	b.manager.options.OpenLink = func(options hosts.LinkOptions) (Link, error) {
		b.mu.Lock()
		defer b.mu.Unlock()
		if r.linkErr != nil {
			return Link{}, r.linkErr
		}
		r.links = append(r.links, options)
		return Link{LocalChat: options.LocalChat, Close: func() {
			b.mu.Lock()
			defer b.mu.Unlock()
			r.closed = append(r.closed, options.Key)
		}}, nil
	}
	return b, r
}

func (r *remote) seen() (prepared []string, links []hosts.LinkOptions, closed []string) {
	r.b.mu.Lock()
	defer r.b.mu.Unlock()
	return slices.Clone(r.prepared), slices.Clone(r.links), slices.Clone(r.closed)
}

func TestASubagentOnAnotherMachineIsPreparedLinkedAndStartedThere(t *testing.T) {
	b, r := remoteBench(t)
	r.rexNote = "Rex on odyssey was too old for subagents, so Claudesaurus updated it, which restarted it there."
	r.appNote = "Claudesaurus on odyssey was updated to 0.16.0."
	ceiling := 3
	b.set(func() { b.ceiling = &ceiling })

	answer := b.spawn(Request{Title: "Remote", Task: "Count the files.", Isolation: "shared", Host: text("odyssey")})
	want := `Started subagent block:2: Claude is working on "Remote" in its own Rex pane. It runs on odyssey, in ~/app there, so it sees that machine's copy of the files, not your uncommitted or unpushed changes. ` +
		r.rexNote + " " + r.appNote + ` When it finishes, the chat sends you its reply in a <subagent-update> message. Do not wait for it, sleep or poll list_subagents: carry on with other work, and end your turn when none is left.`
	if answer != want {
		t.Errorf("answer = %s", answer)
	}

	created := b.subagent("block:2")
	if created.Host == nil || *created.Host != "odyssey" || created.Link == nil || len(*created.Link) != 8 ||
		created.Cwd == nil || *created.Cwd != "app" || created.Worktree != nil {
		t.Fatalf("created %+v", created)
	}
	key := *created.Link
	folder := filepath.Dir(created.ResultFile)

	prepared, links, _ := r.seen()
	if !reflect.DeepEqual(prepared, []string{"rex odyssey", "claudesaurus odyssey s1"}) {
		t.Errorf("prepared %q", prepared)
	}
	wantLink := hosts.LinkOptions{
		Host: "odyssey", Session: "s1", Key: key, ParentSocket: "/tmp/chat-me/chat.sock",
		LocalChat: filepath.Join(folder, "link.sock"),
	}
	if len(links) != 1 || links[0] != wantLink {
		t.Errorf("links %+v, want %+v", links, wantLink)
	}

	calls := b.fake.Args()
	copied := find(calls, "-S", "odyssey", "cp")
	if len(copied) != 6 || copied[3] != "-r" || filepath.Dir(copied[4]) != folder ||
		copied[5] != ":/tmp/claudesaurus-"+key+"-"+filepath.Base(copied[4]) {
		t.Fatalf("the prompt was copied with %q", copied)
	}
	if _, err := os.Stat(copied[4]); !os.IsNotExist(err) {
		t.Errorf("the prompt's folder here is still there: %v", err)
	}
	sockets := hosts.RemoteSockets(key)
	wantCalls := [][]string{
		copied,
		{"-S", "odyssey", "events", "--all", "--json"},
		{"-S", "odyssey", "session", "new", "Subagents · app", "--json", "--", "true"},
		{
			"-S", "odyssey", "run", "-s", "s1", "--focus=false", "--json", "--label", "Remote", "--",
			"claudesaurus", "--agent", "claude-acp",
			"--parent-socket", sockets.Parent, "--chat-socket", sockets.Chat, "--folder", "app",
			"--parent-block", "block:me", "--mode-ceiling", "3",
			"--prompt-file", "/tmp/claudesaurus-" + key + "-" + filepath.Base(copied[4]) + "/prompt.md",
		},
		{"-S", "odyssey", "window", "rename", "-s", "s1", "w2", "Remote"},
	}
	if got := calls[:len(wantCalls)]; !reflect.DeepEqual(got, wantCalls) {
		t.Errorf("rex was called\n%s\nwant\n%s", strings.Join(b.fake.Calls()[:len(wantCalls)], "\n"), wantCalls)
	}
	b.eventually("a check of the pane on that machine", func() bool {
		return len(b.fake.Called("-S odyssey block call -s block:2 -b block:2 program_status")) > 0
	})
	if got := b.manager.Describe(); got != "- Remote (Claude, on odyssey, starting) block:2" {
		t.Errorf("Describe = %q", got)
	}
}

func TestWhatCannotBeDoneOnAnotherMachineIsRefused(t *testing.T) {
	b, r := remoteBench(t)
	_, err := b.manager.Spawn(Request{Title: "Remote", Task: "x", Isolation: "worktree", Host: text("odyssey")})
	if err == nil || err.Error() != "isolation: worktree works only on this machine for now, not on odyssey. Use shared there, or run the subagent here." {
		t.Errorf("err = %v", err)
	}
	if prepared, _, _ := r.seen(); len(prepared) != 0 || len(b.fake.Calls()) != 0 {
		t.Errorf("something was done first: %q, %q", prepared, b.fake.Calls())
	}

	r.rexErr = errors.New("Rex cannot reach odyssey: no route to odyssey")
	if _, err := b.manager.Spawn(Request{Title: "Remote", Task: "x", Isolation: "shared", Host: text("odyssey")}); err != r.rexErr {
		t.Errorf("err = %v", err)
	}
	r.rexErr, r.appErr = nil, errors.New("Claudesaurus on odyssey must be 0.15.0 or newer: it has 0.14.0, and it could not find the newest release.")
	if _, err := b.manager.Spawn(Request{Title: "Remote", Task: "x", Isolation: "shared", Host: text("odyssey")}); err != r.appErr {
		t.Errorf("err = %v", err)
	}
	r.appErr, r.linkErr = nil, errors.New("Rex could not link this chat to odyssey: rex forward stopped.")
	if _, err := b.manager.Spawn(Request{Title: "Remote", Task: "x", Isolation: "shared", Host: text("odyssey")}); err != r.linkErr {
		t.Errorf("err = %v", err)
	}
	if got := b.list(); len(got) != 0 {
		t.Errorf("a subagent that never started is listed: %+v", got)
	}
	if got := b.fake.Called("-S odyssey run"); got != nil {
		t.Errorf("a pane was opened: %q", got)
	}

	b.manager.options.Hosts = nil
	if _, err := b.manager.Spawn(Request{Title: "Remote", Task: "x", Isolation: "shared", Host: text("odyssey")}); err == nil ||
		err.Error() != "This chat cannot run subagents on other machines." {
		t.Errorf("without a preparer: %v", err)
	}
}

func TestASubagentOnAnotherMachineReportsAndIsReachedOverItsLink(t *testing.T) {
	b, r := remoteBench(t)
	b.spawn(Request{Title: "Remote", Task: "x", Isolation: "shared", Host: text("odyssey")})
	created := b.subagent("block:2")
	link := filepath.Join(filepath.Dir(created.ResultFile), "link.sock")

	// Its reply and its session come over the chat's socket, since its files are not here.
	b.emitStatus("block:2", "working", "Reading")
	b.eventually("the subagent at work", func() bool { return b.subagent("block:2").Status == Working })
	if err := b.manager.ReceiveReply("block:2", "Found 12 files.\nAll counted.", text("session-9")); err != nil {
		t.Fatal(err)
	}
	if reply, _ := os.ReadFile(created.ResultFile); string(reply) != "Found 12 files.\nAll counted." {
		t.Errorf("the reply here is %q", reply)
	}
	if session, _ := os.ReadFile(SessionFile(created.ResultFile)); string(session) != "session-9" {
		t.Errorf("the session here is %q", session)
	}
	b.emitStatus("block:2", "done", "")
	b.eventually("the subagent done", func() bool { return b.subagent("block:2").Status == Done })
	if activity := b.subagent("block:2").Activity; activity == nil || *activity != "Found 12 files." {
		t.Errorf("activity = %v", activity)
	}
	b.eventually("word to the agent", func() bool { return len(b.messages()) == 1 })
	if !strings.Contains(b.messages()[0], "All counted.") {
		t.Errorf("the agent was told %q", b.messages()[0])
	}
	// A reply that comes after the pane said done still names the subagent's last line.
	if err := b.manager.ReceiveReply("block:2", "\n  Second thoughts.\nMore.", nil); err != nil {
		t.Fatal(err)
	}
	if activity := b.subagent("block:2").Activity; activity == nil || *activity != "Second thoughts." {
		t.Errorf("activity = %v", activity)
	}
	if err := b.manager.ReceiveReply("block:404", "x", nil); err == nil || err.Error() != "The agent that started you no longer lists you as its subagent." {
		t.Errorf("a stranger's reply: %v", err)
	}

	// A message goes through the link while it is open.
	answer, err := b.manager.Message("block:2", "Now the folders.")
	if err != nil || !strings.HasPrefix(answer, `Sent to "Remote".`) {
		t.Fatalf("Message = %q, %v", answer, err)
	}
	b.mu.Lock()
	sent := slices.Clone(b.sent)
	b.mu.Unlock()
	if !reflect.DeepEqual(sent, []string{link + ` {"type":"parentMessage","text":"Now the folders."}`}) {
		t.Errorf("sent %q", sent)
	}
	if got := b.subagent("block:2"); got.Status != Working || !got.SeenWork {
		t.Errorf("after the message: %+v", got)
	}

	// Its pane closing closes the link; the next message reopens it there, on its session.
	b.emitClosed("block:2")
	b.eventually("the link closed", func() bool { _, _, closed := r.seen(); return len(closed) == 1 })
	b.set(func() { b.blocks = 10 })
	if _, err := b.manager.Message("block:2", "Once more."); err == nil {
		t.Fatal("a closed subagent took a message")
	}
}

func TestAFinishedSubagentOnAnotherMachineIsReopenedThere(t *testing.T) {
	b, r := remoteBench(t)
	b.spawn(Request{Title: "Remote", Task: "x", Isolation: "shared", Host: text("odyssey")})
	created := b.subagent("block:2")
	key := *created.Link
	b.emitStatus("block:2", "working", "Reading")
	b.eventually("the subagent at work", func() bool { return b.subagent("block:2").Status == Working })
	if err := b.manager.ReceiveReply("block:2", "Done.", text("session-9")); err != nil {
		t.Fatal(err)
	}
	b.emitStatus("block:2", "done", "")
	b.eventually("the subagent done", func() bool { return b.subagent("block:2").Status == Done })

	// Its chat has gone (the link with it), but not for good: a message starts it again.
	b.manager.closeLink(&key)
	b.set(func() { b.blocks, b.windows = 10, 1 })
	before := len(b.fake.Calls())
	if _, err := b.manager.Message("block:2", "Now the folders."); err != nil {
		t.Fatal(err)
	}
	calls := b.fake.Args()[before:]
	run := find(calls, "-S", "odyssey", "run")
	sockets := hosts.RemoteSockets(key)
	prompt := argAfter(run, "--prompt-file")
	want := []string{
		"-S", "odyssey", "run", "-s", "s1", "--focus=false", "--json", "--label", "Remote", "--",
		"claudesaurus", "--agent", "claude-acp",
		"--parent-socket", sockets.Parent, "--chat-socket", sockets.Chat, "--folder", "app",
		"--parent-block", "block:me", "--resume", "session-9", "--prompt-file", prompt,
	}
	if !reflect.DeepEqual(run, want) {
		t.Errorf("reopened with %q\nwant %q", run, want)
	}
	if !strings.HasPrefix(prompt, "/tmp/claudesaurus-"+key+"-prompt-") || !strings.HasSuffix(prompt, "/prompt.md") {
		t.Errorf("the prompt there is %s", prompt)
	}
	if find(calls, "-S", "odyssey", "session", "new") != nil {
		t.Error("a second session was made on the host")
	}
	prepared, links, closed := r.seen()
	if !reflect.DeepEqual(prepared, []string{"rex odyssey", "claudesaurus odyssey s1", "rex odyssey", "claudesaurus odyssey s1"}) {
		t.Errorf("prepared %q", prepared)
	}
	if len(links) != 2 || links[1].Key != key || links[1].Session != "s1" || !reflect.DeepEqual(closed, []string{key}) {
		t.Errorf("links %+v, closed %q", links, closed)
	}
	if got := b.subagent("block:2"); got.Status != Starting || got.SeenWork || got.Pane == nil || *got.Pane != "block:11" {
		t.Errorf("after reopening: %+v", got)
	}

	// Stopping it presses Escape in its pane there, and focusing it goes there too.
	if _, err := b.manager.Cancel("block:2"); err != nil {
		t.Fatal(err)
	}
	b.eventually("Escape on the host", func() bool {
		return len(b.fake.Called("-S odyssey send-key -s block:11 -b block:11 escape")) == 1
	})
	b.manager.Focus("block:2")
	b.eventually("the focus on the host", func() bool { return len(b.fake.Called("-S odyssey focus -s block:11 block:11")) == 1 })
}

func TestASubagentThatCouldNotStartOnAnotherMachineSaysWhy(t *testing.T) {
	b, _ := remoteBench(t)
	b.spawn(Request{Title: "Remote", Task: "x", Isolation: "shared", Host: text("odyssey")})
	if err := b.manager.ReceiveFailure("block:2", "/home/me/app does not exist on odyssey"); err != nil {
		t.Fatal(err)
	}
	failed := b.subagent("block:2")
	if failed.Status != Failed || failed.EndedAt == nil || failed.Activity == nil || *failed.Activity != "/home/me/app does not exist on odyssey" {
		t.Errorf("failed %+v", failed)
	}
	b.eventually("word to the agent", func() bool { return len(b.messages()) == 1 })
	if err := b.manager.ReceiveFailure("block:404", "x"); err == nil {
		t.Error("a stranger's failure was taken")
	}
}

func TestRestoredSubagentsAreWatchedAndLinkedOnTheirMachines(t *testing.T) {
	b, r := remoteBench(t)
	here := started
	here.ID, here.Status = "block:1", Working
	there := started
	there.ID, there.Status, there.Host, there.Link = "block:2", Working, text("odyssey"), text("ab12cd34")
	there.ResultFile = filepath.Join(t.TempDir(), "reply.md")
	b.set(func() {
		b.status["block:1"], b.status["block:2"] = "working", "working"
		b.windows = 1
	})
	b.manager.Restore([]Subagent{here, there})
	b.eventually("a watch on each machine", func() bool {
		return len(b.fake.Called("events")) == 1 && len(b.fake.Called("-S odyssey events")) == 1
	})
	b.eventually("the link to the subagent there", func() bool { _, links, _ := r.seen(); return len(links) == 1 })
	_, links, _ := r.seen()
	want := hosts.LinkOptions{
		Host: "odyssey", Session: "s1", Key: "ab12cd34", ParentSocket: "/tmp/chat-me/chat.sock",
		LocalChat: filepath.Join(filepath.Dir(there.ResultFile), "link.sock"),
	}
	if links[0] != want {
		t.Errorf("link %+v, want %+v", links[0], want)
	}
	b.manager.mu.Lock()
	sessions := map[string]string{"": b.manager.sessions[""], "odyssey": b.manager.sessions["odyssey"]}
	b.manager.mu.Unlock()
	if sessions[""] != "s1" || sessions["odyssey"] != "s1" {
		t.Errorf("sessions %v", sessions)
	}

	// A new title renames the session on each machine, and a theme recolours each pane where it is.
	b.set(func() { b.title = text("Count things") })
	b.manager.Retitle()
	b.manager.Retheme(theme{})
	b.eventually("the sessions renamed and the panes recoloured", func() bool {
		return len(b.fake.Called("session rename s1 Subagents · Count things")) == 1 &&
			len(b.fake.Called("-S odyssey session rename s1 Subagents · Count things")) == 1 &&
			len(b.fake.Called("block call -s block:1 -b block:1 set_theme")) == 1 &&
			len(b.fake.Called("-S odyssey block call -s block:2 -b block:2 set_theme")) == 1
	})

	// Restoring another session, and disposing, close the links.
	b.manager.Restore(nil)
	b.eventually("the link closed", func() bool { _, _, closed := r.seen(); return reflect.DeepEqual(closed, []string{"ab12cd34"}) })
}

func TestASubagentsReplyAndFailureComeInOnTheChatsSocket(t *testing.T) {
	b, _ := remoteBench(t)
	b.spawn(Request{Title: "Remote", Task: "x", Isolation: "shared", Host: text("odyssey")})
	created := b.subagent("block:2")
	handle := b.manager.Handler(Chat{})
	if answer, err := handle(chatsocket.Message{Type: chatsocket.SubagentReply, From: "block:2", Reply: "Done."}); answer != nil || err != nil {
		t.Errorf("a reply: %v, %v", answer, err)
	}
	if reply, _ := os.ReadFile(created.ResultFile); string(reply) != "Done." {
		t.Errorf("the reply here is %q", reply)
	}
	if _, err := os.Stat(SessionFile(created.ResultFile)); !os.IsNotExist(err) {
		t.Errorf("a session was recorded for a chat that cannot be resumed: %v", err)
	}
	if _, err := handle(chatsocket.Message{Type: chatsocket.SubagentReply, From: "block:9", Reply: "x"}); err == nil {
		t.Error("a stranger's reply was taken")
	}
	if answer, err := handle(chatsocket.Message{Type: chatsocket.SubagentFailed, From: "block:2", Reason: "no such folder"}); answer != nil || err != nil {
		t.Errorf("a failure: %v, %v", answer, err)
	}
	if got := b.subagent("block:2"); got.Status != Failed {
		t.Errorf("after the failure: %+v", got)
	}
	// The host a spawn names reaches the manager.
	before := len(b.fake.Called("-S odyssey run"))
	b.set(func() { b.windows = 1 })
	if _, err := handle(chatsocket.Message{Type: chatsocket.SpawnSubagent, Title: "Again", Task: "x", Isolation: "shared", Host: text("odyssey")}); err != nil {
		t.Fatal(err)
	}
	if got := len(b.fake.Called("-S odyssey run")); got != before+1 {
		t.Errorf("the spawn ran %d panes on the host", got-before)
	}
}
