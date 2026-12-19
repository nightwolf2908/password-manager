package main

import (
	"fmt"
	"slices"
	"sort"
	"strings"
	"unicode"

	"boveda/internal/vault"
	"github.com/gdamore/tcell/v2"
	"github.com/rivo/uniseg"
)

type page int

const (
	login page = iota
	createPIN
	confirmPIN
	confirmDelete
	home
	detail
	entryName
	entryPassword
)

type terminalUI struct {
	term                   tcell.Screen
	vault                  *vault.Vault
	page                   page
	revealed, editing      bool
	name, notice           string
	importPaths            []string
	pendingPIN             []rune
	input                  []rune
	cursor                 int
	names                  []string
	selected, detailOffset int
}

var (
	normal = tcell.StyleDefault
	muted  = normal.Dim(true)
	strong = normal.Bold(true)
)

func (u *terminalUI) loop() {
	pasting := false
	for {
		if !pasting {
			u.draw()
		}
		switch e := u.term.PollEvent().(type) {
		case *tcell.EventResize:
			u.term.Sync()
		case *tcell.EventPaste:
			pasting = e.Start()
		case *tcell.EventKey:
			if pasting {
				if u.typing() && e.Key() == tcell.KeyRune && !unicode.IsControl(e.Rune()) {
					u.insert(e.Rune())
				}
				continue
			}
			if e.Key() == tcell.KeyCtrlC || u.key(e) {
				return
			}
		case nil:
			return
		}
	}
}

func (u *terminalUI) typing() bool {
	return u.page == login || u.page == createPIN || u.page == confirmPIN || u.page == entryName || u.page == entryPassword
}

func (u *terminalUI) insert(r rune) {
	u.input = slices.Insert(u.input, u.cursor, r)
	u.cursor++
}

func (u *terminalUI) resetInput() {
	clear(u.input)
	u.input = nil
	u.cursor = 0
	u.notice = ""
}

func (u *terminalUI) afterLoad() {
	err := u.vault.ImportDocument(u.importPaths...)
	u.showHome()
	if err != nil {
		u.notice = "Error al importar: " + err.Error()
	}
}

func (u *terminalUI) showHome() {
	u.resetInput()
	u.names = u.vault.Names()
	u.selected = min(u.selected, max(0, len(u.names)-1))
	u.page = home
	u.revealed = false
	u.detailOffset = 0
	u.name = ""
}

func (u *terminalUI) key(e *tcell.EventKey) bool {
	if u.typing() {
		switch e.Key() {
		case tcell.KeyEscape:
			switch u.page {
			case login, createPIN, confirmPIN:
				clear(u.pendingPIN)
				u.resetInput()
				return true
			default:
				u.showHome()
			}
		case tcell.KeyBackspace, tcell.KeyBackspace2:
			if u.cursor > 0 {
				u.cursor--
				u.input = slices.Delete(u.input, u.cursor, u.cursor+1)
			}
		case tcell.KeyDelete:
			if u.cursor < len(u.input) {
				u.input = slices.Delete(u.input, u.cursor, u.cursor+1)
			}
		case tcell.KeyLeft:
			u.cursor = max(0, u.cursor-1)
		case tcell.KeyRight:
			u.cursor = min(len(u.input), u.cursor+1)
		case tcell.KeyHome:
			u.cursor = 0
		case tcell.KeyEnd:
			u.cursor = len(u.input)
		case tcell.KeyCtrlU:
			u.resetInput()
		case tcell.KeyEnter:
			u.submit()
		case tcell.KeyRune:
			if !unicode.IsControl(e.Rune()) {
				u.insert(e.Rune())
			}
		}
		return false
	}
	if u.page == confirmDelete {
		if e.Key() == tcell.KeyEscape {
			u.page = detail
			u.notice = ""
		}
		if e.Key() == tcell.KeyRune && e.Rune() == 's' {
			if err := u.vault.Delete(u.name); err != nil {
				u.notice = err.Error()
			} else {
				u.showHome()
				u.notice = "Clave borrada."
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
			case 'b':
				u.page = confirmDelete
				u.revealed = false
				u.notice = ""
			case 'm':
				u.revealed = !u.revealed
				u.detailOffset = 0
			case 'e':
				u.page = entryPassword
				u.editing = true
				u.revealed = false
			}
		}
		return false
	}
	switch e.Key() {
	case tcell.KeyUp:
		u.selected = max(0, u.selected-1)
	case tcell.KeyDown:
		u.selected = min(max(0, len(u.names)-1), u.selected+1)
	case tcell.KeyEnter:
		if len(u.names) > 0 {
			u.name = u.names[u.selected]
			u.page = detail
		}
	case tcell.KeyRune:
		switch e.Rune() {
		case 'n':
			u.editing = false
			u.page = entryName
		case 'q':
			return true
		}
	}
	return false
}

