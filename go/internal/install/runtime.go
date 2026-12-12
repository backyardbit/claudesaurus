// Package install ports bin/runtime.mjs, bin/rex-actions.mjs and src/main/install.ts: the runtime
// folder under the user's data home, Rex's command palette actions, and downloaded agent binaries.
package install

import (
	"errors"
	"fmt"
	"io"
	"os"
	"os/exec"
	"os/user"
	"path/filepath"
	"regexp"
	"runtime"
	"sort"
	"strings"
	"time"
)

// PNPM is the package manager the Node runtime's dependencies are installed with.
const PNPM = "pnpm@9.15.4"

const (
	// StaleSetup is how long an unfinished setup folder or lock is left alone.
	StaleSetup = time.Hour
	// KeepVersions is how many of the newest installed versions pruning keeps.
	KeepVersions = 2
)

var (
	appFiles = []string{"package.json", "pnpm-lock.yaml", "patches", "bin", "dist", "rex"}
	semverRe = regexp.MustCompile(`^(0|[1-9][0-9]*)\.(0|[1-9][0-9]*)\.(0|[1-9][0-9]*)$`)
)

// HomeDir is the user's home folder, as Node's os.homedir() finds it.
func HomeDir() string {
	if home := os.Getenv("HOME"); home != "" {
		return home
	}
	if current, err := user.Current(); err == nil {
		return current.HomeDir
	}
	return ""
}

// RuntimeHome is where installed versions live: $XDG_DATA_HOME/claudesaurus, or
// ~/.local/share/claudesaurus. A set but empty XDG_DATA_HOME is used as it is, as in the launcher.
func RuntimeHome() string {
	data, ok := os.LookupEnv("XDG_DATA_HOME")
	if !ok {
		data = filepath.Join(HomeDir(), ".local", "share")
	}
	return filepath.Join(data, "claudesaurus")
}

// IsSemver reports whether value is three plain numerals, which is also what makes it safe to use
// as a folder name.
func IsSemver(value string) bool {
	return semverRe.MatchString(value)
}

func compareNumerals(a, b string) int {
	if len(a) != len(b) {
		return len(a) - len(b)
	}
	return strings.Compare(a, b)
}

// CompareVersions orders two semver strings. Anything that is not semver compares equal.
func CompareVersions(a, b string) int {
	left := semverRe.FindStringSubmatch(a)
	right := semverRe.FindStringSubmatch(b)
	if left == nil || right == nil {
		return 0
	}
	for i := 1; i <= 3; i++ {
		if diff := compareNumerals(left[i], right[i]); diff != 0 {
			return diff
		}
	}
	return 0
}

// IsInsideDir reports whether target is strictly inside parent.
func IsInsideDir(target, parent string) bool {
	absParent, err := filepath.Abs(parent)
	if err != nil {
		return false
	}
	absTarget, err := filepath.Abs(target)
	if err != nil {
		return false
	}
	relative, err := filepath.Rel(absParent, absTarget)
	if err != nil {
		return false
	}
	return relative != "." && !strings.HasPrefix(relative, "..") && !filepath.IsAbs(relative)
}

func exists(path string) bool {
	_, err := os.Stat(path)
	return err == nil
}

// resolvePixel finds @zenbu-labs/pixel the way Node resolves it from root/package.json: in
// node_modules of root, then of each folder above it.
func resolvePixel(root string) (string, bool) {
	dir, err := filepath.Abs(root)
	if err != nil {
		return "", false
	}
	for {
		candidate := filepath.Join(dir, "node_modules", "@zenbu-labs", "pixel")
		if exists(filepath.Join(candidate, "package.json")) {
			if real, err := filepath.EvalSymlinks(candidate); err == nil {
				return real, true
			}
			return candidate, true
		}
		parent := filepath.Dir(dir)
		if parent == dir {
			return "", false
		}
		dir = parent
	}
}

