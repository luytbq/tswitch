package tui

import (
	"fmt"
	"strings"
	"time"

	"github.com/charmbracelet/lipgloss"
	"github.com/luytbq/tswitch/internal/tmux"
)

// PreviewMode is a typed enum for the preview panel display mode.
type PreviewMode int

const (
	PreviewMetadata PreviewMode = iota
	PreviewCapture
)

// PreviewPanel displays metadata or captured content for the focused item.
type PreviewPanel struct {
	width   int
	height  int
	styles  Styles
	mode    PreviewMode
	content string
	title   string
}

// NewPreviewPanel creates a new preview panel.
func NewPreviewPanel(width, height int, styles Styles) *PreviewPanel {
	return &PreviewPanel{
		width:  width,
		height: height,
		styles: styles,
		mode:   PreviewCapture,
		title:  "Preview",
	}
}

// SetSize updates the panel dimensions.
func (pp *PreviewPanel) SetSize(width, height int) {
	pp.width = width
	pp.height = height
}

// IsCapture reports whether the panel is in capture mode.
func (pp *PreviewPanel) IsCapture() bool { return pp.mode == PreviewCapture }

// ToggleMode switches between metadata and capture modes.
func (pp *PreviewPanel) ToggleMode() {
	if pp.mode == PreviewCapture {
		pp.mode = PreviewMetadata
	} else {
		pp.mode = PreviewCapture
	}
}

// SetSessionMetadata populates the panel for a session.
func (pp *PreviewPanel) SetSessionMetadata(session tmux.Session) {
	pp.title = "Session"

	var lines []string
	lines = append(lines, pp.styles.CardTitle.Render(session.Name))
	lines = append(lines, "")

	lines = append(lines, fmt.Sprintf("Windows:     %d", session.WindowCount))
	lines = append(lines, fmt.Sprintf("Created:     %s", formatTime(session.Created)))
	lines = append(lines, fmt.Sprintf("Last Active: %s", formatTime(session.LastActive)))

	if session.ActivePaneCmd != "" || session.ActivePaneDir != "" {
		lines = append(lines, "")
		lines = append(lines, pp.styles.CardSubtle.Render("Active pane:"))
		if session.ActivePaneDir != "" {
			lines = append(lines, fmt.Sprintf("  Dir:       %s", session.ActivePaneDir))
		}
		if ssh, ok := tmux.DetectRemoteConnection(session.ActivePaneCmd, session.ActivePaneTitle, session.ActivePanePID); ok {
			lines = append(lines, fmt.Sprintf("  Command:   %s", ssh.Cmd))
			lines = append(lines, fmt.Sprintf("  Remote:    %s", ssh.Display()))
		} else if session.ActivePaneCmd != "" {
			lines = append(lines, fmt.Sprintf("  Command:   %s", session.ActivePaneCmd))
		}
	}

	pp.content = strings.Join(lines, "\n")
}

// SetWindowMetadata populates the panel for a window.
func (pp *PreviewPanel) SetWindowMetadata(window tmux.Window) {
	pp.title = "Window"

	var lines []string
	lines = append(lines, pp.styles.CardTitle.Render(fmt.Sprintf("%d: %s", window.Index, window.Name)))
	lines = append(lines, "")

	lines = append(lines, fmt.Sprintf("Panes:       %d", window.PaneCount))
	lines = append(lines, fmt.Sprintf("Layout:      %s", window.Layout))

	if window.WorkingDir != "" {
		lines = append(lines, fmt.Sprintf("Dir:         %s", window.WorkingDir))
	}
	if window.ActivePaneCmd != "" {
		if ssh, ok := tmux.DetectRemoteConnection(window.ActivePaneCmd, window.ActivePaneTitle, window.ActivePanePID); ok {
			lines = append(lines, fmt.Sprintf("Command:     %s", ssh.Cmd))
			lines = append(lines, fmt.Sprintf("Remote:      %s", ssh.Display()))
		} else {
			lines = append(lines, fmt.Sprintf("Command:     %s", window.ActivePaneCmd))
		}
	}

	pp.content = strings.Join(lines, "\n")
}

