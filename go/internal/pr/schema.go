package pr

import (
	"reflect"
	"strconv"
	"strings"
)

// The shapes of what GitHub answers, from src/main/pr/schemas.ts. A Go type is its own schema:
//
//	string, float64, bool   the field must be there and be of that kind
//	*T                      the field may be missing or null (zod's nullish)
//	struct                  an object; its fields are checked in order
//	[]T                     an array, which must be there; `zod:"nullish"` lets it be missing
//
// checkShape reports the first thing out of shape, with zod's path and wording, so the message
// the page shows is the one the TypeScript app gave.

type issue struct {
	path    []string
	message string
}

// checkShape checks parsed JSON against the shape of the value into points at.
func checkShape(parsed any, into any) *issue {
	return check(reflect.TypeOf(into).Elem(), parsed, true, false, nil)
}

func received(value any, present bool) string {
	if !present {
		return "undefined"
	}
	switch value.(type) {
	case nil:
		return "null"
	case string:
		return "string"
	case float64:
		return "number"
	case bool:
		return "boolean"
	case []any:
		return "array"
	}
	return "object"
}

func check(shape reflect.Type, value any, present, nullish bool, path []string) *issue {
	if shape.Kind() == reflect.Pointer {
		shape, nullish = shape.Elem(), true
	}
	if nullish && (!present || value == nil) {
		return nil
	}
	mismatch := func(expected string) *issue {
		return &issue{path: path, message: "Invalid input: expected " + expected + ", received " + received(value, present)}
	}
	switch shape.Kind() {
	case reflect.String:
		if _, ok := value.(string); !ok {
			return mismatch("string")
		}
	case reflect.Float64:
		if _, ok := value.(float64); !ok {
			return mismatch("number")
		}
	case reflect.Bool:
		if _, ok := value.(bool); !ok {
			return mismatch("boolean")
		}
	case reflect.Slice:
		items, ok := value.([]any)
		if !ok {
			return mismatch("array")
		}
		for i, item := range items {
			if found := check(shape.Elem(), item, true, false, appendPath(path, strconv.Itoa(i))); found != nil {
				return found
			}
		}
	case reflect.Struct:
		object, ok := value.(map[string]any)
		if !ok {
			return mismatch("object")
		}
		return checkFields(shape, object, path)
	default:
		panic("pr: no schema for " + shape.String())
	}
	return nil
}

func checkFields(shape reflect.Type, object map[string]any, path []string) *issue {
	for i := 0; i < shape.NumField(); i++ {
		field := shape.Field(i)
		if field.Anonymous {
			// An embedded struct's fields are the outer object's own (zod's extend).
			if found := checkFields(field.Type, object, path); found != nil {
				return found
			}
			continue
		}
		name, _, _ := strings.Cut(field.Tag.Get("json"), ",")
		value, present := object[name]
		nullish := field.Tag.Get("zod") == "nullish"
		if found := check(field.Type, value, present, nullish, appendPath(path, name)); found != nil {
			return found
		}
	}
	return nil
}

func appendPath(path []string, part string) []string {
	return append(path[:len(path):len(path)], part)
}

// nodesOf is a GraphQL connection: { nodes: [...] }, each node possibly null.
type nodesOf[T any] struct {
	Nodes []*T `json:"nodes"`
}

type rawLogin struct {
	Login *string `json:"login"`
}

type rawActor struct {
	Login     *string `json:"login"`
	Name      *string `json:"name"`
	AvatarURL *string `json:"avatarUrl"`
}

type rawReactionGroup struct {
	Content          *string `json:"content"`
	ViewerHasReacted *bool   `json:"viewerHasReacted"`
	Reactors         *struct {
		TotalCount *float64    `json:"totalCount"`
		Nodes      []*rawLogin `json:"nodes" zod:"nullish"`
	} `json:"reactors"`
}

type rawReviewRequest struct {
	RequestedReviewer *rawActor `json:"requestedReviewer"`
}

type rawLatestReview struct {
	Author *rawActor `json:"author"`
}

type rawCheck struct {
	Name        *string `json:"name"`
	Status      *string `json:"status"`
	Conclusion  *string `json:"conclusion"`
	Title       *string `json:"title"`
	DetailsURL  *string `json:"detailsUrl"`
	StartedAt   *string `json:"startedAt"`
	CompletedAt *string `json:"completedAt"`
	CheckSuite  *struct {
		WorkflowRun *struct {
			Workflow *struct {
				Name *string `json:"name"`
			} `json:"workflow"`
		} `json:"workflowRun"`
	} `json:"checkSuite"`
	Context     *string `json:"context"`
	State       *string `json:"state"`
	Description *string `json:"description"`
	TargetURL   *string `json:"targetUrl"`
	CreatedAt   *string `json:"createdAt"`
}

