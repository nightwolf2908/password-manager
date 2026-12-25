package main

import (
	"slices"
	"unicode"

	"github.com/gdamore/tcell/v2"
	"github.com/rivo/uniseg"
)

// field is an editable text buffer; the cursor counts runes.
type field struct {
	text   []rune
	cursor int
}

func (f *field) reset() {
	clear(f.text)
	*f = field{}
}

func (f *field) set(text string) {
	f.reset()
	f.text = []rune(text)
	f.cursor = len(f.text)
}

func (f *field) insert(r rune) {
	f.text = slices.Insert(f.text, f.cursor, r)
	f.cursor++
}

func (f *field) lineStart() int {
	i := f.cursor
	for i > 0 && f.text[i-1] != '\n' {
		i--
	}
	return i
}

// key handles editing keys and reports whether the text changed.
func (f *field) key(e *tcell.EventKey) bool {
	switch e.Key() {
	case tcell.KeyBackspace, tcell.KeyBackspace2:
		if f.cursor > 0 {
			f.cursor--
			f.text = slices.Delete(f.text, f.cursor, f.cursor+1)
			return true
		}
	case tcell.KeyDelete:
		if f.cursor < len(f.text) {
			f.text = slices.Delete(f.text, f.cursor, f.cursor+1)
			return true
		}
	case tcell.KeyCtrlU:
		start := f.lineStart()
		changed := start < f.cursor
		f.text = slices.Delete(f.text, start, f.cursor)
		f.cursor = start
		return changed
	case tcell.KeyLeft:
		f.cursor = max(0, f.cursor-1)
	case tcell.KeyRight:
		f.cursor = min(len(f.text), f.cursor+1)
	case tcell.KeyHome:
		f.cursor = f.lineStart()
	case tcell.KeyEnd:
		for f.cursor < len(f.text) && f.text[f.cursor] != '\n' {
			f.cursor++
		}
	case tcell.KeyRune:
		if !unicode.IsControl(e.Rune()) {
			f.insert(e.Rune())
			return true
		}
	}
	return false
}

// span is a displayed row, as rune indexes without the line break.
type span struct{ start, end int }

// wrap splits text at line breaks and at the given display width.
func wrap(text []rune, width int) []span {
	rows := []span{}
	start, at, used := 0, 0, 0
	g := uniseg.NewGraphemes(string(text))
	for g.Next() {
		n := len(g.Runes())
		if s := g.Str(); s == "\n" || s == "\r" || s == "\r\n" {
			rows = append(rows, span{start, at})
			at += n
			start, used = at, 0
			continue
		}
		if used > 0 && used+g.Width() > width {
			rows = append(rows, span{start, at})
			start, used = at, 0
		}
		used += g.Width()
		at += n
	}
	return append(rows, span{start, at})
}

// position locates a cursor in wrapped rows.
func position(text []rune, rows []span, cursor int) (row, column int) {
	for row+1 < len(rows) && rows[row+1].start <= cursor {
		row++
	}
	end := max(rows[row].start, min(cursor, rows[row].end))
	return row, uniseg.StringWidth(string(text[rows[row].start:end]))
}

// moveRow moves the cursor vertically, or reports false at the first or last row.
func (f *field) moveRow(delta, width int) bool {
	rows := wrap(f.text, width)
	row, column := position(f.text, rows, f.cursor)
	row += delta
	if row < 0 || row >= len(rows) {
		return false
	}
	f.cursor = rows[row].start
	used := 0
	g := uniseg.NewGraphemes(string(f.text[rows[row].start:rows[row].end]))
	for g.Next() {
		if used += g.Width(); used > column {
			break
		}
		f.cursor += len(g.Runes())
	}
	return true
}
