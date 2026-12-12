// Package sockettest gives tests a folder short enough to hold a Unix socket.
package sockettest

import (
	"os"
	"testing"
)

// MaxPath is the longest path a Unix socket can have on macOS, whose limit is the smallest: the
// 104 bytes of sockaddr_un's sun_path, one of them the closing zero.
const MaxPath = 103

// longestName is the longest name a test puts under the folder: a chat socket's own folder and
// file, "claudesaurus-chat-" and six characters, then "chat.sock".
const longestName = "/claudesaurus-chat-XXXXXX/chat.sock"

// ShortTempDir makes a folder for sockets and removes it when the test ends. t.TempDir() will
// not do: on macOS it is under /var/folders/…/T/ and carries the test's name, and a socket in
// it, or in a folder below it, has a path over the limit, which bind refuses as an invalid
// argument. This one is /tmp/csock- and a few characters.
func ShortTempDir(t testing.TB) string {
	t.Helper()
	dir, err := os.MkdirTemp("/tmp", "csock-")
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { os.RemoveAll(dir) })
	if len(dir)+len(longestName) > MaxPath {
		t.Fatalf("%s is too long a folder for a socket", dir)
	}
	return dir
}
