package app

import (
	"os"
	"os/signal"
	"sync"
	"syscall"

	"github.com/backyardbit/claudesaurus/go/internal/agent"
)

// pullRequestResume tells the terminal how to bring the viewer's pane back after a restart: the
// resume reporter, for a pane that shows a pull request.
type pullRequestResume struct {
	mu       sync.Mutex
	reporter *agent.ResumeReporter
}

func (r *pullRequestResume) ReportPullRequest(target string) {
	r.mu.Lock()
	defer r.mu.Unlock()
	r.reporter.Update(agent.ResumeState{Kind: "pr", Target: target})
}

func (r *pullRequestResume) Clear() {
	r.mu.Lock()
	defer r.mu.Unlock()
	r.reporter.Clear()
}

// rereportWhenContinued sends the report again each time the process is continued, since the
// terminal may have lost it meanwhile. It returns what stops that.
func (r *pullRequestResume) rereportWhenContinued() (stop func()) {
	continued := make(chan os.Signal, 1)
	signal.Notify(continued, syscall.SIGCONT)
	go func() {
		for range continued {
			r.mu.Lock()
			r.reporter.Rereport()
			r.mu.Unlock()
		}
	}()
	return func() {
		signal.Stop(continued)
		close(continued)
	}
}
