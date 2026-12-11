package install

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"fmt"
	"io"
	"math"
	"net/http"
	"net/url"
	"os"
	"os/exec"
	"path/filepath"
	"strconv"
	"strings"
)

const (
	installedMarker = ".claudesaurus-installed"
	progressStep    = 0.05
)

// SHA256Of is the hex SHA-256 of a file.
func SHA256Of(file string) (string, error) {
	in, err := os.Open(file)
	if err != nil {
		return "", err
	}
	defer in.Close()
	hash := sha256.New()
	if _, err := io.Copy(hash, in); err != nil {
		return "", err
	}
	return hex.EncodeToString(hash.Sum(nil)), nil
}

// VerifySHA256 fails unless file's SHA-256 is expected, in either case.
func VerifySHA256(file, expected string) error {
	actual, err := SHA256Of(file)
	if err != nil {
		return err
	}
	if actual != strings.ToLower(expected) {
		return fmt.Errorf("The download's SHA-256 is %s, but the registry says %s.", actual, expected)
	}
	return nil
}

// ArchiveKind tells an archive's format from its address: "zip", "tar.gz", "tar.bz2", or "raw"
// for a bare program. The query string is not part of the name.
func ArchiveKind(address string) (string, error) {
	parsed, err := url.Parse(address)
	if err != nil || parsed.Scheme == "" {
		return "", fmt.Errorf("Invalid URL: %s", address)
	}
	name := strings.ToLower(parsed.EscapedPath())
	switch {
	case strings.HasSuffix(name, ".zip"):
		return "zip", nil
	case strings.HasSuffix(name, ".tar.gz"), strings.HasSuffix(name, ".tgz"):
		return "tar.gz", nil
	case strings.HasSuffix(name, ".tar.bz2"), strings.HasSuffix(name, ".tbz2"):
		return "tar.bz2", nil
	}
	return "raw", nil
}

// RunCommand runs a program and, when it fails, reports it as Node's execFile does: the command
// line, then what it wrote to stderr.
func RunCommand(ctx context.Context, name string, args ...string) error {
	command := exec.CommandContext(ctx, name, args...)
	var stderr strings.Builder
	command.Stderr = &stderr
	if err := command.Run(); err != nil {
		if _, failed := err.(*exec.ExitError); !failed {
			return err
		}
		return fmt.Errorf("Command failed: %s\n%s", strings.Join(append([]string{name}, args...), " "), stderr.String())
	}
	return nil
}

// ExtractArchive unpacks archive into destination with the system's unzip or tar, which keep
// symlinks.
func ExtractArchive(ctx context.Context, archive, kind, destination string) error {
	if err := os.MkdirAll(destination, 0o777); err != nil {
		return err
	}
	switch kind {
	case "zip":
		return RunCommand(ctx, "unzip", "-q", "-o", archive, "-d", destination)
	case "tar.gz":
		return RunCommand(ctx, "tar", "-xzf", archive, "-C", destination)
	case "tar.bz2":
		return RunCommand(ctx, "tar", "-xjf", archive, "-C", destination)
	}
	return fmt.Errorf("Unknown archive kind: %s", kind)
}

// CommandPath is the full path of an agent's command, which must be inside its folder.
func CommandPath(folder, cmd string) (string, error) {
	base, err := filepath.Abs(folder)
	if err != nil {
		return "", err
	}
	resolved := filepath.Clean(cmd)
	if !filepath.IsAbs(cmd) {
		resolved = filepath.Join(base, cmd)
	}
	relative, err := filepath.Rel(base, resolved)
	if err != nil || strings.HasPrefix(relative, "..") || filepath.IsAbs(relative) {
		return "", fmt.Errorf("The agent's command %s is outside its folder.", cmd)
	}
	return resolved, nil
}

// Agent names what is being installed.
type Agent struct {
	ID      string
	Name    string
	Version string
}

// BinaryTarget is one platform's binary release in the ACP registry.
type BinaryTarget struct {
	Archive string            `json:"archive"`
	Cmd     string            `json:"cmd"`
	Args    []string          `json:"args,omitempty"`
	Env     map[string]string `json:"env,omitempty"`
	SHA256  string            `json:"sha256,omitempty"`
}

