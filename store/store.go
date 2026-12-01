// Package store holds the idea board's shared state: display names keyed by
// SSH key fingerprint, ideas, and votes. It persists to a JSON file and is
// safe for concurrent use by many SSH sessions.
package store

import (
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"sort"
	"strings"
	"sync"
	"time"
	"unicode/utf8"
)

const (
	MaxNameLen = 39 // GitHub's login limit
	MaxIdeaLen = 120
)

var (
	ErrEmpty      = errors.New("can't be empty")
	ErrTooLong    = errors.New("too long")
	ErrNoSuchIdea = errors.New("no such idea")
)

// IdeaView is an idea as seen by one user.
type IdeaView struct {
	ID         int
	Text       string
	AuthorName string
	Votes      int
	Voted      bool // whether the viewer has voted for it
}

type idea struct {
	ID      int             `json:"id"`
	Text    string          `json:"text"`
	Author  string          `json:"author"` // fingerprint
	Voters  map[string]bool `json:"voters"`
	Created time.Time       `json:"created"`
}

type data struct {
	Names  map[string]string `json:"names"`
	Ideas  []*idea           `json:"ideas"`
	NextID int               `json:"next_id"`
}

type Store struct {
	mu   sync.Mutex
	path string
	d    data

	sessions map[int]session // connected SSH sessions, keyed by a counter
	nextSess int
}

type session struct {
	fp string
	ch chan struct{}
}

// Open loads the store from path. A missing file yields an empty store; an
// unreadable or corrupt file is an error, so existing ideas are never
// silently replaced.
func Open(path string) (*Store, error) {
	s := &Store{
		path:     path,
		d:        data{Names: map[string]string{}, NextID: 1},
		sessions: map[int]session{},
	}
	raw, err := os.ReadFile(path)
	if errors.Is(err, os.ErrNotExist) {
		return s, nil
	}
	if err != nil {
		return nil, err
	}
	if err := json.Unmarshal(raw, &s.d); err != nil {
		return nil, fmt.Errorf("%s is not valid JSON (move it aside to start fresh): %w", path, err)
	}
	if s.d.Names == nil {
		s.d.Names = map[string]string{}
	}
	for _, i := range s.d.Ideas {
		if i.Voters == nil {
			i.Voters = map[string]bool{}
		}
		if i.ID >= s.d.NextID {
			s.d.NextID = i.ID + 1
		}
	}
	return s, nil
}

func clean(s string, max int) (string, error) {
	s = strings.TrimSpace(s)
	if s == "" {
		return "", ErrEmpty
	}
	if utf8.RuneCountInString(s) > max {
		return "", fmt.Errorf("%w (max %d characters)", ErrTooLong, max)
	}
	return s, nil
}

func (s *Store) Name(fp string) (string, bool) {
	s.mu.Lock()
	defer s.mu.Unlock()
	n, ok := s.d.Names[fp]
	return n, ok
}

func (s *Store) SetName(fp, name string) error {
	name, err := clean(name, MaxNameLen)
	if err != nil {
		return err
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	s.d.Names[fp] = name
	return s.changed()
}

// AddIdea adds an idea by fp and returns its ID.
func (s *Store) AddIdea(fp, text string) (int, error) {
	text, err := clean(text, MaxIdeaLen)
	if err != nil {
		return 0, err
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	id := s.d.NextID
	s.d.NextID++
	s.d.Ideas = append(s.d.Ideas, &idea{
		ID: id, Text: text, Author: fp, Voters: map[string]bool{}, Created: time.Now(),
	})
	return id, s.changed()
}

// ToggleVote adds fp's vote to idea id, or removes it if already present.
func (s *Store) ToggleVote(fp string, id int) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	for _, i := range s.d.Ideas {
		if i.ID == id {
			if i.Voters[fp] {
				delete(i.Voters, fp)
			} else {
				i.Voters[fp] = true
			}
			return s.changed()
		}
	}
	return ErrNoSuchIdea
}

// Ideas returns all ideas sorted by votes (most first), then oldest first.
func (s *Store) Ideas(viewerFP string) []IdeaView {
	s.mu.Lock()
	defer s.mu.Unlock()
	out := make([]IdeaView, 0, len(s.d.Ideas))
	for _, i := range s.d.Ideas {
		out = append(out, IdeaView{
			ID: i.ID, Text: i.Text, AuthorName: s.d.Names[i.Author],
			Votes: len(i.Voters), Voted: i.Voters[viewerFP],
		})
	}
	// Ideas are stored in creation order, so a stable sort keeps oldest first on ties.
	sort.SliceStable(out, func(a, b int) bool { return out[a].Votes > out[b].Votes })
	return out
}

// changed persists the store and notifies every session. Callers hold s.mu.
// Sessions are notified even if saving fails, since in-memory state changed.
func (s *Store) changed() error {
	err := s.save()
	s.notify()
	return err
}

// notify wakes every session without blocking: each channel holds at most one
// pending notification, which is all a session needs to know to re-render.
func (s *Store) notify() {
	for _, sess := range s.sessions {
		select {
		case sess.ch <- struct{}{}:
		default:
		}
	}
}

// Join registers a connected session for user fp. The returned channel
// receives a value whenever anything changes (including people joining or
// leaving). Call leave when the session ends; calling it again is a no-op.
// The channel is never closed.
func (s *Store) Join(fp string) (updates <-chan struct{}, leave func()) {
	ch := make(chan struct{}, 1)
	s.mu.Lock()
	id := s.nextSess
	s.nextSess++
	s.sessions[id] = session{fp: fp, ch: ch}
	s.notify()
	s.mu.Unlock()

	var once sync.Once
	return ch, func() {
		once.Do(func() {
			s.mu.Lock()
			delete(s.sessions, id)
			s.notify()
			s.mu.Unlock()
		})
	}
}

// Online returns the display names of distinct connected users, sorted.
// Users who haven't picked a name yet appear as "(new)".
func (s *Store) Online() []string {
	s.mu.Lock()
	defer s.mu.Unlock()
	seen := map[string]bool{}
	var out []string
	for _, sess := range s.sessions {
		if seen[sess.fp] {
			continue
		}
		seen[sess.fp] = true
		name, ok := s.d.Names[sess.fp]
		if !ok {
			name = "(new)"
		}
		out = append(out, name)
	}
	sort.Strings(out)
	return out
}

// save writes atomically: temp file in the same directory, then rename.
func (s *Store) save() error {
	raw, err := json.MarshalIndent(s.d, "", "  ")
	if err != nil {
		return err
	}
	dir := filepath.Dir(s.path)
	f, err := os.CreateTemp(dir, ".data-*.json")
	if err != nil {
		return err
	}
	defer os.Remove(f.Name()) // no-op after a successful rename
	if _, err := f.Write(raw); err != nil {
		f.Close()
		return err
	}
	if err := f.Close(); err != nil {
		return err
	}
	return os.Rename(f.Name(), s.path)
}
