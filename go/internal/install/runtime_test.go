package install

// bin/runtime.mjs is tested in TypeScript through updater.test.ts (ported in internal/updater).
// These cover the helpers that file leaves untested.

import (
	"bytes"
	"errors"
	"os"
	"path/filepath"
	"reflect"
	"sort"
	"strings"
	"testing"
	"time"
)

func makeNodeRuntime(t *testing.T, home, version string) string {
	t.Helper()
	root := filepath.Join(home, version)
	write(t, filepath.Join(root, "package.json"), `{"version":"`+version+`"}`)
	write(t, filepath.Join(root, "dist", "main.cjs"), "// built\n")
	return root
}

func names(t *testing.T, dir string) []string {
	t.Helper()
	entries, err := os.ReadDir(dir)
	if err != nil {
		t.Fatal(err)
	}
	var result []string
	for _, entry := range entries {
		result = append(result, entry.Name())
	}
	sort.Strings(result)
	return result
}

func TestRuntimeHomeFollowsXDGDataHome(t *testing.T) {
	t.Setenv("HOME", "/home/someone")
	t.Setenv("XDG_DATA_HOME", "/data")
	if got := RuntimeHome(); got != "/data/claudesaurus" {
		t.Errorf("RuntimeHome = %q", got)
	}
	os.Unsetenv("XDG_DATA_HOME")
	if got := RuntimeHome(); got != "/home/someone/.local/share/claudesaurus" {
		t.Errorf("RuntimeHome = %q", got)
	}
}

func TestIsInsideDirIsStrict(t *testing.T) {
	for _, c := range []struct {
		target, parent string
		want           bool
	}{
		{"/a/b/c", "/a/b", true},
		{"/a/b", "/a/b", false},
		{"/a", "/a/b", false},
		{"/a/bc", "/a/b", false},
		{"/a/b/../c", "/a/b", false},
	} {
		if got := IsInsideDir(c.target, c.parent); got != c.want {
			t.Errorf("IsInsideDir(%q, %q) = %v", c.target, c.parent, got)
		}
	}
}

func TestLatestInstalledVersionSkipsUnfinishedAndOlderFolders(t *testing.T) {
	home := t.TempDir()
	makeNodeRuntime(t, home, "0.9.0")
	makeNodeRuntime(t, home, "0.10.0")
	write(t, filepath.Join(home, "0.11.0", "package.json"), "{}")
	write(t, filepath.Join(home, "v0.12.0", "package.json"), "{}")
	always := func(string) bool { return true }
	ready := func(root string) bool { return IsRuntimeReady(root, always) }

	if got := LatestInstalledVersion(home, "", ready); got == nil || got.Version != "0.10.0" {
		t.Errorf("latest = %+v, want 0.10.0", got)
	}
	if got := LatestInstalledVersion(home, "0.9.0", ready); got == nil || got.Root != filepath.Join(home, "0.10.0") {
		t.Errorf("after 0.9.0 = %+v", got)
	}
	if got := LatestInstalledVersion(home, "0.10.0", ready); got != nil {
		t.Errorf("after 0.10.0 = %+v, want none", got)
	}
	if got := LatestInstalledVersion(filepath.Join(home, "missing"), "", ready); got != nil {
		t.Errorf("in a missing home = %+v", got)
	}
	never := func(root string) bool { return IsRuntimeReady(root, func(string) bool { return false }) }
	if got := LatestInstalledVersion(home, "", never); got != nil {
		t.Errorf("with a damaged Electron = %+v, want none", got)
	}
}

func TestAGoRuntimeFolderIsReadyWhenItsProgramCanRun(t *testing.T) {
	home := t.TempDir()
	root := filepath.Join(home, "1.0.0")
	if IsGoRuntimeReady(root) {
		t.Error("a missing folder is ready")
	}
	write(t, GoBinary(root), "#!/bin/sh\n")
	if IsGoRuntimeReady(root) {
		t.Error("a program without its executable bit is ready")
	}
	if err := os.Chmod(GoBinary(root), 0o755); err != nil {
		t.Fatal(err)
	}
	if !IsGoRuntimeReady(root) {
		t.Error("a finished folder is not ready")
	}
	if got := LatestInstalledVersion(home, "0.12.1", IsGoRuntimeReady); got == nil || got.Version != "1.0.0" {
		t.Errorf("latest = %+v", got)
	}
}

