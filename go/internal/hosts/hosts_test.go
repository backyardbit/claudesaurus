package hosts

import (
	"context"
	"os"
	"path/filepath"
	"reflect"
	"sort"
	"strconv"
	"strings"
	"testing"
	"time"
)

var ctx = context.Background()

// fakeRex puts a shell script named rex first on the PATH, and returns the folder it is in.
func fakeRex(t *testing.T, script string) string {
	t.Helper()
	bin := t.TempDir()
	if err := os.WriteFile(filepath.Join(bin, "rex"), []byte("#!/bin/sh\n"+script+"\n"), 0o755); err != nil {
		t.Fatal(err)
	}
	t.Setenv("PATH", bin+string(os.PathListSeparator)+os.Getenv("PATH"))
	return bin
}

// The cases of src/main/hosts.test.ts.

func TestAnotherMachineMustRunAtLeastThisChatsVersionAndOneThatHasRemoteSubagents(t *testing.T) {
	if got := RequiredVersion("0.14.0"); got != FirstRemoteVersion {
		t.Errorf("got %q", got)
	}
	if got := RequiredVersion("0.20.3"); got != "0.20.3" {
		t.Errorf("got %q", got)
	}
}

func TestRexUpdatesAnotherMachineFromTheChannelThisOneRuns(t *testing.T) {
	for version, want := range map[string]string{
		"rex 1.0.1-preview.1":     "preview",
		"rex 0.1.0-snapshot.2506": "snapshot",
		"rex 1.2.0":               "stable",
	} {
		if got := ReleaseChannel(version); got != want {
			t.Errorf("ReleaseChannel(%q) = %q, want %q", version, got, want)
		}
	}
}

func TestAHostsSSHAddressComesFromItsRexEndpoint(t *testing.T) {
	for endpoint, want := range map[string]string{
		"https://odyssey.tail01a02e.ts.net:7297": "ssh://odyssey.tail01a02e.ts.net",
		"ssh://me@box:2222":                      "ssh://me@box:2222",
		"unix:///tmp/rex.sock":                   "",
		"http://Box.Local":                       "ssh://box.local",
		"not an address":                         "",
	} {
		if got := SSHTarget(endpoint); got != want {
			t.Errorf("SSHTarget(%q) = %q, want %q", endpoint, got, want)
		}
	}
}

// versionedRex is a Rex whose host speaks revision 16 until `rex server install` has run, and
// revisionAfterInstall from then on. With packaged, the host has Rex's system package, which
// only --package updates; with restarts, its server keeps speaking 16 until it is restarted
// over ssh, which a stand-in ssh beside the rex records.
func versionedRex(t *testing.T, revisionAfterInstall int, options ...string) string {
	packaged, restarts := "false", "false"
	for _, option := range options {
		switch option {
		case "packaged":
			packaged = "true"
		case "restarts":
			restarts = "true"
		}
	}
	bin := fakeRex(t, `dir=$(dirname "$0")
case "$*" in
  *"server status"*) r=16
    if [ -f "$dir/installed" ] && { ! `+restarts+` || [ -f "$dir/restarted" ]; }; then r=`+strconv.Itoa(revisionAfterInstall)+`; fi
    echo "{\"api_revision\": $r}" ;;
  "hosts --json") echo '{"hosts":[{"host":{"label":"odyssey","endpoints":["https://odyssey.ts.net:7297"]}}]}' ;;
  version) echo "rex 1.0.1-preview.1" ;;
  *--package*) echo "$*" > "$dir/installed" ;;
  "server install"*) if `+packaged+`; then
      echo "+ ssh odyssey.ts.net sh -c 'printf os'" >&2
      echo "Error: odyssey.ts.net already has the Rex package (/usr/bin/rex). Pass --package to update it" >&2
      exit 1
    fi
    echo "$*" > "$dir/installed" ;;
  *) exit 9 ;;
esac`)
	if err := os.WriteFile(filepath.Join(bin, "ssh"), []byte("#!/bin/sh\necho \"$@\" > \"$(dirname \"$0\")/restarted\"\n"), 0o755); err != nil {
		t.Fatal(err)
	}
	return bin
}

