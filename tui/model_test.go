package tui

import (
	"fmt"
	"io"
	"path/filepath"
	"strings"
	"testing"
	"time"

	tea "github.com/charmbracelet/bubbletea"
	"github.com/charmbracelet/lipgloss"

	"ssh-idea-board/store"
)

const anaFP = "ana" // a GitHub login

func newTestStore(t *testing.T) *store.Store {
	t.Helper()
	st, err := store.Open(filepath.Join(t.TempDir(), "data.json"))
	if err != nil {
		t.Fatal(err)
	}
	return st
}

// newTestModel joins fp to st and returns a sized model for it.
func newTestModel(t *testing.T, st *store.Store, fp string, w, h int) Model {
	t.Helper()
	updates, leave := st.Join(fp)
	t.Cleanup(leave)
	m := New(st, fp, updates, lipgloss.NewRenderer(io.Discard))
	m, _ = update(m, tea.WindowSizeMsg{Width: w, Height: h})
	return m
}

func update(m Model, msg tea.Msg) (Model, tea.Cmd) {
	next, cmd := m.Update(msg)
	return next.(Model), cmd
}

func typeText(m Model, s string) Model {
	m, _ = update(m, tea.KeyMsg{Type: tea.KeyRunes, Runes: []rune(s)})
	return m
}

func key(m Model, k tea.KeyType) (Model, tea.Cmd) {
	return update(m, tea.KeyMsg{Type: k})
}

func runes(m Model, s string) (Model, tea.Cmd) {
	return update(m, tea.KeyMsg{Type: tea.KeyRunes, Runes: []rune(s)})
}

// runCmd runs cmd with a timeout and returns its message (nil if none/timeout).
func runCmd(cmd tea.Cmd, timeout time.Duration) tea.Msg {
	if cmd == nil {
		return nil
	}
	ch := make(chan tea.Msg, 1)
	go func() { ch <- cmd() }()
	select {
	case msg := <-ch:
		return msg
	case <-time.After(timeout):
		return nil
	}
}

func isQuit(cmd tea.Cmd) bool {
	_, ok := runCmd(cmd, 100*time.Millisecond).(tea.QuitMsg)
	return ok
}

func assertContains(t *testing.T, view, want string) {
	t.Helper()
	if !strings.Contains(view, want) {
		t.Fatalf("view does not contain %q:\n%s", want, view)
	}
}

func TestHeaderShowsGitHubLogin(t *testing.T) {
	st := newTestStore(t)
	st.SetName(anaFP, "Ana")
	m := newTestModel(t, st, anaFP, 80, 24)
	v := m.View()
	assertContains(t, v, "Welcome, @ana")
	assertContains(t, v, "github.com/ana.keys")
	assertContains(t, v, "1 person connected")
	if strings.Contains(v, "What should we call you?") {
		t.Fatalf("no name prompt expected:\n%s", v)
	}
}

func TestTabSwitching(t *testing.T) {
	st := newTestStore(t)
	st.SetName(anaFP, "Ana")
	st.SetName("bob", "Bobby")
	_, leaveBob := st.Join("bob")
	defer leaveBob()
	m := newTestModel(t, st, anaFP, 80, 24)
	assertContains(t, m.View(), "2 people connected")

	m, _ = runes(m, "2")
	assertContains(t, m.View(), "Bobby")
	m, _ = runes(m, "3")
	assertContains(t, m.View(), "Wish")
	m, _ = key(m, tea.KeyTab)
	if strings.Contains(m.View(), "Wish") {
		t.Fatalf("tab from How this works should wrap to Ideas:\n%s", m.View())
	}
	m, _ = key(m, tea.KeyShiftTab)
	assertContains(t, m.View(), "Wish")
}

func TestQQuitsButNotWhileTyping(t *testing.T) {
	m := newTestModel(t, newTestStore(t), anaFP, 80, 24)
	m, _ = runes(m, "n")
	m, cmd := runes(m, "q")
	if isQuit(cmd) {
		t.Fatal("q in the idea input should type, not quit")
	}
	m, _ = key(m, tea.KeyEsc)
	_, cmd = runes(m, "q")
	if !isQuit(cmd) {
		t.Fatal("q on tabs should quit")
	}
}

func TestCtrlCQuitsWhileTyping(t *testing.T) {
	m := newTestModel(t, newTestStore(t), anaFP, 80, 24)
	m, _ = runes(m, "n")
	_, cmd := key(m, tea.KeyCtrlC)
	if !isQuit(cmd) {
		t.Fatal("ctrl+c should quit")
	}
}

func TestStoreChangeRearmsWait(t *testing.T) {
	st := newTestStore(t)
	st.SetName(anaFP, "Ana")
	m := newTestModel(t, st, anaFP, 80, 24)
	// The first notification is our own join.
	msg := runCmd(m.Init(), time.Second)
	if msg == nil {
		t.Fatal("Init should wait for store updates")
	}
	m, cmd := update(m, msg)
	_, leaveBob := st.Join("bob")
	defer leaveBob()
	msg = runCmd(cmd, time.Second)
	if msg == nil {
		t.Fatal("after a store update the model should wait for the next one")
	}
	m, _ = update(m, msg)
	assertContains(t, m.View(), "2 people connected")
}

func TestWhoListFitsScreen(t *testing.T) {
	st := newTestStore(t)
	st.SetName(anaFP, "Ana")
	for i := 0; i < 20; i++ {
		fp := fmt.Sprintf("fp%02d", i)
		st.SetName(fp, fmt.Sprintf("Person %02d", i))
		_, leave := st.Join(fp)
		t.Cleanup(leave)
	}
	m := newTestModel(t, st, anaFP, 80, 24)
	m, _ = runes(m, "2")
	v := m.View()
	if h := lipgloss.Height(v); h > 24 {
		t.Fatalf("view is %d lines, taller than the 24-line terminal:\n%s", h, v)
	}
	assertContains(t, v, "ssh-idea-board")
	assertContains(t, v, "21 people connected")
	assertContains(t, v, "…and ")
}
