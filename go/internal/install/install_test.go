package install

// The six cases of src/main/install.test.ts, each named after its TypeScript test.

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"net/http"
	"net/http/httptest"
	"os"
	"os/exec"
	"path/filepath"
	"reflect"
	"strings"
	"testing"
)

func makeRelease(t *testing.T, scratch string) string {
	t.Helper()
	release := filepath.Join(scratch, "release")
	if err := os.MkdirAll(filepath.Join(release, "bin"), 0o777); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(release, "bin", "agent"), []byte("#!/bin/sh\necho hi\n"), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.Symlink("bin/agent", filepath.Join(release, "agent")); err != nil {
		t.Fatal(err)
	}
	return release
}

func expectRelease(t *testing.T, folder string) {
	t.Helper()
	info, err := os.Lstat(filepath.Join(folder, "agent"))
	if err != nil {
		t.Fatal(err)
	}
	if info.Mode()&os.ModeSymlink == 0 {
		t.Errorf("%s/agent is not a symlink", folder)
	}
	if target, _ := os.Readlink(filepath.Join(folder, "agent")); target != "bin/agent" {
		t.Errorf("agent points at %q, want bin/agent", target)
	}
	program, err := os.Stat(filepath.Join(folder, "bin", "agent"))
	if err != nil {
		t.Fatal(err)
	}
	if program.Mode()&0o111 == 0 {
		t.Errorf("bin/agent is not executable: %v", program.Mode())
	}
}

func run(t *testing.T, dir, name string, args ...string) {
	t.Helper()
	command := exec.Command(name, args...)
	command.Dir = dir
	if output, err := command.CombinedOutput(); err != nil {
		t.Fatalf("%s %v: %v\n%s", name, args, err, output)
	}
}

func hexSHA256(data []byte) string {
	sum := sha256.Sum256(data)
	return hex.EncodeToString(sum[:])
}

// TS: "checks a file's SHA-256 in either case"
func TestChecksAFilesSHA256InEitherCase(t *testing.T) {
	file := filepath.Join(t.TempDir(), "file")
	if err := os.WriteFile(file, []byte("hello"), 0o666); err != nil {
		t.Fatal(err)
	}
	digest := hexSHA256([]byte("hello"))
	if actual, err := SHA256Of(file); err != nil || actual != digest {
		t.Errorf("SHA256Of = %q, %v; want %q", actual, err, digest)
	}
	if err := VerifySHA256(file, strings.ToUpper(digest)); err != nil {
		t.Errorf("upper-case digest rejected: %v", err)
	}
	if err := VerifySHA256(file, strings.Repeat("0", 64)); err == nil || !strings.Contains(err.Error(), "SHA-256") {
		t.Errorf("wrong digest gave %v, want a SHA-256 error", err)
	}
}

// TS: "knows an archive by its address"
func TestKnowsAnArchiveByItsAddress(t *testing.T) {
	for address, want := range map[string]string{
		"https://x.test/a/agent-1.0-darwin.zip": "zip",
		"https://x.test/agent.tar.gz":           "tar.gz",
		"https://x.test/agent.tgz":              "tar.gz",
		"https://x.test/agent.tar.bz2":          "tar.bz2",
		"https://x.test/agent.tbz2?sig=1":       "tar.bz2",
		"https://x.test/agent":                  "raw",
	} {
		if kind, err := ArchiveKind(address); err != nil || kind != want {
			t.Errorf("ArchiveKind(%q) = %q, %v; want %q", address, kind, err, want)
		}
	}
}

// TS: "an agent's command must stay inside its folder"
func TestAnAgentsCommandMustStayInsideItsFolder(t *testing.T) {
	if path, err := CommandPath("/cache/agent", "./bin/agent"); err != nil || path != "/cache/agent/bin/agent" {
		t.Errorf("CommandPath = %q, %v", path, err)
	}
	for _, cmd := range []string{"../../bin/sh", "/bin/sh"} {
		if _, err := CommandPath("/cache/agent", cmd); err == nil || !strings.Contains(err.Error(), "outside") {
			t.Errorf("CommandPath(%q) gave %v, want an outside error", cmd, err)
		}
	}
}

// TS: "unpacks a zip and keeps its symlinks"
func TestUnpacksAZipAndKeepsItsSymlinks(t *testing.T) {
	scratch := t.TempDir()
	release := makeRelease(t, scratch)
	archive := filepath.Join(scratch, "release.zip")
	run(t, release, "zip", "-q", "-r", "-y", archive, ".")
	out := filepath.Join(scratch, "out")
	if err := ExtractArchive(context.Background(), archive, "zip", out); err != nil {
		t.Fatal(err)
	}
	expectRelease(t, out)
}

