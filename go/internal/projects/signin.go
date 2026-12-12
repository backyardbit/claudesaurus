package projects

import (
	"context"
	"encoding/json"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"time"

	"github.com/backyardbit/claudesaurus/go/internal/jsfmt"
	"github.com/backyardbit/claudesaurus/go/internal/paths"
)

// src/main/projects/signIn.ts: Claude Code's own sign-in, which the viewer borrows.

// SignIn is what a request to Claude's servers is signed with.
type SignIn struct {
	AccessToken    string
	OrganizationID string
}

// SignInError says why there is no sign-in to use. Its text tells the user what to do.
type SignInError struct{ Message string }

func (e *SignInError) Error() string { return e.Message }

func parsed(text string) json.RawMessage {
	if !json.Valid([]byte(text)) {
		return nil
	}
	return json.RawMessage(text)
}

// ParseSignIn reads the sign-in from Claude Code's stored credentials and its account file, at
// a time given in milliseconds since 1970.
func ParseSignIn(credentials, account string, now int64) (SignIn, error) {
	stored, _ := asObject(parsed(credentials))
	oauth, isOAuth := asObject(stored["claudeAiOauth"])
	token, _ := stringOf(oauth["accessToken"])
	expiresAt, expires := jsfmt.AsNumber(oauth["expiresAt"])
	_, present := oauth["expiresAt"]
	if !isOAuth || token == "" || (present && !expires) {
		return SignIn{}, &SignInError{"Claude Code is not signed in to claude.ai. Run `claude` and /login, then reopen this."}
	}
	if present && expiresAt <= float64(now) {
		return SignIn{}, &SignInError{"Claude Code's sign-in has expired. Start `claude` once so it renews it, then refresh."}
	}
	file, _ := asObject(parsed(account))
	named, _ := asObject(file["oauthAccount"])
	organization, _ := stringOf(named["organizationUuid"])
	if organization == "" {
		return SignIn{}, &SignInError{"Claude Code's sign-in names no organization. Run /login again."}
	}
	return SignIn{AccessToken: token, OrganizationID: organization}, nil
}

// storedCredentials is where Claude Code keeps its sign-in: the keychain on macOS, and
// otherwise, or when the keychain has none, a file in its folder.
func storedCredentials() string {
	if runtime.GOOS == "darwin" {
		ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
		defer cancel()
		if found, err := exec.CommandContext(ctx, "security", "find-generic-password", "-s", "Claude Code-credentials", "-w").Output(); err == nil && len(found) > 0 {
			return string(found)
		}
	}
	folder, set := os.LookupEnv("CLAUDE_CONFIG_DIR")
	if !set {
		folder = filepath.Join(paths.Home(), ".claude")
	}
	credentials, _ := os.ReadFile(filepath.Join(folder, ".credentials.json"))
	return string(credentials)
}

// ReadClaudeSignIn reads Claude Code's sign-in as it is now.
func ReadClaudeSignIn() (SignIn, error) {
	accountFile := filepath.Join(paths.Home(), ".claude.json")
	if folder := os.Getenv("CLAUDE_CONFIG_DIR"); folder != "" {
		accountFile = filepath.Join(folder, ".claude.json")
	}
	account, _ := os.ReadFile(accountFile)
	return ParseSignIn(storedCredentials(), string(account), time.Now().UnixMilli())
}
