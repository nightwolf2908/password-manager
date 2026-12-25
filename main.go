package main

import (
	"fmt"
	"os"
	"os/signal"
	"path/filepath"
	"syscall"

	"boveda/internal/vault"
	"github.com/gdamore/tcell/v2"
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
	v, err := vault.Open(filepath.Join(base, "boveda"))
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
	ui.loop()
	return nil
}

func main() {
	if err := run(); err != nil {
		fmt.Fprintln(os.Stderr, "Bóveda:", err)
		os.Exit(1)
	}
}
