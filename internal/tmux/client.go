package tmux

import (
	"fmt"
	"os"
	"os/exec"
	"sort"
	"strconv"
	"strings"
	"time"

	"github.com/luytbq/tswitch/internal/debuglog"
)

// Compile-time check: Client must satisfy Service.
var _ Service = (*Client)(nil)

// Executor abstracts command execution so the client can be tested
// without shelling out to a real tmux binary.
type Executor interface {
	Run(args ...string) (string, error)
}

// shellExecutor runs real tmux commands.
type shellExecutor struct{}

func (e *shellExecutor) Run(args ...string) (string, error) {
	start := time.Now()
	cmd := exec.Command("tmux", args...)
	output, err := cmd.CombinedOutput()
	logRun(args, output, err, time.Since(start))
	if err != nil {
		return "", fmt.Errorf("tmux command failed: %w, output: %s", err, string(output))
	}
	return string(output), nil
}

// logRun records one tmux call with its raw output, which is the only way to
// tell afterwards whether something tmux reported was lost in parsing.
// capture-pane output is screen content refetched every preview tick, so only
// its size is kept.
func logRun(args []string, output []byte, err error, took time.Duration) {
	if !debuglog.On() {
		return
	}
	status := "ok"
	if err != nil {
		status = "error: " + err.Error()
	}
	body := string(output)
	if len(args) > 0 && args[0] == "capture-pane" {
		body = fmt.Sprintf("(%d bytes)", len(output))
	}
	debuglog.Printf("tmux %q took=%s %s\n%s", args, took.Round(time.Microsecond), status, body)
}

// Client wraps tmux commands and implements Service.
type Client struct {
	exec           Executor
	inTmux         bool
	currentSession string // session tswitch is running in (empty if not in tmux)
}

// sessionTarget formats a session name as a tmux target with an exact-match
// prefix ("="), preventing tmux's prefix-matching from resolving it to an
// unrelated session (e.g. "-t l" would otherwise match session "lbqs").
func sessionTarget(sessionName string) string {
	return "=" + sessionName
}

// NewClient creates a Client that shells out to the real tmux binary.
func NewClient() *Client {
	c := &Client{
		exec:   &shellExecutor{},
		inTmux: os.Getenv("TMUX") != "",
	}
	if c.inTmux {
		if out, err := c.exec.Run("display-message", "-p", "#{session_name}"); err == nil {
			c.currentSession = strings.TrimSpace(out)
		}
	}
	return c
}

// NewClientWith creates a Client using the given Executor (useful for tests).
func NewClientWith(exec Executor) *Client {
	return &Client{
		exec:   exec,
		inTmux: os.Getenv("TMUX") != "",
	}
}

// IsInTmux returns true if running inside a tmux session.
func (c *Client) IsInTmux() bool {
	return c.inTmux
}

// CurrentSession returns the session the calling client is attached to, or ""
// when not running inside tmux. The session_attached flag cannot stand in for
// this: several sessions can be attached at once by different clients.
func (c *Client) CurrentSession() string {
	if !c.inTmux {
		return ""
	}
	if c.currentSession == "" {
		if out, err := c.exec.Run("display-message", "-p", "#{session_name}"); err == nil {
			c.currentSession = strings.TrimSpace(out)
		}
	}
	return c.currentSession
}

// ---------------------------------------------------------------------------
// Queries
// ---------------------------------------------------------------------------

func (c *Client) ListSessions() ([]Session, error) {
	output, err := c.exec.Run("list-sessions", "-F",
		"#{session_name}|#{session_windows}|#{session_attached}|#{session_created}|#{session_last_attached}|#{session_width}|#{session_height}|#{pane_current_path}|#{pane_current_command}|#{pane_pid}|#{pane_title}|#{session_panes}")
	if err != nil {
		return nil, fmt.Errorf("failed to list sessions: %w", err)
	}

	var sessions []Session
	for _, line := range splitLines(output) {
		s, err := parseSessionLine(line)
		if err != nil {
			debuglog.Printf("list-sessions: dropped line %q: %v", line, err)
			continue
		}
		sessions = append(sessions, s)
	}

	sort.Slice(sessions, func(i, j int) bool {
		return sessions[i].LastActive.After(sessions[j].LastActive)
	})
	return sessions, nil
}

