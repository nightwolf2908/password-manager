package main

import (
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"time"
	"unicode"

	"github.com/gdamore/tcell/v2"
	"github.com/rivo/uniseg"
	"termvault/internal/vault"
)

type page int

const (
	login page = iota
	createPassphrase
	confirmPassphrase
	currentPassphrase
	confirmDelete
	home
	detail
	editEntry
	importCSV
)

// lockTimeout is how long an unlocked vault may go without a key press.
const lockTimeout = 5 * time.Minute

type terminalUI struct {
	term                   tcell.Screen
	vault                  *vault.Vault
	page                   page
	revealed, changing     bool
	searching              bool
	form                   entryForm
	clip                   clipboard
	lastActivity           time.Time
	copied                 string
	copyID                 int
	name, notice           string
	importPaths            []string
	pending                []rune
	input, query           field
	names                  []string
	selected, detailOffset int
}

var (
	normal = tcell.StyleDefault
	muted  = normal.Dim(true)
	strong = normal.Bold(true)
)

func (u *terminalUI) loop() {
	defer u.clearClipboard()
	if u.lastActivity.IsZero() {
		u.lastActivity = time.Now()
	}
	pasting, afterCR := false, false
	for {
		if !pasting {
			u.draw()
		}
		event := u.term.PollEvent()
		// Check before handling the event: a key must not revive an expired session.
		expired := u.vault.Unlocked() && u.idle(time.Now()) >= lockTimeout
		if expired {
			u.lock("Locked after inactivity.")
		}
		switch e := event.(type) {
		case *tcell.EventResize:
			u.term.Sync()
		case *tcell.EventPaste:
			pasting, afterCR = e.Start(), false
			u.lastActivity = time.Now()
		case *tcell.EventKey:
			u.lastActivity = time.Now()
			if expired {
				continue
			}
			if pasting {
				// CRLF is a single line break.
				if !(afterCR && e.Key() == tcell.KeyLF) {
					u.paste(e)
				}
				afterCR = e.Key() == tcell.KeyEnter
				continue
			}
			if e.Key() == tcell.KeyCtrlC || u.key(e) {
				return
			}
		case *tcell.EventInterrupt:
			switch data := e.Data().(type) {
			case quitRequest:
				return
			case clipboardExpired:
				u.expireClipboard(data)
			}
		case nil:
			return
		}
	}
}

// idle uses the larger of monotonic and wall time, since the monotonic clock
// stops while the computer is suspended.
func (u *terminalUI) idle(now time.Time) time.Duration {
	return max(now.Sub(u.lastActivity), now.Round(0).Sub(u.lastActivity.Round(0)))
}

func (u *terminalUI) lock(notice string) {
	u.vault.Lock()
	u.form.reset()
	u.stopSearch()
	u.showHome()
	u.selected = 0
	u.page = login
	u.notice = notice
}

// paste adds text without running shortcuts. Only notes accept line breaks and tabs.
func (u *terminalUI) paste(e *tcell.EventKey) {
	var target *field
	switch {
	case u.page == editEntry:
		target = &u.form.fields[u.form.focus]
		u.form.generated = false
		u.form.discard = false
		u.notice = ""
	case u.typing():
		target = &u.input
	case u.page == home && u.searching:
		target = &u.query
		defer u.refresh()
	default:
		return
	}
	switch e.Key() {
	case tcell.KeyRune:
		if !unicode.IsControl(e.Rune()) {
			target.insert(e.Rune())
		}
	case tcell.KeyEnter, tcell.KeyLF:
		if u.page == editEntry && u.form.focus == notesField {
			target.insert('\n')
		}
	case tcell.KeyTab:
		if u.page == editEntry && u.form.focus == notesField {
			target.insert('\t')
		}
	}
}

func (u *terminalUI) typing() bool {
	switch u.page {
	case login, createPassphrase, confirmPassphrase, currentPassphrase, importCSV:
		return true
	}
	return false
}

// quitRequest and clipboardExpired reach the loop from other goroutines as
// interrupt events, so only the loop touches the UI state. idleCheck just wakes it.
type quitRequest struct{}
type clipboardExpired int
type idleCheck struct{}

func (u *terminalUI) copy(value, missing string) {
	if value == "" {
		u.notice = missing
		return
	}
	// Invalidate the previous timer, even if this copy fails.
	u.copyID++
	// Assume the clipboard may hold the value even if the tool reports an error.
	u.copied = value
	if err := u.clip.copy(value); err != nil {
		u.clearClipboard()
		u.notice = "Could not copy: " + err.Error()
		return
	}
	u.notice = fmt.Sprintf("Copied. Clears in %d s.", int(clipboardTimeout.Seconds()))
	id, term := clipboardExpired(u.copyID), u.term
	time.AfterFunc(clipboardTimeout, func() { term.PostEvent(tcell.NewEventInterrupt(id)) })
}

