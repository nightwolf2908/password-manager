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
	"maps"
	"os"
	"path/filepath"
	"strings"
	"syscall"
	"unicode"
	"unicode/utf8"

	"golang.org/x/crypto/argon2"
)

// Headers are on-disk identifiers from the original project name. Never rename them.
const legacyHeader = "BOVEDA01"
const localHeader = "BOVEDA02"
const pbkdf2Header = "BOVEDA03"
const header = "BOVEDA04"
const saltSize = 16
const nonceSize = 12
const rounds = 600000 // PBKDF2, formats before BOVEDA04.
// Argon2id parameters belong to the BOVEDA04 format: changing them needs a new header.
const argonTime = 3
const argonMemory = 256 << 10 // KiB
const argonThreads = 4
const maxFile = 16 << 20

// MinPassphrase applies to new passphrases; Unlock accepts any existing one.
const MinPassphrase = 12

var errPassphrase = fmt.Errorf("use at least %d characters", MinPassphrase)

var ErrUnlock = errors.New("wrong master passphrase or damaged vault")

var errLocked = errors.New("the vault is locked")

// Entry is everything stored under one name.
type Entry struct {
	Username string
	Password string
	URL      string
	Notes    string
}

type Vault struct {
	path     string
	lock     *os.File
	salt     []byte
	key      []byte
	imported bool
	entries  map[string]Entry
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
			return nil, errors.New("the vault is already open in another terminal")
		}
		return nil, err
	}
	return &Vault{path: filepath.Join(dir, "vault.bin"), lock: f}, nil
}

func (v *Vault) Close()         { v.Lock(); v.lock.Close() }
func (v *Vault) Unlocked() bool { return v.entries != nil }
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
	Entries  map[string]Entry
	Imported bool
}

// oldContents is the payload of BOVEDA02 and BOVEDA03.
type oldContents struct {
	Entries  map[string]string
	Imported bool
}

// upgrade turns single values into entries. Multi-line values were documents, not passwords.
func (o oldContents) upgrade() contents {
	state := contents{Entries: make(map[string]Entry, len(o.Entries)), Imported: o.Imported}
	for name, value := range o.Entries {
		if strings.ContainsAny(value, "\r\n") {
			state.Entries[name] = Entry{Notes: value}
		} else {
			state.Entries[name] = Entry{Password: value}
		}
	}
	return state
}

func (v *Vault) read() ([]byte, error) {
	f, err := os.Open(v.path)
	if err != nil {
		return nil, err
	}
	defer f.Close()
	data, err := io.ReadAll(io.LimitReader(f, maxFile+1))
	if len(data) > maxFile {
		return nil, errors.New("the vault file is too large")
	}
	return data, err
}

func decrypt(data, key []byte, start int) ([]byte, error) {
	gcm, err := aead(key)
	if err != nil {
		return nil, err
	}
	if len(data) < start+nonceSize+gcm.Overhead() {
		return nil, errors.New("the vault file is incomplete")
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
	case bytes.HasPrefix(data, []byte(header)), bytes.HasPrefix(data, []byte(pbkdf2Header)), bytes.HasPrefix(data, []byte(legacyHeader)):
		return data, false, nil
	default:
		return nil, false, errors.New("unknown vault format")
	}
}

func (v *Vault) NeedsSetup() (bool, error) {
	_, setup, err := v.setupData()
	return setup, err
}

func ValidPassphrase(passphrase string) bool {
	return utf8.RuneCountInString(strings.TrimSpace(passphrase)) >= MinPassphrase
}

func deriveKey(passphrase string, salt []byte) []byte {
	return argon2.IDKey([]byte(passphrase), salt, argonTime, argonMemory, argonThreads, 32)
}

func newKey(passphrase string) (salt, key []byte) {
	salt = make([]byte, saltSize)
	rand.Read(salt)
	return salt, deriveKey(passphrase, salt)
}

// Verify reports whether passphrase is the one protecting the unlocked vault.
func (v *Vault) Verify(passphrase string) (bool, error) {
	if v.entries == nil {
		return false, errLocked
	}
	key := deriveKey(passphrase, v.salt)
	defer clear(key)
	return subtle.ConstantTimeCompare(key, v.key) == 1, nil
}