// SetPaneMetadata populates the panel for a pane.
func (pp *PreviewPanel) SetPaneMetadata(pane tmux.Pane) {
	pp.title = "Pane"

	var lines []string
	lines = append(lines, pp.styles.CardTitle.Render(fmt.Sprintf("Pane %d", pane.Index)))
	lines = append(lines, "")

	if pane.WorkingDir != "" {
		lines = append(lines, fmt.Sprintf("Dir:         %s", pane.WorkingDir))
	}
	if ssh, ok := tmux.DetectRemoteConnection(pane.Command, pane.Title, pane.PID); ok {
		lines = append(lines, fmt.Sprintf("Command:     %s", ssh.Cmd))
		lines = append(lines, fmt.Sprintf("Remote:      %s", ssh.Display()))
	} else {
		lines = append(lines, fmt.Sprintf("Command:     %s", pane.Command))
	}
	lines = append(lines, fmt.Sprintf("Size:        %dx%d", pane.Width, pane.Height))

	pp.content = strings.Join(lines, "\n")
}

// SetCaptureTitle names the item whose capture the panel shows. Cards cut long
// names short, so this title is where the full name can be read.
func (pp *PreviewPanel) SetCaptureTitle(title string) {
	if title == "" {
		title = "Preview"
	}
	pp.title = title
}

// SetCaptureContent sets raw capture-pane output.
func (pp *PreviewPanel) SetCaptureContent(content string) {
	pp.content = content
}

// Render returns the rendered panel string.
//
// pp.width  = content width passed to lipgloss Width(). Rendered = pp.width + 2 (border).
// pp.height = total body height. We set lipgloss Height(pp.height - 2) so
//
//	rendered height = (pp.height - 2) + 2 = pp.height.
func (pp *PreviewPanel) Render() string {
	if pp.width < 10 {
		return ""
	}

	// The title wraps instead of being cut: it exists to show names in full.
	titleLines := wrapWidth(pp.title, pp.width)
	for i, l := range titleLines {
		titleLines[i] = pp.styles.PreviewTitle.Render(l)
	}
	titleLine := strings.Join(titleLines, "\n")

	body := pp.content
	if body == "" {
		body = pp.styles.CardSubtle.Render("(no content)")
	}

	// Usable lines inside the box: total height - border(2) - padding(2) - title - blank after title(1).
	maxLines := pp.height - 5 - len(titleLines)
	if maxLines < 1 {
		maxLines = 1
	}
	lines := strings.Split(body, "\n")
	if len(lines) > maxLines {
		lines = lines[:maxLines]
	}

	// Truncate lines that exceed the panel width to prevent layout overflow.
	// Use lipgloss.Width for accurate visual width (handles wide/multi-byte chars).
	for i, line := range lines {
		if lipgloss.Width(line) > pp.width {
			runes := []rune(line)
			cut := len(runes)
			for cut > 0 && lipgloss.Width(string(runes[:cut])) > pp.width {
				cut--
			}
			lines[i] = string(runes[:cut])
		}
	}

	inner := titleLine + "\n" + strings.Join(lines, "\n")

	// lipgloss: Width/Height set content area; border adds +2 each axis.
	contentH := pp.height - 2
	if contentH < 1 {
		contentH = 1
	}

	// lipgloss Width includes padding; pp.width is the text content width,
	// so add 2 for horizontal padding (Padding(1) = 1 left + 1 right).
	return pp.styles.PreviewBorder.
		Copy().
		Padding(1).
		Width(pp.width + 2).
		Height(contentH).
		Render(inner)
}

// wrapWidth splits s into lines no wider than width cells.
func wrapWidth(s string, width int) []string {
	var lines []string
	runes := []rune(s)
	for len(runes) > 0 {
		cut := len(runes)
		for cut > 1 && lipgloss.Width(string(runes[:cut])) > width {
			cut--
		}
		lines = append(lines, string(runes[:cut]))
		runes = runes[cut:]
	}
	if len(lines) == 0 {
		lines = []string{""}
	}
	return lines
}

// formatTime formats a time for display, handling zero times.
func formatTime(t time.Time) string {
	if t.IsZero() {
		return "?"
	}
	return t.Format("2006-01-02 15:04")
}