func (u *terminalUI) expireClipboard(id clipboardExpired) {
	if int(id) != u.copyID || u.copied == "" {
		return
	}
	notice := "Clipboard cleared."
	if err := u.clearClipboard(); err != nil {
		notice = "Could not clear the clipboard: " + err.Error()
	}
	if u.page == home || u.page == detail {
		u.notice = notice
	}
}

func (u *terminalUI) clearClipboard() error {
	if u.copied == "" {
		return nil
	}
	err := u.clip.clear(u.copied)
	u.copied = ""
	return err
}

func (u *terminalUI) resetInput() {
	u.input.reset()
	u.notice = ""
}

func (u *terminalUI) stopSearch() {
	u.searching = false
	u.query.reset()
}

// refresh reloads the list for the current search.
func (u *terminalUI) refresh() {
	u.names = u.vault.Search(string(u.query.text))
	u.selected = min(u.selected, max(0, len(u.names)-1))
}

func (u *terminalUI) openDetail(name string) {
	u.name = name
	u.page = detail
	u.notice = ""
	u.revealed = false
	u.detailOffset = 0
}

func (u *terminalUI) afterLoad() {
	err := u.vault.ImportDocument(u.importPaths...)
	u.showHome()
	if err != nil {
		u.notice = "Import failed: " + err.Error()
	}
}

func (u *terminalUI) showHome() {
	u.resetInput()
	clear(u.pending)
	u.pending = nil
	u.changing = false
	u.refresh()
	u.page = home
	u.revealed = false
	u.detailOffset = 0
	u.name = ""
}

func (u *terminalUI) key(e *tcell.EventKey) bool {
	if u.page == editEntry {
		u.formKey(e)
		return false
	}
	if u.typing() {
		switch e.Key() {
		case tcell.KeyEscape:
			if !u.vault.Unlocked() {
				clear(u.pending)
				u.resetInput()
				return true
			}
			u.showHome()
		case tcell.KeyEnter:
			u.submit()
		default:
			u.input.key(e)
		}
		return false
	}
	if u.page == confirmDelete {
		if e.Key() == tcell.KeyEscape {
			u.page = detail
			u.notice = ""
		}
		if e.Key() == tcell.KeyRune && e.Rune() == 'y' {
			if err := u.vault.Delete(u.name); err != nil {
				u.notice = err.Error()
			} else {
				u.showHome()
				u.notice = "Entry deleted."
			}
		}
		return false
	}
	if u.page == detail {
		switch e.Key() {
		case tcell.KeyEscape:
			u.showHome()
		case tcell.KeyUp:
			u.detailOffset = max(0, u.detailOffset-1)
		case tcell.KeyDown:
			u.detailOffset++
		case tcell.KeyRune:
			switch e.Rune() {
			case 'd':
				u.page = confirmDelete
				u.revealed = false
				u.notice = ""
			case 's':
				u.revealed = !u.revealed
				u.detailOffset = 0
			case 'c':
				entry, _ := u.vault.Get(u.name)
				u.copy(entry.Password, "This entry has no password.")
			case 'u':
				entry, _ := u.vault.Get(u.name)
				u.copy(entry.Username, "This entry has no username.")
			case 'e':
				u.openForm(u.name)
			case 'l':
				u.lock("")
			}
		}
		return false
	}
	switch e.Key() {
	case tcell.KeyUp:
		u.selected = max(0, u.selected-1)
		return false
	case tcell.KeyDown:
		u.selected = min(max(0, len(u.names)-1), u.selected+1)
		return false
	case tcell.KeyEnter:
		if len(u.names) > 0 {
			u.openDetail(u.names[u.selected])
		}
		return false
	}
	if u.searching {
		if e.Key() == tcell.KeyEscape {
			u.stopSearch()
			u.refresh()
		} else if u.query.key(e) {
			u.selected = 0
			u.refresh()
		}
		return false
	}
	if e.Key() != tcell.KeyRune {
		return false
	}
	u.notice = ""
	switch e.Rune() {
	case 'n':
		u.openForm("")
	case '/':
		u.searching = true
	case 'i':
		u.page = importCSV
	case 'c':
		u.page = currentPassphrase
	case 'l':
		u.lock("")
	case 'q':
		return true
	}
	return false
}

