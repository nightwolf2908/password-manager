// Package vault stores an authenticated, encrypted collection of named passwords.
package vault

import (
	"bytes"
	"crypto/aes"
	"crypto/cipher"
	"crypto/pbkdf2"
	"crypto/rand"
	"crypto/sha256"
	"crypto/subtle"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"sort"
	"strings"
	"syscall"
	"unicode"
	"unicode/utf8"
)

const legacyHeader = "BOVEDA01"
const localHeader = "BOVEDA02"
const header = "BOVEDA03"
const saltSize = 16
const nonceSize = 12
const rounds = 600000
const maxFile = 16 << 20

// MinPassphrase applies to new passphrases; Unlock accepts any existing one.
const MinPassphrase = 12

var errPassphrase = fmt.Errorf("usa al menos %d caracteres", MinPassphrase)

var ErrUnlock = errors.New("frase maestra incorrecta o bóveda dañada")

type Vault struct {
	path     string
	lock     *os.File
	salt     []byte
	key      []byte
	imported bool
	entries  map[string]string
}

func Open(dir string) (*Vault, error) {
	if err := os.MkdirAll(dir, 0700); err != nil {
		return nil, err
	}
	f, err := os.OpenFile(filepath.Join(dir, "session.lock"), os.O_CREATE|os.O_RDWR, 0600)
	if err != nil {
		return nil, err
	}
	if err := syscall.Flock(int(f.Fd()), syscall.LOCK_EX|syscall.LOCK_NB); err != nil {
		f.Close()
		if errors.Is(err, syscall.EWOULDBLOCK) {
			return nil, errors.New("la bóveda ya está abierta en otra terminal")
		}
		return nil, err
	}
	return &Vault{path: filepath.Join(dir, "vault.bin"), lock: f}, nil
}

func (v *Vault) Close() { v.Lock(); v.lock.Close() }
func (v *Vault) Lock() {
	clear(v.key)
	clear(v.entries)
	v.salt = nil
	v.key = nil
	v.entries = nil
	v.imported = false
}

func aead(key []byte) (cipher.AEAD, error) {
	block, err := aes.NewCipher(key)
	if err != nil {
		return nil, err
	}
	return cipher.NewGCM(block)
}

type contents struct {
	Entries  map[string]string
	Imported bool
}

func (v *Vault) read() ([]byte, error) {
	f, err := os.Open(v.path)
	if err != nil {
		return nil, err
	}
	defer f.Close()
	data, err := io.ReadAll(io.LimitReader(f, maxFile+1))
	if len(data) > maxFile {
		return nil, errors.New("bóveda demasiado grande")
	}
	return data, err
}

func decrypt(data, key []byte, start int) ([]byte, error) {
	gcm, err := aead(key)
	if err != nil {
		return nil, err
	}
	if len(data) < start+nonceSize+gcm.Overhead() {
		return nil, errors.New("bóveda incompleta")
	}
	return gcm.Open(nil, data[start:start+nonceSize], data[start+nonceSize:], data[:start])
}

// setupData distinguishes new and local-key vaults from passphrase-protected vaults.
func (v *Vault) setupData() (data []byte, setup bool, err error) {
	data, err = v.read()
	if errors.Is(err, os.ErrNotExist) {
		if _, e := os.Lstat(v.path); errors.Is(e, os.ErrNotExist) {
			return nil, true, nil
		}
	}
	if err != nil {
		return nil, false, err
	}
	switch {
	case bytes.HasPrefix(data, []byte(localHeader)):
		return data, true, nil
	case bytes.HasPrefix(data, []byte(header)), bytes.HasPrefix(data, []byte(legacyHeader)):
		return data, false, nil
	default:
		return nil, false, errors.New("formato de bóveda desconocido")
	}
}

func (v *Vault) NeedsSetup() (bool, error) {
	_, setup, err := v.setupData()
	return setup, err
}

func ValidPassphrase(passphrase string) bool {
	return utf8.RuneCountInString(strings.TrimSpace(passphrase)) >= MinPassphrase
}

func deriveKey(passphrase string, salt []byte) ([]byte, error) {
	return pbkdf2.Key(sha256.New, passphrase, salt, rounds, 32)
}

func newKey(passphrase string) (salt, key []byte, err error) {
	salt = make([]byte, saltSize)
	rand.Read(salt)
	key, err = deriveKey(passphrase, salt)
	return salt, key, err
}

// Verify reports whether passphrase is the one protecting the unlocked vault.
func (v *Vault) Verify(passphrase string) (bool, error) {
	if v.entries == nil {
		return false, errors.New("bóveda bloqueada")
	}
	key, err := deriveKey(passphrase, v.salt)
	if err != nil {
		return false, err
	}
	defer clear(key)
	return subtle.ConstantTimeCompare(key, v.key) == 1, nil
}

// ChangePassphrase re-encrypts the unlocked vault with a new salt and key.
func (v *Vault) ChangePassphrase(passphrase string) error {
	if v.entries == nil {
		return errors.New("bóveda bloqueada")
	}
	if !ValidPassphrase(passphrase) {
		return errPassphrase
	}
	salt, key, err := newKey(passphrase)
	if err != nil {
		return err
	}
	oldSalt, oldKey := v.salt, v.key
	v.salt, v.key = salt, key
	if err := v.save(); err != nil {
		v.salt, v.key = oldSalt, oldKey
		clear(key)
		return err
	}
	clear(oldKey)
	return nil
}

