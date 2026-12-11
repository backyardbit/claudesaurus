package pr

// RunGh against a stand-in gh: a shell script in a temp folder, first on PATH. The real gh is
// never run and nothing reaches the network.

import (
	"context"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

// fakeGh puts a gh made of the given shell script first on PATH and returns the folder to run
// it in.
func fakeGh(t *testing.T, script string) string {
	t.Helper()
	dir := t.TempDir()
	bin := filepath.Join(dir, "bin")
	work := filepath.Join(dir, "work")
	for _, folder := range []string{bin, work} {
		if err := os.Mkdir(folder, 0o777); err != nil {
			t.Fatal(err)
		}
	}
	if err := os.WriteFile(filepath.Join(bin, "gh"), []byte("#!/bin/sh\n"+script+"\n"), 0o755); err != nil {
		t.Fatal(err)
	}
	t.Setenv("PATH", bin+string(os.PathListSeparator)+"/usr/bin:/bin")
	return work
}

func TestGhRunsWithItsArgumentsInputFolderAndAQuietEnvironment(t *testing.T) {
	t.Setenv("GH_PROMPT_DISABLED", "")
	t.Setenv("NO_COLOR", "")
	t.Setenv("CLAUDESAURUS_TEST_PASSED_ON", "yes")
	work := fakeGh(t, `printf 'args:'; printf ' [%s]' "$@"; printf '\n'
printf 'env: %s %s %s %s %s\n' "$GH_PROMPT_DISABLED" "$GH_NO_UPDATE_NOTIFIER" "$GH_SPINNER_DISABLED" "$NO_COLOR" "$CLAUDESAURUS_TEST_PASSED_ON"
printf 'cwd: %s\n' "$(pwd -P)"
printf 'stdin: '; cat`)
	stdin := "a body\nof two lines"
	output, err := RunGh(context.Background(), []string{"pr", "comment", "7", "--body-file", "-", "with space"}, RunOptions{Cwd: work, Stdin: &stdin})
	if err != nil {
		t.Fatal(err)
	}
	real, _ := filepath.EvalSymlinks(work)
	want := "args: [pr] [comment] [7] [--body-file] [-] [with space]\nenv: 1 1 1 1 yes\ncwd: " + real + "\nstdin: a body\nof two lines"
	if string(output.Stdout) != want || output.Truncated {
		t.Errorf("stdout =\n%s\nwant\n%s", output.Stdout, want)
	}

	// Without input gh reads an empty one rather than the terminal.
	output, err = RunGh(context.Background(), []string{"x"}, RunOptions{Cwd: work})
	if err != nil || !strings.HasSuffix(string(output.Stdout), "stdin: ") {
		t.Errorf("without input: %q, %v", output.Stdout, err)
	}
}

func TestGhOutputPastTheLimitIsCutAndSaidToBe(t *testing.T) {
	work := fakeGh(t, `printf '0123456789'`)
	output, err := RunGh(context.Background(), nil, RunOptions{Cwd: work, MaxBytes: 10})
	if err != nil || string(output.Stdout) != "0123456789" || output.Truncated {
		t.Errorf("at the limit: %q, truncated %v, %v", output.Stdout, output.Truncated, err)
	}
	output, err = RunGh(context.Background(), nil, RunOptions{Cwd: work, MaxBytes: 9})
	if err != nil || string(output.Stdout) != "012345678" || !output.Truncated {
		t.Errorf("past the limit: %q, truncated %v, %v", output.Stdout, output.Truncated, err)
	}

	// A gh that would print forever is stopped once enough is read.
	work = fakeGh(t, `while :; do printf 'xxxxxxxxxxxxxxxx'; done`)
	started := time.Now()
	output, err = RunGh(context.Background(), nil, RunOptions{Cwd: work, MaxBytes: 1000})
	if err != nil || len(output.Stdout) != 1000 || !output.Truncated || time.Since(started) > 10*time.Second {
		t.Errorf("endless output: %d bytes, truncated %v, %v, after %v", len(output.Stdout), output.Truncated, err, time.Since(started))
	}
	if defaultMaxBytes != 32<<20 || diffMaxBytes != 8<<20 || fileMaxBytes != 1<<20 || defaultTimeout != time.Minute {
		t.Error("the limits are not the TypeScript client's")
	}
}

func TestGhFailuresAreWordedForThePage(t *testing.T) {
	work := fakeGh(t, `echo 'gh: Could not resolve to a PullRequest with the number of 9.' >&2; echo partial; exit 1`)
	_, err := RunGh(context.Background(), nil, RunOptions{Cwd: work})
	if err == nil || err.Error() != "GitHub: Could not resolve to a PullRequest with the number of 9." {
		t.Errorf("a failure gave %v", err)
	}

	work = fakeGh(t, `exit 3`)
	if _, err := RunGh(context.Background(), nil, RunOptions{Cwd: work}); err == nil || err.Error() != "The GitHub CLI failed (exit code 3)." {
		t.Errorf("a silent failure gave %v", err)
	}

	work = fakeGh(t, `kill -KILL $$`)
	if _, err := RunGh(context.Background(), nil, RunOptions{Cwd: work}); err == nil || err.Error() != "The GitHub CLI failed (exit code unknown)." {
		t.Errorf("a killed gh gave %v", err)
	}

	work = fakeGh(t, `exec sleep 30`)
	started := time.Now()
	_, err = RunGh(context.Background(), nil, RunOptions{Cwd: work, Timeout: 100 * time.Millisecond})
	if err == nil || err.Error() != "The GitHub CLI took too long to answer. Try again." || time.Since(started) > 10*time.Second {
		t.Errorf("a slow gh gave %v after %v", err, time.Since(started))
	}

	ctx, cancel := context.WithCancel(context.Background())
	time.AfterFunc(100*time.Millisecond, cancel)
	if _, err := RunGh(ctx, nil, RunOptions{Cwd: work}); err == nil || time.Since(started) > 20*time.Second {
		t.Errorf("a cancelled call gave %v", err)
	}

	t.Setenv("PATH", t.TempDir())
	_, err = RunGh(context.Background(), nil, RunOptions{Cwd: work})
	if err == nil || err.Error() != "The GitHub CLI (gh) is not installed or not on PATH. Install it from https://cli.github.com, then run `gh auth login`." {
		t.Errorf("a missing gh gave %v", err)
	}
}

func TestAGhAnswerThatIsTooLongOrNotJSONIsRefused(t *testing.T) {
	var view struct {
		NameWithOwner string `json:"nameWithOwner"`
	}
	answer := func(output Output) RunGhFunc {
		return func(context.Context, []string, RunOptions) (Output, error) { return output, nil }
	}
	ctx := context.Background()
	err := ghJSON(ctx, answer(Output{Stdout: []byte(`{"nameWith`), Truncated: true}), "/work", nil, &view, "the repository", nil)
	if err == nil || err.Error() != "GitHub sent too much the repository to read." {
		t.Errorf("got %v", err)
	}
	err = ghJSON(ctx, answer(Output{Stdout: []byte(`<html>`)}), "/work", nil, &view, "the repository", nil)
	if err == nil || err.Error() != "GitHub sent the repository that is not JSON." {
		t.Errorf("got %v", err)
	}
	if err := ghJSON(ctx, answer(Output{Stdout: []byte(`{"nameWithOwner":"a/b"}`)}), "/work", nil, &view, "the repository", nil); err != nil || view.NameWithOwner != "a/b" {
		t.Errorf("got %+v, %v", view, err)
	}
}

func TestAGraphQLRequestKeepsItsVariablesInOrderAndItsTextAsWritten(t *testing.T) {
	var cursor *string
	body := graphqlBody("query { x }", variables{{"owner", "o"}, {"name", "n"}, {"number", 7}, {"cursor", cursor}, {"body", "a <b> & \"c\"\n"}})
	want := `{"query":"query { x }","variables":{"owner":"o","name":"n","number":7,"cursor":null,"body":"a <b> & \"c\"\n"}}`
	if *body != want {
		t.Errorf("body = %s\nwant   %s", *body, want)
	}
	if empty := graphqlBody("q", nil); *empty != `{"query":"q","variables":{}}` {
		t.Errorf("body = %s", *empty)
	}
}
