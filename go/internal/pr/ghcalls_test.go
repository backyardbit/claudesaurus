package pr

// Every gh command the client runs is compared with the TypeScript client's. testdata/ghcalls.jsonl
// records, for each of a set of calls from the page, the gh commands src/main/pr/github.ts ran
// against a fake gh, what the fake answered and what the page got; see testdata/README.md.
// Here the same answers are replayed to the Go client, which must run exactly those commands,
// with the same input, and hand the page the same result or the same error.

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"reflect"
	"sync"
	"testing"
)

type recordedGh struct {
	Args   []string          `json:"args"`
	Stdin  string            `json:"stdin"`
	Cwd    string            `json:"cwd"`
	Env    map[string]string `json:"env"`
	Stdout string            `json:"stdout"`
	Stderr string            `json:"stderr"`
	Code   int               `json:"code"`
}

// sameInput compares what gh is given on stdin: as JSON when both are JSON, since the order of
// an object's keys and the escaping of a character do not change what GitHub reads.
func sameInput(got, want string) bool {
	var gotJSON, wantJSON any
	if json.Unmarshal([]byte(got), &gotJSON) == nil && json.Unmarshal([]byte(want), &wantJSON) == nil {
		return reflect.DeepEqual(gotJSON, wantJSON)
	}
	return got == want
}

func TestTheClientRunsTheGhCommandsTheTypeScriptClientRuns(t *testing.T) {
	cases := readCases[struct {
		Method string          `json:"method"`
		Input  json.RawMessage `json:"input"`
		Gh     []recordedGh    `json:"gh"`
		Result any             `json:"result"`
		Error  *string         `json:"error"`
	}](t, "ghcalls.jsonl")
	if len(cases) < 60 {
		t.Fatalf("only %d cases", len(cases))
	}
	methods := map[string]bool{}
	for i, c := range cases {
		methods[c.Method] = true
		t.Run(fmt.Sprintf("%d %s %s", i, c.Method, c.Input), func(t *testing.T) {
			var mu sync.Mutex
			used := make([]bool, len(c.Gh))
			gh := func(_ context.Context, args []string, options RunOptions) (Output, error) {
				mu.Lock()
				defer mu.Unlock()
				stdin := ""
				if options.Stdin != nil {
					stdin = *options.Stdin
				}
				if options.Cwd != "/work" {
					t.Errorf("gh %q ran in %q, want the client's folder", args, options.Cwd)
				}
				for n, recorded := range c.Gh {
					if used[n] || !reflect.DeepEqual(args, recorded.Args) || !sameInput(stdin, recorded.Stdin) {
						continue
					}
					used[n] = true
					if recorded.Code != 0 {
						return Output{}, errors.New(GhFailureMessage(recorded.Stderr, &recorded.Code))
					}
					return Output{Stdout: []byte(recorded.Stdout)}, nil
				}
				t.Errorf("ran a gh command the TypeScript client did not: %q with input %q", args, stdin)
				return Output{}, errors.New("unexpected gh command")
			}

			client := &GitHub{Cwd: "/work", Gh: gh}
			result, err := client.Call(context.Background(), c.Method, c.Input)

			for n, recorded := range c.Gh {
				if !used[n] {
					t.Errorf("did not run: gh %q with input %q", recorded.Args, recorded.Stdin)
				}
			}
			if c.Error != nil {
				if err == nil || err.Error() != *c.Error {
					t.Errorf("error %v, want %q", err, *c.Error)
				}
				return
			}
			if err != nil {
				t.Fatal(err)
			}
			if plain := asJSON(t, result); !reflect.DeepEqual(plain, c.Result) {
				t.Errorf("the page gets %s\nwant          %s", marshal(plain), marshal(c.Result))
			}
		})
	}
	for _, method := range Methods {
		if !methods[method] {
			t.Errorf("no recorded call of %s", method)
		}
	}
	// The record is of the real environment every gh call gets.
	want := map[string]string{"GH_PROMPT_DISABLED": "1", "GH_NO_UPDATE_NOTIFIER": "1", "GH_SPINNER_DISABLED": "1", "NO_COLOR": "1"}
	if !reflect.DeepEqual(cases[0].Gh[0].Env, want) {
		t.Errorf("the TypeScript client's gh environment is %v", cases[0].Gh[0].Env)
	}
}