func (v *Vault) Setup(passphrase string) error {
	if !ValidPassphrase(passphrase) {
		return errPassphrase
	}
	data, setup, err := v.setupData()
	if err != nil {
		return err
	}
	if !setup {
		return errors.New("ya hay una frase maestra configurada")
	}
	state := contents{Entries: map[string]string{}}
	if data != nil {
		key, err := os.ReadFile(filepath.Join(filepath.Dir(v.path), "vault.key"))
		if err != nil {
			return err
		}
		defer clear(key)
		if len(key) != 32 {
			return errors.New("llave local inválida")
		}
		plain, err := decrypt(data, key, len(localHeader))
		if err != nil {
			return err
		}
		defer clear(plain)
		if json.Unmarshal(plain, &state) != nil || state.Entries == nil {
			return errors.New("bóveda dañada")
		}
	}
	salt, key, err := newKey(passphrase)
	if err != nil {
		return err
	}
	v.salt, v.key, v.entries, v.imported = salt, key, state.Entries, state.Imported
	if err = v.save(); err != nil {
		v.Lock()
	}
	return err
}

func (v *Vault) Unlock(passphrase string) error {
	v.Lock()
	data, err := v.read()
	if err != nil {
		return err
	}
	legacy := bytes.HasPrefix(data, []byte(legacyHeader))
	start := len(header) + saltSize
	if (!legacy && !bytes.HasPrefix(data, []byte(header))) || len(data) < start {
		return ErrUnlock
	}
	salt := data[len(header):start]
	key, err := deriveKey(passphrase, salt)
	if err != nil {
		return err
	}
	plain, err := decrypt(data, key, start)
	if err != nil {
		clear(key)
		return ErrUnlock
	}
	defer clear(plain)
	var state contents
	if legacy {
		err = json.Unmarshal(plain, &state.Entries)
	} else {
		err = json.Unmarshal(plain, &state)
	}
	if err != nil || state.Entries == nil {
		clear(key)
		return ErrUnlock
	}
	v.salt, v.key, v.entries, v.imported = bytes.Clone(salt), key, state.Entries, state.Imported
	if legacy {
		err = v.save()
		if err != nil {
			v.Lock()
		}
	}
	return err
}

// ImportDocument saves the full UTF-8 document and the completion flag together.
func (v *Vault) ImportDocument(paths ...string) error {
	if v.imported {
		return nil
	}
	if v.entries == nil {
		return errors.New("abre la bóveda antes de importar")
	}
	for _, path := range paths {
		f, err := os.Open(path)
		if errors.Is(err, os.ErrNotExist) {
			continue
		}
		if err != nil {
			return err
		}
		data, err := io.ReadAll(io.LimitReader(f, maxFile+1))
		f.Close()
		if err != nil {
			return err
		}
		defer clear(data)
		if len(data) > maxFile || !utf8.Valid(data) {
			return errors.New("documento demasiado grande o con codificación no admitida")
		}
		const base = "Datos personales"
		name := base
		for n := 2; ; n++ {
			if _, ok := v.entries[name]; !ok {
				break
			}
			name = fmt.Sprintf("%s (%d)", base, n)
		}
		v.imported = true
		v.entries[name] = string(data)
		if err = v.save(); err != nil {
			v.imported = false
			delete(v.entries, name)
		}
		return err
	}
	return nil
}

func (v *Vault) Names() []string {
	names := make([]string, 0, len(v.entries))
	for k := range v.entries {
		names = append(names, k)
	}
	sort.Strings(names)
	return names
}
func (v *Vault) Get(k string) (string, bool) { s, ok := v.entries[k]; return s, ok }

func (v *Vault) Put(k, s string) error {
	if v.entries == nil {
		return errors.New("bóveda bloqueada")
	}
	if strings.TrimSpace(k) == "" || strings.IndexFunc(k, unicode.IsControl) >= 0 || s == "" {
		return errors.New("escribe una clave válida y una contraseña")
	}
	old, exists := v.entries[k]
	v.entries[k] = s
	if err := v.save(); err != nil {
		if exists {
			v.entries[k] = old
		} else {
			delete(v.entries, k)
		}
		return err
	}
	return nil
}

func (v *Vault) Delete(name string) error {
	if v.entries == nil {
		return errors.New("bóveda bloqueada")
	}
	value, ok := v.entries[name]
	if !ok {
		return errors.New("esa clave no existe")
	}
	delete(v.entries, name)
	if err := v.save(); err != nil {
		v.entries[name] = value
		return err
	}
	return nil
}

func (v *Vault) save() error {
	plain, err := json.Marshal(contents{v.entries, v.imported})
	if err != nil {
		return err
	}
	defer clear(plain)
	gcm, err := aead(v.key)
	if err != nil {
		return err
	}
	prefix := append([]byte(header), v.salt...)
	nonce := make([]byte, nonceSize)
	rand.Read(nonce)
	data := append(append([]byte{}, prefix...), nonce...)
	if len(data)+len(plain)+gcm.Overhead() > maxFile {
		return errors.New("la bóveda excede los 16 MiB")
	}
	data = gcm.Seal(data, nonce, plain, prefix)
	f, err := os.CreateTemp(filepath.Dir(v.path), ".vault-*")
	if err != nil {
		return err
	}
	defer os.Remove(f.Name())
	if _, err = f.Write(data); err == nil {
		err = f.Sync()
	}
	closeErr := f.Close()
	if err != nil {
		return err
	}
	if closeErr != nil {
		return closeErr
	}
	return os.Rename(f.Name(), v.path)
}
