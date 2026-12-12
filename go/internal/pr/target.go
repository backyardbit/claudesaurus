package pr

import (
	"context"
	"fmt"
	"math"
	"regexp"
	"strconv"
	"strings"

	"github.com/backyardbit/claudesaurus/go/internal/jsfmt"
)

const repoPattern = `[A-Za-z0-9](?:[A-Za-z0-9-]*[A-Za-z0-9])?/[A-Za-z0-9._-]+`

var (
	repositoryRe = regexp.MustCompile(`^` + repoPattern + `$`)
	bareNumberRe = regexp.MustCompile(`^#?([0-9]+)$`)
	shortRefRe   = regexp.MustCompile(`^(` + repoPattern + `)#([0-9]+)$`)
	// JavaScript's i flag folds ASCII letters only here; Go's (?i) would also let in the long s
	// and the Kelvin sign, so the letters are spelled out in both cases instead.
	urlRefRe = regexp.MustCompile(`^(?:[Hh][Tt][Tt][Pp][Ss]?://)?(?:[Ww][Ww][Ww]\.)?[Gg][Ii][Tt][Hh][Uu][Bb]\.[Cc][Oo][Mm]/(` + repoPattern + `)/[Pp][Uu][Ll][Ll]/([0-9]+)(?:[/?#].*)?$`)
)

// maxSafeInteger is JavaScript's Number.MAX_SAFE_INTEGER, the largest number a page can send
// exactly.
const maxSafeInteger = 1<<53 - 1

// formatNumber writes a number as JavaScript prints it in a message.
func formatNumber(number float64) string {
	switch {
	case math.IsNaN(number):
		return "NaN"
	case math.IsInf(number, 1):
		return "Infinity"
	case math.IsInf(number, -1):
		return "-Infinity"
	case number == math.Trunc(number) && math.Abs(number) < 1e21:
		return strconv.FormatFloat(number, 'f', -1, 64)
	}
	return strconv.FormatFloat(number, 'g', -1, 64)
}

// SplitRepository checks that repository is an owner/name pair before it reaches a request
// path, and returns its halves.
func SplitRepository(repository string) (owner, name string, err error) {
	if !repositoryRe.MatchString(repository) {
		return "", "", fmt.Errorf("%q is not a GitHub repository name (owner/name).", repository)
	}
	owner, name, _ = strings.Cut(repository, "/")
	return owner, name, nil
}

// CheckNumber checks that number is a pull request number: a whole number above zero.
func CheckNumber(number float64) (int, error) {
	if number != math.Trunc(number) || math.Abs(number) > maxSafeInteger || number <= 0 {
		return 0, fmt.Errorf("%s is not a pull request number.", formatNumber(number))
	}
	return int(number), nil
}

// Target is what a `claudesaurus pr` argument names. Repository is empty when the argument is a
// bare number, which means the working folder's repository.
type Target struct {
	Repository string
	Number     int
}

// ParseTarget reads a pull request from 15, #15, owner/repo#15 or a github.com pull request URL
// with anything after the number. It returns nil for anything else.
func ParseTarget(arg string) *Target {
	input := strings.TrimFunc(arg, jsfmt.IsSpace)
	repository, digits := "", ""
	if bare := bareNumberRe.FindStringSubmatch(input); bare != nil {
		digits = bare[1]
	} else if named := shortRefRe.FindStringSubmatch(input); named != nil {
		repository, digits = named[1], named[2]
	} else if named := urlRefRe.FindStringSubmatch(input); named != nil {
		repository, digits = named[1], named[2]
	} else {
		return nil
	}
	number, err := strconv.ParseFloat(digits, 64)
	if err != nil || number > maxSafeInteger || number <= 0 {
		return nil
	}
	return &Target{Repository: repository, Number: int(number)}
}

// ResolveTarget turns a `claudesaurus pr` argument into a pull request, asking gh which
// repository cwd is a checkout of when the argument does not say.
func ResolveTarget(ctx context.Context, gh RunGhFunc, arg, cwd string) (Ref, error) {
	target := ParseTarget(arg)
	if target == nil {
		return Ref{}, fmt.Errorf("%q is not a pull request. Name a pull request as 15, #15, owner/repo#15, or a github.com pull request URL.", strings.TrimFunc(arg, jsfmt.IsSpace))
	}
	if target.Repository != "" {
		return Ref{Repository: target.Repository, Number: target.Number}, nil
	}
	var view struct {
		NameWithOwner string `json:"nameWithOwner"`
	}
	if err := ghJSON(ctx, gh, cwd, []string{"repo", "view", "--json", "nameWithOwner"}, &view, "the repository", nil); err != nil {
		return Ref{}, fmt.Errorf("Could not tell which GitHub repository %s is (%s). Name it as owner/repo#%d, or paste the pull request's URL.", cwd, err, target.Number)
	}
	return Ref{Repository: view.NameWithOwner, Number: target.Number}, nil
}