// electronIntactAt is the macOS check, kept apart from the platform so it can be tested anywhere.
func electronIntactAt(root string) bool {
	pixel, ok := resolvePixel(root)
	if !ok {
		return false
	}
	framework := filepath.Join(
		pixel,
		"electron/dist/Electron.app/Contents/Frameworks/Electron Framework.framework",
	)
	info, err := os.Lstat(filepath.Join(framework, "Electron Framework"))
	return err == nil && info.Mode()&os.ModeSymlink != 0
}

// ElectronIntact reports whether the Node runtime in root still has Electron's symlinks, which a
// copy through Homebrew or a careless unpacker flattens on macOS. Other platforms always pass.
// It only matters for a Node runtime folder; a Go build has no Electron.
func ElectronIntact(root string) bool {
	if runtime.GOOS != "darwin" {
		return true
	}
	return electronIntactAt(root)
}

// IsRuntimeReady reports whether root is a finished Node runtime folder (the TypeScript app's
// isRuntimeReady). A nil checkElectron means ElectronIntact.
func IsRuntimeReady(root string, checkElectron func(root string) bool) bool {
	if checkElectron == nil {
		checkElectron = ElectronIntact
	}
	return exists(filepath.Join(root, "package.json")) &&
		exists(filepath.Join(root, "dist", "main.cjs")) &&
		checkElectron(root)
}

// GoBinary is where a Go runtime folder keeps its program.
func GoBinary(root string) string {
	return filepath.Join(root, "bin", "claudesaurus")
}

// IsGoRuntimeReady reports whether root is a finished Go runtime folder: one that holds an
// executable bin/claudesaurus.
func IsGoRuntimeReady(root string) bool {
	info, err := os.Stat(GoBinary(root))
	return err == nil && info.Mode().IsRegular() && info.Mode()&0o111 != 0
}

// Installed is one version in the runtime home.
type Installed struct {
	Version string `json:"version"`
	Root    string `json:"root"`
}

// LatestInstalledVersion finds the newest ready version in home that is newer than afterVersion
// (any version when afterVersion is empty). ready decides what a finished folder is; nil means a
// Node runtime folder, as in the TypeScript app.
func LatestInstalledVersion(home, afterVersion string, ready func(root string) bool) *Installed {
	if ready == nil {
		ready = func(root string) bool { return IsRuntimeReady(root, nil) }
	}
	entries, err := os.ReadDir(home)
	if err != nil {
		return nil
	}
	var best *Installed
	for _, entry := range entries {
		name := entry.Name()
		if !IsSemver(name) {
			continue
		}
		if afterVersion != "" && CompareVersions(name, afterVersion) <= 0 {
			continue
		}
		if best != nil && CompareVersions(name, best.Version) <= 0 {
			continue
		}
		root := filepath.Join(home, name)
		if ready(root) {
			best = &Installed{Version: name, Root: root}
		}
	}
	return best
}

// PruneOldVersions removes everything in home except the running version and the newest
// KeepVersions installed ones. Setup folders and locks younger than stale are left for whoever
// is still writing them. It stops quietly at the first error.
func PruneOldVersions(home, version string, now time.Time, stale time.Duration) {
	entries, err := os.ReadDir(home)
	if err != nil {
		return
	}
	var installed []string
	for _, entry := range entries {
		if IsSemver(entry.Name()) {
			installed = append(installed, entry.Name())
		}
	}
	sort.SliceStable(installed, func(i, j int) bool {
		return CompareVersions(installed[i], installed[j]) > 0
	})
	keep := map[string]bool{version: true}
	for i := 0; i < len(installed) && i < KeepVersions; i++ {
		keep[installed[i]] = true
	}
	for _, entry := range entries {
		name := entry.Name()
		if keep[name] {
			continue
		}
		path := filepath.Join(home, name)
		if strings.Contains(name, ".setup-") || strings.HasSuffix(name, ".lock") {
			info, err := os.Stat(path)
			if err != nil {
				return
			}
			if now.Sub(info.ModTime()) < stale {
				continue
			}
		}
		if err := os.RemoveAll(path); err != nil {
			return
		}
	}
}