type rawLabel struct {
	Name  *string `json:"name"`
	Color *string `json:"color"`
}

type rawStatusCommit struct {
	Commit struct {
		StatusCheckRollup *struct {
			Contexts struct {
				Nodes []*rawCheck `json:"nodes"`
			} `json:"contexts"`
		} `json:"statusCheckRollup"`
	} `json:"commit"`
}

type detailPullRequest struct {
	Number              float64   `json:"number"`
	Title               string    `json:"title"`
	Body                *string   `json:"body"`
	URL                 string    `json:"url"`
	State               *string   `json:"state"`
	IsDraft             *bool     `json:"isDraft"`
	Mergeable           *string   `json:"mergeable"`
	Additions           *float64  `json:"additions"`
	Deletions           *float64  `json:"deletions"`
	ChangedFiles        *float64  `json:"changedFiles"`
	HeadRefName         string    `json:"headRefName"`
	BaseRefName         string    `json:"baseRefName"`
	CreatedAt           string    `json:"createdAt"`
	UpdatedAt           string    `json:"updatedAt"`
	MergedAt            *string   `json:"mergedAt"`
	ClosedAt            *string   `json:"closedAt"`
	HeadRepositoryOwner *rawLogin `json:"headRepositoryOwner"`
	Author              *rawActor `json:"author"`
	ViewerCanUpdate     *bool     `json:"viewerCanUpdate"`
	ViewerDidAuthor     *bool     `json:"viewerDidAuthor"`
	ViewerCanUpdateBr   *bool     `json:"viewerCanUpdateBranch"`
	AutoMergeRequest    *struct {
		EnabledAt *string `json:"enabledAt"`
	} `json:"autoMergeRequest"`
	Labels         *nodesOf[rawLabel]         `json:"labels"`
	ReviewRequests *nodesOf[rawReviewRequest] `json:"reviewRequests"`
	LatestReviews  *nodesOf[rawLatestReview]  `json:"latestReviews"`
	Commits        *nodesOf[rawStatusCommit]  `json:"commits"`
}

// detailResponse is DetailResponseSchema.
type detailResponse struct {
	Data struct {
		Viewer     *rawLogin `json:"viewer"`
		Repository struct {
			NameWithOwner      string            `json:"nameWithOwner"`
			MergeCommitAllowed bool              `json:"mergeCommitAllowed"`
			SquashMergeAllowed bool              `json:"squashMergeAllowed"`
			RebaseMergeAllowed bool              `json:"rebaseMergeAllowed"`
			ViewerPermission   *string           `json:"viewerPermission"`
			PullRequest        detailPullRequest `json:"pullRequest"`
		} `json:"repository"`
	} `json:"data"`
}

// baseComparison is BaseComparisonSchema.
type baseComparison struct {
	Data struct {
		Repository *struct {
			PullRequest *struct {
				BaseRef *struct {
					Compare *struct {
						BehindBy float64 `json:"behindBy"`
					} `json:"compare"`
				} `json:"baseRef"`
			} `json:"pullRequest"`
		} `json:"repository"`
	} `json:"data"`
}

type rawReactable struct {
	ID             *string            `json:"id"`
	Author         *rawActor          `json:"author"`
	URL            *string            `json:"url"`
	ReactionGroups []rawReactionGroup `json:"reactionGroups" zod:"nullish"`
}

type rawThreadComment struct {
	ID             string             `json:"id"`
	Author         *rawActor          `json:"author"`
	Body           *string            `json:"body"`
	CreatedAt      string             `json:"createdAt"`
	URL            *string            `json:"url"`
	ReactionGroups []rawReactionGroup `json:"reactionGroups" zod:"nullish"`
}

type rawThread struct {
	ID         *string  `json:"id"`
	IsResolved *bool    `json:"isResolved"`
	IsOutdated *bool    `json:"isOutdated"`
	Path       *string  `json:"path"`
	Line       *float64 `json:"line"`
	DiffSide   *string  `json:"diffSide"`
	Comments   struct {
		TotalCount *float64 `json:"totalCount"`
		PageInfo   *struct {
			HasNextPage *bool `json:"hasNextPage"`
		} `json:"pageInfo"`
		Nodes []rawThreadComment `json:"nodes"`
	} `json:"comments"`
}

type rawDismissal struct {
	DismissalMessage *string `json:"dismissalMessage"`
	Review           *struct {
		ID *string `json:"id"`
	} `json:"review"`
}

