// Package tui is the idea board's terminal UI: one Model per SSH session.
package tui

import (
	"fmt"
	"strings"

	"github.com/charmbracelet/bubbles/cursor"
	"github.com/charmbracelet/bubbles/textinput"
	tea "github.com/charmbracelet/bubbletea"
	"github.com/charmbracelet/lipgloss"
	"github.com/charmbracelet/x/ansi"

	"ssh-idea-board/store"
)

const (
	minWidth  = 40
	selMarker = "▸"
)

type tab int

const (
	tabIdeas tab = iota
	tabWho
	tabHow
	numTabs
)

var tabNames = [numTabs]string{"Ideas", "Who's here", "How this works"}

// storeChangedMsg means shared state changed and the view should refresh.
type storeChangedMsg struct{}

type Model struct {
	st      *store.Store
	user    string // GitHub login
	updates <-chan struct{}
	s       styles

	width, height int
	err           string // last input error, shown under the idea input

	tab tab

	// Ideas tab. The selection is tracked by idea ID so it follows the idea
	// when live votes re-sort the list; selIdx is the fallback position if
	// that idea disappears. offset is the first visible row.
	selID, selIdx, offset int
	adding                bool
	ideaInput             textinput.Model
}

// New returns the UI for one session of GitHub user login. updates comes
// from store.Join; r is the session's renderer.
func New(st *store.Store, login string, updates <-chan struct{}, r *lipgloss.Renderer) Model {
	return Model{
		st: st, user: login, updates: updates, s: newStyles(r),
		width: 80, height: 24,
		ideaInput: newInput(r, "what could we serve over SSH?", store.MaxIdeaLen),
	}
}

func newInput(r *lipgloss.Renderer, placeholder string, limit int) textinput.Model {
	ti := textinput.New()
	ti.Placeholder = placeholder
	ti.CharLimit = limit
	ti.Prompt = "› "
	ti.PromptStyle = r.NewStyle().Foreground(accent)
	ti.PlaceholderStyle = r.NewStyle().Foreground(subtle)
	ti.Cursor.Style = r.NewStyle().Foreground(accent)
	// A blinking cursor would mean a redraw every half second for every client.
	ti.Cursor.SetMode(cursor.CursorStatic)
	return ti
}

func waitForUpdate(ch <-chan struct{}) tea.Cmd {
	return func() tea.Msg {
		if _, ok := <-ch; !ok {
			return nil
		}
		return storeChangedMsg{}
	}
}

func (m Model) Init() tea.Cmd { return waitForUpdate(m.updates) }

func (m Model) Update(msg tea.Msg) (tea.Model, tea.Cmd) {
	switch msg := msg.(type) {
	case tea.WindowSizeMsg:
		m.width, m.height = msg.Width, msg.Height
		m.ideaInput.Width = m.innerWidth() - lipgloss.Width(newIdeaLabel) - 4
		return m.syncSelection(), nil
	case storeChangedMsg:
		return m.syncSelection(), waitForUpdate(m.updates)
	case tea.KeyMsg:
		if msg.Type == tea.KeyCtrlC {
			return m, tea.Quit
		}
		// Over SSH, quickly typed keys can arrive as one multi-rune event
		// (e.g. "nIdea"). Handle them one key at a time so shortcuts work.
		if msg.Type == tea.KeyRunes && len(msg.Runes) > 1 && !msg.Paste {
			var cmds []tea.Cmd
			var next tea.Model = m
			for _, r := range msg.Runes {
				var cmd tea.Cmd
				next, cmd = next.Update(tea.KeyMsg{Type: tea.KeyRunes, Runes: []rune{r}, Alt: msg.Alt})
				cmds = append(cmds, cmd)
			}
			return next, tea.Batch(cmds...)
		}
		if m.adding {
			return m.updateAdding(msg)
		}
		return m.updateTabs(msg)
	}
	return m, nil
}

func (m Model) updateTabs(msg tea.KeyMsg) (Model, tea.Cmd) {
	switch msg.String() {
	case "q":
		return m, tea.Quit
	case "tab":
		m.tab = (m.tab + 1) % numTabs
	case "shift+tab":
		m.tab = (m.tab + numTabs - 1) % numTabs
	case "1", "2", "3":
		m.tab = tab(msg.String()[0] - '1')
	default:
		if m.tab == tabIdeas {
			return m.updateIdeas(msg)
		}
	}
	return m, nil
}

// innerWidth is the usable width inside the frame's border and padding.
func (m Model) innerWidth() int { return max(m.width, minWidth) - 4 }

func (m Model) View() string {
	body, footer := m.tabsView()
	w := m.innerWidth()
	content := lipgloss.JoinVertical(lipgloss.Left,
		m.s.title.Render("ssh-idea-board"),
		"",
		body,
		"",
		m.s.footer.Render(truncate(footer, w)),
	)
	return m.s.frame.Width(w + 2).Render(content)
}

func (m Model) tabsView() (body, footer string) {
	n := len(m.st.Online())
	people := fmt.Sprintf("%d people connected", n)
	if n == 1 {
		people = "1 person connected"
	}
	w := m.innerWidth()
	header := []string{
		truncate("Welcome, "+m.s.bold.Render("@"+m.user)+m.s.dim.Render("  via github.com/"+m.user+".keys"), w),
		m.s.online.Render("●") + " " + people,
		"",
		m.tabBar(),
		"",
	}

	var content string
	switch m.tab {
	case tabIdeas:
		content, footer = m.ideasView(), "n new · ↑↓ move · space vote · tab switch · q quit"
		if m.adding {
			footer = "enter add · esc cancel"
		}
	case tabWho:
		content, footer = m.whoView(), "tab switch · q quit"
	case tabHow:
		content, footer = m.howView(), "tab switch · q quit"
	}
	return strings.Join(header, "\n") + "\n" + content, footer
}

func (m Model) tabBar() string {
	parts := make([]string, numTabs)
	for i, name := range tabNames {
		if tab(i) == m.tab {
			parts[i] = m.s.activeTab.Render(name)
		} else {
			parts[i] = m.s.tab.Render(name)
		}
	}
	return lipgloss.JoinHorizontal(lipgloss.Top, parts...)
}

func (m Model) whoView() string {
	names := m.st.Online()
	rows := max(m.height-chromeLines, 1)
	shown := names
	if len(names) > rows {
		shown = names[:max(rows-1, 0)] // leave a row for the "and N more" line
	}
	var lines []string
	for _, name := range shown {
		lines = append(lines, m.s.online.Render("●")+" "+truncate(name, m.innerWidth()-2))
	}
	if more := len(names) - len(shown); more > 0 {
		lines = append(lines, m.s.dim.Render(fmt.Sprintf("…and %d more", more)))
	}
	return strings.Join(lines, "\n")
}

var howLines = []string{
	"• SSH is just the transport: an encrypted pipe between your terminal and this server.",
	"• You sign in as your GitHub user: the server checks your key against github.com/<you>.keys and your org membership. No passwords.",
	"• Instead of a shell, the server runs this app, one copy per connection.",
	"• Your terminal only draws the text and colours the server sends back.",
	"• Built in Go with Charm's Wish (SSH server) and Bubble Tea (TUI).",
}

func (m Model) howView() string {
	style := m.s.dim.Width(m.innerWidth())
	var lines []string
	for _, l := range howLines {
		lines = append(lines, style.Render(l))
	}
	return strings.Join(lines, "\n")
}

// truncate shortens s (which may contain ANSI styling) to at most w cells,
// ending in "…" when cut.
func truncate(s string, w int) string {
	return ansi.Truncate(s, w, "…")
}
