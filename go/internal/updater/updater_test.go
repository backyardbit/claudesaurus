package updater

// The cases of src/main/updater.test.ts, each named after its TypeScript test. Its eighth case,
// "restartArgs replaces session flags…", tests the launcher and is ported in internal/launcher.

import (
	"bytes"
	"context"
	"crypto/sha256"
	"encoding/hex"
	"io"
	"net/http"
	"os"
	"os/exec"
	"path/filepath"
	"reflect"
	"strconv"
	"strings"
	"testing"
	"time"

	"github.com/backyardbit/claudesaurus/go/internal/install"
)

// fetchFn stands in for the network, as the TypeScript tests' fetchFn does.
type fetchFn func(request *http.Request) (*http.Response, error)

func (f fetchFn) Do(request *http.Request) (*http.Response, error) { return f(request) }

func respond(status int, body []byte, headers map[string]string) *http.Response {
	response := &http.Response{
		StatusCode: status,
		Header:     http.Header{},
		Body:       io.NopCloser(bytes.NewReader(body)),
	}
	for name, value := range headers {
		response.Header.Set(name, value)
	}
	return response
}

func mustWrite(t *testing.T, file, content string, mode os.FileMode) {
	t.Helper()
	if err := os.MkdirAll(filepath.Dir(file), 0o777); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(file, []byte(content), mode); err != nil {
		t.Fatal(err)
	}
}

func archiveOf(t *testing.T, dir, name string) (bytes []byte, digest string) {
	t.Helper()
	archive := filepath.Join(dir, name+".tar.gz")
	if output, err := exec.Command("tar", "-czf", archive, "-C", dir, name).CombinedOutput(); err != nil {
		t.Fatalf("tar: %v\n%s", err, output)
	}
	bytes, err := os.ReadFile(archive)
	if err != nil {
		t.Fatal(err)
	}
	sum := sha256.Sum256(bytes)
	return bytes, hex.EncodeToString(sum[:])
}

func makeReleaseArchive(t *testing.T, dir, version, pkgVersion string) (bytes []byte, digest string) {
	t.Helper()
	name := "claudesaurus-" + version
	src := filepath.Join(dir, name)
	mustWrite(t, filepath.Join(src, "package.json"), `{"name":"claudesaurus","version":"`+pkgVersion+`"}`, 0o666)
	mustWrite(t, filepath.Join(src, "pnpm-lock.yaml"), "lockfileVersion: '9.0'\n", 0o666)
	mustWrite(t, filepath.Join(src, "dist", "main.cjs"), "// built\n", 0o666)
	return archiveOf(t, dir, name)
}

func makeInstalledVersion(t *testing.T, home, version string) string {
	t.Helper()
	root := filepath.Join(home, version)
	mustWrite(t, filepath.Join(root, "package.json"), `{"version":"`+version+`"}`, 0o666)
	mustWrite(t, filepath.Join(root, "dist", "main.cjs"), "// built\n", 0o666)
	return root
}

// testLayout is the Node layout with the TypeScript tests' fakes: checkElectron always passes
// and installDependencies records where it ran.
func testLayout(installedIn *string) *Layout {
	return NodeLayout(
		func(_ context.Context, staging, _ string) error {
			if installedIn != nil {
				*installedIn = staging
			}
			return nil
		},
		func(string) bool { return true },
	)
}

func ptr[T any](value T) *T { return &value }

// TS: "compares plain semver strings and rejects unsafe folder names"
func TestComparesPlainSemverStringsAndRejectsUnsafeFolderNames(t *testing.T) {
	if !IsSemver("0.3.1") || IsSemver("v0.3.1") || IsSemver("../0.3.1") {
		t.Error("IsSemver")
	}
	for _, c := range []struct {
		a, b string
		sign int
	}{
		{"0.3.1", "0.3.0", 1},
		{"0.10.0", "0.3.9", 1},
		{"1.0.0", "0.99.99", 1},
		{"0.3.0", "0.3.0", 0},
		{"0.2.9", "0.3.0", -1},
	} {
		got := CompareVersions(c.a, c.b)
		if (got > 0) != (c.sign > 0) || (got < 0) != (c.sign < 0) {
			t.Errorf("CompareVersions(%q, %q) = %d", c.a, c.b, got)
		}
	}
}

