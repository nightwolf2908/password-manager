package main

import (
	"errors"
	"fmt"
	"os"
	"os/signal"
	"path/filepath"
	"syscall"
	"time"

	"github.com/gdamore/tcell/v2"
	"termvault/internal/vault"
)

func run() error {
	base := os.Getenv("XDG_DATA_HOME")
	if !filepath.IsAbs(base) {
		home, err := os.UserHomeDir()
		if err != nil {
			return err
		}
		base = filepath.Join(home, ".local", "share")
	}
	dir := filepath.Join(base, "termvault")
	if err := moveOldData(filepath.Join(base, "boveda"), dir); err != nil {
		return err
	}
	v, err := vault.Open(dir)
	if err != nil {
		return err
	}
	defer v.Close()
	homeDir, err := os.UserHomeDir()
	if err != nil {
		return err
	}
	setup, err := v.NeedsSetup()
	if err != nil {
		return err
	}
	ui := terminalUI{vault: v, importPaths: []string{
		filepath.Join(homeDir, "Documentos", "DatosPersonales.txt"),
		filepath.Join(homeDir, "Documentos", "DatosPersonales", "Datos personales.txt"),
	}}
	if setup {
		ui.page = createPassphrase
	} else {
		ui.page = login
	}
	term, err := tcell.NewScreen()
	if err != nil {
		return err
	}
	if err := term.Init(); err != nil {
		return err
	}
	defer term.Fini()
	term.EnablePaste()
	ui.term = term
	ui.clip = newClipboard(term)
	// Quit through the loop so the clipboard is cleared and the terminal restored.
	signals := make(chan os.Signal, 1)
	signal.Notify(signals, syscall.SIGHUP, syscall.SIGTERM)
	defer signal.Stop(signals)
	go func() {
		<-signals
		term.PostEvent(tcell.NewEventInterrupt(quitRequest{}))
	}()
	ticker := time.NewTicker(10 * time.Second)
	defer ticker.Stop()
	go func() {
		for range ticker.C {
			term.PostEvent(tcell.NewEventInterrupt(idleCheck{}))
		}
	}()
	ui.loop()
	return nil
}

// moveOldData adopts the directory used before the project was renamed. Opening
// the old vault first makes sure no other process is using it.
func moveOldData(old, dir string) error {
	if _, err := os.Lstat(dir); !errors.Is(err, os.ErrNotExist) {
		return err
	}
	if _, err := os.Lstat(old); errors.Is(err, os.ErrNotExist) {
		return nil
	}
	v, err := vault.Open(old)
	if err != nil {
		return err
	}
	defer v.Close()
	return os.Rename(old, dir)
}

func main() {
	if err := run(); err != nil {
		fmt.Fprintln(os.Stderr, "TermVault:", err)
		os.Exit(1)
	}
}