func TestAnOldRexOnTheHostIsUpdatedOverSSHFromThisMachinesChannelOnce(t *testing.T) {
	bin := versionedRex(t, 31)
	hosts := &Preparer{OwnVersion: "0.15.0"}
	note, err := hosts.Rex(ctx, "odyssey")
	if err != nil || !strings.Contains(note, "updated it") {
		t.Fatalf("note %q, %v", note, err)
	}
	installed, _ := os.ReadFile(filepath.Join(bin, "installed"))
	if got := strings.TrimSpace(string(installed)); got != "server install ssh://odyssey.ts.net --channel preview --yes" {
		t.Errorf("rex ran %q", got)
	}
	os.Remove(filepath.Join(bin, "installed"))
	if note, err := hosts.Rex(ctx, "odyssey"); err != nil || !strings.Contains(note, "updated it") {
		t.Errorf("the second time: %q, %v", note, err)
	}
	if _, err := os.Stat(filepath.Join(bin, "installed")); !os.IsNotExist(err) {
		t.Error("the host was updated a second time")
	}
	hosts.Forget("odyssey")
	if _, err := hosts.Rex(ctx, "odyssey"); err != nil {
		t.Fatal(err)
	}
	if _, err := os.Stat(filepath.Join(bin, "installed")); err != nil {
		t.Error("a forgotten host was not checked again")
	}
}

func TestARexThatIsNewEnoughIsLeftAlone(t *testing.T) {
	bin := versionedRex(t, 31)
	os.WriteFile(filepath.Join(bin, "installed"), []byte("before"), 0o644)
	hosts := &Preparer{OwnVersion: "0.15.0"}
	if note, err := hosts.Rex(ctx, "odyssey"); err != nil || note != "" {
		t.Errorf("note %q, %v", note, err)
	}
	if installed, _ := os.ReadFile(filepath.Join(bin, "installed")); string(installed) != "before" {
		t.Errorf("installed = %q", installed)
	}
}

func TestAHostThatCannotBeReachedSaysSoAndIsTriedAgainNextTime(t *testing.T) {
	fakeRex(t, "echo 'Error: no route to odyssey' >&2\nexit 1")
	hosts := &Preparer{OwnVersion: "0.15.0"}
	if _, err := hosts.Rex(ctx, "odyssey"); err == nil || err.Error() != "Rex cannot reach odyssey: no route to odyssey" {
		t.Errorf("err = %v", err)
	}
	versionedRex(t, 31)
	if note, err := hosts.Rex(ctx, "odyssey"); err != nil || !strings.Contains(note, "updated it") {
		t.Errorf("the next time: %q, %v", note, err)
	}
}

func TestAHostWithRexsSystemPackageIsUpdatedThroughThatPackage(t *testing.T) {
	bin := versionedRex(t, 31, "packaged")
	hosts := &Preparer{OwnVersion: "0.15.0"}
	if note, err := hosts.Rex(ctx, "odyssey"); err != nil || !strings.Contains(note, "updated it") {
		t.Fatalf("note %q, %v", note, err)
	}
	installed, _ := os.ReadFile(filepath.Join(bin, "installed"))
	if got := strings.TrimSpace(string(installed)); got != "server install ssh://odyssey.ts.net --channel preview --yes --package" {
		t.Errorf("rex ran %q", got)
	}
}

func TestAFailedUpdateGivesRexsOwnErrorNotTheCommandsItRan(t *testing.T) {
	fakeRex(t, `case "$*" in
  *"server status"*) echo '{"api_revision": 16}' ;;
  "hosts --json") echo '{"hosts":[{"host":{"label":"odyssey","endpoints":["https://odyssey.ts.net:7297"]}}]}' ;;
  version) echo "rex 1.0.1-preview.1" ;;
  "server install"*) echo "+ ssh box true" >&2; echo "Error: sudo needs a password" >&2; exit 1 ;;
esac`)
	hosts := &Preparer{OwnVersion: "0.15.0"}
	_, err := hosts.Rex(ctx, "odyssey")
	if err == nil || !strings.HasSuffix(err.Error(), "updating it over ssh://odyssey.ts.net failed: sudo needs a password") {
		t.Errorf("err = %v", err)
	}
}

