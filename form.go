package main

import (
	"fmt"
	"slices"
	"strings"

	"github.com/gdamore/tcell/v2"
	"termvault/internal/vault"
)

const (
	nameField = iota
	usernameField
	passwordField
	urlField
	notesField
	fieldCount
)

var labels = [fieldCount]string{"Name", "Username", "Password", "URL", "Notes"}

const labelWidth = 12

// entryForm edits a whole entry. original is empty for a new one.
type entryForm struct {
	fields    [fieldCount]field
	initial   [fieldCount]string
	focus     int
	original  string
	revealed  bool
	generated bool
	length    int
	discard   bool // Esc was pressed once with unsaved changes.
}

func (f *entryForm) reset() {
	for i := range f.fields {
		f.fields[i].reset()
	}
	*f = entryForm{}
}

func (f *entryForm) dirty() bool {
	for i := range f.fields {
		if string(f.fields[i].text) != f.initial[i] {
			return true
		}
	}
	return false
}

func (f *entryForm) move(delta int) {
	f.focus = (f.focus + delta + fieldCount) % fieldCount
	f.revealed = false
	f.generated = false
}

func (f *entryForm) generate(length int) {
	f.length = min(vault.MaxGenerated, max(vault.MinGenerated, length))
	f.fields[passwordField].set(vault.Generate(f.length))
	f.generated = true
}

func (u *terminalUI) openForm(name string) {
	u.form.reset()
	u.notice = ""
	u.revealed = false
	u.form.original = name
	if name != "" {
		e, _ := u.vault.Get(name)
		u.form.initial = [fieldCount]string{name, e.Username, e.Password, e.URL, e.Notes}
		for i, text := range u.form.initial {
			u.form.fields[i].set(text)
		}
		// Show long notes from the top.
		u.form.fields[notesField].cursor = 0
	}
	u.page = editEntry
}

func (u *terminalUI) closeForm() {
	name := u.form.original
	u.form.reset()
	u.showHome()
	if name != "" {
		u.openDetail(name)
	}
}

func (u *terminalUI) formKey(e *tcell.EventKey) {
	f := &u.form
	current := &f.fields[f.focus]
	if e.Key() != tcell.KeyEscape {
		f.discard = false
		u.notice = ""
	}
	switch e.Key() {
	case tcell.KeyEscape:
		if f.dirty() && !f.discard {
			f.discard = true
			u.notice = "Unsaved changes. Press Esc again to discard them."
			return
		}
		u.closeForm()
	case tcell.KeyCtrlS:
		u.saveForm()
	case tcell.KeyTab:
		f.move(1)
	case tcell.KeyBacktab:
		f.move(-1)
	case tcell.KeyEnter:
		if f.focus == notesField {
			current.insert('\n')
		} else {
			f.move(1)
		}
	case tcell.KeyUp, tcell.KeyDown:
		delta := 1
		if e.Key() == tcell.KeyUp {
			delta = -1
		}
		switch {
		case f.generated:
			f.generate(f.length - delta)
		case f.focus == notesField && current.moveRow(delta, u.notesWidth()):
		case f.focus+delta >= 0 && f.focus+delta < fieldCount:
			f.move(delta)
		}
	case tcell.KeyCtrlG:
		if f.focus == passwordField {
			if f.length == 0 {
				f.length = vault.DefaultGenerated
			}
			f.generate(f.length)
		}
	case tcell.KeyCtrlR:
		if f.focus == passwordField {
			f.revealed = !f.revealed
		}
	default:
		if current.key(e) {
			f.generated = false
		}
	}
}

func (u *terminalUI) saveForm() {
	text := func(i int) string { return string(u.form.fields[i].text) }
	name := strings.TrimSpace(text(nameField))
	err := u.vault.Put(u.form.original, name, vault.Entry{
		Username: strings.TrimSpace(text(usernameField)),
		Password: text(passwordField),
		URL:      strings.TrimSpace(text(urlField)),
		Notes:    text(notesField),
	})
	if err != nil {
		u.notice = "Not saved: " + err.Error()
		return
	}
	edited := u.form.original != ""
	u.form.reset()
	u.stopSearch() // The saved entry may not match the search.
	u.showHome()
	u.selected = max(0, slices.Index(u.names, name))
	if edited {
		u.openDetail(name)
	}
	u.notice = "Entry saved."
}

// margins returns the left column and usable width of full-screen pages.
func (u *terminalUI) margins() (x, width int) {
	w, _ := u.term.Size()
	x = min(3, w/12)
	return x, max(1, w-2*x)
}

// notesWidth keeps a free column for the cursor.
func (u *terminalUI) notesWidth() int {
	_, width := u.margins()
	return max(1, width-1)
}

func (u *terminalUI) drawForm(w, h int) {
	x, width := u.margins()
	f := &u.form
	title := "New entry"
	if f.original != "" {
		title = "Edit · " + f.original
	}
	u.line(x, 1, width, "›_ "+title, strong)
	for i := range f.fields {
		style := muted
		if i == f.focus {
			style = strong
		}
		u.line(x, 3+i, labelWidth, labels[i], style)
		if i != notesField {
			masked := i == passwordField && !f.revealed
			u.drawField(x+labelWidth, 3+i, width-labelWidth, &f.fields[i], masked, i == f.focus)
		}
	}
	notes := &f.fields[notesField]
	rows := wrap(notes.text, u.notesWidth())
	row, column := 0, 0
	if f.focus == notesField {
		row, column = position(notes.text, rows, notes.cursor)
	}
	top := 4 + notesField
	count := max(1, h-2-top)
	offset := max(0, row-count+1)
	for i := offset; i < min(len(rows), offset+count); i++ {
		u.line(x, top+i-offset, width, string(notes.text[rows[i].start:rows[i].end]), normal)
	}
	if f.focus == notesField && top+row-offset < h {
		u.term.ShowCursor(x+column, top+row-offset)
	}
	help := "^S save · Tab next · Esc cancel"
	if f.focus == passwordField {
		help = "^G generate · ^R show/hide · " + help
		if f.generated {
			help = fmt.Sprintf("%d characters · ↑↓ length · ^R show/hide · ^S save", f.length)
		}
	}
	u.line(x, h-2, width, u.notice, normal)
	u.line(x, h-1, width, help, muted)
}