// TS: "parses GitHub latest release metadata and ignores drafts, prereleases or missing assets"
func TestParsesGitHubLatestReleaseMetadataAndIgnoresDraftsPrereleasesOrMissingAssets(t *testing.T) {
	valid := `{"tag_name":"v0.4.0","draft":false,"prerelease":false,"assets":[{"name":"claudesaurus-0.4.0.tar.gz","browser_download_url":"https://example.test/claudesaurus-0.4.0.tar.gz","digest":"sha256:abcdef0123456789"}]}`
	want := &ReleaseInfo{
		Version: "0.4.0",
		URL:     "https://example.test/claudesaurus-0.4.0.tar.gz",
		SHA256:  ptr("abcdef0123456789"),
	}
	if got := ParseLatestRelease(valid, nil); !reflect.DeepEqual(got, want) {
		t.Errorf("valid release = %+v", got)
	}
	for name, text := range map[string]string{
		"prerelease":    `{"tag_name":"v0.4.0","prerelease":true,"assets":[{"name":"claudesaurus-0.4.0.tar.gz","browser_download_url":"https://example.test/claudesaurus-0.4.0.tar.gz"}]}`,
		"missing asset": `{"tag_name":"v0.4.0","assets":[{"name":"other.tar.gz","browser_download_url":"https://example.test/other.tar.gz"}]}`,
		"not json":      "not json",
	} {
		if got := ParseLatestRelease(text, nil); got != nil {
			t.Errorf("%s = %+v, want nil", name, got)
		}
	}
}

// TS: "shares update checks via disk cache and ETag 304 without burning rate limit"
func TestSharesUpdateChecksViaDiskCacheAndETag304WithoutBurningRateLimit(t *testing.T) {
	cacheFile := filepath.Join(t.TempDir(), "update-check.json")
	calls := 0
	lastIfNoneMatch := ""
	currentTime := int64(1_000_000)

	fetch := fetchFn(func(request *http.Request) (*http.Response, error) {
		calls++
		lastIfNoneMatch = request.Header.Get("If-None-Match")
		if lastIfNoneMatch == `"etag-1"` {
			return respond(304, nil, nil), nil
		}
		return respond(200, []byte(`{"tag_name":"v0.3.1","assets":[{"name":"claudesaurus-0.3.1.tar.gz","browser_download_url":"https://example.test/claudesaurus-0.3.1.tar.gz","digest":"sha256:1234"}]}`), map[string]string{"etag": `"etag-1"`}), nil
	})
	check := func() *ReleaseInfo {
		return CheckLatestRelease(context.Background(), CheckOptions{
			URL:            "https://example.test/latest",
			CurrentVersion: "0.3.0",
			CacheFile:      cacheFile,
			CheckInterval:  ptr(60 * time.Second),
			Now:            func() time.Time { return time.UnixMilli(currentTime) },
			Client:         fetch,
		})
	}

	if first := check(); first == nil || first.Version != "0.3.1" {
		t.Errorf("first = %+v", first)
	}
	if calls != 1 {
		t.Errorf("calls = %d, want 1", calls)
	}

	currentTime += 10_000
	if cached := check(); cached == nil || cached.Version != "0.3.1" {
		t.Errorf("cached = %+v", cached)
	}
	if calls != 1 {
		t.Errorf("calls = %d, want 1", calls)
	}

	currentTime += 60_000
	if revalidated := check(); revalidated == nil || revalidated.Version != "0.3.1" {
		t.Errorf("revalidated = %+v", revalidated)
	}
	if calls != 2 || lastIfNoneMatch != `"etag-1"` {
		t.Errorf("calls = %d, If-None-Match = %q", calls, lastIfNoneMatch)
	}

	// Not in the TypeScript test: the cache file is what JSON.stringify(cache, null, 2) writes,
	// so a TypeScript pane and a Go pane can share it.
	want := "{\n  \"checkedAt\": 1070000,\n  \"etag\": \"\\\"etag-1\\\"\",\n  \"release\": {\n    \"version\": \"0.3.1\",\n    \"url\": \"https://example.test/claudesaurus-0.3.1.tar.gz\",\n    \"sha256\": \"1234\"\n  }\n}\n"
	if got, _ := os.ReadFile(cacheFile); string(got) != want {
		t.Errorf("cache file =\n%s\nwant\n%s", got, want)
	}
}

