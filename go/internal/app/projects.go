package app

import (
	"context"
	"encoding/json"
	"errors"
	"os"
	"path/filepath"
	"regexp"
	"strings"
	"sync"

	"github.com/backyardbit/claudesaurus/go/internal/agent"
	"github.com/backyardbit/claudesaurus/go/internal/jsfmt"
	"github.com/backyardbit/claudesaurus/go/internal/launcher"
	"github.com/backyardbit/claudesaurus/go/internal/page"
	"github.com/backyardbit/claudesaurus/go/internal/projects"
	"github.com/backyardbit/claudesaurus/go/internal/protocol"
	"github.com/backyardbit/claudesaurus/go/internal/rex"
)

// src/main/projectsViewer.ts: `claudesaurus projects`, the view of the user's Claude Code
// Projects.

var projectArg = regexp.MustCompile(`^chan_[A-Za-z0-9_-]{1,120}$`)

// projectsApp is the Projects viewer.
type projectsApp struct{ terminal *terminal }

// projectsViewer is one run of it.
type projectsViewer struct {
	session launcher.ProjectsSession
	page    page.Page
	client  *projects.Client
	rex     *rex.Client
	write   func(sequence string)
	debug   *agent.DebugCapture

	// Stands in for what the viewer reaches outside itself, in tests.
	watchProject func(options projects.WatchOptions) (stopper, error)
	openInTerm   func(link string) error
	iconFont     func() string

	mu      sync.Mutex
	watched string
	stop    func()
}

type stopper interface{ Stop() }

func (a projectsApp) RunProjects(ctx context.Context, session launcher.ProjectsSession) int {
	opened, err := page.Open(page.Options{
		Name:     "Claude Projects",
		HTML:     filepath.Join("projects", "index.html"),
		Terminal: a.terminal.take(),
		Cells:    session.Cells,
		DebugDir: session.DebugDir,
		Rex:      rex.FromEnv(),
	})
	if err != nil {
		os.Stderr.WriteString("claudesaurus projects: " + err.Error() + "\n")
		return 1
	}
	viewer := &projectsViewer{
		session: session,
		page:    opened,
		client:  &projects.Client{},
		rex:     rex.FromEnv(),
		write:   terminalWriter(),
		watchProject: func(options projects.WatchOptions) (stopper, error) {
			return projects.WatchProject(options)
		},
		openInTerm: func(link string) error { return projects.OpenInTerminalBrowser(link, nil) },
		iconFont:   projects.ClaudeIconFontURL,
	}
	opened.SetTitle("Claude Projects")
	if session.DebugDir != "" {
		viewer.debug, _ = agent.StartDebugCapture(session.DebugDir)
	}
	opened.Run(ctx, viewer.handler())
	viewer.watch(nil)
	return 0
}

// watch follows a project for the page, in place of the one followed before. Nil follows none.
func (v *projectsViewer) watch(project *string) {
	v.mu.Lock()
	defer v.mu.Unlock()
	wanted := ""
	if project != nil {
		wanted = *project
	}
	if v.stop != nil && v.watched == wanted && project != nil {
		return
	}
	if v.stop != nil {
		v.stop()
		v.stop, v.watched = nil, ""
	}
	if project == nil {
		return
	}
	watching, err := v.watchProject(projects.WatchOptions{
		ProjectID: wanted,
		OnEvent:   func(event projects.Event) { v.page.Post(page.ChannelProjectsEvent, event) },
	})
	if err != nil {
		// Not a project's id: there is nothing to follow.
		return
	}
	v.stop, v.watched = watching.Stop, wanted
}

func (v *projectsViewer) close() {
	v.watch(nil)
	v.write(agent.ClearStatus)
	v.page.Stop()
}

var httpsLink = regexp.MustCompile(`^https://\S+$`)

// isLink is the test of src/main/projectsViewer.ts's LinkSchema: an https address with no
// white space in it, as JavaScript counts white space.
func isLink(text string) bool {
	return httpsLink.MatchString(text) && strings.IndexFunc(text, jsfmt.IsSpace) < 0
}