func (c *Client) ListWindows(sessionName string) ([]Window, error) {
	output, err := c.exec.Run("list-windows", "-t", sessionTarget(sessionName), "-F",
		"#{window_index}|#{window_name}|#{window_panes}|#{window_active}|#{window_layout}|#{pane_current_path}|#{pane_current_command}|#{pane_pid}|#{pane_title}")
	if err != nil {
		return nil, fmt.Errorf("failed to list windows in session %s: %w", sessionName, err)
	}

	var windows []Window
	for _, line := range splitLines(output) {
		w, err := parseWindowLine(line)
		if err != nil {
			debuglog.Printf("list-windows: dropped line %q: %v", line, err)
			continue
		}
		windows = append(windows, w)
	}
	return windows, nil
}

// ListAllWindows returns every window of every session, keyed by session name,
// in one list-windows -a call. The tree view needs window data for sessions it
// has not drilled into, so fetching per session would mean one call per row.
func (c *Client) ListAllWindows() (map[string][]Window, error) {
	output, err := c.exec.Run("list-windows", "-a", "-F",
		"#{session_name}|#{window_index}|#{window_name}|#{window_panes}|#{window_active}|#{window_layout}|#{pane_current_path}|#{pane_current_command}|#{pane_pid}|#{pane_title}")
	if err != nil {
		return nil, fmt.Errorf("failed to list all windows: %w", err)
	}

	result := make(map[string][]Window)
	for _, line := range splitLines(output) {
		sessName, rest, ok := strings.Cut(line, "|")
		if !ok {
			debuglog.Printf("list-windows -a: dropped line %q: no session field", line)
			continue
		}
		w, err := parseWindowLine(rest)
		if err != nil {
			debuglog.Printf("list-windows -a: dropped line %q: %v", line, err)
			continue
		}
		result[sessName] = append(result[sessName], w)
	}
	return result, nil
}

// ListAllPanes returns every pane of every session in one list-panes -a call,
// keyed by session name then window index.
func (c *Client) ListAllPanes() (map[string]map[int][]Pane, error) {
	output, err := c.exec.Run("list-panes", "-a", "-F",
		"#{session_name}|#{window_index}|#{pane_index}|#{pane_active}|#{pane_width}|#{pane_height}|#{pane_current_command}|#{pane_current_path}|#{pane_pid}|#{pane_title}")
	if err != nil {
		return nil, fmt.Errorf("failed to list all panes: %w", err)
	}

	result := make(map[string]map[int][]Pane)
	for _, line := range splitLines(output) {
		sessName, rest, ok := strings.Cut(line, "|")
		if !ok {
			debuglog.Printf("list-panes -a: dropped line %q: no session field", line)
			continue
		}
		winField, paneFields, ok := strings.Cut(rest, "|")
		if !ok {
			debuglog.Printf("list-panes -a: dropped line %q: no window field", line)
			continue
		}
		var winIdx int
		if _, err := fmt.Sscanf(winField, "%d", &winIdx); err != nil {
			debuglog.Printf("list-panes -a: dropped line %q: window index: %v", line, err)
			continue
		}
		p, err := parsePaneLine(paneFields)
		if err != nil {
			debuglog.Printf("list-panes -a: dropped line %q: %v", line, err)
			continue
		}
		if result[sessName] == nil {
			result[sessName] = make(map[int][]Pane)
		}
		result[sessName][winIdx] = append(result[sessName][winIdx], p)
	}
	return result, nil
}

func (c *Client) ListPanes(sessionName string, windowIndex int) ([]Pane, error) {
	target := fmt.Sprintf("%s:%d", sessionTarget(sessionName), windowIndex)
	output, err := c.exec.Run("list-panes", "-t", target, "-F",
		"#{pane_index}|#{pane_active}|#{pane_width}|#{pane_height}|#{pane_current_command}|#{pane_current_path}|#{pane_pid}|#{pane_title}")
	if err != nil {
		return nil, fmt.Errorf("failed to list panes: %w", err)
	}

	var panes []Pane
	for _, line := range splitLines(output) {
		p, err := parsePaneLine(line)
		if err != nil {
			debuglog.Printf("list-panes: dropped line %q: %v", line, err)
			continue
		}
		panes = append(panes, p)
	}
	return panes, nil
}

func (c *Client) CapturePane(sessionName string, windowIndex int, paneIndex int) (string, error) {
	var target string
	if windowIndex < 0 {
		// Capture the active pane of the session. The trailing colon is what
		// makes tmux read an exact-match session name as a pane target; without
		// it capture-pane reports "can't find pane: =name".
		target = sessionTarget(sessionName) + ":"
	} else {
		target = fmt.Sprintf("%s:%d.%d", sessionTarget(sessionName), windowIndex, paneIndex)
	}
	return c.exec.Run("capture-pane", "-t", target, "-p")
}

// ---------------------------------------------------------------------------
// Navigation
// ---------------------------------------------------------------------------

