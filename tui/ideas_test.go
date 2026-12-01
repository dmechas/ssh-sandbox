package tui

import (
	"fmt"
	"strings"
	"testing"

	tea "github.com/charmbracelet/bubbletea"
	"github.com/charmbracelet/lipgloss"

	"ssh-idea-board/store"
)

func namedModel(t *testing.T, w, h int) (Model, *store.Store) {
	t.Helper()
	st := newTestStore(t)
	st.SetName(anaFP, "Ana")
	return newTestModel(t, st, anaFP, w, h), st
}

// selectedLine returns the list row marked as selected.
func selectedLine(t *testing.T, view string) string {
	t.Helper()
	for _, l := range strings.Split(view, "\n") {
		if strings.Contains(l, selMarker) {
			return l
		}
	}
	t.Fatalf("no selected row in view:\n%s", view)
	return ""
}

func TestEmptyBoardHint(t *testing.T) {
	m, _ := namedModel(t, 80, 24)
	assertContains(t, m.View(), "No ideas yet — press n to add the first one")
	m, _ = runes(m, " ") // voting on an empty board must not panic
	m, _ = runes(m, "j")
}

func TestAddIdeaFlow(t *testing.T) {
	m, st := namedModel(t, 80, 24)
	m, _ = runes(m, "n")
	assertContains(t, m.View(), "New idea")
	m = typeText(m, "Deploy approvals")
	m, _ = key(m, tea.KeyEnter)
	ideas := st.Ideas(anaFP)
	if len(ideas) != 1 || ideas[0].Text != "Deploy approvals" {
		t.Fatalf("store ideas = %+v", ideas)
	}
	v := m.View()
	if strings.Contains(v, "New idea") {
		t.Fatalf("input should close after adding:\n%s", v)
	}
	assertContains(t, selectedLine(t, v), "Deploy approvals")
}

func TestTypingQInIdeaDoesNotQuit(t *testing.T) {
	m, _ := namedModel(t, 80, 24)
	m, _ = runes(m, "n")
	_, cmd := runes(m, "q")
	if isQuit(cmd) {
		t.Fatal("q while typing an idea should type, not quit")
	}
}

func TestEmptyIdeaRejected(t *testing.T) {
	m, st := namedModel(t, 80, 24)
	m, _ = runes(m, "n")
	m, _ = key(m, tea.KeyEnter)
	v := m.View()
	assertContains(t, v, "New idea")
	assertContains(t, v, "can't be empty")
	m, _ = key(m, tea.KeyEsc)
	if strings.Contains(m.View(), "New idea") {
		t.Fatal("esc should close the input")
	}
	if len(st.Ideas(anaFP)) != 0 {
		t.Fatal("no idea should be stored")
	}
}

func TestVoteWithSpace(t *testing.T) {
	m, st := namedModel(t, 80, 24)
	st.AddIdea("bob", "Alpha")
	b, _ := st.AddIdea("bob", "Bravo")
	m, _ = update(m, storeChangedMsg{})
	m, _ = runes(m, "j")
	m, _ = runes(m, " ")
	ideas := st.Ideas(anaFP)
	if ideas[0].ID != b || ideas[0].Votes != 1 || !ideas[0].Voted {
		t.Fatalf("Bravo should be first with my vote: %+v", ideas)
	}
	assertContains(t, selectedLine(t, m.View()), "Bravo")
	m, _ = runes(m, " ") // toggles the same idea back
	if st.Ideas(anaFP)[1].Votes != 0 {
		t.Fatalf("second space should remove the vote: %+v", st.Ideas(anaFP))
	}
}

func TestSelectionFollowsLiveResort(t *testing.T) {
	m, st := namedModel(t, 80, 24)
	st.AddIdea("bob", "Xray")
	y, _ := st.AddIdea("bob", "Yankee")
	m, _ = update(m, storeChangedMsg{})
	assertContains(t, selectedLine(t, m.View()), "Xray")
	st.ToggleVote("bob", y) // someone else pushes Yankee above Xray
	m, _ = update(m, storeChangedMsg{})
	assertContains(t, selectedLine(t, m.View()), "Xray")
}

func TestScrollKeepsSelectionVisible(t *testing.T) {
	m, st := namedModel(t, 80, 15)
	for i := 1; i <= 30; i++ {
		st.AddIdea("bob", fmt.Sprintf("idea %02d", i))
	}
	m, _ = update(m, storeChangedMsg{})
	for i := 0; i < 25; i++ {
		m, _ = runes(m, "j")
	}
	v := m.View()
	assertContains(t, selectedLine(t, v), "idea 26")
	if strings.Contains(v, "idea 01") {
		t.Fatalf("list should have scrolled past idea 01:\n%s", v)
	}
	if h := lipgloss.Height(v); h > 15 {
		t.Fatalf("view is %d lines, taller than the 15-line terminal:\n%s", h, v)
	}
	for i := 0; i < 25; i++ {
		m, _ = runes(m, "k")
	}
	assertContains(t, selectedLine(t, m.View()), "idea 01")
}

func TestNarrowTerminalTruncates(t *testing.T) {
	m, st := namedModel(t, 40, 24)
	st.AddIdea("bob", strings.Repeat("long idea text ", 8)[:120])
	m, _ = update(m, storeChangedMsg{})
	v := m.View()
	for _, l := range strings.Split(v, "\n") {
		if w := lipgloss.Width(l); w > 40 {
			t.Fatalf("line is %d wide, want <= 40: %q", w, l)
		}
	}
	row := selectedLine(t, v)
	if !strings.Contains(row, "long idea") || !strings.Contains(row, "…") {
		t.Fatalf("idea row should be truncated with …: %q", row)
	}
}

// Over SSH, keystrokes typed quickly can arrive as one multi-rune key event.
func TestBurstOfKeysIsHandledPerKey(t *testing.T) {
	m, st := namedModel(t, 80, 24)
	m, _ = runes(m, "nDemo idea")
	m, _ = key(m, tea.KeyEnter)
	ideas := st.Ideas(anaFP)
	if len(ideas) != 1 || ideas[0].Text != "Demo idea" {
		t.Fatalf("ideas = %+v, want one 'Demo idea'", ideas)
	}
	st.AddIdea("bob", "Second")
	m, _ = update(m, storeChangedMsg{})
	m, _ = runes(m, "j ")
	if st.Ideas(anaFP)[0].Text != "Second" || st.Ideas(anaFP)[0].Votes != 1 {
		t.Fatalf("burst 'j ' should move then vote: %+v", st.Ideas(anaFP))
	}
}
