package main

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/gdamore/tcell/v2"
	"termvault/internal/vault"
)

func TestHomeColumnsAfterResize(t *testing.T) {
	screen := tcell.NewSimulationScreen("UTF-8")
	if err := screen.Init(); err != nil {
		t.Fatal(err)
	}
	defer screen.Fini()
	ui := terminalUI{term: screen, page: home, names: []string{"email"}}
	for _, width := range []int{120, 42} {
		screen.SetSize(width, 24)
		ui.draw()
		var left, right strings.Builder
		for x := 0; x < width; x++ {
			r, _, _, _ := screen.GetContent(x, 4)
			if x < width/2 {
				left.WriteRune(r)
			} else {
				right.WriteRune(r)
			}
		}
		if !strings.Contains(left.String(), "New entry") || !strings.Contains(right.String(), "email") {
			t.Fatalf("wrong columns at %d cells: %q | %q", width, left.String(), right.String())
		}
	}
}

func TestLoginAndDeleteConfirmation(t *testing.T) {
	v, err := vault.Open(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	defer v.Close()
	ui := terminalUI{vault: v, page: createPassphrase}
	submit := func(value string) { ui.input.set(value); ui.submit() }
	submit("correct long passphrase")
	submit("wrong long passphrase")
	if ui.page != createPassphrase {
		t.Fatal("accepted mismatched passphrases")
	}
	submit("correct long passphrase")
	submit("correct long passphrase")
	if ui.page != home {
		t.Fatal(ui.notice)
	}
	if err := v.Put("", "email", vault.Entry{Password: "value"}); err != nil {
		t.Fatal(err)
	}
	v.Lock()
	ui = terminalUI{vault: v, page: login}
	submit("wrong long passphrase")
	if ui.page != login || len(ui.names) > 0 {
		t.Fatal("unlocked with a wrong passphrase")
	}
	submit("correct long passphrase")
	if ui.page != home || len(ui.names) != 1 {
		t.Fatal(ui.notice)
	}
	key := func(k tcell.Key, r rune) { ui.key(tcell.NewEventKey(k, r, tcell.ModNone)) }
	key(tcell.KeyEnter, 0)
	key(tcell.KeyRune, 'd')
	key(tcell.KeyEscape, 0)
	if _, ok := v.Get("email"); ui.page != detail || !ok {
		t.Fatal("cancel failed")
	}
	key(tcell.KeyRune, 'd')
	key(tcell.KeyRune, 'y')
	if ui.page != home || len(ui.names) != 0 {
		t.Fatal("delete failed")
	}
}

type fakeClipboard struct{ text string }

func (c *fakeClipboard) copy(text string) error { c.text = text; return nil }
func (c *fakeClipboard) clear(text string) error {
	if c.text == text {
		c.text = ""
	}
	return nil
}

func TestCopyGenerateAndChangePassphrase(t *testing.T) {
	const first, second = "first long passphrase", "second long passphrase"
	v, err := vault.Open(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	defer v.Close()
	if err := v.Setup(first); err != nil {
		t.Fatal(err)
	}
	screen := tcell.NewSimulationScreen("UTF-8")
	if err := screen.Init(); err != nil {
		t.Fatal(err)
	}
	defer screen.Fini()
	clip := &fakeClipboard{}
	ui := terminalUI{term: screen, vault: v, clip: clip}
	ui.showHome()
	key := func(k tcell.Key, r rune) bool { return ui.key(tcell.NewEventKey(k, r, tcell.ModNone)) }
	submit := func(value string) { ui.input.set(value); ui.submit() }

	key(tcell.KeyRune, 'n')
	for _, r := range "email" {
		key(tcell.KeyRune, r)
	}
	key(tcell.KeyEnter, 0)
	key(tcell.KeyTab, 0)
	key(tcell.KeyCtrlG, 0)
	key(tcell.KeyUp, 0)
	want := string(ui.form.fields[passwordField].text)
	if len(want) != vault.DefaultGenerated+1 {
		t.Fatalf("generated length: %d", len(want))
	}
	key(tcell.KeyCtrlS, 0)
	if got, _ := v.Get("email"); got.Password != want {
		t.Fatal("generated password not saved")
	}

	key(tcell.KeyEnter, 0)
	key(tcell.KeyRune, 'c')
	stale := clipboardExpired(ui.copyID)
	key(tcell.KeyRune, 'c')
	ui.expireClipboard(stale)
	if clip.text != want || ui.revealed {
		t.Fatal("copy failed or an old timer cleared it")
	}
	ui.expireClipboard(clipboardExpired(ui.copyID))
	if clip.text != "" {
		t.Fatal("clipboard not cleared")
	}
	key(tcell.KeyRune, 'c')
	clip.text = "something else"
	ui.clearClipboard()
	if clip.text != "something else" {
		t.Fatal("cleared unrelated content")
	}
	key(tcell.KeyEscape, 0)

	key(tcell.KeyRune, 'c')
	submit(second)
	if ui.page != currentPassphrase {
		t.Fatal("accepted a wrong current passphrase")
	}
	submit(first)
	if key(tcell.KeyEscape, 0) || ui.page != home || ui.changing {
		t.Fatal("cancelling the change did not return home")
	}
	key(tcell.KeyRune, 'c')
	submit(first)
	submit(second)
	submit(second)
	if ui.page != home {
		t.Fatal(ui.notice)
	}
	if ok, err := v.Verify(second); err != nil || !ok {
		t.Fatal("passphrase not changed", err)
	}
}

func newTestUI(t *testing.T) (*terminalUI, func(tcell.Key, rune) bool) {
	t.Helper()
	v, err := vault.Open(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(v.Close)
	if err := v.Setup("correct long passphrase"); err != nil {
		t.Fatal(err)
	}
	screen := tcell.NewSimulationScreen("UTF-8")
	if err := screen.Init(); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(screen.Fini)
	ui := &terminalUI{term: screen, vault: v, clip: &fakeClipboard{}}
	ui.showHome()
	return ui, func(k tcell.Key, r rune) bool {
		quit := ui.key(tcell.NewEventKey(k, r, tcell.ModNone))
		ui.draw() // Every state must be drawable.
		return quit
	}
}

func TestEditKeepsDataAndSearch(t *testing.T) {
	ui, key := newTestUI(t)
	entry := vault.Entry{Username: "ana", Password: "secret", URL: "https://x.example", Notes: "one\r\ntwo\tcol\n"}
	if err := ui.vault.Put("", "Café", entry); err != nil {
		t.Fatal(err)
	}
	if err := ui.vault.Put("", "Bank", vault.Entry{Password: "p"}); err != nil {
		t.Fatal(err)
	}
	ui.showHome()
	key(tcell.KeyRune, '/')
	for _, r := range "cafe" {
		key(tcell.KeyRune, r)
	}
	if len(ui.names) != 1 || ui.names[0] != "Café" {
		t.Fatalf("search: %q", ui.names)
	}
	key(tcell.KeyEnter, 0)
	key(tcell.KeyRune, 'e')
	key(tcell.KeyRune, '2')
	key(tcell.KeyEscape, 0)
	if ui.page != editEntry {
		t.Fatal("discarded changes without warning")
	}
	key(tcell.KeyCtrlS, 0)
	if got, _ := ui.vault.Get("Café2"); got != entry || ui.name != "Café2" || len(ui.names) != 2 {
		t.Fatalf("changed more than the name: %+v", got)
	}

	key(tcell.KeyRune, 'e')
	key(tcell.KeyBacktab, 0)
	for _, e := range []*tcell.EventKey{
		tcell.NewEventKey(tcell.KeyRune, 'q', 0), tcell.NewEventKey(tcell.KeyEnter, 0, 0),
	} {
		ui.paste(e)
	}
	key(tcell.KeyDown, 0)
	key(tcell.KeyUp, 0)
	key(tcell.KeyCtrlS, 0)
	if got, _ := ui.vault.Get("Café2"); got.Notes != "q\n"+entry.Notes {
		t.Fatalf("notes: %q", got.Notes)
	}
	for _, size := range [][2]int{{1, 1}, {10, 4}, {80, 24}} {
		ui.term.(tcell.SimulationScreen).SetSize(size[0], size[1])
		for _, p := range []page{login, home, detail, editEntry, importCSV, confirmDelete} {
			ui.page = p
			ui.draw()
		}
	}
}

func TestIdleLock(t *testing.T) {
	ui, key := newTestUI(t)
	if err := ui.vault.Put("", "email", vault.Entry{Password: "p"}); err != nil {
		t.Fatal(err)
	}
	run := func(events ...tcell.Event) {
		for _, e := range append(events, tcell.NewEventInterrupt(quitRequest{})) {
			if err := ui.term.PostEvent(e); err != nil {
				t.Fatal(err)
			}
		}
		ui.loop()
	}
	ui.showHome()
	ui.lastActivity = time.Now().Add(-lockTimeout + time.Minute)
	run(tcell.NewEventInterrupt(idleCheck{}))
	if !ui.vault.Unlocked() {
		t.Fatal("locked too early")
	}
	key(tcell.KeyRune, 'n')
	key(tcell.KeyRune, 'x')
	ui.lastActivity = time.Now().Add(-lockTimeout)
	run(tcell.NewEventKey(tcell.KeyRune, 'y', tcell.ModNone))
	if ui.vault.Unlocked() || ui.page != login || len(ui.names) != 0 || ui.form.dirty() || len(ui.input.text) != 0 {
		t.Fatal("not locked, or data left on screen")
	}
	ui.input.set("correct long passphrase")
	ui.submit()
	if ui.page != home || len(ui.names) != 1 {
		t.Fatal(ui.notice)
	}
	key(tcell.KeyRune, 'l')
	if ui.vault.Unlocked() || ui.page != login {
		t.Fatal("the key did not lock")
	}
}

func TestWrap(t *testing.T) {
	f := field{text: []rune("abcd\r\nñ漢e\u0301\n")}
	rows := wrap(f.text, 3)
	var got []string
	for _, s := range rows {
		got = append(got, string(f.text[s.start:s.end]))
	}
	if strings.Join(got, "|") != "abc|d|ñ漢|e\u0301|" {
		t.Fatalf("%q", got)
	}
	f.cursor = 2
	for f.moveRow(1, 3) {
	}
	if f.cursor != len(f.text) {
		t.Fatalf("cursor %d", f.cursor)
	}
}

func TestMoveOldData(t *testing.T) {
	base := t.TempDir()
	old, dir := filepath.Join(base, "boveda"), filepath.Join(base, "termvault")
	if err := moveOldData(old, dir); err != nil {
		t.Fatal("fresh install", err)
	}
	v, err := vault.Open(old)
	if err != nil {
		t.Fatal(err)
	}
	defer v.Close()
	if err := os.WriteFile(filepath.Join(old, "vault.bin"), []byte("data"), 0600); err != nil {
		t.Fatal(err)
	}
	if moveOldData(old, dir) == nil {
		t.Fatal("moved a vault in use")
	}
	v.Close()
	if err := moveOldData(old, dir); err != nil {
		t.Fatal(err)
	}
	if data, _ := os.ReadFile(filepath.Join(dir, "vault.bin")); string(data) != "data" {
		t.Fatal("data not moved")
	}
	// An existing new directory always wins.
	if err := os.Mkdir(old, 0700); err != nil {
		t.Fatal(err)
	}
	if err := moveOldData(old, dir); err != nil {
		t.Fatal(err)
	}
	if _, err := os.Stat(old); err != nil {
		t.Fatal("replaced the current directory")
	}
}