func TestAServerStillRunningTheOldRexAfterTheUpdateIsRestartedOverSSH(t *testing.T) {
	bin := versionedRex(t, 31, "packaged", "restarts")
	hosts := &Preparer{OwnVersion: "0.15.0"}
	if note, err := hosts.Rex(ctx, "odyssey"); err != nil || !strings.Contains(note, "updated it") {
		t.Fatalf("note %q, %v", note, err)
	}
	restarted, _ := os.ReadFile(filepath.Join(bin, "restarted"))
	if !strings.Contains(string(restarted), `-o BatchMode=yes odyssey.ts.net sh -c 'PATH="$HOME/.local/bin:$PATH"; rex server stop;`) {
		t.Errorf("ssh ran %q", restarted)
	}
}

func TestAServerThatCameBackOnTheNewRexByItselfIsNotRestarted(t *testing.T) {
	bin := versionedRex(t, 31)
	hosts := &Preparer{OwnVersion: "0.15.0"}
	if _, err := hosts.Rex(ctx, "odyssey"); err != nil {
		t.Fatal(err)
	}
	if _, err := os.Stat(filepath.Join(bin, "restarted")); !os.IsNotExist(err) {
		t.Errorf("the server was restarted: %v", err)
	}
}

func TestSSHReachesTheHostAsItsRexAddressNamesIt(t *testing.T) {
	if got := SSHArgs("ssh://odyssey.ts.net"); !reflect.DeepEqual(got, []string{"-o", "BatchMode=yes", "odyssey.ts.net"}) {
		t.Errorf("args %q", got)
	}
	if got := SSHArgs("ssh://me@box:2222"); !reflect.DeepEqual(got, []string{"-o", "BatchMode=yes", "-p", "2222", "me@box"}) {
		t.Errorf("args %q", got)
	}
}

// The cases below have no TypeScript test.

func TestAnUpdateOfRexThatDoesNotTakeSaysWhatBecameOfIt(t *testing.T) {
	restartWait, restartPoll = 50*time.Millisecond, 10*time.Millisecond
	t.Cleanup(func() { restartWait, restartPoll = 90*time.Second, 2*time.Second })
	versionedRex(t, 20)
	hosts := &Preparer{}
	_, err := hosts.Rex(ctx, "odyssey")
	want := "Rex on odyssey is too old for subagents (API revision 16; they need 28). Claudesaurus updated it over ssh://odyssey.ts.net, but the server there still speaks revision 20."
	if err == nil || err.Error() != want {
		t.Errorf("err = %v", err)
	}

	fakeRex(t, `case "$*" in
  *"server status"*) echo '{"api_revision": 3}' ;;
  "hosts --json") echo '{"hosts":[{"host":{"label":"odyssey","endpoints":["unix:///tmp/rex.sock"]}}]}' ;;
esac`)
	_, err = hosts.Rex(ctx, "odyssey")
	want = "Rex on odyssey is too old for subagents (API revision 3; they need 28), and Claudesaurus has no ssh address to update it."
	if err == nil || err.Error() != want {
		t.Errorf("err = %v", err)
	}

	fakeRex(t, `case "$*" in
  *"server status"*) echo '{"api_revision": 3}' ;;
  version) echo "rex 1.2.0" ;;
  "server install"*) echo "Error: permission denied (publickey)" >&2; exit 1 ;;
esac`)
	_, err = hosts.Rex(ctx, "ssh://me@box")
	want = "Rex on ssh://me@box is too old for subagents (API revision 3; they need 28), and updating it over ssh://me@box failed: permission denied (publickey)"
	if err == nil || err.Error() != want {
		t.Errorf("err = %v", err)
	}
}

// remoteRex is a Rex whose other machine is a folder here: cp copies into and out of it, and
// run runs the command, with claudesaurus on its PATH being the script given.
func remoteRex(t *testing.T, claudesaurus string) (bin, log string) {
	t.Helper()
	remote := t.TempDir()
	tools := t.TempDir()
	if claudesaurus != "" {
		if err := os.WriteFile(filepath.Join(tools, "claudesaurus"), []byte("#!/bin/sh\n"+claudesaurus+"\n"), 0o755); err != nil {
			t.Fatal(err)
		}
	}
	log = filepath.Join(remote, "calls")
	bin = fakeRex(t, `echo "$*" >> "`+log+`"
[ "$1" = "-S" ] && shift 2
case "$1" in
  cp)
    shift
    [ "$1" = "-r" ] && shift
    from=$1; to=$2
    case "$from" in :*) from="`+remote+`${from#:}" ;; esac
    case "$to" in :*) to="`+remote+`${to#:}"; mkdir -p "$(dirname "$to")" ;; esac
    cp -r "$from" "$to" ;;
  run)
    while [ "$1" != "--" ]; do shift; done
    shift
    script="`+remote+`$2"; shift 2
    PATH="`+tools+`:/usr/bin:/bin" sh "$script" "$1" "`+remote+`$2" ;;
  *) exit 9 ;;
esac`)
	return bin, log
}

