package agent

import (
	"crypto/sha256"
	"encoding/base64"
	"encoding/hex"
	"encoding/json"
	"os"
	"path/filepath"
	"regexp"
	"strconv"
	"strings"

	"github.com/backyardbit/claudesaurus/go/internal/install"
	"github.com/backyardbit/claudesaurus/go/internal/paths"
	"github.com/backyardbit/claudesaurus/go/internal/protocol"
)

// OSC 7577 tells the terminal how to start this program again where it left off, after the
// terminal itself restarts.
const (
	Osc7577TokenEnv    = install.ResumeTokenEnv
	MaxResumeBytes     = 2048
	MaxResumeArgv      = 64
	ResumeFileMaxAgeMs = 30 * 24 * 60 * 60 * 1000
)

const maxSafeInteger = 1<<53 - 1

var (
	controlChar = regexp.MustCompile(`\p{Cc}`)
	pidPattern  = regexp.MustCompile(`^[1-9][0-9]*$`)
)

// ResumeState is what a resume file holds: the chat to reopen, or the pull request to show
// again. Kind is "chat" or "pr".
type ResumeState struct {
	Kind string
	// AgentID, SessionID, Model, Effort and Mode are a chat's. SessionID is nil for a chat with
	// no session yet, and the last three are only there for such a chat.
	AgentID   string
	SessionID *string
	Model     string
	Effort    string
	Mode      string
	// Target is a pull request's.
	Target string
}

func (s ResumeState) MarshalJSON() ([]byte, error) {
	fields := protocol.Object{{Key: "version", Value: 1}, {Key: "kind", Value: s.Kind}}
	if s.Kind == "pr" {
		return protocol.Marshal(append(fields, protocol.Member{Key: "target", Value: s.Target}))
	}
	fields = append(fields, protocol.Member{Key: "agentId", Value: s.AgentID}, protocol.Member{Key: "sessionId", Value: s.SessionID})
	for _, optional := range []protocol.Member{{Key: "model", Value: s.Model}, {Key: "effort", Value: s.Effort}, {Key: "mode", Value: s.Mode}} {
		if optional.Value != "" {
			fields = append(fields, optional)
		}
	}
	return protocol.Marshal(fields)
}

func isPositiveInt(value int64) bool { return value > 0 && value <= maxSafeInteger }

