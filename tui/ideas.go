package tui

import (
	"fmt"
	"strings"

	tea "github.com/charmbracelet/bubbletea"
	"github.com/charmbracelet/lipgloss"

	"ssh-idea-board/store"
)

const newIdeaLabel = "New idea "

// chromeLines is every line the view draws around the ideas list: frame
// border (2), title + blank (2), header block (5), blank + footer (2).
const chromeLines = 11

func (m Model) updateIdeas(msg tea.KeyMsg) (Model, tea.Cmd) {
	ideas := m.st.Ideas(m.user)
	switch msg.String() {
	case "n":
		m.adding, m.err = true, ""
		m.ideaInput.Reset()
		m.ideaInput.Focus()
		return m, nil
	case "up", "k":
		m.selIdx--
		m.selID = -1 // move by index, not by ID
	case "down", "j":
		m.selIdx++
		m.selID = -1
	case " ":
		if i := m.selectedIndex(ideas); i >= 0 {
			m.st.ToggleVote(m.user, ideas[i].ID)
		}
	}
	return m.syncSelection(), nil
}

func (m Model) updateAdding(msg tea.KeyMsg) (Model, tea.Cmd) {
	switch msg.Type {
	case tea.KeyEsc:
		m.adding, m.err = false, ""
		m.ideaInput.Blur()
		return m.syncSelection(), nil
	case tea.KeyEnter:
		id, err := m.st.AddIdea(m.user, m.ideaInput.Value())
		if err != nil {
			m.err = err.Error()
			return m, nil
		}
		m.adding, m.err = false, ""
		m.ideaInput.Blur()
		m.selID = id
		return m.syncSelection(), nil
	}
	var cmd tea.Cmd
	m.ideaInput, cmd = m.ideaInput.Update(msg)
	return m, cmd
}

// selectedIndex finds the selected idea in ideas: by ID if it is still
// there, else the clamped fallback index. -1 means the list is empty.
func (m Model) selectedIndex(ideas []store.IdeaView) int {
	if len(ideas) == 0 {
		return -1
	}
	for i, idea := range ideas {
		if idea.ID == m.selID {
			return i
		}
	}
	return min(max(m.selIdx, 0), len(ideas)-1)
}

// syncSelection re-resolves the selection against current ideas and
// scrolls so it stays visible.
func (m Model) syncSelection() Model {
	ideas := m.st.Ideas(m.user)
	i := m.selectedIndex(ideas)
	if i < 0 {
		m.selID, m.selIdx, m.offset = -1, 0, 0
		return m
	}
	m.selIdx, m.selID = i, ideas[i].ID
	rows := m.listRows()
	if i < m.offset {
		m.offset = i
	}
	if i >= m.offset+rows {
		m.offset = i - rows + 1
	}
	m.offset = min(m.offset, max(len(ideas)-rows, 0))
	return m
}

// listRows is how many idea rows fit on screen.
func (m Model) listRows() int {
	used := chromeLines
	if m.adding {
		used += 2 // input line + blank
		if m.err != "" {
			used++
		}
	}
	return max(m.height-used, 1)
}

func (m Model) ideasView() string {
	w := m.innerWidth()
	var lines []string
	if m.adding {
		lines = append(lines, m.s.bold.Render(newIdeaLabel)+m.ideaInput.View())
		if m.err != "" {
			lines = append(lines, m.s.err.Render(truncate(m.err, w)))
		}
		lines = append(lines, "")
	}

	ideas := m.st.Ideas(m.user)
	if len(ideas) == 0 {
		return strings.Join(append(lines, m.s.dim.Render(truncate("No ideas yet — press n to add the first one", w))), "\n")
	}
	sel := m.selectedIndex(ideas)
	end := min(m.offset+m.listRows(), len(ideas))
	for i := m.offset; i < end; i++ {
		lines = append(lines, m.ideaRow(ideas[i], i == sel, w))
	}
	return strings.Join(lines, "\n")
}

// ideaRow renders "▸ ▲ 3  text  — author", fitted to w cells.
func (m Model) ideaRow(idea store.IdeaView, selected bool, w int) string {
	marker := "  "
	if selected {
		marker = m.s.selected.Render(selMarker) + " "
	}
	votes := fmt.Sprintf("▲ %-3d", idea.Votes)
	if idea.Voted {
		votes = m.s.voted.Render(votes)
	} else {
		votes = m.s.dim.Render(votes)
	}
	textW := w - 2 - 5 - 1 // marker, votes, gap
	author := ""
	if idea.AuthorName != "" {
		author = "  — " + idea.AuthorName
	}
	text := idea.Text
	if lipgloss.Width(text)+lipgloss.Width(author) > textW {
		author = "" // drop the author before cutting the idea itself
	}
	text = truncate(text, textW-lipgloss.Width(author))
	if selected {
		text = m.s.selected.Render(text)
	}
	return marker + votes + " " + text + m.s.dim.Render(author)
}
