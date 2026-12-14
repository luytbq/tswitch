// Package debuglog writes a trace of what tswitch asked tmux and what it got
// back. It is off unless enabled at startup, and every call is a no-op while
// off, so call sites need no guard of their own.
package debuglog

import (
	"fmt"
	"log"
	"os"
	"path/filepath"
	"strings"
)

// EnvVar enables debug logging when set to any non-empty value other than "0".
const EnvVar = "TSWITCH_DEBUG"

const maxSize = 5 << 20

var logger *log.Logger

// Enabled reports whether debug logging was requested, by flag or by EnvVar.
func Enabled(flag bool) bool {
	if flag {
		return true
	}
	v := os.Getenv(EnvVar)
	return v != "" && v != "0"
}

// Open starts appending to ~/.tswitch/debug.log and returns its path. The log
// is appended rather than truncated because the runs worth reading are often
// the ones before the run that noticed something was wrong.
func Open() (string, error) {
	home, err := os.UserHomeDir()
	if err != nil {
		return "", err
	}
	dir := filepath.Join(home, ".tswitch")
	if err := os.MkdirAll(dir, 0o755); err != nil {
		return "", err
	}
	path := filepath.Join(dir, "debug.log")
	// The preview refresh logs about once a second, so a log left enabled
	// for days needs a bound. One rotated copy keeps the history before it.
	if fi, err := os.Stat(path); err == nil && fi.Size() > maxSize {
		_ = os.Rename(path, path+".1")
	}
	f, err := os.OpenFile(path, os.O_CREATE|os.O_WRONLY|os.O_APPEND, 0o644)
	if err != nil {
		return "", err
	}
	// The pid tells apart runs that overlap: a popup tswitch and a
	// "tswitch gotomark" fired from a key binding can write at the same time.
	logger = log.New(f, fmt.Sprintf("[%d] ", os.Getpid()), log.Ldate|log.Lmicroseconds)
	return path, nil
}

// On reports whether the log is open. Use it to skip building expensive
// arguments; plain Printf calls need no check.
func On() bool { return logger != nil }

// Printf writes one entry. Embedded newlines are indented so a multi-line
// value stays visually attached to the entry it belongs to.
func Printf(format string, args ...any) {
	if logger == nil {
		return
	}
	msg := strings.TrimRight(fmt.Sprintf(format, args...), "\n")
	logger.Print(strings.ReplaceAll(msg, "\n", "\n    "))
}
