package pr

// The mapping and the queries are compared with what the TypeScript gives for the same inputs.
// testdata/golden.jsonl and testdata/queries.jsonl were written by running the TypeScript; see
// testdata/README.md for how to write them again.

import (
	"encoding/json"
	"os"
	"path/filepath"
	"reflect"
	"strings"
	"testing"
)

// readCases reads a testdata file that holds one JSON case to a line.
func readCases[T any](t *testing.T, name string) []T {
	t.Helper()
	content, err := os.ReadFile(filepath.Join("testdata", name))
	if err != nil {
		t.Fatal(err)
	}
	var cases []T
	for _, line := range strings.Split(strings.TrimSpace(string(content)), "\n") {
		var one T
		if err := json.Unmarshal([]byte(line), &one); err != nil {
			t.Fatalf("%s: %v in %s", name, err, line)
		}
		cases = append(cases, one)
	}
	return cases
}

// decode reads JSON a test wrote into a typed value, through the same shape check the answers
// from GitHub get.
func decode[T any](t *testing.T, raw []byte) *T {
	t.Helper()
	var value T
	if err := decodeJSON(raw, &value, "the test's input"); err != nil {
		t.Fatal(err)
	}
	return &value
}

// asJSON is a value as the page would get it: marshalled, then read back as plain JSON.
func asJSON(t *testing.T, value any) any {
	t.Helper()
	var plain any
	if err := json.Unmarshal(marshal(value), &plain); err != nil {
		t.Fatal(err)
	}
	return plain
}

func parse(t *testing.T, text string) any {
	t.Helper()
	var plain any
	if err := json.Unmarshal([]byte(text), &plain); err != nil {
		t.Fatalf("%v in %s", err, text)
	}
	return plain
}

// expectJSON checks that a value is, as JSON, exactly want.
func expectJSON(t *testing.T, got any, want string) {
	t.Helper()
	if plain := asJSON(t, got); !reflect.DeepEqual(plain, parse(t, want)) {
		t.Errorf("got  %s\nwant %s", marshal(plain), want)
	}
}

func TestTheQueriesAreTheTypeScriptOnes(t *testing.T) {
	want := readCases[struct {
		Name string `json:"name"`
		Text string `json:"text"`
	}](t, "queries.jsonl")
	if len(want) != len(queries) {
		t.Errorf("queries.ts exports %d, Go has %d", len(want), len(queries))
	}
	for _, query := range want {
		if queries[query.Name] != query.Text {
			t.Errorf("%s differs:\n%s\nwant\n%s", query.Name, queries[query.Name], query.Text)
		}
	}
}

func TestTheMappingGivesWhatTheTypeScriptMappingGives(t *testing.T) {
	cases := readCases[struct {
		Name   string                     `json:"name"`
		Fn     string                     `json:"fn"`
		Input  map[string]json.RawMessage `json:"input"`
		Result any                        `json:"result"`
		Error  *string                    `json:"error"`
	}](t, "golden.jsonl")
	if len(cases) < 80 {
		t.Fatalf("only %d cases", len(cases))
	}
	for _, c := range cases {
		t.Run(c.Fn+"/"+c.Name, func(t *testing.T) {
			whole, _ := json.Marshal(c.Input)
			var got any
			var failed error
			switch c.Fn {
			case "toReactions":
				in := decode[struct {
					Groups []rawReactionGroup `json:"groups" zod:"nullish"`
					Viewer *string            `json:"viewer"`
				}](t, whole)
				got = toReactions(in.Groups, in.Viewer)
			case "toChecks":
				in := decode[struct {
					Checks []*rawCheck `json:"checks"`
				}](t, whole)
				got = toChecks(in.Checks)
			case "toViewerPermissions":
				in := decode[struct {
					CanWrite        bool `json:"canWrite"`
					CanUpdate       bool `json:"canUpdate"`
					DidAuthor       bool `json:"didAuthor"`
					CanUpdateBranch bool `json:"canUpdateBranch"`
				}](t, whole)
				got = toViewerPermissions(viewerAccess{in.CanWrite, in.CanUpdate, in.DidAuthor, in.CanUpdateBranch})
			case "comparisonHeadRef":
				in := decode[struct {
					Response detailResponse `json:"response"`
				}](t, whole)
				if head := comparisonHeadRef(&in.Response); head != "" {
					got = head
				}
			case "toPullRequestDetail":
				in := decode[struct {
					Response      detailResponse `json:"response"`
					WorkspaceRoot string         `json:"workspaceRoot"`
					BehindBy      *float64       `json:"behindBy"`
				}](t, whole)
				var behindBy *int
				if in.BehindBy != nil {
					value := int(*in.BehindBy)
					behindBy = &value
				}
				got = toPullRequestDetail(&in.Response, in.WorkspaceRoot, behindBy)
			case "toPullRequestActivity":
				in := decode[struct {
					Conversation conversation        `json:"conversation"`
					Pages        []*activityResponse `json:"pages"`
					ThreadsCut   bool                `json:"threadsCut"`
				}](t, whole)
				got, failed = toPullRequestActivity(&in.Conversation, in.Pages, in.ThreadsCut)
			case "filesToPatch":
				in := decode[struct {
					Files []changedFile `json:"files"`
				}](t, whole)
				patch, truncated, omitted := filesToPatch(in.Files)
				got = map[string]any{"patch": patch, "truncated": truncated, "omittedFileStats": omitted}
			case "toDraftThread":
				var draft ReviewCommentDraft
				if err := json.Unmarshal(whole, &draft); err != nil {
					t.Fatal(err)
				}
				got = toDraftThread(draft)
			case "toReviewerCandidates":
				in := decode[struct {
					Response reviewerCandidatesResponse `json:"response"`
				}](t, whole)
				got = toReviewerCandidates(&in.Response)
			case "reviewerRequestBody":
				var in struct {
					Reviewers []ReviewerRef `json:"reviewers"`
				}
				if err := json.Unmarshal(whole, &in); err != nil {
					t.Fatal(err)
				}
				got = parse(t, reviewerRequestBody(in.Reviewers))
			case "subjectBelongs":
				in := decode[struct {
					Response subjectScope `json:"response"`
				}](t, whole)
				got = subjectBelongs(&in.Response)
			case "gitHubReactionContent":
				var in struct {
					Content string `json:"content"`
				}
				if err := json.Unmarshal(whole, &in); err != nil {
					t.Fatal(err)
				}
				got = gitHubReactionContent(in.Content)
			case "ghFailureMessage":
				var in struct {
					Stderr   string `json:"stderr"`
					ExitCode *int   `json:"exitCode"`
				}
				if err := json.Unmarshal(whole, &in); err != nil {
					t.Fatal(err)
				}
				got = GhFailureMessage(in.Stderr, in.ExitCode)
			default:
				t.Fatalf("no Go counterpart for %s", c.Fn)
			}

			if c.Error != nil {
				if failed == nil || failed.Error() != *c.Error {
					t.Errorf("error %v, want %q", failed, *c.Error)
				}
				return
			}
			if failed != nil {
				t.Fatal(failed)
			}
			if plain := asJSON(t, got); !reflect.DeepEqual(plain, c.Result) {
				t.Errorf("got  %s\nwant %s", marshal(plain), marshal(c.Result))
			}
		})
	}
}
