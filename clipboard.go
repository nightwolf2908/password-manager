package main

import (
	"context"
	"os"
	"os/exec"
	"strings"
	"time"

	"github.com/gdamore/tcell/v2"
)

const clipboardTimeout = 30 * time.Second

// clipboard writes a secret and later removes it.
type clipboard interface {
	copy(text string) error
	// clear empties the clipboard unless it is known to hold something else.
	clear(text string) error
}

// commandClipboard uses external tools. Secrets go through stdin, never argv.
type commandClipboard struct{ write, read, erase []string }

// terminalClipboard uses OSC 52, which terminals may ignore and cannot confirm.
type terminalClipboard struct{ term tcell.Screen }

func newClipboard(term tcell.Screen) clipboard {
	has := func(name string) bool { _, err := exec.LookPath(name); return err == nil }
	if os.Getenv("WAYLAND_DISPLAY") != "" && has("wl-copy") && has("wl-paste") {
		write := []string{"wl-copy", "--type", "text/plain;charset=utf-8"}
		// Older wl-clipboard versions lack the hint that keeps secrets out of histories.
		if help, _ := exec.Command("wl-copy", "--help").CombinedOutput(); strings.Contains(string(help), "--sensitive") {
			write = append(write, "--sensitive")
		}
		return commandClipboard{write, []string{"wl-paste", "--no-newline"}, []string{"wl-copy", "--clear"}}
	}
	if os.Getenv("DISPLAY") != "" && has("xclip") {
		write := []string{"xclip", "-selection", "clipboard"}
		return commandClipboard{write, []string{"xclip", "-selection", "clipboard", "-o"}, write}
	}
	return terminalClipboard{term}
}

func command(ctx context.Context, args []string) *exec.Cmd {
	cmd := exec.CommandContext(ctx, args[0], args[1:]...)
	// wl-copy spools stdin to a temporary file; keep it in the private runtime directory.
	if dir := os.Getenv("XDG_RUNTIME_DIR"); dir != "" {
		cmd.Env = append(os.Environ(), "TMPDIR="+dir)
	}
	return cmd
}

func (c commandClipboard) copy(text string) error {
	ctx, cancel := context.WithTimeout(context.Background(), 2*time.Second)
	defer cancel()
	cmd := command(ctx, c.write)
	cmd.Stdin = strings.NewReader(text)
	return cmd.Run()
}

func (c commandClipboard) clear(text string) error {
	ctx, cancel := context.WithTimeout(context.Background(), 2*time.Second)
	defer cancel()
	current, err := command(ctx, c.read).Output()
	if ctx.Err() == nil && (err != nil || string(current) != text) {
		return nil // Empty, or replaced by the user.
	}
	eraseCtx, cancelErase := context.WithTimeout(context.Background(), 2*time.Second)
	defer cancelErase()
	return command(eraseCtx, c.erase).Run()
}

func (c terminalClipboard) copy(text string) error {
	c.term.SetClipboard([]byte(text))
	return nil
}

func (c terminalClipboard) clear(string) error {
	c.term.SetClipboard(nil)
	return nil
}