// SwitchToSession switches to a session without specifying a window,
// letting tmux choose the current/last-active window automatically.
func (c *Client) SwitchToSession(sessionName string) error {
	_, err := c.exec.Run("switch-client", "-t", sessionTarget(sessionName))
	return err
}

// SwitchToLast switches to the last (previously active) session.
func (c *Client) SwitchToLast() error {
	_, err := c.exec.Run("switch-client", "-l")
	return err
}

func (c *Client) SwitchClient(sessionName string, windowIndex int) error {
	target := fmt.Sprintf("%s:%d", sessionTarget(sessionName), windowIndex)
	_, err := c.exec.Run("switch-client", "-t", target)
	return err
}

func (c *Client) SelectPane(sessionName string, windowIndex int, paneIndex int) error {
	target := fmt.Sprintf("%s:%d.%d", sessionTarget(sessionName), windowIndex, paneIndex)
	_, err := c.exec.Run("switch-client", "-t", target)
	return err
}

func (c *Client) AttachSession(sessionName string) error {
	_, err := c.exec.Run("attach-session", "-t", sessionTarget(sessionName))
	return err
}

// ---------------------------------------------------------------------------
// Session management
// ---------------------------------------------------------------------------

func (c *Client) NewSession(sessionName string) error {
	_, err := c.exec.Run("new-session", "-d", "-s", sessionName)
	return err
}

func (c *Client) NewSessionInDir(sessionName string, dir string) error {
	_, err := c.exec.Run("new-session", "-d", "-s", sessionName, "-c", dir)
	return err
}

func (c *Client) HasSession(sessionName string) bool {
	_, err := c.exec.Run("has-session", "-t", sessionTarget(sessionName))
	return err == nil
}

func (c *Client) RenameSession(oldName, newName string) error {
	_, err := c.exec.Run("rename-session", "-t", sessionTarget(oldName), newName)
	return err
}

func (c *Client) KillSession(sessionName string) error {
	// If we're running inside the session being killed, switch to another
	// session first so tswitch isn't terminated mid-execution.
	if c.currentSession == sessionName {
		c.exec.Run("switch-client", "-n") // ignore error — best effort
	}
	_, err := c.exec.Run("kill-session", "-t", sessionTarget(sessionName))
	return err
}

// ---------------------------------------------------------------------------
// Window management
// ---------------------------------------------------------------------------

// NewWindow creates a window and returns the index tmux gave it. The index is
// not simply the old window count: tmux fills the first free slot, so a session
// holding windows 0 and 2 gets 1 back rather than 3.
func (c *Client) NewWindow(sessionName string, windowName string) (int, error) {
	home, _ := os.UserHomeDir()
	out, err := c.exec.Run("new-window", "-t", sessionTarget(sessionName), "-n", windowName,
		"-c", home, "-P", "-F", "#{window_index}")
	if err != nil {
		return -1, err
	}
	idx, convErr := strconv.Atoi(strings.TrimSpace(out))
	if convErr != nil {
		// The window exists either way, so the caller carries on without a
		// cursor target rather than reporting a failed creation.
		return -1, nil
	}
	return idx, nil
}

func (c *Client) RenameWindow(sessionName string, windowIndex int, newName string) error {
	target := fmt.Sprintf("%s:%d", sessionTarget(sessionName), windowIndex)
	_, err := c.exec.Run("rename-window", "-t", target, newName)
	return err
}

func (c *Client) KillWindow(sessionName string, windowIndex int) error {
	// If we're running in the same session, switch focus away first to avoid
	// tswitch being terminated if it happens to be in this window.
	if c.currentSession == sessionName {
		c.exec.Run("switch-client", "-n") // ignore error — best effort
	}
	target := fmt.Sprintf("%s:%d", sessionTarget(sessionName), windowIndex)
	_, err := c.exec.Run("kill-window", "-t", target)
	return err
}

// MoveWindow moves a window from one session to another, appending it to the
// end of the destination session's window list.
func (c *Client) MoveWindow(srcSession string, srcIndex int, dstSession string) error {
	src := fmt.Sprintf("%s:%d", sessionTarget(srcSession), srcIndex)
	dst := fmt.Sprintf("%s:", sessionTarget(dstSession)) // trailing colon = append to end
	_, err := c.exec.Run("move-window", "-s", src, "-t", dst)
	return err
}

// SwapWindow swaps two windows within the same session by their indices.
func (c *Client) SwapWindow(sessionName string, srcIndex, dstIndex int) error {
	src := fmt.Sprintf("%s:%d", sessionTarget(sessionName), srcIndex)
	dst := fmt.Sprintf("%s:%d", sessionTarget(sessionName), dstIndex)
	_, err := c.exec.Run("swap-window", "-s", src, "-t", dst)
	return err
}