// Doer sends an HTTP request. *http.Client is one.
type Doer interface {
	Do(request *http.Request) (*http.Response, error)
}

// HTTPClient downloads agent binaries. Tests point it at a local server.
var HTTPClient Doer = http.DefaultClient

// InstallBinary downloads an agent's binary release into home/agents/ID/VERSION, once: a folder
// that already holds the installed marker is returned as it is. report gets a line for each step
// and each 5% of the download.
func InstallBinary(ctx context.Context, home string, agent Agent, target BinaryTarget, report func(status string)) (folder string, err error) {
	parent := filepath.Join(home, "agents", agent.ID)
	folder = filepath.Join(parent, agent.Version)
	if exists(filepath.Join(folder, installedMarker)) {
		return folder, nil
	}

	if err := os.MkdirAll(parent, 0o777); err != nil {
		return "", err
	}
	staging := folder + ".setup-" + strconv.Itoa(os.Getpid())
	archive := staging + ".download"
	if err := os.RemoveAll(staging); err != nil {
		return "", err
	}
	defer func() {
		_ = os.Remove(archive)
		_ = os.RemoveAll(staging)
	}()

	label := "Downloading " + agent.Name + " " + agent.Version
	report(label + "…")
	request, err := http.NewRequestWithContext(ctx, http.MethodGet, target.Archive, nil)
	if err != nil {
		return "", err
	}
	response, err := HTTPClient.Do(request)
	if err != nil {
		return "", err
	}
	defer response.Body.Close()
	if response.StatusCode < 200 || response.StatusCode > 299 {
		return "", fmt.Errorf("HTTP %d from %s", response.StatusCode, target.Archive)
	}
	total, _ := strconv.ParseFloat(response.Header.Get("Content-Length"), 64)
	if math.IsNaN(total) {
		total = 0
	}
	out, err := os.Create(archive)
	if err != nil {
		return "", err
	}
	progress := &counted{total: total, label: label, report: report}
	_, err = io.Copy(io.MultiWriter(out, progress), response.Body)
	if closeErr := out.Close(); err == nil {
		err = closeErr
	}
	if err != nil {
		return "", err
	}

	if target.SHA256 != "" {
		report("Checking " + agent.Name + "…")
		if err := VerifySHA256(archive, target.SHA256); err != nil {
			return "", err
		}
	}
	report("Unpacking " + agent.Name + "…")
	kind, err := ArchiveKind(target.Archive)
	if err != nil {
		return "", err
	}
	if kind == "raw" {
		if err := os.MkdirAll(staging, 0o777); err != nil {
			return "", err
		}
		program, err := CommandPath(staging, target.Cmd)
		if err != nil {
			return "", err
		}
		if err := os.MkdirAll(filepath.Dir(program), 0o777); err != nil {
			return "", err
		}
		if err := os.Rename(archive, program); err != nil {
			return "", err
		}
		if err := os.Chmod(program, 0o755); err != nil {
			return "", err
		}
	} else if err := ExtractArchive(ctx, archive, kind, staging); err != nil {
		return "", err
	}
	if err := os.WriteFile(filepath.Join(staging, installedMarker), []byte(target.Archive+"\n"), 0o666); err != nil {
		return "", err
	}
	if exists(filepath.Join(folder, installedMarker)) {
		return folder, nil
	}
	if err := os.RemoveAll(folder); err != nil {
		return "", err
	}
	if err := os.Rename(staging, folder); err != nil {
		return "", err
	}
	return folder, nil
}

// counted reports a download's progress in steps of progressStep.
type counted struct {
	total    float64
	received float64
	shown    float64
	label    string
	report   func(string)
}

func (c *counted) Write(chunk []byte) (int, error) {
	c.received += float64(len(chunk))
	if c.total != 0 {
		fraction := c.received / c.total
		if fraction-c.shown >= progressStep || (fraction >= 1 && c.shown != 1) {
			c.shown = fraction
			c.report(fmt.Sprintf("%s… %d%%", c.label, int(math.Floor(fraction*100+0.5))))
		}
	}
	return len(chunk), nil
}
