// Package updater ports src/main/updater.ts: it checks GitHub for a newer release, installs it
// beside the running version in the runtime home, and says when it is ready to restart into.
//
// What a release is made of differs between the TypeScript app and a Go build, so that part is a
// Layout: NodeLayout is the TypeScript app's (an archive of the built app, whose dependencies are
// then installed), GoLayout a Go build's (one program per platform). PACKAGING.md has the details.
package updater

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"sync"
	"time"

	"github.com/backyardbit/claudesaurus/go/internal/install"
)

const (
	// LatestReleaseURL is where GitHub describes the newest release.
	LatestReleaseURL = "https://api.github.com/repos/backyardbit/claudesaurus/releases/latest"

	initialDelay  = 3 * time.Second
	pollInterval  = 60 * time.Second
	checkInterval = 10 * time.Minute
	checkTimeout  = 8 * time.Second
	staleLock     = 15 * time.Minute
)

// ReadyUpdate is an installed version the app can restart into.
type ReadyUpdate = install.Installed

// ReleaseInfo is a published release: where its archive is and, if GitHub gave one, its SHA-256.
type ReleaseInfo struct {
	Version string  `json:"version"`
	URL     string  `json:"url"`
	SHA256  *string `json:"sha256"`
}

// Doer sends an HTTP request. *http.Client is one.
type Doer interface {
	Do(request *http.Request) (*http.Response, error)
}

// CompareVersions, IsSemver and LatestInstalledVersion are the runtime's, as updater.ts
// re-exports them.
var (
	CompareVersions        = install.CompareVersions
	IsSemver               = install.IsSemver
	LatestInstalledVersion = install.LatestInstalledVersion
)

// ParseLatestRelease reads GitHub's description of a release. It returns nil for a draft, a
// prerelease, a tag that is not a version, or a release without the layout's archive. A nil
// layout means NodeLayout.
func ParseLatestRelease(text string, layout *Layout) *ReleaseInfo {
	layout = layout.orNode()
	var parsed any
	if err := json.Unmarshal([]byte(text), &parsed); err != nil {
		return nil
	}
	release, ok := parsed.(map[string]any)
	if !ok {
		return nil
	}
	tag, ok := release["tag_name"].(string)
	if !ok {
		return nil
	}
	draft, ok := optionalBool(release, "draft")
	if !ok {
		return nil
	}
	prerelease, ok := optionalBool(release, "prerelease")
	if !ok {
		return nil
	}
	assets, ok := release["assets"].([]any)
	if !ok {
		return nil
	}
	type asset struct {
		name, url string
		digest    *string
	}
	var found []asset
	for _, raw := range assets {
		entry, ok := raw.(map[string]any)
		if !ok {
			return nil
		}
		name, ok := entry["name"].(string)
		if !ok {
			return nil
		}
		url, ok := entry["browser_download_url"].(string)
		if !ok {
			return nil
		}
		var digest *string
		switch value := entry["digest"].(type) {
		case nil:
		case string:
			digest = &value
		default:
			return nil
		}
		found = append(found, asset{name, url, digest})
	}
	if draft || prerelease {
		return nil
	}
	version := strings.TrimPrefix(tag, "v")
	if !IsSemver(version) {
		return nil
	}
	want := layout.AssetName(version)
	for _, candidate := range found {
		if candidate.name != want {
			continue
		}
		info := &ReleaseInfo{Version: version, URL: candidate.url}
		if candidate.digest != nil && strings.HasPrefix(*candidate.digest, "sha256:") {
			digest := (*candidate.digest)[len("sha256:"):]
			info.SHA256 = &digest
		}
		return info
	}
	return nil
}

// optionalBool reads a field that may be absent but, when present, must be a boolean.
func optionalBool(object map[string]any, name string) (value, ok bool) {
	raw, present := object[name]
	if !present {
		return false, true
	}
	value, ok = raw.(bool)
	return value, ok
}

// updateCache is update-check.json, shared by every pane so they do not each ask GitHub.
type updateCache struct {
	CheckedAt float64      `json:"checkedAt"`
	ETag      *string      `json:"etag"`
	Release   *ReleaseInfo `json:"release"`
}

func readCache(file string) *updateCache {
	content, err := os.ReadFile(file)
	if err != nil {
		return nil
	}
	var raw map[string]json.RawMessage
	if err := json.Unmarshal(content, &raw); err != nil {
		return nil
	}
	// Each key must be there, as the TypeScript schema has it: a missing etag or release is not
	// the same as a null one.
	for _, key := range []string{"checkedAt", "etag", "release"} {
		if _, present := raw[key]; !present {
			return nil
		}
	}
	if isNull(raw["checkedAt"]) {
		return nil
	}
	var cache updateCache
	if err := json.Unmarshal(content, &cache); err != nil {
		return nil
	}
	if !isNull(raw["release"]) {
		var fields map[string]json.RawMessage
		if err := json.Unmarshal(raw["release"], &fields); err != nil {
			return nil
		}
		for _, key := range []string{"version", "url", "sha256"} {
			if _, present := fields[key]; !present {
				return nil
			}
		}
		if isNull(fields["version"]) || isNull(fields["url"]) || !IsSemver(cache.Release.Version) {
			return nil
		}
	}
	return &cache
}

