package main

import (
	"strings"
	"testing"

	"boveda/internal/vault"
	"github.com/gdamore/tcell/v2"
)

func TestHomeColumnsAfterResize(t *testing.T) {
	screen := tcell.NewSimulationScreen("UTF-8")
	if err := screen.Init(); err != nil {
		t.Fatal(err)
	}
	defer screen.Fini()
	ui := terminalUI{term: screen, page: home, names: []string{"correo"}}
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
		if !strings.Contains(left.String(), "Nueva entrada") || !strings.Contains(right.String(), "correo") {
			t.Fatalf("columnas incorrectas a %d celdas: %q | %q", width, left.String(), right.String())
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
	submit := func(value string) { ui.input = []rune(value); ui.submit() }
	submit("frase correcta larga")
	submit("frase equivocada larga")
	if ui.page != createPassphrase {
		t.Fatal("se aceptaron frases distintas")
	}
	submit("frase correcta larga")
	submit("frase correcta larga")
	if ui.page != home {
		t.Fatal(ui.notice)
	}
	if err := v.Put("correo", "valor"); err != nil {
		t.Fatal(err)
	}
	v.Lock()
	ui = terminalUI{vault: v, page: login}
	submit("frase equivocada larga")
	if ui.page != login || len(ui.names) > 0 {
		t.Fatal("acceso con frase incorrecta")
	}
	submit("frase correcta larga")
	if ui.page != home || len(ui.names) != 1 {
		t.Fatal(ui.notice)
	}
	key := func(k tcell.Key, r rune) { ui.key(tcell.NewEventKey(k, r, tcell.ModNone)) }
	key(tcell.KeyEnter, 0)
	key(tcell.KeyRune, 'b')
	key(tcell.KeyEscape, 0)
	if _, ok := v.Get("correo"); ui.page != detail || !ok {
		t.Fatal("falló la cancelación")
	}
	key(tcell.KeyRune, 'b')
	key(tcell.KeyRune, 's')
	if ui.page != home || len(ui.names) != 0 {
		t.Fatal("falló el borrado")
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
	const first, second = "primera frase larga", "segunda frase larga"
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
	submit := func(value string) { ui.input = []rune(value); ui.submit() }

	key(tcell.KeyRune, 'n')
	submit("correo")
	key(tcell.KeyCtrlG, 0)
	key(tcell.KeyUp, 0)
	if len(ui.input) != vault.DefaultGenerated+1 {
		t.Fatalf("longitud generada: %d", len(ui.input))
	}
	want := string(ui.input)
	key(tcell.KeyEnter, 0)
	if got, _ := v.Get("correo"); got != want {
		t.Fatal("no se guardó la contraseña generada")
	}

	key(tcell.KeyEnter, 0)
	key(tcell.KeyRune, 'c')
	stale := clipboardExpired(ui.copyID)
	key(tcell.KeyRune, 'c')
	ui.expireClipboard(stale)
	if clip.text != want || ui.revealed {
		t.Fatal("falló la copia o venció con el temporizador anterior")
	}
	ui.expireClipboard(clipboardExpired(ui.copyID))
	if clip.text != "" {
		t.Fatal("no se borró el portapapeles")
	}
	key(tcell.KeyRune, 'c')
	clip.text = "otra cosa"
	ui.clearClipboard()
	if clip.text != "otra cosa" {
		t.Fatal("se borró contenido ajeno")
	}
	key(tcell.KeyEscape, 0)

	key(tcell.KeyRune, 'c')
	submit(second)
	if ui.page != currentPassphrase {
		t.Fatal("se aceptó una frase actual incorrecta")
	}
	submit(first)
	if key(tcell.KeyEscape, 0) || ui.page != home || ui.changing {
		t.Fatal("cancelar el cambio no volvió a la lista")
	}
	key(tcell.KeyRune, 'c')
	submit(first)
	submit(second)
	submit(second)
	if ui.page != home {
		t.Fatal(ui.notice)
	}
	if ok, err := v.Verify(second); err != nil || !ok {
		t.Fatal("no cambió la frase", err)
	}
}