func (u *terminalUI) submit() {
	value := string(u.input.text)
	u.resetInput()
	var err error
	switch u.page {
	case createPassphrase:
		if !vault.ValidPassphrase(value) {
			u.notice = fmt.Sprintf("Use at least %d characters.", vault.MinPassphrase)
			return
		}
		u.pending = []rune(value)
		u.page = confirmPassphrase
	case confirmPassphrase:
		matches := value == string(u.pending)
		clear(u.pending)
		u.pending = nil
		u.page = createPassphrase
		if !matches {
			u.notice = "The passphrases do not match. Try again."
			return
		}
		if u.changing {
			err = u.vault.ChangePassphrase(value)
			if err == nil {
				u.showHome()
				u.notice = "Master passphrase changed."
			}
			break
		}
		err = u.vault.Setup(value)
		if err == nil {
			u.afterLoad()
		}
	case currentPassphrase:
		var ok bool
		ok, err = u.vault.Verify(value)
		if err == nil && !ok {
			u.notice = "Wrong master passphrase."
		} else if ok {
			u.changing = true
			u.page = createPassphrase
		}
	case login:
		err = u.vault.Unlock(value)
		if err == nil {
			u.afterLoad()
		}
	case importCSV:
		added, skipped, importErr := u.vault.ImportCSV(expandPath(value))
		if importErr != nil {
			u.input.set(value) // Let the user correct the path.
			err = importErr
			break
		}
		u.showHome()
		u.notice = fmt.Sprintf("Imported: %d · duplicates: %d. Delete the CSV: it is not encrypted.", added, skipped)
	}
	if err != nil {
		u.notice = err.Error()
	}
}

// expandPath accepts a typed path or one quoted by the terminal when dropping a file.
func expandPath(path string) string {
	path = strings.TrimSpace(path)
	if len(path) > 1 && (path[0] == '\'' || path[0] == '"') && path[len(path)-1] == path[0] {
		path = path[1 : len(path)-1]
	}
	if rest, ok := strings.CutPrefix(path, "~/"); ok {
		if dir, err := os.UserHomeDir(); err == nil {
			return filepath.Join(dir, rest)
		}
	}
	return path
}

// line draws only complete grapheme clusters inside the allotted columns.
func (u *terminalUI) line(x, y, width int, text string, style tcell.Style) int {
	w, h := u.term.Size()
	if y < 0 || y >= h || x < 0 {
		return 0
	}
	used := 0
	g := uniseg.NewGraphemes(text)
	for g.Next() {
		n := g.Width()
		if n == 0 {
			continue
		}
		if used+n > min(width, w-x) {
			break
		}
		r := g.Runes()
		u.term.SetContent(x+used, y, r[0], r[1:], style)
		used += n
	}
	return used
}

func (u *terminalUI) draw() {
	u.term.Clear()
	u.term.HideCursor()
	w, h := u.term.Size()
	switch u.page {
	case login, createPassphrase, confirmPassphrase, currentPassphrase, importCSV:
		u.drawPrompt(w, h)
	case editEntry:
		u.drawForm(w, h)
	case confirmDelete:
		u.line(1, 1, w-2, "Delete this entry?", strong)
		u.line(1, 3, w-2, u.name, normal)
		u.line(1, 5, w-2, "y delete · Esc cancel", muted)
		u.line(1, 7, w-2, u.notice, normal)
	case home:
		u.drawHome(w, h)
	case detail:
		u.drawDetail(w, h)
	}
	u.term.Show()
}

func (u *terminalUI) drawPrompt(w, h int) {
	width := max(1, min(w-2, 48))
	x, y := (w-width)/2, max(0, (h-7)/2)
	title, help := "Master passphrase", "Enter unlock · Esc quit"
	switch u.page {
	case createPassphrase:
		title = fmt.Sprintf("Create a master passphrase (min. %d chars)", vault.MinPassphrase)
		help = "Enter continue · Esc quit"
		if u.changing {
			title = fmt.Sprintf("New master passphrase (min. %d chars)", vault.MinPassphrase)
			help = "Enter continue · Esc cancel"
		}
	case confirmPassphrase:
		title = "Confirm your master passphrase"
		help = "Enter save · Esc quit"
		if u.changing {
			help = "Enter save · Esc cancel"
		}
	case currentPassphrase:
		title = "Current master passphrase"
		help = "Enter continue · Esc cancel"
	case importCSV:
		title = "Path to the CSV exported from Chrome"
		help = "Enter import · Esc cancel"
	}
	u.line(x, y, width, "╭─ TermVault "+strings.Repeat("─", max(0, width-14))+"╮", muted)
	u.line(x+2, y+2, width-4, title, strong)
	u.line(x+1, y+3, 2, "›", strong)
	u.drawField(x+3, y+3, width-5, &u.input, u.page != importCSV, true)
	u.line(x, y+4, width, "╰"+strings.Repeat("─", max(0, width-2))+"╯", muted)
	if u.notice != "" {
		help = u.notice
	}
	u.line(x+1, y+6, width-2, help, muted)
}