func isNull(raw json.RawMessage) bool {
	return bytes.Equal(bytes.TrimSpace(raw), []byte("null"))
}

func writeCache(file string, cache updateCache) {
	var out bytes.Buffer
	encoder := json.NewEncoder(&out)
	encoder.SetEscapeHTML(false)
	encoder.SetIndent("", "  ")
	if err := encoder.Encode(cache); err != nil {
		return
	}
	_ = writeAtomic(file, out.Bytes())
}

// writeAtomic writes a file through a temporary one beside it, so a reader never sees half.
func writeAtomic(file string, content []byte) error {
	if err := os.MkdirAll(filepath.Dir(file), 0o777); err != nil {
		return err
	}
	temporary := file + "." + strconv.Itoa(os.Getpid()) + ".tmp"
	if err := os.WriteFile(temporary, content, 0o666); err != nil {
		return err
	}
	return os.Rename(temporary, file)
}

// CacheHome is $XDG_CACHE_HOME/claudesaurus, or ~/.cache/claudesaurus.
func CacheHome() string {
	cache, ok := os.LookupEnv("XDG_CACHE_HOME")
	if !ok {
		cache = filepath.Join(install.HomeDir(), ".cache")
	}
	return filepath.Join(cache, "claudesaurus")
}

// CheckOptions say where and how to look for the newest release.
type CheckOptions struct {
	URL            string
	CurrentVersion string
	CacheFile      string
	// CheckInterval is how long a cached answer is good for. Nil means ten minutes.
	CheckInterval *time.Duration
	// Now is time.Now unless set.
	Now func() time.Time
	// Client is http.DefaultClient unless set.
	Client Doer
	// Layout is NodeLayout unless set.
	Layout *Layout
}

// CheckLatestRelease answers from the cache while it is fresh, and otherwise asks GitHub, sending
// the cached ETag so an unchanged release costs nothing against the rate limit. When GitHub
// cannot be asked it falls back to what the cache has.
func CheckLatestRelease(ctx context.Context, options CheckOptions) *ReleaseInfo {
	now := time.Now()
	if options.Now != nil {
		now = options.Now()
	}
	nowMs := float64(now.UnixMilli())
	interval := checkInterval
	if options.CheckInterval != nil {
		interval = *options.CheckInterval
	}
	cached := readCache(options.CacheFile)
	if cached != nil && nowMs-cached.CheckedAt < float64(interval.Milliseconds()) {
		return cached.Release
	}
	fallback := func() *ReleaseInfo {
		if cached == nil {
			return nil
		}
		return cached.Release
	}

	ctx, cancel := context.WithTimeout(ctx, checkTimeout)
	defer cancel()
	request, err := http.NewRequestWithContext(ctx, http.MethodGet, options.URL, nil)
	if err != nil {
		return fallback()
	}
	request.Header.Set("Accept", "application/vnd.github+json")
	request.Header.Set("User-Agent", "claudesaurus/"+options.CurrentVersion)
	if cached != nil && cached.ETag != nil && *cached.ETag != "" {
		request.Header.Set("If-None-Match", *cached.ETag)
	}
	client := options.Client
	if client == nil {
		client = http.DefaultClient
	}
	response, err := client.Do(request)
	if err != nil {
		return fallback()
	}
	defer response.Body.Close()
	if response.StatusCode == http.StatusNotModified && cached != nil {
		refreshed := *cached
		refreshed.CheckedAt = nowMs
		writeCache(options.CacheFile, refreshed)
		return cached.Release
	}
	if response.StatusCode < 200 || response.StatusCode > 299 {
		return fallback()
	}
	body, err := io.ReadAll(response.Body)
	if err != nil {
		return fallback()
	}
	release := ParseLatestRelease(string(body), options.Layout)
	var etag *string
	if values := response.Header.Values("ETag"); len(values) > 0 {
		joined := strings.Join(values, ", ")
		etag = &joined
	}
	writeCache(options.CacheFile, updateCache{CheckedAt: nowMs, ETag: etag, Release: release})
	return release
}

// parseOwner reads a lock's owner as parseInt does: the leading whole number, if there is one.
func parseOwner(text string) (int, bool) {
	text = strings.TrimSpace(text)
	end := 0
	if end < len(text) && (text[end] == '+' || text[end] == '-') {
		end++
	}
	digits := end
	for end < len(text) && text[end] >= '0' && text[end] <= '9' {
		end++
	}
	if end == digits {
		return 0, false
	}
	owner, err := strconv.Atoi(text[:end])
	return owner, err == nil
}

