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
	ui := terminalUI{vault: v, page: createPIN}
	submit := func(value string) { ui.input = []rune(value); ui.submit() }
	submit("123456")
	submit("123457")
	if ui.page != createPIN {
		t.Fatal("se aceptaron PIN distintos")
	}
	submit("123456")
	submit("123456")
	if ui.page != home {
		t.Fatal(ui.notice)
	}
	if err := v.Put("correo", "valor"); err != nil {
		t.Fatal(err)
	}
	v.Lock()
	ui = terminalUI{vault: v, page: login}
	submit("123457")
	if ui.page != login || len(ui.names) > 0 {
		t.Fatal("acceso con PIN incorrecto")
	}
	submit("123456")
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