func (v *projectsViewer) handler() page.Handler {
	return page.Handler{
		Invoke: func(ctx context.Context, channel string, args []json.RawMessage) (any, error) {
			if channel != page.ChannelProjects || len(args) == 0 {
				return nil, errors.New("This window takes no such requests.")
			}
			return v.invoke(ctx, operation(args), args[1:])
		},
		Receive: func(channel string, args []json.RawMessage) {
			if channel == page.ChannelProjects && len(args) > 0 {
				v.receive(operation(args), args[1:])
			}
		},
		Quit:  v.close,
		Focus: func(focused bool) { v.page.Post(page.ChannelProjectsFocus, focused) },
		Note: func(label string, value any) {
			if v.debug != nil {
				v.debug.Note(label, value)
			}
		},
	}
}

func arg(args []json.RawMessage, index int) json.RawMessage {
	if index < len(args) {
		return args[index]
	}
	return nil
}

// invoke answers a request of the page: "start", for the project to open and the font to draw
// icons with, or "call", for one of the client's methods.
func (v *projectsViewer) invoke(ctx context.Context, operation string, args []json.RawMessage) (any, error) {
	if operation == "start" {
		var asked any
		for _, given := range v.session.Args {
			if projectArg.MatchString(given) {
				asked = given
				break
			}
		}
		var font any
		if url := v.iconFont(); url != "" {
			font = url
		}
		return protocol.Object{{Key: "projectId", Value: asked}, {Key: "iconFont", Value: font}}, nil
	}
	if operation != "call" {
		return nil, errors.New("No such request: " + operation)
	}
	method, _ := protocol.AsString(arg(args, 0))
	if v.session.ReadOnly && projects.Writes[method] {
		return nil, &projects.RequestError{Message: "This pane was opened read-only, so nothing was sent."}
	}
	return v.client.Call(ctx, method, arg(args, 1))
}

// receive takes what the page sends without waiting for an answer.
func (v *projectsViewer) receive(operation string, args []json.RawMessage) {
	first := arg(args, 0)
	switch operation {
	case "copy":
		if text, ok := protocol.AsString(first); ok && len(first) > 0 {
			v.page.SetClipboard(text)
		}
	case "quit":
		v.close()
	case "report":
		state, _ := protocol.AsString(protocol.Field(first, "state"))
		raw := protocol.Field(first, "message")
		message, isText := protocol.AsString(raw)
		if !protocol.IsObject(first) || (!isText && !protocol.IsNull(raw)) || raw == nil {
			return
		}
		switch state {
		case "idle":
			message = ""
		case "working":
		case "blocked":
			if !isText {
				message = "A thread is waiting on you"
			}
		default:
			return
		}
		v.write(agent.EncodeStatus(agent.StatusReport{State: state, Message: message}, ""))
	case "open":
		link, ok := protocol.AsString(first)
		if !ok || !isLink(link) {
			return
		}
		go v.open(link)
	case "watch":
		if protocol.IsNull(first) && len(first) > 0 {
			v.watch(nil)
		} else if project, ok := protocol.AsString(first); ok && len(first) > 0 {
			v.watch(&project)
		}
	}
}

// open opens a link the user followed: a claude.ai page in a terminal browser beside the pane,
// where they are signed in, and anything else, or that when it fails, on the computer they sit
// at. Failing that too the link goes on the clipboard.
func (v *projectsViewer) open(link string) {
	if projects.OpensInTerminalBrowser(link) && v.openInTerm(link) == nil {
		return
	}
	if v.rex.Block == "" || v.rex.OpenInClient(context.Background(), link) != nil {
		v.page.SetClipboard(link)
	}
}

// projectChoices are the projects of a list that the chat's /project menu offers: those that
// are not closed.
func projectChoices(summaries []projects.Summary) []protocol.ProjectChoice {
	choices := []protocol.ProjectChoice{}
	for _, project := range summaries {
		if project.Closed {
			continue
		}
		choices = append(choices, protocol.ProjectChoice{
			ID: project.ID, Name: project.Name, Icon: project.Icon, Color: project.Color,
			HasUnread: project.HasUnread, WaitingCount: project.WaitingCount, LastActivityAt: project.LastActivityAt,
		})
	}
	return choices
}

// listProjects is the answer to the page's listProjects: the user's projects, or the problem
// that kept them from being listed.
func listProjects(ctx context.Context, client *projects.Client, iconFont func() string) protocol.MainProjects {
	summaries, err := client.List(ctx)
	if err != nil {
		problem := err.Error()
		return protocol.MainProjects{Problem: &problem}
	}
	listed := protocol.MainProjects{Projects: projectChoices(summaries)}
	if font := iconFont(); font != "" {
		listed.IconFont = &font
	}
	return listed
}
