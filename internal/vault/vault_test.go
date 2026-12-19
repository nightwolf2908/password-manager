package vault

import (
	"bytes"
	"crypto/pbkdf2"
	"crypto/sha256"
	"errors"
	"os"
	"path/filepath"
	"testing"
)

func openTest(t *testing.T, dir string) *Vault {
	t.Helper()
	v, err := Open(dir)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(v.Close)
	return v
}

func TestLocalVaultAndImport(t *testing.T) {
	dir := t.TempDir()
	v := openTest(t, dir)
	if err := v.Setup("012345"); err != nil {
		t.Fatal(err)
	}
	if other, err := Open(dir); err == nil {
		other.Close()
		t.Fatal("dos sesiones")
	}
	if err := v.Put("Datos personales", "anterior"); err != nil {
		t.Fatal(err)
	}
	doc := filepath.Join(dir, "test.txt")
	const body = "línea uno\r\n\n  línea dos\tcon espacios\n"
	if err := os.WriteFile(doc, []byte(body), 0600); err != nil {
		t.Fatal(err)
	}
	if err := v.ImportDocument(doc); err != nil {
		t.Fatal(err)
	}
	v.Lock()
	if err := v.Unlock("012345"); err != nil {
		t.Fatal(err)
	}
	if err := v.ImportDocument(doc); err != nil {
		t.Fatal(err)
	}
	if len(v.Names()) != 2 {
		t.Fatal("importación duplicada")
	}
	if s, _ := v.Get("Datos personales (2)"); s != body {
		t.Fatal("importación incompleta")
	}
	data, err := os.ReadFile(v.path)
	if err != nil {
		t.Fatal(err)
	}
	if bytes.Contains(data, []byte("nea dos")) {
		t.Fatal("valor visible en disco")
	}
	info, err := os.Stat(v.path)
	if err != nil || info.Mode().Perm() != 0600 {
		t.Fatal("permisos", err)
	}
	data[len(data)-1] ^= 1
	if err = os.WriteFile(v.path, data, 0600); err != nil {
		t.Fatal(err)
	}
	if err = v.Unlock("012345"); err == nil {
		t.Fatal("alteración no detectada")
	}
}

func TestLegacyMigration(t *testing.T) {
	v := openTest(t, t.TempDir())
	prefix := append([]byte(legacyHeader), make([]byte, saltSize)...)
	key, err := pbkdf2.Key(sha256.New, "0123", prefix[len(legacyHeader):], rounds, 32)
	if err != nil {
		t.Fatal(err)
	}
	gcm, err := aead(key)
	if err != nil {
		t.Fatal(err)
	}
	nonce := make([]byte, nonceSize)
	data := append(append([]byte{}, prefix...), nonce...)
	data = gcm.Seal(data, nonce, []byte(`{"correo":"prueba"}`), prefix)
	if err = os.WriteFile(v.path, data, 0600); err != nil {
		t.Fatal(err)
	}
	if setup, err := v.NeedsSetup(); err != nil || setup {
		t.Fatal(err)
	}
	if err = v.Unlock("4321"); !errors.Is(err, ErrUnlock) {
		t.Fatal(err)
	}
	unchanged, err := os.ReadFile(v.path)
	if err != nil || !bytes.Equal(data, unchanged) {
		t.Fatal("cambio tras PIN incorrecto")
	}
	if err = v.Unlock("0123"); err != nil {
		t.Fatal(err)
	}
	v.Lock()
	if err = v.Unlock("0123"); err != nil {
		t.Fatal(err)
	}
	if s, _ := v.Get("correo"); s != "prueba" {
		t.Fatal("se perdió una clave")
	}
}

func TestLocalMigrationAndDeletion(t *testing.T) {
	dir := t.TempDir()
	v := openTest(t, dir)
	key := make([]byte, 32)
	g, err := aead(key)
	if err != nil {
		t.Fatal(err)
	}
	prefix := []byte(localHeader)
	nonce := make([]byte, nonceSize)
	data := g.Seal(append([]byte(localHeader), nonce...), nonce, []byte(`{"Entries":{"correo":"valor","otra":"clave"},"Imported":true}`), prefix)
	if err = os.WriteFile(v.path, data, 0600); err != nil {
		t.Fatal(err)
	}
	if err = v.Setup("123456"); err == nil {
		t.Fatal("migración sin llave")
	}
	if err = os.WriteFile(filepath.Join(dir, "vault.key"), key, 0600); err != nil {
		t.Fatal(err)
	}
	if err = v.Setup("123456"); err != nil {
		t.Fatal(err)
	}
	if !v.imported {
		t.Fatal("se perdió la marca de importación")
	}
	v.Lock()
	if err = v.Setup("654321"); err == nil {
		t.Fatal("se reemplazó el PIN")
	}
	if err = v.Unlock("654321"); !errors.Is(err, ErrUnlock) {
		t.Fatal(err)
	}
	if err = v.Delete("correo"); err == nil {
		t.Fatal("borrado sin PIN")
	}
	if err = v.Unlock("123456"); err != nil {
		t.Fatal(err)
	}
	if err = v.Delete("correo"); err != nil {
		t.Fatal(err)
	}
	if err = v.Unlock("123456"); err != nil {
		t.Fatal(err)
	}
	if _, ok := v.Get("correo"); ok {
		t.Fatal("borrado no persistente")
	}
	if val, _ := v.Get("otra"); val != "clave" {
		t.Fatal("se perdió otra entrada")
	}
}