// acquireLock takes the install lock for one version. A lock is taken over when it is older than
// staleLock or its owner is gone.
func acquireLock(lockFile string, now time.Time) bool {
	tryCreate := func() error {
		file, err := os.OpenFile(lockFile, os.O_WRONLY|os.O_CREATE|os.O_EXCL, 0o666)
		if err != nil {
			return err
		}
		_, err = file.WriteString(strconv.Itoa(os.Getpid()) + "\n")
		if closeErr := file.Close(); err == nil {
			err = closeErr
		}
		return err
	}
	err := tryCreate()
	if err == nil {
		return true
	}
	if !os.IsExist(err) {
		return false
	}
	info, err := os.Stat(lockFile)
	if err != nil {
		return false
	}
	content, err := os.ReadFile(lockFile)
	if err != nil {
		return false
	}
	owner, ok := parseOwner(string(content))
	if now.Sub(info.ModTime()) < staleLock && ok && isProcessAlive(owner) {
		return false
	}
	if err := os.Remove(lockFile); err != nil && !os.IsNotExist(err) {
		return false
	}
	return tryCreate() == nil
}

// InstallOptions say where a release is installed.
type InstallOptions struct {
	// Home is the runtime home.
	Home string
	// CurrentVersion is the running version, which pruning never removes.
	CurrentVersion string
	// NodePath is the node program whose npx installs a Node runtime's dependencies.
	NodePath string
	// Now is time.Now unless set.
	Now func() time.Time
	// Client is http.DefaultClient unless set.
	Client Doer
	// Layout is NodeLayout unless set.
	Layout *Layout
}

// InstallUpdate downloads a release into home/VERSION and returns it once it is ready. It returns
// nil, with no error, when another pane holds the lock and is installing the same version.
func InstallUpdate(ctx context.Context, release ReleaseInfo, options InstallOptions) (result *ReadyUpdate, err error) {
	layout := options.Layout.orNode()
	ready := filepath.Join(options.Home, release.Version)
	done := &ReadyUpdate{Version: release.Version, Root: ready}
	if layout.Ready(ready) {
		return done, nil
	}

	if err := os.MkdirAll(options.Home, 0o777); err != nil {
		return nil, err
	}
	now := time.Now()
	if options.Now != nil {
		now = options.Now()
	}
	lockFile := filepath.Join(options.Home, release.Version+".lock")
	if !acquireLock(lockFile, now) {
		return nil, nil
	}

	staging := ready + ".setup-" + strconv.Itoa(os.Getpid())
	archive := staging + ".tar.gz"
	defer func() {
		_ = os.Remove(archive)
		_ = os.RemoveAll(staging)
		_ = os.Remove(lockFile)
	}()

	if layout.Ready(ready) {
		return done, nil
	}
	if err := os.RemoveAll(staging); err != nil {
		return nil, err
	}
	if err := os.Remove(archive); err != nil && !os.IsNotExist(err) {
		return nil, err
	}

	if err := download(ctx, options.Client, release.URL, archive); err != nil {
		return nil, err
	}
	if release.SHA256 != nil && *release.SHA256 != "" {
		if err := install.VerifySHA256(archive, *release.SHA256); err != nil {
			return nil, err
		}
	}

	if err := os.MkdirAll(staging, 0o777); err != nil {
		return nil, err
	}
	if err := install.RunCommand(ctx, "tar", "-xzf", archive, "--strip-components=1", "-C", staging); err != nil {
		return nil, err
	}
	if err := layout.CheckArchive(ctx, staging, release.Version); err != nil {
		return nil, err
	}
	if layout.InstallDependencies != nil {
		if err := layout.InstallDependencies(ctx, staging, options.NodePath); err != nil {
			return nil, err
		}
	}
	if !layout.Ready(staging) {
		return nil, fmt.Errorf("Installed runtime for %s failed verification.", release.Version)
	}
	if err := os.Rename(staging, ready); err != nil && !layout.Ready(ready) {
		return nil, err
	}

	install.PruneOldVersions(options.Home, options.CurrentVersion, now, staleLock)
	return done, nil
}

func download(ctx context.Context, client Doer, address, file string) error {
	if client == nil {
		client = http.DefaultClient
	}
	request, err := http.NewRequestWithContext(ctx, http.MethodGet, address, nil)
	if err != nil {
		return err
	}
	response, err := client.Do(request)
	if err != nil {
		return err
	}
	defer response.Body.Close()
	if response.StatusCode < 200 || response.StatusCode > 299 {
		return fmt.Errorf("HTTP %d from %s", response.StatusCode, address)
	}
	out, err := os.Create(file)
	if err != nil {
		return err
	}
	_, err = io.Copy(out, response.Body)
	if closeErr := out.Close(); err == nil {
		err = closeErr
	}
	return err
}