func TestTheCheckIsCopiedToTheHostRunThereAndItsAnswerBroughtBack(t *testing.T) {
	_, log := remoteRex(t, `echo 0.16.2`)
	hosts := &Preparer{OwnVersion: "0.15.0"}
	note, err := hosts.Claudesaurus(ctx, "odyssey", "session:7")
	if err != nil || note != "" {
		t.Fatalf("note %q, %v", note, err)
	}
	calls, _ := os.ReadFile(log)
	lines := strings.Split(strings.TrimSpace(string(calls)), "\n")
	if len(lines) != 3 {
		t.Fatalf("rex was called:\n%s", calls)
	}
	local := strings.Fields(lines[0])[4]
	remote := "/tmp/" + filepath.Base(local)
	want := []string{
		"-S odyssey cp -r " + local + " :" + remote,
		"-S odyssey run -s session:7 --focus=false --wait --label Updating Claudesaurus -- sh " + remote + "/host-check.sh 0.15.0 " + remote + "/result.json",
		"-S odyssey cp :" + remote + "/result.json " + local + "/",
	}
	if !reflect.DeepEqual(lines, want) {
		t.Errorf("rex was called\n%s\nwant\n%s", strings.Join(lines, "\n"), strings.Join(want, "\n"))
	}
	if !strings.HasPrefix(filepath.Base(local), "claudesaurus-check-") {
		t.Errorf("the check's folder is %s", local)
	}
	if _, err := os.Stat(local); !os.IsNotExist(err) {
		t.Errorf("the check's folder is still there: %v", err)
	}
	// Asked again, the host is not checked again.
	if _, err := hosts.Claudesaurus(ctx, "odyssey", "session:7"); err != nil {
		t.Fatal(err)
	}
	if again, _ := os.ReadFile(log); string(again) != string(calls) {
		t.Error("the host was checked a second time")
	}
}

func TestAHostWhoseClaudesaurusIsTooOldOrMissingIsRefusedWithTheReason(t *testing.T) {
	remoteRex(t, `echo 0.13.0`)
	hosts := &Preparer{OwnVersion: "0.15.0"}
	_, err := hosts.Claudesaurus(ctx, "odyssey", "s")
	want := "Claudesaurus on odyssey must be 0.15.0 or newer: it has 0.13.0, and a Claudesaurus that old cannot be updated from another machine; update it there."
	if err == nil || err.Error() != want {
		t.Errorf("err = %v", err)
	}

	remoteRex(t, "")
	_, err = hosts.Claudesaurus(ctx, "odyssey", "s")
	want = "Claudesaurus on odyssey must be 0.15.0 or newer: Claudesaurus is not installed there."
	if err == nil || err.Error() != want {
		t.Errorf("err = %v", err)
	}

	fakeRex(t, "echo 'Error: no such session' >&2\nexit 1")
	_, err = hosts.Claudesaurus(ctx, "odyssey", "s")
	want = "Claudesaurus could not check its version on odyssey: no such session"
	if err == nil || err.Error() != want {
		t.Errorf("err = %v", err)
	}
}

// A Go build on the other machine is asked to check itself, and its answer is the result: here
// one that says it updated itself.
func TestAGoBuildOnTheHostChecksAndUpdatesItself(t *testing.T) {
	remoteRex(t, `if [ "$CLAUDESAURUS_ENTRY" = host-check ]; then
  [ "$1" = --version ] && [ "$2" = 0.15.0 ] || exit 3
  printf '{"ok":true,"version":"0.16.0","updated":true}' > "$3"
  exit 0
fi
echo 0.14.1`)
	hosts := &Preparer{OwnVersion: "0.15.0"}
	note, err := hosts.Claudesaurus(ctx, "odyssey", "s")
	if err != nil || note != "Claudesaurus on odyssey was updated to 0.16.0." {
		t.Errorf("note %q, %v", note, err)
	}
}

