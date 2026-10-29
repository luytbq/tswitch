package tui

import (
	"github.com/charmbracelet/bubbles/cursor"
	"github.com/charmbracelet/bubbles/textinput"
	"github.com/charmbracelet/lipgloss"
)

// newTextInput returns a focused single-line editor holding value, with the
// cursor at its end. The cursor does not blink: a blinking one needs a timer
// running for as long as the input is open, only to repaint the cursor.
func newTextInput(value string, width int, textStyle lipgloss.Style) textinput.Model {
	ti := textinput.New()
	ti.Prompt = ""
	ti.Width = width
	ti.TextStyle = textStyle
	ti.Cursor.Style = lipgloss.NewStyle().Foreground(lipgloss.Color("33"))
	ti.Cursor.SetMode(cursor.CursorStatic)
	ti.SetValue(value)
	ti.CursorEnd()
	ti.Focus()
	return ti
}
