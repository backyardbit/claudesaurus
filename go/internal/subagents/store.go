package subagents

import (
	"bytes"
	"encoding/json"
	"os"

	"github.com/backyardbit/claudesaurus/go/internal/jsfmt"
	"github.com/backyardbit/claudesaurus/go/internal/paths"
	"github.com/backyardbit/claudesaurus/go/internal/worktree"
)

func storeFile(sessionID string) string {
	return paths.State(nil, "subagents", jsfmt.SafeName(sessionID)+".json")
}

func nullableNumber(object jsfmt.Object, key string) (*int64, bool) {
	raw, present := object[key]
	if !present {
		return nil, false
	}
	if jsfmt.IsNull(raw) {
		return nil, true
	}
	value, ok := jsfmt.AsNumber(raw)
	whole := int64(value)
	return &whole, ok
}

// stored reads one entry of a saved list, as strictly as the TypeScript's schema: the keys up
// to seenWork must be there, the later ones (added since) default to null.
func stored(object jsfmt.Object) (Subagent, bool) {
	var s Subagent
	var status string
	var startedAt float64
	ok := true
	read := func(fits bool) { ok = ok && fits }
	var fits bool
	s.ID, fits = object.String("id")
	read(fits)
	s.AgentID, fits = object.String("agentId")
	read(fits)
	s.AgentName, fits = object.String("agentName")
	read(fits)
	s.Title, fits = object.String("title")
	read(fits)
	status, fits = object.String("status")
	s.Status = Status(status)
	read(fits && s.Status.known())
	s.Activity, fits = object.NullableString("activity")
	read(fits)
	startedAt, fits = jsfmt.AsNumber(object["startedAt"])
	s.StartedAt = int64(startedAt)
	read(fits)
	s.EndedAt, fits = nullableNumber(object, "endedAt")
	read(fits)
	s.ResultFile, fits = object.String("resultFile")
	read(fits)
	s.SeenWork, fits = object.Bool("seenWork")
	read(fits)
	if raw, present := object["worktree"]; present && !jsfmt.IsNull(raw) {
		inner, fits := jsfmt.AsObject(raw)
		path, fitsPath := inner.String("path")
		branch, fitsBranch := inner.String("branch")
		read(fits && fitsPath && fitsBranch)
		s.Worktree = &worktree.Worktree{Path: path, Branch: branch}
	}
	s.Question, fits = object.NullishString("question")
	read(fits)
	s.Pane, fits = object.NullishString("pane")
	read(fits)
	s.Cwd, fits = object.NullishString("cwd")
	read(fits)
	s.Host, fits = object.NullishString("host")
	read(fits)
	s.Link, fits = object.NullishString("link")
	read(fits)
	return s, ok
}

// Load reads the subagents stored with a session. Entries of kind "command", which an older
// version stored for watched commands, are dropped. A list that cannot be read, or holds an
// entry that does not fit, reads as empty.
func Load(sessionID string) []Subagent {
	raw, err := os.ReadFile(storeFile(sessionID))
	if err != nil {
		return []Subagent{}
	}
	entries, ok := jsfmt.AsArray(raw)
	if !ok {
		return []Subagent{}
	}
	list := make([]Subagent, 0, len(entries))
	for _, entry := range entries {
		object, isObject := jsfmt.AsObject(entry)
		if kind, ok := object.String("kind"); isObject && ok && kind == "command" {
			continue
		}
		subagent, ok := stored(object)
		if !isObject || !ok {
			return []Subagent{}
		}
		list = append(list, subagent)
	}
	return list
}

// Save stores the subagents with a session. Nothing is written for an empty list when no
// file is there yet. A failure is ignored.
func Save(sessionID string, subagents []Subagent) {
	file := storeFile(sessionID)
	if len(subagents) == 0 {
		if _, err := os.Stat(file); err != nil {
			return
		}
	}
	if subagents == nil {
		subagents = []Subagent{}
	}
	var encoded bytes.Buffer
	encoder := json.NewEncoder(&encoded)
	encoder.SetEscapeHTML(false)
	if encoder.Encode(subagents) != nil {
		return
	}
	if os.MkdirAll(paths.State(nil, "subagents"), 0o777) != nil {
		return
	}
	_ = os.WriteFile(file, bytes.TrimSuffix(encoded.Bytes(), []byte("\n")), 0o666)
}