// TS: "downloads, verifies SHA-256, extracts, installs, and keeps the running version"
func TestDownloadsVerifiesSHA256ExtractsInstallsAndKeepsTheRunningVersion(t *testing.T) {
	dir := t.TempDir()
	home := filepath.Join(dir, "runtime")
	makeInstalledVersion(t, home, "0.2.0")
	makeInstalledVersion(t, home, "0.3.0")
	archive, digest := makeReleaseArchive(t, dir, "0.3.1", "0.3.1")

	installedIn := ""
	layout := testLayout(&installedIn)
	result, err := InstallUpdate(
		context.Background(),
		ReleaseInfo{Version: "0.3.1", URL: "https://example.test/claudesaurus-0.3.1.tar.gz", SHA256: &digest},
		InstallOptions{
			Home:           home,
			CurrentVersion: "0.3.0",
			NodePath:       "node",
			Client:         fetchFn(func(*http.Request) (*http.Response, error) { return respond(200, archive, nil), nil }),
			Layout:         layout,
		},
	)
	if err != nil {
		t.Fatal(err)
	}
	want := &ReadyUpdate{Version: "0.3.1", Root: filepath.Join(home, "0.3.1")}
	if !reflect.DeepEqual(result, want) {
		t.Errorf("result = %+v, want %+v", result, want)
	}
	if installedIn == "" {
		t.Error("dependencies were not installed")
	}
	exists := func(parts ...string) bool {
		_, err := os.Stat(filepath.Join(append([]string{home}, parts...)...))
		return err == nil
	}
	if !exists("0.3.1", "dist", "main.cjs") || !exists("0.3.0") || exists("0.2.0") {
		t.Errorf("0.3.1: %v, 0.3.0: %v, 0.2.0: %v", exists("0.3.1", "dist", "main.cjs"), exists("0.3.0"), exists("0.2.0"))
	}
	if latest := LatestInstalledVersion(home, "0.3.0", layout.Ready); !reflect.DeepEqual(latest, want) {
		t.Errorf("latest = %+v", latest)
	}
}

// TS: "rejects archives whose SHA-256 or package.json version does not match"
func TestRejectsArchivesWhoseSHA256OrPackageJSONVersionDoesNotMatch(t *testing.T) {
	dir := t.TempDir()
	home := filepath.Join(dir, "runtime")
	archive, digest := makeReleaseArchive(t, dir, "0.3.1", "0.3.0")
	options := InstallOptions{
		Home:           home,
		CurrentVersion: "0.3.0",
		NodePath:       "node",
		Client:         fetchFn(func(*http.Request) (*http.Response, error) { return respond(200, archive, nil), nil }),
		Layout:         testLayout(nil),
	}

	_, err := InstallUpdate(context.Background(), ReleaseInfo{Version: "0.3.1", URL: "https://example.test/bad.tar.gz", SHA256: ptr(strings.Repeat("0", 64))}, options)
	if err == nil || !strings.Contains(err.Error(), "SHA-256") {
		t.Errorf("wrong digest gave %v", err)
	}
	_, err = InstallUpdate(context.Background(), ReleaseInfo{Version: "0.3.1", URL: "https://example.test/mismatch.tar.gz", SHA256: &digest}, options)
	if err == nil || !strings.Contains(err.Error(), "package.json version") {
		t.Errorf("wrong version gave %v", err)
	}
	if _, err := os.Stat(filepath.Join(home, "0.3.1")); err == nil {
		t.Error("0.3.1 was installed")
	}
	if entries, _ := os.ReadDir(home); len(entries) != 0 {
		t.Errorf("home is not empty after failed installs: %v", entries)
	}
}

// TS: "skips install when a live lock exists and recovers stale locks from dead processes"
func TestSkipsInstallWhenALiveLockExistsAndRecoversStaleLocksFromDeadProcesses(t *testing.T) {
	dir := t.TempDir()
	home := filepath.Join(dir, "runtime")
	if err := os.MkdirAll(home, 0o777); err != nil {
		t.Fatal(err)
	}
	archive, digest := makeReleaseArchive(t, dir, "0.3.2", "0.3.2")
	release := ReleaseInfo{Version: "0.3.2", URL: "https://example.test/claudesaurus-0.3.2.tar.gz", SHA256: &digest}
	options := InstallOptions{
		Home:           home,
		CurrentVersion: "0.3.0",
		NodePath:       "node",
		Client:         fetchFn(func(*http.Request) (*http.Response, error) { return respond(200, archive, nil), nil }),
		Layout:         testLayout(nil),
	}

	lockFile := filepath.Join(home, "0.3.2.lock")
	mustWrite(t, lockFile, strconv.Itoa(os.Getpid())+"\n", 0o666)
	if skipped, err := InstallUpdate(context.Background(), release, options); skipped != nil || err != nil {
		t.Errorf("with a live lock: %+v, %v", skipped, err)
	}

	mustWrite(t, lockFile, "99999999\n", 0o666)
	recovered, err := InstallUpdate(context.Background(), release, options)
	if err != nil || recovered == nil || recovered.Version != "0.3.2" {
		t.Errorf("with a dead lock: %+v, %v", recovered, err)
	}
	if _, err := os.Stat(lockFile); err == nil {
		t.Error("the lock is still there")
	}
}

