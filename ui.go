package main

import (
	"fmt"
	"slices"
	"sort"
	"strings"
	"time"
	"unicode"

	"boveda/internal/vault"
	"github.com/gdamore/tcell/v2"
	"github.com/rivo/uniseg"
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
	entryName
	entryPassword
)

type terminalUI struct {
	term                   tcell.Screen
	vault                  *vault.Vault
	page                   page
	revealed, editing      bool
	changing, generated    bool
	length                 int
	clip                   clipboard
	copied                 string
	copyID                 int
	name, notice           string
	importPaths            []string
	pending                []rune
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
	defer u.clearClipboard()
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

func (u *terminalUI) typing() bool {
	switch u.page {
	case login, createPassphrase, confirmPassphrase, currentPassphrase, entryName, entryPassword:
		return true
	}
	return false
}

// quitRequest and clipboardExpired reach the loop from other goroutines as
// interrupt events, so only the loop touches the UI state.
type quitRequest struct{}
type clipboardExpired int

func (u *terminalUI) copyValue() {
	value, ok := u.vault.Get(u.name)
	if !ok {
		return
	}
	// Invalidate the previous timer, even if this copy fails.
	u.copyID++
	// Assume the clipboard may hold the value even if the tool reports an error.
	u.copied = value
	if err := u.clip.copy(value); err != nil {
		u.clearClipboard()
		u.notice = "No se pudo copiar: " + err.Error()
		return
	}
	u.notice = fmt.Sprintf("Copiada. Se borrará en %d s.", int(clipboardTimeout.Seconds()))
	id, term := clipboardExpired(u.copyID), u.term
	time.AfterFunc(clipboardTimeout, func() { term.PostEvent(tcell.NewEventInterrupt(id)) })
}

func (u *terminalUI) expireClipboard(id clipboardExpired) {
	if int(id) != u.copyID || u.copied == "" {
		return
	}
	notice := "Portapapeles borrado."
	if err := u.clearClipboard(); err != nil {
		notice = "No se pudo borrar el portapapeles: " + err.Error()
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

func (u *terminalUI) generate(length int) {
	u.resetInput()
	u.length = min(vault.MaxGenerated, max(vault.MinGenerated, length))
	u.input = []rune(vault.Generate(u.length))
	u.cursor = len(u.input)
	u.generated = true
}

func (u *terminalUI) insert(r rune) {
	u.generated = false
	u.input = slices.Insert(u.input, u.cursor, r)
	u.cursor++
}

func (u *terminalUI) resetInput() {
	clear(u.input)
	u.input = nil
	u.cursor = 0
	u.notice = ""
	u.generated = false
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
	clear(u.pending)
	u.pending = nil
	u.changing = false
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
			locked := u.page == login || (!u.changing && (u.page == createPassphrase || u.page == confirmPassphrase))
			if locked {
				clear(u.pending)
				u.resetInput()
				return true
			}
			u.showHome()
		case tcell.KeyBackspace, tcell.KeyBackspace2:
			if u.cursor > 0 {
				u.generated = false
				u.cursor--
				u.input = slices.Delete(u.input, u.cursor, u.cursor+1)
			}
		case tcell.KeyDelete:
			if u.cursor < len(u.input) {
				u.generated = false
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
		case tcell.KeyCtrlG:
			if u.page == entryPassword {
				if u.length == 0 {
					u.length = vault.DefaultGenerated
				}
				u.generate(u.length)
			}
		case tcell.KeyUp:
			if u.generated {
				u.generate(u.length + 1)
			}
		case tcell.KeyDown:
			if u.generated {
				u.generate(u.length - 1)
			}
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
			case 'c':
				u.copyValue()
			case 'e':
				u.notice = ""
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
			u.notice = ""
		}
	case tcell.KeyRune:
		switch e.Rune() {
		case 'n':
			u.editing = false
			u.notice = ""
			u.page = entryName
		case 'c':
			u.notice = ""
			u.page = currentPassphrase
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
	case createPassphrase:
		if !vault.ValidPassphrase(value) {
			u.notice = fmt.Sprintf("Usa al menos %d caracteres.", vault.MinPassphrase)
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
			u.notice = "Las frases no coinciden. Vuelve a crearla."
			return
		}
		if u.changing {
			err = u.vault.ChangePassphrase(value)
			if err == nil {
				u.showHome()
				u.notice = "Frase maestra cambiada."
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
			u.notice = "Frase maestra incorrecta."
		} else if ok {
			u.changing = true
			u.page = createPassphrase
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
	case login, createPassphrase, confirmPassphrase, currentPassphrase, entryName, entryPassword:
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
	title, help := "Frase maestra", "Enter desbloquear · Esc salir"
	switch u.page {
	case createPassphrase:
		title = fmt.Sprintf("Crea tu frase maestra (mínimo %d caracteres)", vault.MinPassphrase)
		help = "Enter continuar · Esc salir"
		if u.changing {
			title = fmt.Sprintf("Nueva frase maestra (mínimo %d)", vault.MinPassphrase)
			help = "Enter continuar · Esc cancelar"
		}
	case confirmPassphrase:
		title = "Confirma tu frase maestra"
		help = "Enter guardar · Esc salir"
		if u.changing {
			help = "Enter guardar · Esc cancelar"
		}
	case currentPassphrase:
		title = "Frase maestra actual"
		help = "Enter continuar · Esc cancelar"
	case entryName:
		title = "Nombre de la clave"
		help = "Enter continuar · Esc cancelar"
	case entryPassword:
		title = "Contraseña"
		help = "Enter guardar · ^G generar · Esc cancelar"
		if u.generated {
			help = fmt.Sprintf("%d caracteres · ↑↓ longitud · Enter guardar", u.length)
		}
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
	actions := []string{"n  Nueva entrada", "c  Cambiar frase", "q  Salir"}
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
	if u.notice != "" {
		u.line(x, h-2, width, u.notice, normal)
	}
	u.line(x, h-1, width, action+" · c copiar · e editar · b borrar · Esc volver", muted)
}
