// Package paths says where Claudesaurus keeps its files: the same folders as the TypeScript app,
// so that either reads what the other wrote.
package paths

import (
	"os"
	"os/user"
	"path/filepath"
	"strings"
)

// Home is the user's home folder, as Node's os.homedir() finds it: $HOME, or the account's.
func Home() string {
	if home := os.Getenv("HOME"); home != "" {
		return home
	}
	if current, err := user.Current(); err == nil {
		return current.HomeDir
	}
	return ""
}

func lookup(env map[string]string, key string) (string, bool) {
	if env == nil {
		return os.LookupEnv(key)
	}
	value, ok := env[key]
	return value, ok
}

// State is a path in the app's state folder: $XDG_STATE_HOME/claudesaurus, or
// ~/.local/state/claudesaurus when that is unset or empty. A nil env is the process's.
func State(env map[string]string, parts ...string) string {
	base, _ := lookup(env, "XDG_STATE_HOME")
	if base == "" {
		base = filepath.Join(Home(), ".local", "state")
	}
	return filepath.Join(append([]string{base, "claudesaurus"}, parts...)...)
}

// Cache is the app's cache folder: $XDG_CACHE_HOME/claudesaurus, or ~/.cache/claudesaurus when
// that is unset.
func Cache() string {
	base, ok := os.LookupEnv("XDG_CACHE_HOME")
	if !ok {
		base = filepath.Join(Home(), ".cache")
	}
	return filepath.Join(base, "claudesaurus")
}

// AppRoot locates dist, node_modules and rex relative to the resolved executable.
// The development bundle lives in the CEF build directory. Installed binaries
// live in bin, and packaged bundles keep their files under Contents.
func AppRoot(program string) string {
	root := filepath.Dir(filepath.Dir(program))
	const suffix = "/go/internal/page/cef/out/claudesaurus.app/Contents"
	if checkout, ok := strings.CutSuffix(root, suffix); ok {
		return checkout
	}
	return root
}