// ChangePassphrase re-encrypts the unlocked vault with a new salt and key.
func (v *Vault) ChangePassphrase(passphrase string) error {
	if v.entries == nil {
		return errLocked
	}
	if !ValidPassphrase(passphrase) {
		return errPassphrase
	}
	salt, key := newKey(passphrase)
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
		return errors.New("a master passphrase is already set")
	}
	state := contents{Entries: map[string]Entry{}}
	if data != nil {
		key, err := os.ReadFile(filepath.Join(filepath.Dir(v.path), "vault.key"))
		if err != nil {
			return err
		}
		defer clear(key)
		if len(key) != 32 {
			return errors.New("invalid local key")
		}
		plain, err := decrypt(data, key, len(localHeader))
		if err != nil {
			return err
		}
		defer clear(plain)
		var old oldContents
		if json.Unmarshal(plain, &old) != nil || old.Entries == nil {
			return errors.New("damaged vault")
		}
		state = old.upgrade()
	}
	salt, key := newKey(passphrase)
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
	start := len(header) + saltSize
	if len(data) < start {
		return ErrUnlock
	}
	version := string(data[:len(header)])
	salt := bytes.Clone(data[len(header):start])
	var key []byte
	switch version {
	case header:
		key = deriveKey(passphrase, salt)
	case pbkdf2Header, legacyHeader:
		if key, err = pbkdf2.Key(sha256.New, passphrase, salt, rounds, 32); err != nil {
			return err
		}
	default:
		return ErrUnlock
	}
	plain, err := decrypt(data, key, start)
	if err != nil {
		clear(key)
		return ErrUnlock
	}
	defer clear(plain)
	var state contents
	if version == header {
		err = json.Unmarshal(plain, &state)
	} else {
		var old oldContents
		if version == legacyHeader {
			err = json.Unmarshal(plain, &old.Entries)
		} else {
			err = json.Unmarshal(plain, &old)
		}
		if old.Entries != nil {
			state = old.upgrade()
		}
	}
	if err != nil || state.Entries == nil {
		clear(key)
		return ErrUnlock
	}
	if version != header {
		clear(key)
		salt, key = newKey(passphrase)
	}
	v.salt, v.key, v.entries, v.imported = salt, key, state.Entries, state.Imported
	if version != header {
		if err = v.save(); err != nil {
			v.Lock()
		}
	}
	return err
}

// change applies edit to a copy of the entries and keeps it only if it is saved.
func (v *Vault) change(edit func(entries map[string]Entry) error) error {
	if v.entries == nil {
		return errLocked
	}
	old := v.entries
	updated := maps.Clone(old)
	if err := edit(updated); err != nil {
		return err
	}
	v.entries = updated
	if err := v.save(); err != nil {
		v.entries = old
		return err
	}
	return nil
}

// ImportDocument saves the full UTF-8 document as notes, and the completion flag together.
func (v *Vault) ImportDocument(paths ...string) error {
	if v.imported {
		return nil
	}
	if v.entries == nil {
		return errors.New("unlock the vault before importing")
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
			return errors.New("the document is too large or not valid UTF-8")
		}
		v.imported = true
		err = v.change(func(entries map[string]Entry) error {
			entries[freeName(entries, "Personal data")] = Entry{Notes: string(data)}
			return nil
		})
		if err != nil {
			v.imported = false
		}
		return err
	}
	return nil
}

// freeName adds a numeric suffix when base is taken.
func freeName(entries map[string]Entry, base string) string {
	name := base
	for n := 2; ; n++ {
		if _, taken := entries[name]; !taken {
			return name
		}
		name = fmt.Sprintf("%s (%d)", base, n)
	}
}

func (v *Vault) Get(name string) (Entry, bool) { e, ok := v.entries[name]; return e, ok }

// Put stores an entry in a single write. old is the name being edited, or empty
// for a new entry; another entry is never overwritten.
func (v *Vault) Put(old, name string, e Entry) error {
	return v.change(func(entries map[string]Entry) error {
		if strings.TrimSpace(name) == "" || strings.IndexFunc(name, unicode.IsControl) >= 0 {
			return errors.New("enter a valid name")
		}
		if e == (Entry{}) {
			return errors.New("fill in at least one field besides the name")
		}
		if _, taken := entries[name]; taken && name != old {
			return errors.New("an entry with that name already exists")
		}
		if old != "" {
			if _, ok := entries[old]; !ok {
				return errors.New("that entry does not exist")
			}
			delete(entries, old)
		}
		entries[name] = e
		return nil
	})
}

func (v *Vault) Delete(name string) error {
	return v.change(func(entries map[string]Entry) error {
		if _, ok := entries[name]; !ok {
			return errors.New("that entry does not exist")
		}
		delete(entries, name)
		return nil
	})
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
		return errors.New("the vault exceeds 16 MiB")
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