// PrepareOptions are the parts of PrepareRuntime a test or another runtime replaces.
type PrepareOptions struct {
	// Home is the runtime home. Empty means RuntimeHome().
	Home string
	// NodePath is the node program whose npx installs the dependencies. Empty means "node".
	NodePath string
	// Stderr gets the notes about what is happening. Nil means os.Stderr.
	Stderr io.Writer
	// InstallDependencies fills staging's node_modules. Nil runs pnpm through npx.
	InstallDependencies func(staging string) error
	// CheckElectron is ElectronIntact unless set.
	CheckElectron func(root string) bool
	// Now is time.Now unless set.
	Now func() time.Time
}

// SetupError is a failed setup, worded as the launcher prints it after "claudesaurus: ".
type SetupError struct{ Message string }

func (e *SetupError) Error() string { return e.Message }

// PrepareRuntime copies the app from appRoot into the runtime home as version and installs its
// Node dependencies there, as the TypeScript launcher does on first run. A Go build does not
// need it (see RUNTIME.md); it is here for a launcher that still has to set up a Node runtime.
func PrepareRuntime(appRoot, version string, options PrepareOptions) (string, error) {
	home := options.Home
	if home == "" {
		home = RuntimeHome()
	}
	stderr := options.Stderr
	if stderr == nil {
		stderr = os.Stderr
	}
	checkElectron := options.CheckElectron
	if checkElectron == nil {
		checkElectron = ElectronIntact
	}
	now := time.Now
	if options.Now != nil {
		now = options.Now
	}

	ready := filepath.Join(home, version)
	existing := exists(ready)
	if existing && checkElectron(ready) {
		return ready, nil
	}
	if existing {
		fmt.Fprintf(stderr, "The Claudesaurus %s runtime in %s has a damaged copy of Electron. Setting it up again, which takes about a minute.\n", version, home)
	} else {
		fmt.Fprintf(stderr, "Setting up Claudesaurus %s for first use. This downloads its runtime into %s and takes about a minute.\n", version, home)
	}

	staging := fmt.Sprintf("%s.setup-%d", ready, os.Getpid())
	if err := os.RemoveAll(staging); err != nil {
		return "", err
	}
	if err := os.MkdirAll(staging, 0o777); err != nil {
		return "", err
	}
	for _, name := range appFiles {
		source := filepath.Join(appRoot, name)
		if !exists(source) {
			continue
		}
		if err := copyTree(source, filepath.Join(staging, name)); err != nil {
			return "", err
		}
	}

	temporary := filepath.Join(staging, ".tmp")
	if err := os.Mkdir(temporary, 0o777); err != nil {
		return "", err
	}
	installDependencies := options.InstallDependencies
	if installDependencies == nil {
		nodePath := options.NodePath
		installDependencies = func(staging string) error {
			return runPnpmInstall(staging, nodePath, temporary)
		}
	}
	installErr := installDependencies(staging)
	if installErr != nil || !checkElectron(staging) {
		_ = os.RemoveAll(staging)
		if installErr != nil {
			return "", &SetupError{fmt.Sprintf("setup failed (%s). Check the network and run it again.", installErr)}
		}
		return "", &SetupError{"setup failed: Electron was installed without its symlinks."}
	}
	_ = os.RemoveAll(temporary)

	if existing {
		_ = os.Rename(ready, fmt.Sprintf("%s.damaged-%d", ready, os.Getpid()))
	}
	if err := os.Rename(staging, ready); err != nil {
		_ = os.RemoveAll(staging)
		if !exists(ready) {
			return "", err
		}
	}
	PruneOldVersions(home, version, now(), StaleSetup)
	return ready, nil
}

