package tui

import (
	"os"
	"os/exec"
	"runtime"
	"strings"
	"unicode/utf8"

	tea "charm.land/bubbletea/v2"
	"github.com/charmbracelet/x/ansi"
)

// selection is text being selected by dragging. goh captures the mouse for
// the wheel, which takes selecting away from the terminal, so goh does it.
// shortcut: one screen at a time, and wrapped lines copy as separate lines;
// /copy takes a whole message as written.
type selection struct {
	rows        []string // the screen as it was when the button went down
	left, right int      // columns that can be selected
	x0, y0      int
	x1, y1      int
}

type copiedMsg struct{ characters int }

// update follows a drag over screen. handled is false for messages the
// screen should get as usual; copied counts the characters just copied.
func (s *selection) update(msg tea.Msg, screen tea.Model) (copied int, cmd tea.Cmd, handled bool) {
	switch v := msg.(type) {
	case tea.MouseClickMsg:
		*s = selection{}
		if v.Button != tea.MouseLeft {
			return 0, nil, false
		}
		s.rows = strings.Split(screen.View().Content, "\n")
		for _, row := range s.rows {
			s.right = max(s.right, ansi.StringWidth(row))
		}
		if m, ok := screen.(*model); ok && !m.overlayOpen() {
			if v.X < m.textRight {
				s.left, s.right = m.textLeft, m.textRight
			} else {
				s.left = m.textRight + 1 // the sidebar
			}
		}
		s.x0, s.y0, s.x1, s.y1 = v.X, v.Y, v.X, v.Y
		return 0, nil, true
	case tea.MouseMotionMsg:
		if s.rows == nil {
			return 0, nil, false
		}
		s.x1, s.y1 = v.X, v.Y
		return 0, nil, true
	case tea.MouseReleaseMsg:
		if s.rows == nil {
			return 0, nil, false
		}
		s.x1, s.y1 = v.X, v.Y
		text := s.text()
		*s = selection{}
		if strings.TrimSpace(text) == "" {
			return 0, nil, true
		}
		return utf8.RuneCountInString(text), setClipboard(text), true
	case tea.KeyPressMsg, tea.PasteMsg, tea.WindowSizeMsg:
		*s = selection{}
	}
	return 0, nil, false
}

// span returns the selected columns of row y; from == to when there are none.
func (s *selection) span(y int) (from, to int) {
	x0, y0, x1, y1 := s.x0, s.y0, s.x1, s.y1
	if x0 == x1 && y0 == y1 {
		return 0, 0
	}
	if y1 < y0 || y1 == y0 && x1 < x0 {
		x0, y0, x1, y1 = x1, y1, x0, y0
	}
	if y < y0 || y > y1 {
		return 0, 0
	}
	from, to = s.left, s.right
	if y == y0 {
		from = max(from, x0)
	}
	if y == y1 {
		to = min(to, x1+1) // the cell under the pointer is included
	}
	return from, max(from, to)
}

func (s *selection) text() string {
	var lines []string
	for y, row := range s.rows {
		if from, to := s.span(y); to > from {
			lines = append(lines, strings.TrimRight(ansi.Strip(ansi.Cut(row, from, to)), " "))
		}
	}
	return strings.Join(lines, "\n")
}

// draw shows the frozen screen with the selection reversed, so what is
// highlighted is what gets copied even while a reply streams in.
func (s *selection) draw(view tea.View) tea.View {
	if s.rows == nil || s.x0 == s.x1 && s.y0 == s.y1 {
		return view
	}
	rows := make([]string, len(s.rows))
	for y, row := range s.rows {
		rows[y] = row
		if from, to := s.span(y); to > from {
			rows[y] = ansi.Cut(row, 0, from) + "\x1b[0;7m" + ansi.Strip(ansi.Cut(row, from, to)) + "\x1b[0m" + ansi.Cut(row, to, ansi.StringWidth(row))
		}
	}
	view.Content = strings.Join(rows, "\n")
	return view
}

// setClipboard copies through the terminal (OSC 52), which also works over
// SSH, and on a local Mac through pbcopy, because Terminal.app ignores OSC 52.
var setClipboard = func(text string) tea.Cmd {
	set := tea.SetClipboard(text)
	if runtime.GOOS != "darwin" || os.Getenv("SSH_CONNECTION") != "" {
		return set
	}
	return tea.Batch(set, func() tea.Msg { pbcopy(text, "/usr/bin/pbcopy"); return nil })
}

func pbcopy(text, path string) {
	cmd := exec.Command(path)
	cmd.Env = append(os.Environ(), "LC_CTYPE=UTF-8") // without it other scripts are garbled
	cmd.Stdin = strings.NewReader(text)
	_ = cmd.Run() // the terminal was asked as well
}
