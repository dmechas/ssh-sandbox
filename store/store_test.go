package store

import (
	"encoding/json"
	"errors"
	"os"
	"path/filepath"
	"reflect"
	"strings"
	"testing"
)

func newStore(t *testing.T) (*Store, string) {
	t.Helper()
	path := filepath.Join(t.TempDir(), "data.json")
	s, err := Open(path)
	if err != nil {
		t.Fatalf("Open: %v", err)
	}
	return s, path
}

func TestSetNameValidation(t *testing.T) {
	s, _ := newStore(t)
	if err := s.SetName("fp1", "  "); !errors.Is(err, ErrEmpty) {
		t.Fatalf("blank name: got %v, want ErrEmpty", err)
	}
	if err := s.SetName("fp1", strings.Repeat("a", MaxNameLen+1)); !errors.Is(err, ErrTooLong) {
		t.Fatalf("long name: got %v, want ErrTooLong", err)
	}
	if err := s.SetName("fp1", " Ana "); err != nil {
		t.Fatalf("SetName: %v", err)
	}
	if name, ok := s.Name("fp1"); !ok || name != "Ana" {
		t.Fatalf("Name = %q, %v; want Ana, true", name, ok)
	}
}

func TestAddIdeaValidation(t *testing.T) {
	s, _ := newStore(t)
	if _, err := s.AddIdea("fp1", "   "); !errors.Is(err, ErrEmpty) {
		t.Fatalf("blank idea: got %v, want ErrEmpty", err)
	}
	if _, err := s.AddIdea("fp1", strings.Repeat("x", 121)); !errors.Is(err, ErrTooLong) {
		t.Fatalf("long idea: got %v, want ErrTooLong", err)
	}
	if _, err := s.AddIdea("fp1", strings.Repeat("x", 120)); err != nil {
		t.Fatalf("120-char idea: %v", err)
	}
}

func TestVoteToggleAndSort(t *testing.T) {
	s, _ := newStore(t)
	s.SetName("ana", "Ana")
	s.SetName("bob", "Bob")
	if _, err := s.AddIdea("ana", "A"); err != nil {
		t.Fatal(err)
	}
	b, err := s.AddIdea("bob", "B")
	if err != nil {
		t.Fatal(err)
	}
	if err := s.ToggleVote("bob", b); err != nil {
		t.Fatal(err)
	}
	anaView := s.Ideas("ana")
	if anaView[0].Text != "B" || anaView[0].Votes != 1 || anaView[0].Voted {
		t.Fatalf("ana view after vote: %+v", anaView)
	}
	if anaView[0].AuthorName != "Bob" {
		t.Fatalf("AuthorName = %q, want Bob", anaView[0].AuthorName)
	}
	if !s.Ideas("bob")[0].Voted {
		t.Fatalf("bob should see own vote")
	}
	if err := s.ToggleVote("bob", b); err != nil {
		t.Fatal(err)
	}
	v := s.Ideas("ana")
	if v[0].Text != "A" || v[1].Text != "B" || v[1].Votes != 0 {
		t.Fatalf("after unvote want A,B with 0 votes: %+v", v)
	}
	if err := s.ToggleVote("bob", 999); !errors.Is(err, ErrNoSuchIdea) {
		t.Fatalf("unknown idea: got %v, want ErrNoSuchIdea", err)
	}
}

func TestPersistenceRoundTrip(t *testing.T) {
	s, path := newStore(t)
	s.SetName("ana", "Ana")
	id, _ := s.AddIdea("ana", "Lunch bot")
	s.ToggleVote("ana", id)

	s2, err := Open(path)
	if err != nil {
		t.Fatalf("reopen: %v", err)
	}
	if !reflect.DeepEqual(s.Ideas("ana"), s2.Ideas("ana")) {
		t.Fatalf("ideas differ: %+v vs %+v", s.Ideas("ana"), s2.Ideas("ana"))
	}
	if name, _ := s2.Name("ana"); name != "Ana" {
		t.Fatalf("name after reopen = %q", name)
	}
	// New ideas after reopen must not reuse IDs.
	id2, _ := s2.AddIdea("ana", "Another")
	if id2 == id {
		t.Fatalf("reused idea ID %d", id)
	}
}

func TestOpenMissingFile(t *testing.T) {
	s, err := Open(filepath.Join(t.TempDir(), "nope.json"))
	if err != nil {
		t.Fatalf("Open missing: %v", err)
	}
	if len(s.Ideas("x")) != 0 {
		t.Fatalf("want empty store")
	}
}

func TestOpenCorruptFile(t *testing.T) {
	path := filepath.Join(t.TempDir(), "data.json")
	os.WriteFile(path, []byte("{not json"), 0o644)
	if _, err := Open(path); err == nil {
		t.Fatalf("want error for corrupt file")
	}
	got, _ := os.ReadFile(path)
	if string(got) != "{not json" {
		t.Fatalf("corrupt file was modified: %q", got)
	}
}

func TestSaveIsAtomic(t *testing.T) {
	s, path := newStore(t)
	s.AddIdea("ana", "Idea")
	entries, _ := os.ReadDir(filepath.Dir(path))
	if len(entries) != 1 || entries[0].Name() != "data.json" {
		var names []string
		for _, e := range entries {
			names = append(names, e.Name())
		}
		t.Fatalf("want only data.json, got %v", names)
	}
	raw, _ := os.ReadFile(path)
	if !json.Valid(raw) {
		t.Fatalf("data file not valid JSON: %q", raw)
	}
}