func (u *terminalUI) submit() {
	value := string(u.input)
	u.resetInput()
	var err error
	switch u.page {
	case createPIN:
		if !vault.ValidPIN(value) {
			u.notice = "Usa al menos 6 dígitos."
			return
		}
		u.pendingPIN = []rune(value)
		u.page = confirmPIN
	case confirmPIN:
		matches := value == string(u.pendingPIN)
		clear(u.pendingPIN)
		u.pendingPIN = nil
		u.page = createPIN
		if !matches {
			u.notice = "Los PIN no coinciden. Vuelve a crearlo."
			return
		}
		err = u.vault.Setup(value)
		if err == nil {
			u.afterLoad()
		}
	case login:
		err = u.vault.Unlock(value)
		if err == nil {
			u.afterLoad()
		}
	case entryName:
		name := strings.TrimSpace(value)
		if name == "" {
			u.notice = "Escribe un nombre para la clave."
			return
		}
		if _, exists := u.vault.Get(name); exists {
			u.notice = "Esa clave ya existe."
			return
		}
		u.name = name
		u.page = entryPassword
	case entryPassword:
		name := u.name
		err = u.vault.Put(name, value)
		if err == nil {
			u.showHome()
			u.selected = sort.SearchStrings(u.names, name)
		}
	}
	if err != nil {
		u.notice = err.Error()
	}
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
	case login, createPIN, confirmPIN, entryName, entryPassword:
		u.drawPrompt(w, h)
	case confirmDelete:
		u.line(1, 1, w-2, "¿Borrar esta clave?", strong)
		u.line(1, 3, w-2, u.name, normal)
		u.line(1, 5, w-2, "s borrar · Esc cancelar", muted)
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
	title, help := "PIN de inicio de sesión", "Enter desbloquear · Esc salir"
	switch u.page {
	case createPIN:
		title = "Crea tu PIN (mínimo 6 dígitos)"
		help = "Enter continuar · Esc salir"
	case confirmPIN:
		title = "Confirma tu PIN"
		help = "Enter guardar · Esc salir"
	case entryName:
		title = "Nombre de la clave"
		help = "Enter continuar · Esc cancelar"
	case entryPassword:
		title = "Contraseña"
		help = "Enter guardar · Esc cancelar"
		if u.editing {
			title = "Nueva contraseña"
		}
	}
	u.line(x, y, width, "╭─ Bóveda "+strings.Repeat("─", max(0, width-11))+"╮", muted)
	u.line(x+2, y+2, width-4, title, strong)
	u.line(x+1, y+3, 2, "›", strong)
	before := strings.Repeat("•", u.cursor)
	after := strings.Repeat("•", len(u.input)-u.cursor)
	if u.page == entryName {
		before, after = string(u.input[:u.cursor]), string(u.input[u.cursor:])
	}
	available := max(0, width-5)
	g := uniseg.NewGraphemes(before)
	original := before
	for extra := uniseg.StringWidth(before) - available; extra > 0 && g.Next(); {
		extra -= g.Width()
		_, end := g.Positions()
		before = original[end:]
	}
	u.line(x+3, y+3, available, before+after, normal)
	cx := x + 3 + uniseg.StringWidth(before)
	if cx < w && y+3 < h {
		u.term.ShowCursor(cx, y+3)
	}
	u.line(x, y+4, width, "╰"+strings.Repeat("─", max(0, width-2))+"╯", muted)
	if u.notice != "" {
		help = u.notice
	}
	u.line(x+1, y+6, width-2, help, muted)
}

func (u *terminalUI) drawHome(w, h int) {
	left := min(3, w/12)
	right := max(left+1, w/2)
	y := min(2, h/8)
	u.line(left, y, right-left-1, "›_ Bóveda", strong)
	u.line(right, y, w-right, fmt.Sprintf("Mis claves · %d", len(u.names)), strong)
	row := y + 2
	actions := []string{"n  Nueva entrada", "q  Salir"}
	for i, text := range actions {
		u.line(left, row+i, right-left-1, text, muted)
	}
	for i := y; i < min(h-2, row+max(len(actions), min(len(u.names), h))); i++ {
		u.line(right-2, i, 1, "│", muted)
	}
	if len(u.names) == 0 {
		u.line(right, row, w-right, "Sin entradas", muted)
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
	u.line(right, h-1, w-right, "↑↓ elegir · Enter abrir", muted)
}

func (u *terminalUI) drawDetail(w, h int) {
	x := min(3, w/12)
	width := max(1, w-2*x)
	u.line(x, 1, width, "›_ "+u.name, strong)
	u.line(x, 3, width, "Valor", muted)
	action := "m mostrar"
	if u.revealed {
		action = "m ocultar"
		value, _ := u.vault.Get(u.name)
		rows := []string{""}
		used := 0
		g := uniseg.NewGraphemes(value)
		start := 0
		for g.Next() {
			a, end := g.Positions()
			if strings.ContainsAny(g.Str(), "\r\n") {
				rows[len(rows)-1] = value[start:a]
				rows = append(rows, "")
				start = end
				used = 0
				continue
			}
			if used > 0 && used+g.Width() > width {
				rows[len(rows)-1] = value[start:a]
				rows = append(rows, "")
				start = a
				used = 0
			}
			used += g.Width()
		}
		rows[len(rows)-1] = value[start:]
		count := max(1, h-6)
		u.detailOffset = min(u.detailOffset, max(0, len(rows)-count))
		for i := u.detailOffset; i < min(len(rows), u.detailOffset+count); i++ {
			u.line(x, 4+i-u.detailOffset, width, rows[i], normal)
		}
		if len(rows) > count {
			action += " · ↑↓ desplazar"
		}
	} else {
		u.line(x, 4, width, "••••••••", normal)
	}
	u.line(x, h-1, width, action+" · e editar · b borrar · Esc volver", muted)
}