func TestTheScriptComparesVersionsAsNumbers(t *testing.T) {
	for _, c := range []struct {
		has, needs string
		ok         bool
	}{
		{"0.15.0", "0.15.0", true}, {"0.15.1", "0.15.0", true}, {"0.9.9", "0.10.0", false},
		{"1.0.0", "0.99.99", true}, {"0.14.9", "0.15.0", false}, {"0.15.0", "0.15.1", false},
	} {
		remoteRex(t, `echo launcher chatter; echo `+c.has)
		hosts := &Preparer{OwnVersion: c.needs}
		_, err := hosts.Claudesaurus(ctx, "odyssey", "s")
		if (err == nil) != c.ok {
			t.Errorf("%s for %s: %v", c.has, c.needs, err)
		}
	}
}

// The cases of src/main/hostCheck.test.ts.

func machine(versions []string, latest string, installs bool) (Machine, *[]string) {
	installed := &[]string{}
	return Machine{
		Installed: func() string {
			if len(versions) == 0 {
				return ""
			}
			version := versions[0]
			versions = versions[1:]
			return version
		},
		Latest: func(string) *Release {
			if latest == "" {
				return nil
			}
			return &Release{Version: latest, URL: "https://x/" + latest + ".tgz"}
		},
		Install: func(release Release, _ string) (bool, error) {
			*installed = append(*installed, release.Version)
			return installs, nil
		},
	}, installed
}

func TestAMachineThatIsNewEnoughIsLeftAlone(t *testing.T) {
	deps, installed := machine([]string{"0.15.0"}, "0.16.0", true)
	check, err := EnsureVersion("0.15.0", deps)
	if err != nil || check != (Check{OK: true, Version: "0.15.0"}) || len(*installed) != 0 {
		t.Errorf("check %+v, %v, installed %q", check, err, *installed)
	}
}

func TestAnOlderMachineGetsTheNewestReleaseAndSaysWhatItRunsThen(t *testing.T) {
	deps, installed := machine([]string{"0.14.0", "0.16.0"}, "0.16.0", true)
	check, err := EnsureVersion("0.15.0", deps)
	if err != nil || check != (Check{OK: true, Version: "0.16.0", Updated: true}) || !reflect.DeepEqual(*installed, []string{"0.16.0"}) {
		t.Errorf("check %+v, %v, installed %q", check, err, *installed)
	}
}

func TestItSaysWhyWhenItCannotBringTheMachineUpToDate(t *testing.T) {
	for _, c := range []struct {
		versions []string
		latest   string
		installs bool
		reason   string
	}{
		{nil, "0.16.0", true, "Claudesaurus is not installed there"},
		{[]string{"0.14.0"}, "0.14.0", true, "it has 0.14.0, and the newest release, 0.14.0, is older than the 0.15.0 this chat needs"},
		{[]string{"0.14.0"}, "", true, "it has 0.14.0, and it could not find the newest release"},
		{[]string{"0.14.0"}, "0.15.0", false, "another update of Claudesaurus is running there; try again soon"},
		{[]string{"0.14.0", "0.14.0"}, "0.15.0", true, "it installed 0.15.0, but claudesaurus still runs 0.14.0"},
	} {
		deps, _ := machine(c.versions, c.latest, c.installs)
		check, err := EnsureVersion("0.15.0", deps)
		if err != nil || check != (Check{Reason: c.reason}) {
			t.Errorf("check %+v, %v, want the reason %q", check, err, c.reason)
		}
	}
}

func TestACheckSweepsUpWhatOldChecksAndLinksLeftAndNothingNewerOrInUse(t *testing.T) {
	folder := t.TempDir()
	old := time.Now().Add(-2 * time.Hour)
	for _, name := range []string{"claudesaurus-check-old", "claudesaurus-check-new", "other-old", "link-empty", "link-live"} {
		os.Mkdir(filepath.Join(folder, name), 0o755)
	}
	os.WriteFile(filepath.Join(folder, "claudesaurus-check-old", "result.json"), []byte("{}"), 0o644)
	os.WriteFile(filepath.Join(folder, "link-live", "chat.sock"), nil, 0o644)
	for _, name := range []string{"claudesaurus-check-old", "other-old", "link-empty", "link-live"} {
		os.Chtimes(filepath.Join(folder, name), old, old)
	}
	Sweep(folder, "claudesaurus-check-", false, time.Now())
	Sweep(folder, "link-", true, time.Now())
	entries, _ := os.ReadDir(folder)
	left := []string{}
	for _, entry := range entries {
		left = append(left, entry.Name())
	}
	sort.Strings(left)
	if !reflect.DeepEqual(left, []string{"claudesaurus-check-new", "link-live", "other-old"}) {
		t.Errorf("left %q", left)
	}
}

