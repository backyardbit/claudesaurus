package agent

import (
	"encoding/json"
	"os"
	"sort"
	"sync"
	"time"

	"github.com/backyardbit/claudesaurus/go/internal/paths"
	"github.com/backyardbit/claudesaurus/go/internal/protocol"
)

// StoredSession is what the app remembers of a session: the agent it ran with, its title, and
// how much of the context it had used.
type StoredSession struct {
	Agent *string
	Title *string
	Used  *float64
	Size  *float64
	// UpdatedAt is when it last changed, in milliseconds since 1970.
	UpdatedAt float64

	// keys are the entry's keys in the order JSON.stringify would write them.
	keys []string
}

// SessionChange is the part of a StoredSession to change. A nil field is left as it is.
type SessionChange struct {
	Agent *string
	Title *string
	Used  *float64
	Size  *float64
}

const (
	maxSessions = 500
	saveDelay   = time.Second
)

var storedKeys = []string{"agent", "title", "used", "size", "updatedAt"}

func (s StoredSession) field(key string) any {
	switch key {
	case "agent":
		return s.Agent
	case "title":
		return s.Title
	case "used":
		return s.Used
	case "size":
		return s.Size
	}
	return s.UpdatedAt
}

func (s StoredSession) has(key string) bool {
	for _, known := range s.keys {
		if known == key {
			return true
		}
	}
	return false
}

func (s StoredSession) MarshalJSON() ([]byte, error) {
	fields := protocol.Object{}
	for _, key := range s.keys {
		fields = append(fields, protocol.Member{Key: key, Value: s.field(key)})
	}
	return protocol.Marshal(fields)
}

type storedList struct {
	ids     []string
	entries map[string]StoredSession
}

func (l *storedList) set(id string, entry StoredSession) {
	if _, ok := l.entries[id]; !ok {
		l.ids = append(l.ids, id)
	}
	l.entries[id] = entry
}

// readStored reads the sessions file. Like the zod schema it ports it takes the file whole or
// not at all: one entry that is not as it should be, and the file reads as empty.
func readStored(file string) *storedList {
	empty := &storedList{entries: map[string]StoredSession{}}
	data, err := os.ReadFile(file)
	if err != nil {
		return empty
	}
	members, ok := protocol.ObjectMembers(data)
	if !ok {
		return empty
	}
	list := &storedList{entries: map[string]StoredSession{}}
	for _, member := range members {
		fields, ok := protocol.ObjectMembers(member.Value)
		if !ok {
			return empty
		}
		var entry StoredSession
		present := map[string]bool{}
		hasTime := false
		for _, field := range fields {
			var good bool
			switch field.Key {
			case "agent":
				entry.Agent = protocol.OptionalString(field.Value)
				good = entry.Agent != nil
			case "title":
				entry.Title = protocol.OptionalString(field.Value)
				good = entry.Title != nil
			case "used":
				entry.Used = protocol.OptionalNumber(field.Value)
				good = entry.Used != nil
			case "size":
				entry.Size = protocol.OptionalNumber(field.Value)
				good = entry.Size != nil
			case "updatedAt":
				entry.UpdatedAt, good = protocol.AsNumber(field.Value)
				hasTime = good
			default:
				continue
			}
			if !good {
				return empty
			}
			present[field.Key] = true
		}
		if !hasTime {
			return empty
		}
		for _, key := range storedKeys {
			if present[key] {
				entry.keys = append(entry.keys, key)
			}
		}
		list.set(member.Key, entry)
	}
	return list
}

// SessionStore keeps what is known of past sessions in sessions.json, shared by every running
// copy of the app. It is safe for concurrent use.
type SessionStore struct {
	file  string
	clock Clock

	mu    sync.Mutex
	mine  *storedList
	timer Timer
}

// SessionsFile is where the sessions are kept.
func SessionsFile() string { return paths.State(nil, "sessions.json") }

// NewSessionStore opens the store kept in file. A nil clock is the real one.
func NewSessionStore(file string, clock Clock) *SessionStore {
	if clock == nil {
		clock = SystemClock()
	}
	return &SessionStore{file: file, clock: clock, mine: &storedList{entries: map[string]StoredSession{}}}
}

func (s *SessionStore) get(sessionID string) (StoredSession, bool) {
	if entry, ok := s.mine.entries[sessionID]; ok {
		return entry, true
	}
	entry, ok := readStored(s.file).entries[sessionID]
	return entry, ok
}

// Get is what the store knows of a session, and false when it knows nothing.
func (s *SessionStore) Get(sessionID string) (StoredSession, bool) {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.get(sessionID)
}

// Update changes what is known of a session, and saves it a second later with whatever else
// changes meanwhile.
func (s *SessionStore) Update(sessionID string, change SessionChange) {
	s.mu.Lock()
	defer s.mu.Unlock()
	entry, _ := s.get(sessionID)
	entry.keys = append([]string(nil), entry.keys...)
	touch := func(key string, changed bool) {
		if changed && !entry.has(key) {
			entry.keys = append(entry.keys, key)
		}
	}
	if change.Agent != nil {
		entry.Agent = change.Agent
	}
	if change.Title != nil {
		entry.Title = change.Title
	}
	if change.Used != nil {
		entry.Used = change.Used
	}
	if change.Size != nil {
		entry.Size = change.Size
	}
	touch("agent", change.Agent != nil)
	touch("title", change.Title != nil)
	touch("used", change.Used != nil)
	touch("size", change.Size != nil)
	touch("updatedAt", true)
	entry.UpdatedAt = float64(s.clock.NowMs())
	s.mine.set(sessionID, entry)
	if s.timer == nil {
		s.timer = s.clock.AfterFunc(saveDelay, func() {
			s.mu.Lock()
			defer s.mu.Unlock()
			if s.timer != nil {
				s.save()
			}
		})
	}
}

// Flush saves now what an Update left to save later.
func (s *SessionStore) Flush() {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.timer == nil {
		return
	}
	s.timer.Stop()
	s.save()
}

// save writes the file: what another copy saved, overlaid with this copy's sessions, newest
// first, and no more than the 500 newest.
func (s *SessionStore) save() {
	s.timer = nil
	merged := readStored(s.file)
	for _, id := range s.mine.ids {
		merged.set(id, s.mine.entries[id])
	}
	ids := merged.ids
	sort.SliceStable(ids, func(a, b int) bool {
		return merged.entries[ids[a]].UpdatedAt > merged.entries[ids[b]].UpdatedAt
	})
	if len(ids) > maxSessions {
		ids = ids[:maxSessions]
	}
	newest := protocol.Object{}
	for _, id := range ids {
		newest = append(newest, protocol.Member{Key: id, Value: merged.entries[id]})
	}
	text, err := protocol.Marshal(newest)
	if err != nil {
		return
	}
	WriteAtomic(s.file, string(text), nil)
}

var _ json.Marshaler = StoredSession{}
