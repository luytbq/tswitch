// Package panewatch records which panes tmux closes, for "tswitch hook".
//
// By the time a close hook runs the pane is gone: pane-exited only knows the
// pane id, and after-kill-pane called without -t (as prefix-x does) does not
// even know that. So every hook call compares the live pane list with the one
// saved by the previous call and logs each pane that went missing, with the
// last known location, command and directory.
//
// Each missing pane gets one "gone" line, from whichever hook noticed first;
// hooks run in the background and in no fixed order, so that hook is not
// necessarily the cause. pane-exited and pane-died carry the pane id and add a
// "process exited" line for that pane alone. A pane with a "process exited"
// line ended on its own (exit, Ctrl-D, a crash, a signal); a pane with only a
// "gone" line was closed by a command (kill-pane, kill-window, kill-session).
package panewatch

import (
	"bufio"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"sort"
	"strconv"
	"strings"
	"syscall"
	"time"

	"github.com/luytbq/tswitch/internal/debuglog"
)

const listFormat = "#{pane_id}|#{session_name}:#{window_index}.#{pane_index}|#{pane_current_command}|#{pane_pid}|#{pane_current_path}"

// keepGone is how long a closed pane stays in the snapshot, so that a
// pane-exited hook arriving after the pane was already reported gone can
// still describe it.
const keepGone = 10 * time.Minute

type pane struct {
	id, loc, cmd, pid, dir string
	goneAt                 int64 // unix seconds, 0 while the pane is live
}

func (p pane) String() string {
	return fmt.Sprintf("%s %s cmd=%s pid=%s dir=%s", p.id, p.loc, p.cmd, p.pid, p.dir)
}

// Run handles one hook call. event is the tmux hook name, or "snapshot" for a
// call that only refreshes the saved list. args are key=value pairs copied
// into the log line; pane=%N names the pane a pane-exited or pane-died hook
// is about.
func Run(event string, args []string) error {
	dir, err := stateDir()
	if err != nil {
		return err
	}

	// Hooks run with run-shell -b, so several can overlap: three windows whose
	// shells exit together fire six hooks at once.
	lock, err := os.OpenFile(filepath.Join(dir, "panes.lock"), os.O_CREATE|os.O_RDWR, 0o644)
	if err != nil {
		return err
	}
	defer lock.Close()
	if err := syscall.Flock(int(lock.Fd()), syscall.LOCK_EX); err != nil {
		return err
	}

	snapPath := filepath.Join(dir, "panes.snapshot")
	before, haveBefore := readSnapshot(snapPath)
	live, err := listPanes()
	if err != nil {
		debuglog.Printf("hook %s %q: list panes: %v", event, args, err)
		return err
	}

	now := time.Now().Unix()
	next := make(map[string]pane, len(live))
	for id, p := range live {
		next[id] = p
	}
	var lines []string
	for id, p := range before {
		if _, ok := live[id]; ok {
			continue
		}
		if p.goneAt == 0 {
			p.goneAt = now
			if haveBefore && event != "snapshot" {
				lines = append(lines, fmt.Sprintf("gone %s", p))
			}
		}
		if now-p.goneAt < int64(keepGone/time.Second) {
			next[id] = p
		}
	}
	sort.Strings(lines)

	if id := argValue(args, "pane"); id != "" && (event == "pane-exited" || event == "pane-died") {
		if p, ok := before[id]; ok {
			lines = append(lines, fmt.Sprintf("process exited %s", p))
		} else {
			lines = append(lines, fmt.Sprintf("process exited %s (opened after the last snapshot)", id))
		}
	}

	if err := writeSnapshot(snapPath, next); err != nil {
		debuglog.Printf("hook %s %q: save snapshot: %v", event, args, err)
	}

	if event == "snapshot" {
		return nil
	}
	if !haveBefore {
		debuglog.Printf("hook %s %q: no earlier snapshot, closed panes unknown", event, args)
	}
	for _, l := range lines {
		debuglog.Printf("hook %s %q: %s", event, args, l)
	}
	return nil
}

func argValue(args []string, key string) string {
	for _, a := range args {
		if v, ok := strings.CutPrefix(a, key+"="); ok {
			return v
		}
	}
	return ""
}

func stateDir() (string, error) {
	home, err := os.UserHomeDir()
	if err != nil {
		return "", err
	}
	dir := filepath.Join(home, ".tswitch")
	return dir, os.MkdirAll(dir, 0o755)
}

func listPanes() (map[string]pane, error) {
	out, err := exec.Command("tmux", "list-panes", "-a", "-F", listFormat).Output()
	if err != nil {
		return nil, err
	}
	return parse(string(out), false), nil
}

// parse reads "id|loc|cmd|pid|dir" lines; with goneField each line carries a
// leading goneAt field as well. The directory is last so a "|" inside it
// stays part of it.
func parse(s string, goneField bool) map[string]pane {
	panes := make(map[string]pane)
	sc := bufio.NewScanner(strings.NewReader(s))
	for sc.Scan() {
		line := sc.Text()
		var goneAt int64
		if goneField {
			g, rest, ok := strings.Cut(line, "|")
			if !ok {
				continue
			}
			goneAt, _ = strconv.ParseInt(g, 10, 64)
			line = rest
		}
		f := strings.SplitN(line, "|", 5)
		if len(f) != 5 {
			continue
		}
		panes[f[0]] = pane{id: f[0], loc: f[1], cmd: f[2], pid: f[3], dir: f[4], goneAt: goneAt}
	}
	return panes
}

func readSnapshot(path string) (map[string]pane, bool) {
	data, err := os.ReadFile(path)
	if err != nil {
		return map[string]pane{}, false
	}
	return parse(string(data), true), true
}

func writeSnapshot(path string, panes map[string]pane) error {
	var b strings.Builder
	for _, p := range panes {
		fmt.Fprintf(&b, "%d|%s|%s|%s|%s|%s\n", p.goneAt, p.id, p.loc, p.cmd, p.pid, p.dir)
	}
	tmp := path + ".tmp"
	if err := os.WriteFile(tmp, []byte(b.String()), 0o644); err != nil {
		return err
	}
	return os.Rename(tmp, path)
}