// TS: "startAutoUpdater notifies when a release is downloaded or already installed by another pane"
func TestStartAutoUpdaterNotifiesWhenAReleaseIsDownloadedOrAlreadyInstalledByAnotherPane(t *testing.T) {
	dir := t.TempDir()
	home := filepath.Join(dir, "runtime")
	cacheFile := filepath.Join(dir, "update-check.json")
	archive, digest := makeReleaseArchive(t, dir, "0.3.1", "0.3.1")

	fetch := fetchFn(func(request *http.Request) (*http.Response, error) {
		if strings.HasSuffix(request.URL.String(), "/latest") {
			return respond(200, []byte(`{"tag_name":"v0.3.1","assets":[{"name":"claudesaurus-0.3.1.tar.gz","browser_download_url":"https://example.test/claudesaurus-0.3.1.tar.gz","digest":"sha256:`+digest+`"}]}`), nil), nil
		}
		return respond(200, archive, nil), nil
	})

	ready := make(chan ReadyUpdate, 1)
	var updater *Updater
	started := make(chan struct{})
	updater = Start(Options{
		CurrentVersion: "0.3.0",
		NodePath:       "node",
		ReleaseURL:     "https://example.test/latest",
		Home:           home,
		CacheFile:      cacheFile,
		InitialDelay:   ptr(5 * time.Millisecond),
		PollInterval:   ptr(50 * time.Millisecond),
		CheckInterval:  ptr(time.Duration(0)),
		Client:         fetch,
		Layout:         testLayout(nil),
		OnUpdateReady: func(update ReadyUpdate) {
			<-started
			updater.Stop()
			ready <- update
		},
	})
	close(started)

	select {
	case update := <-ready:
		if want := (ReadyUpdate{Version: "0.3.1", Root: filepath.Join(home, "0.3.1")}); update != want {
			t.Errorf("ready = %+v, want %+v", update, want)
		}
	case <-time.After(10 * time.Second):
		t.Fatal("the updater never said an update was ready")
	}
}

// Not in the TypeScript tests: the half of the last case its name promises, a version another
// pane installed, and that one version is announced once.
func TestStartNotifiesOnceOfAVersionAnotherPaneInstalled(t *testing.T) {
	dir := t.TempDir()
	home := filepath.Join(dir, "runtime")
	makeInstalledVersion(t, home, "0.3.5")
	announced := make(chan ReadyUpdate, 8)
	updater := Start(Options{
		CurrentVersion: "0.3.0",
		Home:           home,
		CacheFile:      filepath.Join(dir, "update-check.json"),
		ReleaseURL:     "https://example.test/latest",
		InitialDelay:   ptr(time.Millisecond),
		PollInterval:   ptr(5 * time.Millisecond),
		CheckInterval:  ptr(time.Duration(0)),
		Client:         fetchFn(func(*http.Request) (*http.Response, error) { return respond(500, nil, nil), nil }),
		Layout:         testLayout(nil),
		OnUpdateReady:  func(update ReadyUpdate) { announced <- update },
	})
	defer updater.Stop()
	select {
	case update := <-announced:
		if update.Version != "0.3.5" {
			t.Errorf("announced %+v", update)
		}
	case <-time.After(10 * time.Second):
		t.Fatal("nothing was announced")
	}
	select {
	case again := <-announced:
		t.Errorf("announced again: %+v", again)
	case <-time.After(100 * time.Millisecond):
	}

	never := Start(Options{CurrentVersion: "dev", InitialDelay: ptr(time.Millisecond), OnUpdateReady: func(ReadyUpdate) { t.Error("a version that is not semver updated") }})
	time.Sleep(20 * time.Millisecond)
	never.Stop()
	never.Stop()
}