func TestElectronIsIntactOnlyWithItsFrameworkSymlink(t *testing.T) {
	root := t.TempDir()
	if electronIntactAt(root) {
		t.Error("intact without PixelGUI")
	}
	pixel := filepath.Join(root, "node_modules", "@zenbu-labs", "pixel")
	write(t, filepath.Join(pixel, "package.json"), "{}")
	framework := filepath.Join(pixel, "electron/dist/Electron.app/Contents/Frameworks/Electron Framework.framework")
	write(t, filepath.Join(framework, "Versions", "A", "Electron Framework"), "binary")
	write(t, filepath.Join(framework, "Electron Framework"), "binary")
	if electronIntactAt(root) {
		t.Error("intact with the framework copied as a file")
	}
	if err := os.Remove(filepath.Join(framework, "Electron Framework")); err != nil {
		t.Fatal(err)
	}
	if err := os.Symlink("Versions/A/Electron Framework", filepath.Join(framework, "Electron Framework")); err != nil {
		t.Fatal(err)
	}
	if !electronIntactAt(root) {
		t.Error("not intact with the symlink in place")
	}
	if !electronIntactAt(filepath.Join(root, "dist")) {
		t.Error("PixelGUI is not found from a folder below the runtime's root")
	}
}

func TestPruneKeepsTheRunningVersionTheNewestTwoAndFreshSetups(t *testing.T) {
	home := t.TempDir()
	for _, version := range []string{"0.1.0", "0.2.0", "0.9.0", "0.10.0"} {
		makeNodeRuntime(t, home, version)
	}
	write(t, filepath.Join(home, "0.11.0.setup-1", "x"), "")
	write(t, filepath.Join(home, "0.11.0.lock"), "1\n")
	write(t, filepath.Join(home, "0.8.0.setup-2", "x"), "")
	write(t, filepath.Join(home, "0.10.0.damaged-3", "x"), "")
	now := time.Now()
	old := now.Add(-2 * time.Hour)
	if err := os.Chtimes(filepath.Join(home, "0.8.0.setup-2"), old, old); err != nil {
		t.Fatal(err)
	}

	PruneOldVersions(home, "0.1.0", now, StaleSetup)
	want := []string{"0.1.0", "0.10.0", "0.11.0.lock", "0.11.0.setup-1", "0.9.0"}
	if got := names(t, home); !reflect.DeepEqual(got, want) {
		t.Errorf("left %v, want %v", got, want)
	}
	PruneOldVersions(filepath.Join(home, "missing"), "0.1.0", now, StaleSetup)
}