// TS: "unpacks a tarball and keeps its symlinks"
func TestUnpacksATarballAndKeepsItsSymlinks(t *testing.T) {
	scratch := t.TempDir()
	release := makeRelease(t, scratch)
	for _, c := range [][2]string{{"tar.gz", "-czf"}, {"tar.bz2", "-cjf"}} {
		kind, flag := c[0], c[1]
		archive := filepath.Join(scratch, "release."+kind)
		run(t, scratch, "tar", flag, archive, "-C", release, ".")
		out := filepath.Join(scratch, "out-"+kind)
		if err := ExtractArchive(context.Background(), archive, kind, out); err != nil {
			t.Fatal(err)
		}
		expectRelease(t, out)
	}
}

// TS: "downloads, checks and unpacks a release once"
func TestDownloadsChecksAndUnpacksAReleaseOnce(t *testing.T) {
	scratch := t.TempDir()
	release := makeRelease(t, scratch)
	archive := filepath.Join(scratch, "release.tar.gz")
	run(t, scratch, "tar", "-czf", archive, "-C", release, ".")
	bytes, err := os.ReadFile(archive)
	if err != nil {
		t.Fatal(err)
	}
	requests := 0
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		requests++
		_, _ = w.Write(bytes)
	}))
	defer server.Close()

	home := filepath.Join(scratch, "home")
	agent := Agent{ID: "test-agent", Name: "Test", Version: "1.0.0"}
	target := BinaryTarget{
		Archive: server.URL + "/release.tar.gz",
		Cmd:     "./agent",
		SHA256:  hexSHA256(bytes),
	}
	var reports []string
	ctx := context.Background()
	folder, err := InstallBinary(ctx, home, agent, target, func(status string) { reports = append(reports, status) })
	if err != nil {
		t.Fatal(err)
	}
	if want := filepath.Join(home, "agents", "test-agent", "1.0.0"); folder != want {
		t.Errorf("folder = %q, want %q", folder, want)
	}
	expectRelease(t, folder)
	if last := reports[len(reports)-1]; last != "Unpacking Test…" {
		t.Errorf("last report = %q", last)
	}
	if reports[0] != "Downloading Test 1.0.0…" {
		t.Errorf("first report = %q", reports[0])
	}
	again, err := InstallBinary(ctx, home, agent, target, func(string) {})
	if err != nil || again != folder {
		t.Errorf("second install = %q, %v", again, err)
	}
	if requests != 1 {
		t.Errorf("requests = %d, want 1", requests)
	}

	tampered := target
	tampered.SHA256 = strings.Repeat("0", 64)
	other := agent
	other.Version = "2.0.0"
	if _, err := InstallBinary(ctx, home, other, tampered, func(string) {}); err == nil || !strings.Contains(err.Error(), "SHA-256") {
		t.Errorf("tampered install gave %v, want a SHA-256 error", err)
	}
	entries, err := os.ReadDir(filepath.Join(home, "agents", "test-agent"))
	if err != nil {
		t.Fatal(err)
	}
	var names []string
	for _, entry := range entries {
		names = append(names, entry.Name())
	}
	if !reflect.DeepEqual(names, []string{"1.0.0"}) {
		t.Errorf("agent folder holds %v, want only 1.0.0", names)
	}
}

// Not in the TypeScript tests: a bare program is installed under its command's name.
func TestInstallsABareProgramUnderItsCommand(t *testing.T) {
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		_, _ = w.Write([]byte("#!/bin/sh\necho hi\n"))
	}))
	defer server.Close()
	home := t.TempDir()
	var reports []string
	folder, err := InstallBinary(
		context.Background(),
		home,
		Agent{ID: "raw", Name: "Raw", Version: "1.0.0"},
		BinaryTarget{Archive: server.URL + "/agent", Cmd: "./bin/agent"},
		func(status string) { reports = append(reports, status) },
	)
	if err != nil {
		t.Fatal(err)
	}
	info, err := os.Stat(filepath.Join(folder, "bin", "agent"))
	if err != nil || info.Mode().Perm() != 0o755 {
		t.Errorf("program: %v, %v", info, err)
	}
	marker, _ := os.ReadFile(filepath.Join(folder, installedMarker))
	if string(marker) != server.URL+"/agent\n" {
		t.Errorf("marker = %q", marker)
	}
	want := []string{"Downloading Raw 1.0.0…", "Downloading Raw 1.0.0… 100%", "Unpacking Raw…"}
	if !reflect.DeepEqual(reports, want) {
		t.Errorf("reports = %q, want %q", reports, want)
	}
}