// ---------------------------------------------------------------------------
// Pane management
// ---------------------------------------------------------------------------

// JoinPane moves a pane from one window into another (possibly in a different
// session), joining the end of the destination window's pane list.
func (c *Client) JoinPane(srcSession string, srcWindow, srcPane int, dstSession string, dstWindow int) error {
	src := fmt.Sprintf("%s:%d.%d", sessionTarget(srcSession), srcWindow, srcPane)
	dst := fmt.Sprintf("%s:%d", sessionTarget(dstSession), dstWindow)
	_, err := c.exec.Run("join-pane", "-s", src, "-t", dst)
	return err
}

// ---------------------------------------------------------------------------
// Parsing helpers
// ---------------------------------------------------------------------------

func splitLines(output string) []string {
	var lines []string
	for _, line := range strings.Split(strings.TrimSpace(output), "\n") {
		if line != "" {
			lines = append(lines, line)
		}
	}
	return lines
}

func parseSessionLine(line string) (Session, error) {
	parts := strings.SplitN(line, "|", 12)
	if len(parts) < 7 {
		return Session{}, fmt.Errorf("invalid session line: need 7 fields, got %d", len(parts))
	}

	var windowCount int
	if _, err := fmt.Sscanf(parts[1], "%d", &windowCount); err != nil {
		return Session{}, fmt.Errorf("invalid window count %q: %w", parts[1], err)
	}

	var width, height int
	fmt.Sscanf(parts[5], "%d", &width)  // non-critical, zero is acceptable
	fmt.Sscanf(parts[6], "%d", &height) // non-critical, zero is acceptable

	s := Session{
		Name:        parts[0],
		WindowCount: windowCount,
		// session_attached is a client count, not a flag: a session opened in
		// two terminals reports "2".
		Attached:   parts[2] != "" && parts[2] != "0",
		Created:    parseUnixTime(parts[3]),
		LastActive: parseUnixTime(parts[4]),
		Width:      width,
		Height:     height,
	}
	if len(parts) >= 11 {
		s.ActivePaneDir = parts[7]
		s.ActivePaneCmd = parts[8]
		fmt.Sscanf(parts[9], "%d", &s.ActivePanePID)
		s.ActivePaneTitle = parts[10]
	}
	if len(parts) >= 12 {
		fmt.Sscanf(parts[11], "%d", &s.PaneCount)
	}
	return s, nil
}

func parseWindowLine(line string) (Window, error) {
	parts := strings.SplitN(line, "|", 9)
	if len(parts) < 6 {
		return Window{}, fmt.Errorf("invalid window line: need 6 fields, got %d", len(parts))
	}

	var index, paneCount int
	if _, err := fmt.Sscanf(parts[0], "%d", &index); err != nil {
		return Window{}, fmt.Errorf("invalid window index %q: %w", parts[0], err)
	}
	fmt.Sscanf(parts[2], "%d", &paneCount) // zero is acceptable fallback

	w := Window{
		Index:      index,
		Name:       parts[1],
		PaneCount:  paneCount,
		Active:     parts[3] == "1",
		Layout:     parts[4],
		WorkingDir: parts[5],
	}
	if len(parts) >= 9 {
		w.ActivePaneCmd = parts[6]
		fmt.Sscanf(parts[7], "%d", &w.ActivePanePID)
		w.ActivePaneTitle = parts[8]
	}
	return w, nil
}

func parsePaneLine(line string) (Pane, error) {
	parts := strings.SplitN(line, "|", 8)
	if len(parts) < 6 {
		return Pane{}, fmt.Errorf("invalid pane line: need 6 fields, got %d", len(parts))
	}

	var index, width, height int
	if _, err := fmt.Sscanf(parts[0], "%d", &index); err != nil {
		return Pane{}, fmt.Errorf("invalid pane index %q: %w", parts[0], err)
	}
	fmt.Sscanf(parts[2], "%d", &width)  // zero is acceptable fallback
	fmt.Sscanf(parts[3], "%d", &height) // zero is acceptable fallback

	p := Pane{
		Index:      index,
		Active:     parts[1] == "1",
		Width:      width,
		Height:     height,
		Command:    parts[4],
		WorkingDir: parts[5],
	}
	if len(parts) >= 8 {
		fmt.Sscanf(parts[6], "%d", &p.PID)
		p.Title = parts[7]
	}
	return p, nil
}

func parseUnixTime(s string) time.Time {
	var unix int64
	if _, err := fmt.Sscanf(s, "%d", &unix); err == nil && unix > 0 {
		return time.Unix(unix, 0)
	}
	return time.Time{}
}