func TestPrepareRuntimeCopiesTheAppAndInstallsItsDependencies(t *testing.T) {
	scratch := t.TempDir()
	appRoot := filepath.Join(scratch, "app")
	home := filepath.Join(scratch, "home")
	write(t, filepath.Join(appRoot, "package.json"), `{"version":"0.5.0"}`)
	write(t, filepath.Join(appRoot, "pnpm-lock.yaml"), "lockfileVersion: '9.0'\n")
	write(t, filepath.Join(appRoot, "dist", "main.cjs"), "// built\n")
	write(t, filepath.Join(appRoot, "bin", "claudesaurus.mjs"), "#!/usr/bin/env node\n")
	write(t, filepath.Join(appRoot, "README.md"), "not part of the runtime\n")
	if err := os.Chmod(filepath.Join(appRoot, "bin", "claudesaurus.mjs"), 0o755); err != nil {
		t.Fatal(err)
	}
	makeNodeRuntime(t, home, "0.1.0")
	makeNodeRuntime(t, home, "0.2.0")
	makeNodeRuntime(t, home, "0.3.0")

	var stderr bytes.Buffer
	installedIn := ""
	intact := true
	options := PrepareOptions{
		Home:   home,
		Stderr: &stderr,
		InstallDependencies: func(staging string) error {
			installedIn = staging
			if !exists(filepath.Join(staging, ".tmp")) {
				t.Error("the staging folder has no .tmp while dependencies install")
			}
			return os.Mkdir(filepath.Join(staging, "node_modules"), 0o777)
		},
		CheckElectron: func(string) bool { return intact },
	}
	ready, err := PrepareRuntime(appRoot, "0.5.0", options)
	if err != nil {
		t.Fatal(err)
	}
	if ready != filepath.Join(home, "0.5.0") || !strings.HasPrefix(installedIn, ready+".setup-") {
		t.Errorf("ready = %q, installed in %q", ready, installedIn)
	}
	if got, want := names(t, ready), []string{"bin", "dist", "node_modules", "package.json", "pnpm-lock.yaml"}; !reflect.DeepEqual(got, want) {
		t.Errorf("runtime holds %v, want %v", got, want)
	}
	if info, _ := os.Stat(filepath.Join(ready, "bin", "claudesaurus.mjs")); info == nil || info.Mode()&0o111 == 0 {
		t.Error("the launcher lost its executable bit")
	}
	if got, want := names(t, home), []string{"0.3.0", "0.5.0"}; !reflect.DeepEqual(got, want) {
		t.Errorf("home holds %v, want %v", got, want)
	}
	if want := "Setting up Claudesaurus 0.5.0 for first use. This downloads its runtime into " + home + " and takes about a minute.\n"; stderr.String() != want {
		t.Errorf("stderr = %q", stderr.String())
	}

	stderr.Reset()
	installedIn = ""
	if again, err := PrepareRuntime(appRoot, "0.5.0", options); err != nil || again != ready || installedIn != "" || stderr.Len() != 0 {
		t.Errorf("a second run did work: %q, %v, %q, %q", again, err, installedIn, stderr.String())
	}

	intact = false
	options.CheckElectron = func(root string) bool { return intact || root != ready }
	if again, err := PrepareRuntime(appRoot, "0.5.0", options); err != nil || again != ready {
		t.Errorf("repairing gave %q, %v", again, err)
	}
	if !strings.HasPrefix(stderr.String(), "The Claudesaurus 0.5.0 runtime in "+home+" has a damaged copy of Electron.") {
		t.Errorf("stderr = %q", stderr.String())
	}
}

func TestPrepareRuntimeReportsAFailedSetupAndLeavesNothingBehind(t *testing.T) {
	scratch := t.TempDir()
	appRoot := filepath.Join(scratch, "app")
	home := filepath.Join(scratch, "home")
	write(t, filepath.Join(appRoot, "package.json"), "{}")
	var stderr bytes.Buffer

	_, err := PrepareRuntime(appRoot, "0.5.0", PrepareOptions{
		Home:                home,
		Stderr:              &stderr,
		InstallDependencies: func(string) error { return errors.New("pnpm exited with status 1") },
		CheckElectron:       func(string) bool { return true },
	})
	var setup *SetupError
	if !errors.As(err, &setup) || setup.Message != "setup failed (pnpm exited with status 1). Check the network and run it again." {
		t.Errorf("err = %v", err)
	}
	_, err = PrepareRuntime(appRoot, "0.5.0", PrepareOptions{
		Home:                home,
		Stderr:              &stderr,
		InstallDependencies: func(string) error { return nil },
		CheckElectron:       func(string) bool { return false },
	})
	if !errors.As(err, &setup) || setup.Message != "setup failed: Electron was installed without its symlinks." {
		t.Errorf("err = %v", err)
	}
	if got := names(t, home); len(got) != 0 {
		t.Errorf("home holds %v after failed setups", got)
	}
}

func TestSetEnvReplacesAndEnvWithoutResumeTokenDrops(t *testing.T) {
	env := []string{"A=1", "OSC7577_TOKEN=secret", "B=2", "A=old"}
	if got, want := EnvWithoutResumeToken(env), []string{"A=1", "B=2", "A=old"}; !reflect.DeepEqual(got, want) {
		t.Errorf("EnvWithoutResumeToken = %v", got)
	}
	if got, want := SetEnv(env, "A", "3", "C", "4"), []string{"OSC7577_TOKEN=secret", "B=2", "A=3", "C=4"}; !reflect.DeepEqual(got, want) {
		t.Errorf("SetEnv = %v", got)
	}
}
