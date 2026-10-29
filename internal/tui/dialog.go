package tui

import (
	"github.com/charmbracelet/bubbles/textinput"
	"github.com/charmbracelet/lipgloss"
)

// DialogKind distinguishes confirmation from input dialogs.
type DialogKind int

const (
	DialogConfirm DialogKind = iota
	DialogInput
)

// dialogWidth includes the padding but not the border.
const dialogWidth = 44

// dialogInputWidth is what remains for the typed text once the padding, the
// "> " prompt and the cell the cursor takes past the last character are gone.
const dialogInputWidth = dialogWidth - 4 - 2 - 1

// Dialog represents a modal overlay (confirm or text-input).
type Dialog struct {
	Kind        DialogKind
	Title       string
	Message     string
	Input       textinput.Model
	Options     []string
	SelectedIdx int
	styles      Styles
}

// NewConfirmDialog creates a yes/no confirmation dialog.
func NewConfirmDialog(title, message string, styles Styles) *Dialog {
	return &Dialog{
		Kind:        DialogConfirm,
		Title:       title,
		Message:     message,
		Options:     []string{"Yes", "No"},
		SelectedIdx: 1, // default to "No"
		styles:      styles,
	}
}

// NewInputDialog creates a text-input dialog.
func NewInputDialog(title, message, defaultValue string, styles Styles) *Dialog {
	return &Dialog{
		Kind:    DialogInput,
		Title:   title,
		Message: message,
		Input:   newTextInput(defaultValue, dialogInputWidth, lipgloss.NewStyle()),
		styles:  styles,
	}
}

// Value returns the text typed into an input dialog.
func (d *Dialog) Value() string {
	return d.Input.Value()
}

// Render returns the dialog overlay string.
func (d *Dialog) Render(_, _ int) string {
	title := lipgloss.NewStyle().Bold(true).Foreground(lipgloss.Color("33")).Render(d.Title)

	var body string
	switch d.Kind {
	case DialogConfirm:
		var opts string
		for i, opt := range d.Options {
			s := lipgloss.NewStyle().Foreground(lipgloss.Color("240"))
			if i == d.SelectedIdx {
				s = lipgloss.NewStyle().Foreground(lipgloss.Color("33")).Bold(true).Underline(true)
			}
			opts += "  " + s.Render(opt)
		}
		hint := lipgloss.NewStyle().Foreground(lipgloss.Color("240")).Render("  (y/n · ←/→ · enter)")
		body = title + "\n\n" + d.Message + "\n\n" + opts + "\n" + hint

	case DialogInput:
		hint := lipgloss.NewStyle().Foreground(lipgloss.Color("240")).Render("enter: confirm · esc: cancel")
		body = title + "\n\n" + d.Message + "\n\n> " + d.Input.View() + "\n\n" + hint
	}

	return lipgloss.NewStyle().
		Border(lipgloss.RoundedBorder()).
		BorderForeground(lipgloss.Color("39")).
		Padding(1, 2).
		Width(dialogWidth).
		Render(body)
}
