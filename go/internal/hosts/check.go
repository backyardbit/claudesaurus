package hosts

import (
	"context"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"time"

	"github.com/backyardbit/claudesaurus/go/internal/install"
	"github.com/backyardbit/claudesaurus/go/internal/jsfmt"
	"github.com/backyardbit/claudesaurus/go/internal/paths"
	"github.com/backyardbit/claudesaurus/go/internal/updater"
)

// src/main/hostCheck.ts: the check that runs on another machine before a subagent starts
// there, and brings its Claudesaurus up to the version the chat needs.

// Check is what the check found: the version the machine runs and whether the check updated
// it, or the reason it is not new enough.
type Check struct {
	OK      bool
	Version string
	Updated bool
	Reason  string
}

// JSON is the check as it is written to the result file: JSON.stringify of the TypeScript's
// HostCheck.
func (c Check) JSON() string {
	if c.OK {
		return `{"ok":true,"version":` + jsfmt.Quote(c.Version) + `,"updated":` + map[bool]string{true: "true", false: "false"}[c.Updated] + `}`
	}
	return `{"ok":false,"reason":` + jsfmt.Quote(c.Reason) + `}`
}

// ParseCheck reads a result file, and reports false for anything that is not one.
func ParseCheck(data []byte) (Check, bool) {
	object, isObject := jsfmt.AsObject(data)
	ok, isBool := object.Bool("ok")
	if !isObject || !isBool {
		return Check{}, false
	}
	if !ok {
		reason, isText := object.String("reason")
		return Check{Reason: reason}, isText
	}
	version, isText := object.String("version")
	updated, isFlag := object.Bool("updated")
	return Check{OK: true, Version: version, Updated: updated}, isText && isFlag
}

// Release is a published release, as the updater finds it.
type Release = updater.ReleaseInfo

// Machine is what EnsureVersion asks of the machine it runs on.
type Machine struct {
	// Installed is the version the `claudesaurus` command runs, "" when there is none.
	Installed func() string
	// Latest is the newest release, nil when it cannot be found.
	Latest func(current string) *Release
	// Install installs a release, and reports false when another install is under way.
	Install func(release Release, current string) (installed bool, err error)
}

// EnsureVersion makes sure the machine runs at least the required version, installing the
// newest release when it does not.
func EnsureVersion(required string, machine Machine) (Check, error) {
	before := machine.Installed()
	if before == "" {
		return Check{Reason: "Claudesaurus is not installed there"}, nil
	}
	if install.CompareVersions(before, required) >= 0 {
		return Check{OK: true, Version: before}, nil
	}
	release := machine.Latest(before)
	if release == nil {
		return Check{Reason: "it has " + before + ", and it could not find the newest release"}, nil
	}
	if install.CompareVersions(release.Version, required) < 0 {
		return Check{Reason: "it has " + before + ", and the newest release, " + release.Version + ", is older than the " + required + " this chat needs"}, nil
	}
	installed, err := machine.Install(*release, before)
	if err != nil {
		return Check{}, err
	}
	if !installed {
		return Check{Reason: "another update of Claudesaurus is running there; try again soon"}, nil
	}
	after := machine.Installed()
	if after != "" && install.CompareVersions(after, required) >= 0 {
		return Check{OK: true, Version: after, Updated: true}, nil
	}
	if after == "" {
		after = "null"
	}
	return Check{Reason: "it installed " + release.Version + ", but claudesaurus still runs " + after}, nil
}

// installedVersion is what `claudesaurus --version` prints here: the launcher on the PATH, which
// hands over to the newest version installed.
func installedVersion() string {
	ctx, cancel := context.WithTimeout(context.Background(), time.Minute)
	defer cancel()
	stdout, _ := exec.CommandContext(ctx, "claudesaurus", "--version").Output()
	lines := strings.Split(jsfmt.Trim(string(stdout)), "\n")
	if version := lines[len(lines)-1]; install.IsSemver(version) {
		return version
	}
	return ""
}

const sweepAge = time.Hour

// Sweep removes the entries of a folder whose names start with prefix and that were last
// changed over an hour ago: whatever they hold, or with onlyEmpty only the empty folders among
// them. It is how a check clears what older checks and links left behind.
func Sweep(folder, prefix string, onlyEmpty bool, now time.Time) {
	entries, err := os.ReadDir(folder)
	if err != nil {
		return
	}
	for _, entry := range entries {
		if !strings.HasPrefix(entry.Name(), prefix) {
			continue
		}
		path := filepath.Join(folder, entry.Name())
		info, err := os.Stat(path)
		if err != nil || now.Sub(info.ModTime()) < sweepAge {
			continue
		}
		if onlyEmpty {
			// Remove refuses a folder that holds anything, as rmdir does.
			if info.IsDir() {
				os.Remove(path)
			}
			continue
		}
		os.RemoveAll(path)
	}
}

// Main is the check as the program runs it on the machine it is installed on: asked for with
// EntryEnv set to "host-check" and the arguments --version, the required version and the file
// to write the result to. (--version is there for a Claudesaurus that does not know the entry:
// it prints its version and stops, instead of opening a chat.) It returns the exit status.
func Main(args []string) int {
	if len(args) != 3 || args[0] != "--version" || args[1] == "" || args[2] == "" {
		return 2
	}
	required, resultFile := args[1], args[2]
	Sweep("/tmp", "claudesaurus-check-", false, time.Now())
	Sweep(paths.State(nil, "links"), "", true, time.Now())
	none := time.Duration(0)
	check, err := EnsureVersion(required, Machine{
		Installed: installedVersion,
		Latest: func(current string) *Release {
			return updater.CheckLatestRelease(context.Background(), updater.CheckOptions{
				URL:            updater.LatestReleaseURL,
				CurrentVersion: current,
				CacheFile:      filepath.Join(paths.Cache(), "update-check.json"),
				CheckInterval:  &none,
				Layout:         updater.GoLayout(),
			})
		},
		Install: func(release Release, current string) (bool, error) {
			installed, err := updater.InstallUpdate(context.Background(), release, updater.InstallOptions{
				Home:           install.RuntimeHome(),
				CurrentVersion: current,
				Layout:         updater.GoLayout(),
			})
			return installed != nil, err
		},
	})
	if err != nil {
		check = Check{Reason: err.Error()}
	}
	os.WriteFile(resultFile, []byte(check.JSON()), 0o666)
	return 0
}