// BesideNode is program in node's folder when node is given by its full path and the program is
// there, and the bare program name otherwise.
func BesideNode(nodePath, program string) string {
	beside := filepath.Join(filepath.Dir(nodePath), program)
	if filepath.IsAbs(nodePath) && exists(beside) {
		return beside
	}
	return program
}

// PnpmInstallArgs are npx's arguments for installing a runtime's dependencies.
func PnpmInstallArgs() []string {
	return []string{"--yes", PNPM, "install", "--prod", "--frozen-lockfile", "--config.side-effects-cache=false"}
}

func runPnpmInstall(staging, nodePath, temporary string) error {
	if nodePath == "" {
		nodePath = "node"
	}
	nodeFolder := filepath.Dir(nodePath)
	command := exec.Command(BesideNode(nodePath, "npx"), PnpmInstallArgs()...)
	command.Dir = staging
	command.Stdout = os.Stdout
	command.Stderr = os.Stderr
	command.Env = SetEnv(
		EnvWithoutResumeToken(os.Environ()),
		"TMPDIR", temporary,
		"PATH", nodeFolder+string(os.PathListSeparator)+os.Getenv("PATH"),
	)
	err := command.Run()
	var exit *exec.ExitError
	if errors.As(err, &exit) {
		return fmt.Errorf("pnpm exited with status %d", exit.ExitCode())
	}
	return err
}

// ResumeTokenEnv is the terminal's resume token, which must not reach programs we start.
const ResumeTokenEnv = "OSC7577_TOKEN"

// EnvWithoutResumeToken is env without the terminal's resume token.
func EnvWithoutResumeToken(env []string) []string {
	clean := make([]string, 0, len(env))
	for _, entry := range env {
		if !strings.HasPrefix(entry, ResumeTokenEnv+"=") {
			clean = append(clean, entry)
		}
	}
	return clean
}

// SetEnv returns env with each name set to its value, given as name, value pairs. Earlier
// entries for a name are dropped, so the result has it once.
func SetEnv(env []string, pairs ...string) []string {
	set := make(map[string]string, len(pairs)/2)
	for i := 0; i+1 < len(pairs); i += 2 {
		set[pairs[i]] = pairs[i+1]
	}
	result := make([]string, 0, len(env)+len(set))
	for _, entry := range env {
		name, _, _ := strings.Cut(entry, "=")
		if _, replaced := set[name]; !replaced {
			result = append(result, entry)
		}
	}
	for i := 0; i+1 < len(pairs); i += 2 {
		if value, ok := set[pairs[i]]; ok {
			result = append(result, pairs[i]+"="+value)
			delete(set, pairs[i])
		}
	}
	return result
}

// copyTree copies a file or folder as fs.cpSync does with recursive set: modes are kept, and a
// symlink stays a symlink, pointing at its target's full path.
func copyTree(source, destination string) error {
	info, err := os.Lstat(source)
	if err != nil {
		return err
	}
	switch {
	case info.Mode()&os.ModeSymlink != 0:
		target, err := os.Readlink(source)
		if err != nil {
			return err
		}
		if !filepath.IsAbs(target) {
			target = filepath.Join(filepath.Dir(source), target)
		}
		return os.Symlink(target, destination)
	case info.IsDir():
		if err := os.MkdirAll(destination, info.Mode().Perm()|0o700); err != nil {
			return err
		}
		entries, err := os.ReadDir(source)
		if err != nil {
			return err
		}
		for _, entry := range entries {
			if err := copyTree(filepath.Join(source, entry.Name()), filepath.Join(destination, entry.Name())); err != nil {
				return err
			}
		}
		return nil
	default:
		in, err := os.Open(source)
		if err != nil {
			return err
		}
		defer in.Close()
		out, err := os.OpenFile(destination, os.O_WRONLY|os.O_CREATE|os.O_TRUNC, info.Mode().Perm())
		if err != nil {
			return err
		}
		if _, err := io.Copy(out, in); err != nil {
			out.Close()
			return err
		}
		return out.Close()
	}
}
