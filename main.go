package main

import (
	"fmt"
	"log"
	"os"
	"os/exec"
	"runtime/debug"
	"strings"

	tea "github.com/charmbracelet/bubbletea"
	"github.com/charmbracelet/lipgloss"
	"github.com/luytbq/tswitch/internal/config"
	"github.com/luytbq/tswitch/internal/debuglog"
	"github.com/luytbq/tswitch/internal/keys"
	"github.com/luytbq/tswitch/internal/panewatch"
	"github.com/luytbq/tswitch/internal/tmux"
	"github.com/luytbq/tswitch/internal/tui"
	"github.com/muesli/termenv"
)

// version is populated by -ldflags "-X main.version=..." during `make build`.
// When installed via `go install module@version` there are no ldflags, so fall
// back to the module version embedded by the Go toolchain in build info.
var version = "dev"

func resolveVersion() string {
	if version != "dev" {
		return version
	}
	info, ok := debug.ReadBuildInfo()
	if !ok {
		return version
	}
	if v := info.Main.Version; v != "" && v != "(devel)" {
		return v
	}
	return version
}

func main() {
	if len(os.Args) > 2 && os.Args[1] == "hook" {
		runHook(os.Args[2], os.Args[3:])
		return
	}
	startDebugLog()

	// Load JSON app config and apply key overrides before anything else.
	appCfg, err := config.LoadAppConfig()
	if err != nil {
		fmt.Fprintf(os.Stderr, "Warning: failed to load app config: %v\n", err)
	}
	if appCfg != nil && len(appCfg.Keys) > 0 {
		keys.ApplyOverrides(appCfg.Keys)
	}

	if len(os.Args) > 1 && os.Args[1] == "version" {
		fmt.Println("tswitch " + resolveVersion())
		return
	}

	if len(os.Args) > 1 {
		if err := runSubcommand(os.Args[1], appCfg); err != nil {
			debuglog.Printf("exit: %v", err)
			fmt.Fprintf(os.Stderr, "Error: %v\n", err)
			os.Exit(1)
		}
		return
	}

	ensureColorInsideTmux()

	model, err := tui.NewModel(appCfg)
	if err != nil {
		fmt.Fprintf(os.Stderr, "Error: %v\n", err)
		os.Exit(1)
	}

	p := tea.NewProgram(model, tea.WithAltScreen())
	if _, err := p.Run(); err != nil {
		debuglog.Printf("exit: %v", err)
		log.Fatal(err)
	}
	debuglog.Printf("exit")
}

// runHook serves the tmux hooks in example.tmux.conf. It logs whether or not
// debug is enabled, since installing the hooks is the opt-in, and it never
// fails visibly: tmux would show any output or error from a hook in the
// user's pane.
func runHook(event string, args []string) {
	if _, err := debuglog.Open(); err != nil {
		return
	}
	_ = panewatch.Run(event, args)
}

// startDebugLog opens the debug log when --debug or TSWITCH_DEBUG asks for it.
// --debug is removed from os.Args wherever it appears, so subcommands keep
// reading their arguments by position.
func startDebugLog() {
	flag := false
	args := os.Args[:1]
	for _, a := range os.Args[1:] {
		if a == "--debug" {
			flag = true
			continue
		}
		args = append(args, a)
	}
	os.Args = args

	if !debuglog.Enabled(flag) {
		return
	}
	if _, err := debuglog.Open(); err != nil {
		fmt.Fprintf(os.Stderr, "Warning: debug log disabled: %v\n", err)
		return
	}
	debuglog.Printf("start tswitch %s args=%q TMUX=%q", resolveVersion(), os.Args[1:], os.Getenv("TMUX"))
}

func runSubcommand(cmd string, appCfg *config.AppConfig) error {
	client := tmux.NewClient()
	if !client.IsInTmux() {
		return fmt.Errorf("not inside a tmux session")
	}

	switch cmd {
	case "last":
		return client.SwitchToLast()
	case "browse":
		return runBrowse(client, appCfg)
	case "gotomark":
		if len(os.Args) != 3 {
			return fmt.Errorf("usage: tswitch gotomark <mark>")
		}
		return tui.GoToMark(client, os.Args[2])
	default:
		return fmt.Errorf("unknown command: %s\nUsage: tswitch [last|browse|gotomark <mark>]", cmd)
	}
}

func runBrowse(client *tmux.Client, appCfg *config.AppConfig) error {
	if appCfg == nil || len(appCfg.BrowseDirs) == 0 {
		return fmt.Errorf("no browse directories configured")
	}

	shellCmd, tmpPath, err := tui.BuildBrowseCommand(appCfg)
	if err != nil {
		return err
	}

	// Run fzf interactively. fzf renders its UI on stderr and writes the
	// selection to stdout (redirected to tmpfile by the shell command).
	c := exec.Command("sh", "-c", shellCmd)
	c.Stdin = os.Stdin
	c.Stderr = os.Stderr
	fzfErr := c.Run()

	defer os.Remove(tmpPath)

	if fzfErr != nil {
		// User cancelled or fzf error — exit silently.
		return nil
	}

	data, err := os.ReadFile(tmpPath)
	if err != nil {
		return err
	}
	selected := strings.TrimSpace(string(data))
	if selected == "" {
		return nil
	}

	return tui.SwitchOrCreateSession(client, selected)
}

// ensureColorInsideTmux upgrades the color profile when running inside tmux.
// Older tmux versions default to TERM=screen (or TERM=tmux), which termenv
// maps to the Ascii profile and strips every color, including the focused-card
// highlight. tmux itself always understands 256 colors and downsamples for the
// outer terminal, so ANSI256 is safe. NO_COLOR is still honored.
func ensureColorInsideTmux() {
	if os.Getenv("TMUX") == "" || os.Getenv("NO_COLOR") != "" {
		return
	}
	if lipgloss.ColorProfile() == termenv.Ascii {
		lipgloss.SetColorProfile(termenv.ANSI256)
	}
}
