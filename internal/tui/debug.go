package tui

import (
	"fmt"
	"strings"

	"github.com/luytbq/tswitch/internal/debuglog"
	"github.com/luytbq/tswitch/internal/tmux"
)

func (t focusTarget) String() string {
	if !t.ok {
		return "none"
	}
	switch t.kind {
	case targetPane:
		return fmt.Sprintf("pane %s:%d.%d", t.session, t.window, t.pane)
	case targetWindow:
		return fmt.Sprintf("window %s:%d", t.session, t.window)
	default:
		return "session " + t.session
	}
}

// layerName names the handler a key goes to, matching the interception order
// in handleKey.
func (m *Model) layerName() string {
	switch {
	case m.dialog != nil:
		return "dialog"
	case m.filterMode:
		return "filter"
	case m.markingMode:
		return "marking"
	case m.helpShown:
		return "help"
	case m.isListView():
		return "list"
	}
	return fmt.Sprintf("grid mode=%d", m.currentMode)
}

func (m *Model) logKey(key string) {
	if !debuglog.On() {
		return
	}
	debuglog.Printf("key %q layer=%s focus=%s", key, m.layerName(), m.focusedTarget())
}

// logSessions records the list as it reaches the screen, after ordering and
// pinning. Comparing it with the raw list-sessions output just above it in the
// log separates "tmux did not report it" from "tswitch lost it".
func (m *Model) logSessions() {
	if !debuglog.On() {
		return
	}
	names := make([]string, len(m.sessions))
	for i, s := range m.sessions {
		names[i] = s.Name
	}
	debuglog.Printf("sessions shown=%d sort=%s client=%q pin=%v filter=%q: %s",
		len(m.sessions), m.config.Settings.SortBy, m.clientSess,
		m.config.PinCurrentFirst(), m.filterQuery, strings.Join(names, ", "))
}

func logRawSessions(sessions []tmux.Session) {
	if !debuglog.On() {
		return
	}
	names := make([]string, len(sessions))
	for i, s := range sessions {
		names[i] = s.Name
	}
	debuglog.Printf("sessions parsed=%d: %s", len(sessions), strings.Join(names, ", "))
}