// Not in the TypeScript tests: main.ts's rule for when the updater runs.
func TestFromEnvFollowsTheLaunchersEnvironment(t *testing.T) {
	env := func(pairs ...string) func(string) string {
		return func(name string) string {
			for i := 0; i+1 < len(pairs); i += 2 {
				if pairs[i] == name {
					return pairs[i+1]
				}
			}
			return ""
		}
	}
	for _, c := range []struct {
		env  func(string) string
		want bool
	}{
		{env(), false},
		{env("CLAUDESAURUS_PACKAGED", "0"), false},
		{env("CLAUDESAURUS_PACKAGED", "1"), true},
		{env("CLAUDESAURUS_PACKAGED", "1", "CLAUDESAURUS_NO_AUTO_UPDATE", "1"), false},
		{env("CLAUDESAURUS_PACKAGED", "1", "CLAUDESAURUS_NO_AUTO_UPDATE", "0"), true},
		{env("CLAUDESAURUS_PACKAGED", "1", "CLAUDESAURUS_REPLAY", "/tmp/replay"), false},
		{env("CLAUDESAURUS_UPDATE_URL", "http://127.0.0.1:1/latest"), true},
	} {
		if _, enabled := FromEnv(c.env); enabled != c.want {
			t.Errorf("enabled = %v, want %v", enabled, c.want)
		}
	}
	options, _ := FromEnv(env("CLAUDESAURUS_UPDATE_URL", "http://127.0.0.1:1/latest"))
	if options.ReleaseURL != "http://127.0.0.1:1/latest" || *options.InitialDelay != 500*time.Millisecond || *options.PollInterval != 2*time.Second || *options.CheckInterval != 0 {
		t.Errorf("options = %+v", options)
	}
	if options, _ := FromEnv(env("CLAUDESAURUS_PACKAGED", "1")); options.ReleaseURL != "" || options.InitialDelay != nil {
		t.Errorf("options = %+v", options)
	}
}

// Not in the TypeScript tests: a Go release is one program per platform.
func TestAGoReleaseIsOneProgramForThisPlatform(t *testing.T) {
	layout := GoLayout()
	name := layout.AssetName("1.2.3")
	if !strings.HasPrefix(name, "claudesaurus-1.2.3-") || !strings.HasSuffix(name, ".tar.gz") {
		t.Errorf("asset name = %q", name)
	}
	if got := GoAssetName("1.2.3", "darwin", "arm64"); got != "claudesaurus-1.2.3-darwin-arm64.tar.gz" {
		t.Errorf("GoAssetName = %q", got)
	}
	release := ParseLatestRelease(`{"tag_name":"v1.2.3","assets":[{"name":"claudesaurus-1.2.3.tar.gz","browser_download_url":"https://example.test/node"},{"name":"`+name+`","browser_download_url":"https://example.test/go","digest":null}]}`, layout)
	if release == nil || release.URL != "https://example.test/go" || release.SHA256 != nil {
		t.Errorf("release = %+v", release)
	}

	dir := t.TempDir()
	home := filepath.Join(dir, "runtime")
	top := strings.TrimSuffix(name, ".tar.gz")
	mustWrite(t, filepath.Join(dir, top, "bin", "claudesaurus"), "#!/bin/sh\n[ \"$CLAUDESAURUS_DELEGATED\" = 1 ] || exit 3\necho 1.2.3\n", 0o755)
	archive, digest := archiveOf(t, dir, top)
	options := InstallOptions{
		Home:           home,
		CurrentVersion: "1.2.2",
		Client:         fetchFn(func(*http.Request) (*http.Response, error) { return respond(200, archive, nil), nil }),
		Layout:         layout,
	}
	result, err := InstallUpdate(context.Background(), ReleaseInfo{Version: "1.2.3", URL: "https://example.test/go", SHA256: &digest}, options)
	if err != nil {
		t.Fatal(err)
	}
	if result == nil || result.Root != filepath.Join(home, "1.2.3") || !install.IsGoRuntimeReady(result.Root) {
		t.Errorf("result = %+v", result)
	}
	if latest := LatestInstalledVersion(home, "1.2.2", layout.Ready); latest == nil || latest.Version != "1.2.3" {
		t.Errorf("latest = %+v", latest)
	}

	// The same archive offered as another version is refused, and leaves nothing behind.
	_, err = InstallUpdate(context.Background(), ReleaseInfo{Version: "1.2.4", URL: "https://example.test/go", SHA256: &digest}, options)
	if err == nil || !strings.Contains(err.Error(), "version does not match 1.2.4") {
		t.Errorf("mislabelled archive gave %v", err)
	}
	if entries, _ := os.ReadDir(home); len(entries) != 1 {
		t.Errorf("home holds %v", entries)
	}
}