func isValidProgram(program string) bool {
	if program == "" || controlChar.MatchString(program) {
		return false
	}
	if filepath.IsAbs(program) {
		return true
	}
	return !strings.HasPrefix(program, "-") && !strings.Contains(program, "/") && !strings.Contains(program, `\`)
}

func signSequence(pid, time int64, pairs []string, token string) (string, bool) {
	if token == "" || !isPositiveInt(pid) || !isPositiveInt(time) {
		return "", false
	}
	parts := append([]string{"pid=" + strconv.FormatInt(pid, 10), "time=" + strconv.FormatInt(time, 10)}, pairs...)
	body := strings.Join(parts, ":")
	mac := sha256.Sum256([]byte(body + ":" + token))
	sequence := "\x1b]7577;" + body + ":mac=" + hex.EncodeToString(mac[:]) + "\x1b\\"
	return sequence, len(sequence) <= MaxResumeBytes
}

func b64(text string) string { return base64.StdEncoding.EncodeToString([]byte(text)) }

// ResumeReport is what an OSC 7577 report says: the process it is about, the time in seconds,
// the command that resumes it, and the directory to run that in, when it matters.
type ResumeReport struct {
	Pid   int64
	Time  int64
	Argv  []string
	Cwd   *string
	Token string
}

// EncodeResume is the sequence for a report, and false when the report is not one the protocol
// allows: no command or too long a one, a program that is neither an absolute path nor a bare
// name, a relative directory, a control character anywhere, or more than 2048 bytes in all.
func EncodeResume(report ResumeReport) (string, bool) {
	if len(report.Argv) == 0 || len(report.Argv) > MaxResumeArgv || !isValidProgram(report.Argv[0]) {
		return "", false
	}
	encoded := make([]string, len(report.Argv))
	for i, arg := range report.Argv {
		if controlChar.MatchString(arg) {
			return "", false
		}
		encoded[i] = b64(arg)
	}
	pairs := []string{"argv=" + strings.Join(encoded, ",")}
	if report.Cwd != nil {
		if !filepath.IsAbs(*report.Cwd) || controlChar.MatchString(*report.Cwd) {
			return "", false
		}
		pairs = append(pairs, "cwd="+b64(*report.Cwd))
	}
	return signSequence(report.Pid, report.Time, pairs, report.Token)
}

// EncodeClearResume is the sequence that withdraws a process's report.
func EncodeClearResume(pid, time int64, token string) (string, bool) {
	return signSequence(pid, time, []string{"clear=1"}, token)
}

// TakeResumeToken reads the terminal's token and removes it from the environment, so that no
// program started from here inherits it. A nil env is the process's. It is "" when there is none.
func TakeResumeToken(env map[string]string) string {
	token, _ := getenv(env, Osc7577TokenEnv)
	if env == nil {
		os.Unsetenv(Osc7577TokenEnv)
	} else {
		delete(env, Osc7577TokenEnv)
	}
	return token
}

// OwnerPid is the process the terminal knows this pane by: the launcher's, which it passes down
// in CLAUDESAURUS_OWNER_PID, or this process's own.
func OwnerPid(env map[string]string) int64 {
	raw, _ := getenv(env, "CLAUDESAURUS_OWNER_PID")
	if pidPattern.MatchString(raw) {
		if parsed, err := strconv.ParseInt(raw, 10, 64); err == nil && isPositiveInt(parsed) {
			return parsed
		}
	}
	return int64(os.Getpid())
}

// ResumeCommand is the command that starts this app again, which the launcher passes down as a
// JSON list in CLAUDESAURUS_COMMAND. It is nil when there is none or it is not one to trust.
func ResumeCommand(env map[string]string) []string {
	raw, _ := getenv(env, "CLAUDESAURUS_COMMAND")
	if raw == "" {
		return nil
	}
	var command []string
	items, ok := protocol.AsArray(json.RawMessage(raw))
	if !ok || len(items) == 0 {
		return nil
	}
	for _, item := range items {
		word, ok := protocol.AsString(item)
		if !ok || word == "" {
			return nil
		}
		command = append(command, word)
	}
	if !isValidProgram(command[0]) {
		return nil
	}
	return command
}

// PruneResumeFiles deletes the .json files of a directory that were last written longer ago
// than maxAgeMs.
func PruneResumeFiles(dir string, nowMs, maxAgeMs int64) {
	entries, err := os.ReadDir(dir)
	if err != nil {
		return
	}
	for _, entry := range entries {
		if !strings.HasSuffix(entry.Name(), ".json") {
			continue
		}
		file := filepath.Join(dir, entry.Name())
		info, err := os.Stat(file)
		if err != nil || !info.Mode().IsRegular() {
			continue
		}
		if float64(nowMs)-float64(info.ModTime().UnixNano())/1e6 > float64(maxAgeMs) {
			os.Remove(file)
		}
	}
}

// ResumeOptions are what a ResumeReporter needs. Without a Token or a Command it does nothing.
type ResumeOptions struct {
	Write   func(sequence string)
	Token   string
	Pid     int64
	Command []string
	Cwd     string
	// Dir is where the state file goes; "" is the app's resume directory.
	Dir string
	// ID names the state file; "" is a new UUID.
	ID string
	// Now gives the time in milliseconds; nil is the real time.
	Now func() int64
}

// ResumeReporter keeps the terminal told how to reopen this pane: it writes the pane's state to
// a file and reports a command that reads it. It is not safe for concurrent use.
type ResumeReporter struct {
	options  ResumeOptions
	active   bool
	file     string
	pruned   bool
	reported bool
	lastJSON string
	hasLast  bool
	lastTime int64
}

// NewResumeReporter makes a reporter. It touches no file until its first Update.
func NewResumeReporter(options ResumeOptions) *ResumeReporter {
	reporter := &ResumeReporter{options: options}
	if options.Token == "" || len(options.Command) == 0 {
		return reporter
	}
	reporter.active = true
	if reporter.options.Dir == "" {
		reporter.options.Dir = paths.State(nil, "resume")
	}
	if reporter.options.ID == "" {
		reporter.options.ID = randomUUID()
	}
	if reporter.options.Now == nil {
		reporter.options.Now = SystemClock().NowMs
	}
	reporter.file = filepath.Join(reporter.options.Dir, reporter.options.ID+".json")
	return reporter
}

// timestamp is the time in seconds, never earlier than the last one given.
func (r *ResumeReporter) timestamp() int64 {
	if now := floorDiv(r.options.Now(), 1000); now > r.lastTime {
		r.lastTime = now
	}
	return r.lastTime
}

func floorDiv(a, b int64) int64 {
	quotient := a / b
	if a%b != 0 && (a < 0) != (b < 0) {
		quotient--
	}
	return quotient
}

// Clear deletes the state file and withdraws the report, when there is one.
func (r *ResumeReporter) Clear() {
	if !r.active {
		return
	}
	os.Remove(r.file)
	if !r.reported {
		return
	}
	r.reported = false
	r.hasLast = false
	if sequence, ok := EncodeClearResume(r.options.Pid, r.timestamp(), r.options.Token); ok {
		r.options.Write(sequence)
	}
}

func (r *ResumeReporter) sendCurrent() {
	argv := append(append([]string{}, r.options.Command...), "--resume-file", r.file)
	sequence, ok := EncodeResume(ResumeReport{Pid: r.options.Pid, Time: r.timestamp(), Argv: argv, Cwd: &r.options.Cwd, Token: r.options.Token})
	if !ok {
		r.Clear()
		return
	}
	r.reported = true
	r.options.Write(sequence)
}

// Update records the pane's state and reports it, unless it is the state already reported.
func (r *ResumeReporter) Update(state ResumeState) {
	if !r.active {
		return
	}
	encoded, err := protocol.Marshal(state)
	if err != nil {
		return
	}
	text := string(encoded)
	if r.hasLast && text == r.lastJSON && r.reported {
		return
	}
	if !r.pruned {
		r.pruned = true
		PruneResumeFiles(r.options.Dir, r.options.Now(), ResumeFileMaxAgeMs)
	}
	mode := os.FileMode(0o600)
	if err := WriteAtomic(r.file, text+"\n", &mode); err != nil {
		r.Clear()
		return
	}
	r.lastJSON, r.hasLast = text, true
	r.sendCurrent()
}

// Rereport sends the standing report again, for a terminal that may have lost it: after the
// process is continued, say.
func (r *ResumeReporter) Rereport() {
	if r.active && r.reported {
		r.sendCurrent()
	}
}