type rawCommitAuthor struct {
	Name      *string   `json:"name"`
	AvatarURL *string   `json:"avatarUrl"`
	User      *rawLogin `json:"user"`
}

type rawCommitNode struct {
	Commit struct {
		OID             string                    `json:"oid"`
		MessageHeadline *string                   `json:"messageHeadline"`
		CommittedDate   *string                   `json:"committedDate"`
		Additions       *float64                  `json:"additions"`
		Deletions       *float64                  `json:"deletions"`
		Authors         *nodesOf[rawCommitAuthor] `json:"authors"`
	} `json:"commit"`
}

type activityPullRequest struct {
	ReviewThreads struct {
		PageInfo *struct {
			HasNextPage *bool   `json:"hasNextPage"`
			EndCursor   *string `json:"endCursor"`
		} `json:"pageInfo"`
		Nodes []rawThread `json:"nodes"`
	} `json:"reviewThreads"`
	Author           *rawActor                  `json:"author"`
	ReactionGroups   []rawReactionGroup         `json:"reactionGroups" zod:"nullish"`
	Comments         *nodesOf[rawReactable]     `json:"comments"`
	Reviews          *nodesOf[rawReactable]     `json:"reviews"`
	ReviewRequests   *nodesOf[rawReviewRequest] `json:"reviewRequests"`
	LatestReviews    *nodesOf[rawLatestReview]  `json:"latestReviews"`
	ReviewDismissals *nodesOf[rawDismissal]     `json:"reviewDismissals"`
	Commits          *nodesOf[rawCommitNode]    `json:"commits"`
}

// activityResponse is ActivityResponseSchema.
type activityResponse struct {
	Data struct {
		Viewer     *rawLogin `json:"viewer"`
		Repository struct {
			PullRequest activityPullRequest `json:"pullRequest"`
		} `json:"repository"`
	} `json:"data"`
}

type rawConversationComment struct {
	ID        string    `json:"id"`
	Author    *rawActor `json:"author"`
	Body      *string   `json:"body"`
	CreatedAt string    `json:"createdAt"`
	URL       *string   `json:"url"`
}

type rawConversationReview struct {
	ID          string    `json:"id"`
	Author      *rawActor `json:"author"`
	Body        *string   `json:"body"`
	State       *string   `json:"state"`
	SubmittedAt *string   `json:"submittedAt"`
}

// conversation is ConversationSchema: what `gh pr view --json comments,reviews` prints.
type conversation struct {
	Comments []rawConversationComment `json:"comments" zod:"nullish"`
	Reviews  []rawConversationReview  `json:"reviews" zod:"nullish"`
}

type rawRequestedReviewer struct {
	rawActor
	Slug *string `json:"slug"`
}

// reviewerCandidatesResponse is ReviewerCandidatesSchema.
type reviewerCandidatesResponse struct {
	Data struct {
		Repository struct {
			AssignableUsers struct {
				PageInfo *struct {
					HasNextPage *bool `json:"hasNextPage"`
				} `json:"pageInfo"`
				Nodes []*rawActor `json:"nodes"`
			} `json:"assignableUsers"`
			PullRequest *struct {
				Author         *rawActor `json:"author"`
				ReviewRequests *nodesOf[struct {
					RequestedReviewer *rawRequestedReviewer `json:"requestedReviewer"`
				}] `json:"reviewRequests"`
			} `json:"pullRequest"`
		} `json:"repository"`
	} `json:"data"`
}

// pullRequestID is PullRequestIdSchema.
type pullRequestID struct {
	Data struct {
		Repository struct {
			PullRequest struct {
				ID string `json:"id"`
			} `json:"pullRequest"`
		} `json:"repository"`
	} `json:"data"`
}

type rawID struct {
	ID string `json:"id"`
}

// subjectScope is SubjectScopeSchema.
type subjectScope struct {
	Data struct {
		Repository *struct {
			PullRequest *rawID `json:"pullRequest"`
		} `json:"repository"`
		Node *struct {
			ID          string `json:"id"`
			PullRequest *rawID `json:"pullRequest"`
		} `json:"node"`
	} `json:"data"`
}

// changedFile is one entry of FilesSchema, GitHub's list of a pull request's or commit's files.
type changedFile struct {
	Filename         string   `json:"filename"`
	Status           *string  `json:"status"`
	PreviousFilename *string  `json:"previous_filename"`
	Patch            *string  `json:"patch"`
	Additions        *float64 `json:"additions"`
	Deletions        *float64 `json:"deletions"`
}

// revisions is what the jq filters of the revisions calls print.
type revisions struct {
	Base *string `json:"base"`
	Head string  `json:"head"`
}

type mergeBase struct {
	Base string `json:"base"`
}