// What the check writes is what the chat that sent it reads, in either app.
func TestTheResultIsWrittenAsTheTypeScriptWritesIt(t *testing.T) {
	for _, c := range []struct {
		check Check
		json  string
	}{
		{Check{OK: true, Version: "0.16.0", Updated: true}, `{"ok":true,"version":"0.16.0","updated":true}`},
		{Check{OK: true, Version: "0.15.0"}, `{"ok":true,"version":"0.15.0","updated":false}`},
		{Check{Reason: `it has 0.14.0, and "x"`}, `{"ok":false,"reason":"it has 0.14.0, and \"x\""}`},
	} {
		if got := c.check.JSON(); got != c.json {
			t.Errorf("JSON = %s, want %s", got, c.json)
		}
		if back, ok := ParseCheck([]byte(c.json)); !ok || back != c.check {
			t.Errorf("ParseCheck(%s) = %+v, %v", c.json, back, ok)
		}
	}
	for _, bad := range []string{``, `{}`, `{"ok":true}`, `{"ok":false}`, `{"ok":"yes","reason":"x"}`, `[]`} {
		if _, ok := ParseCheck([]byte(bad)); ok {
			t.Errorf("ParseCheck(%s) was taken", bad)
		}
	}
	if Main(nil) != 2 || Main([]string{"0.15.0", "/tmp/x"}) != 2 {
		t.Error("the check ran without its arguments")
	}
}

// The cases of src/main/links.test.ts.

func linkOptions(localChat string) LinkOptions {
	return LinkOptions{Host: "odyssey", Session: "session:1", Key: "ab12", ParentSocket: "/tmp/parent.sock", LocalChat: localChat}
}

func TestALinkForwardsTheParentsSocketThereAndTheChildsSocketHereOnThatHost(t *testing.T) {
	bin := fakeRex(t, `echo "$@" > "$(dirname "$0")/args"; : > "$(dirname "$0")/link.sock"; sleep 5`)
	localChat := filepath.Join(bin, "link.sock")
	link, err := OpenLink(linkOptions(localChat))
	if err != nil {
		t.Fatal(err)
	}
	sockets := RemoteSockets("ab12")
	if sockets.Parent != "~/.local/state/claudesaurus/links/ab12/parent.sock" || sockets.Chat != "~/.local/state/claudesaurus/links/ab12/chat.sock" {
		t.Errorf("sockets %+v", sockets)
	}
	args, _ := os.ReadFile(filepath.Join(bin, "args"))
	want := "-S odyssey forward new -s session:1 -R " + sockets.Parent + ":/tmp/parent.sock -L " + localChat + ":" + sockets.Chat
	if got := strings.TrimSpace(string(args)); got != want {
		t.Errorf("rex ran %q, want %q", got, want)
	}
	link.Close()
	link.Close()
	if _, err := os.Stat(localChat); !os.IsNotExist(err) {
		t.Errorf("the local socket is still there: %v", err)
	}
}

func TestALinkThatRexRefusesSaysWhy(t *testing.T) {
	bin := fakeRex(t, `echo "Error: the server is too old to forward Unix sockets on its side" >&2; exit 1`)
	_, err := OpenLink(linkOptions(filepath.Join(bin, "link.sock")))
	want := "Rex could not link this chat to odyssey: the server is too old to forward Unix sockets on its side"
	if err == nil || err.Error() != want {
		t.Errorf("err = %v", err)
	}

	fakeRex(t, `exit 0`)
	if _, err := OpenLink(linkOptions(filepath.Join(bin, "link.sock"))); err == nil || err.Error() != "Rex could not link this chat to odyssey: rex forward stopped." {
		t.Errorf("a forward that stops: %v", err)
	}

	readyTimeout = 100 * time.Millisecond
	t.Cleanup(func() { readyTimeout = 15 * time.Second })
	fakeRex(t, `sleep 5`)
	if _, err := OpenLink(linkOptions(filepath.Join(bin, "link.sock"))); err == nil || err.Error() != "Rex could not link this chat to odyssey: rex forward did not start in time." {
		t.Errorf("a forward that never starts: %v", err)
	}
}