// Options start the background updater.
type Options struct {
	CurrentVersion string
	NodePath       string
	// OnUpdateReady is told, once per version, that a newer one is installed. It is called from
	// the updater's own goroutine and may call Stop.
	OnUpdateReady func(update ReadyUpdate)
	// ReleaseURL is LatestReleaseURL unless set.
	ReleaseURL string
	// Home is the runtime home unless set.
	Home string
	// CacheFile is update-check.json in CacheHome unless set.
	CacheFile string
	// InitialDelay, PollInterval and CheckInterval are 3 s, 60 s and 10 min unless set.
	InitialDelay  *time.Duration
	PollInterval  *time.Duration
	CheckInterval *time.Duration
	Now           func() time.Time
	Client        Doer
	// Layout is NodeLayout unless set.
	Layout *Layout
}

// Updater is a running background updater.
type Updater struct {
	cancel  context.CancelFunc
	stopped sync.Once
}

// Stop ends the updater and abandons a check or download in progress.
func (u *Updater) Stop() {
	u.stopped.Do(u.cancel)
}

// Start begins checking for updates in the background: first after the initial delay, then at
// each poll interval. Each round first looks for a version another pane already installed, then
// asks GitHub and installs what it names. A current version that is not semver never updates.
func Start(options Options) *Updater {
	ctx, cancel := context.WithCancel(context.Background())
	updater := &Updater{cancel: cancel}
	if !IsSemver(options.CurrentVersion) {
		return updater
	}

	layout := options.Layout.orNode()
	home := options.Home
	if home == "" {
		home = install.RuntimeHome()
	}
	cacheFile := options.CacheFile
	if cacheFile == "" {
		cacheFile = filepath.Join(CacheHome(), "update-check.json")
	}
	releaseURL := options.ReleaseURL
	if releaseURL == "" {
		releaseURL = LatestReleaseURL
	}
	first, poll := initialDelay, pollInterval
	if options.InitialDelay != nil {
		first = *options.InitialDelay
	}
	if options.PollInterval != nil {
		poll = *options.PollInterval
	}

	notifiedVersion := options.CurrentVersion
	notify := func(update ReadyUpdate) {
		if ctx.Err() != nil || CompareVersions(update.Version, notifiedVersion) <= 0 {
			return
		}
		notifiedVersion = update.Version
		if options.OnUpdateReady != nil {
			options.OnUpdateReady(update)
		}
	}
	tick := func() {
		if existing := LatestInstalledVersion(home, notifiedVersion, layout.Ready); existing != nil {
			notify(*existing)
		}
		release := CheckLatestRelease(ctx, CheckOptions{
			URL:            releaseURL,
			CurrentVersion: options.CurrentVersion,
			CacheFile:      cacheFile,
			CheckInterval:  options.CheckInterval,
			Now:            options.Now,
			Client:         options.Client,
			Layout:         layout,
		})
		if ctx.Err() != nil || release == nil || CompareVersions(release.Version, notifiedVersion) <= 0 {
			return
		}
		installed, err := InstallUpdate(ctx, *release, InstallOptions{
			Home:           home,
			CurrentVersion: options.CurrentVersion,
			NodePath:       options.NodePath,
			Now:            options.Now,
			Client:         options.Client,
			Layout:         layout,
		})
		if err == nil && installed != nil {
			notify(*installed)
		}
	}

	go func() {
		timer := time.NewTimer(first)
		defer timer.Stop()
		for {
			select {
			case <-ctx.Done():
				return
			case <-timer.C:
				tick()
				timer.Reset(poll)
			}
		}
	}()
	return updater
}

// FromEnv reads how main.ts starts the updater from the launcher's environment: whether it runs
// at all, and the faster timings a test release address (CLAUDESAURUS_UPDATE_URL) brings. The
// caller fills in the version, the callback and the layout.
func FromEnv(getenv func(name string) string) (options Options, enabled bool) {
	updateURL := getenv("CLAUDESAURUS_UPDATE_URL")
	enabled = (getenv("CLAUDESAURUS_PACKAGED") == "1" || updateURL != "") &&
		getenv("CLAUDESAURUS_REPLAY") == "" &&
		getenv("CLAUDESAURUS_NO_AUTO_UPDATE") != "1"
	if updateURL != "" {
		first, poll, check := 500*time.Millisecond, 2*time.Second, time.Duration(0)
		options.ReleaseURL = updateURL
		options.InitialDelay = &first
		options.PollInterval = &poll
		options.CheckInterval = &check
	}
	return options, enabled
}