// drawField shows the end of the text before the cursor when it does not fit.
func (u *terminalUI) drawField(x, y, width int, f *field, masked, focused bool) {
	w, h := u.term.Size()
	width = max(0, width)
	before, after := string(f.text[:f.cursor]), string(f.text[f.cursor:])
	if masked {
		before = strings.Repeat("•", f.cursor)
		after = strings.Repeat("•", len(f.text)-f.cursor)
	}
	if !focused {
		before, after = "", before+after
	}
	g := uniseg.NewGraphemes(before)
	original := before
	for extra := uniseg.StringWidth(before) - (width - 1); extra > 0 && g.Next(); {
		extra -= g.Width()
		_, end := g.Positions()
		before = original[end:]
	}
	u.line(x, y, width, before+after, normal)
	if cx := x + uniseg.StringWidth(before); focused && cx < w && y < h {
		u.term.ShowCursor(cx, y)
	}
}

func (u *terminalUI) drawHome(w, h int) {
	left := min(3, w/12)
	right := max(left+1, w/2)
	y := min(2, h/8)
	u.line(left, y, right-left-1, "›_ TermVault", strong)
	empty, help := "No entries", "↑↓ select · Enter open"
	if u.searching {
		empty, help = "No results", "↑↓ select · Enter open · Esc clear"
		u.line(right, y, 1, "/", strong)
		u.drawField(right+1, y, w-right-1, &u.query, false, true)
	} else {
		u.line(right, y, w-right, fmt.Sprintf("Entries · %d", len(u.names)), strong)
	}
	row := y + 2
	actions := []string{"n  New entry", "/  Search", "i  Import CSV", "c  Passphrase", "l  Lock", "q  Quit"}
	for i, text := range actions {
		u.line(left, row+i, right-left-1, text, muted)
	}
	for i := y; i < min(h-2, row+max(len(actions), min(len(u.names), h))); i++ {
		u.line(right-2, i, 1, "│", muted)
	}
	if len(u.names) == 0 {
		u.line(right, row, w-right, empty, muted)
	}
	count := max(1, h-row-2)
	start := max(0, u.selected-count+1)
	for i := start; i < min(len(u.names), start+count); i++ {
		style := normal
		if i == u.selected {
			u.line(right, row+i-start, 1, "›", strong)
			style = strong
		}
		u.line(right+2, row+i-start, w-right-3, u.names[i], style)
	}
	if u.notice != "" {
		u.line(left, h-2, w-left, u.notice, normal)
	}
	u.line(right, h-1, w-right, help, muted)
}

func (u *terminalUI) drawDetail(w, h int) {
	x, width := u.margins()
	u.line(x, 1, width, "›_ "+u.name, strong)
	type row struct {
		text  string
		style tcell.Style
	}
	var rows []row
	add := func(label, value string, secret bool) {
		if value == "" {
			return
		}
		rows = append(rows, row{label, muted})
		if secret && !u.revealed {
			value = "••••••••"
		}
		text := []rune(strings.ReplaceAll(value, "\t", "    "))
		for _, s := range wrap(text, width) {
			rows = append(rows, row{string(text[s.start:s.end]), normal})
		}
		rows = append(rows, row{})
	}
	entry, _ := u.vault.Get(u.name)
	add(labels[usernameField], entry.Username, false)
	add(labels[passwordField], entry.Password, true)
	add(labels[urlField], entry.URL, false)
	add(labels[notesField], entry.Notes, true)
	rows = rows[:max(0, len(rows)-1)]
	count := max(1, h-5)
	u.detailOffset = min(u.detailOffset, max(0, len(rows)-count))
	for i := u.detailOffset; i < min(len(rows), u.detailOffset+count); i++ {
		u.line(x, 3+i-u.detailOffset, width, rows[i].text, rows[i].style)
	}
	help := "c copy password · u copy username · s show · e edit · d delete · Esc"
	if u.revealed {
		help = strings.Replace(help, "s show", "s hide", 1)
	}
	if len(rows) > count {
		help = "↑↓ · " + help
	}
	u.line(x, h-2, width, u.notice, normal)
	u.line(x, h-1, width, help, muted)
}
