package vault

import (
	"bytes"
	"crypto/pbkdf2"
	"crypto/sha256"
	"errors"
	"os"
	"path/filepath"
	"slices"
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
	if err := v.Setup("initial long passphrase"); err != nil {
		t.Fatal(err)
	}
	if other, err := Open(dir); err == nil {
		other.Close()
		t.Fatal("two sessions")
	}
	if err := v.Put("", "Personal data", Entry{Password: "previous"}); err != nil {
		t.Fatal(err)
	}
	doc := filepath.Join(dir, "test.txt")
	const body = "line one\r\n\n  line twó\twith spaces\n"
	if err := os.WriteFile(doc, []byte(body), 0600); err != nil {
		t.Fatal(err)
	}
	if err := v.ImportDocument(doc); err != nil {
		t.Fatal(err)
	}
	v.Lock()
	if err := v.Unlock("initial long passphrase"); err != nil {
		t.Fatal(err)
	}
	if err := v.ImportDocument(doc); err != nil {
		t.Fatal(err)
	}
	if len(v.Search("")) != 2 {
		t.Fatal("duplicate import")
	}
	if s, _ := v.Get("Personal data (2)"); s.Notes != body {
		t.Fatal("incomplete import")
	}
	data, err := os.ReadFile(v.path)
	if err != nil {
		t.Fatal(err)
	}
	if bytes.Contains(data, []byte("ne tw")) {
		t.Fatal("plaintext on disk")
	}
	info, err := os.Stat(v.path)
	if err != nil || info.Mode().Perm() != 0600 {
		t.Fatal("permissions", err)
	}
	data[len(data)-1] ^= 1
	if err = os.WriteFile(v.path, data, 0600); err != nil {
		t.Fatal(err)
	}
	if err = v.Unlock("initial long passphrase"); err == nil {
		t.Fatal("tampering not detected")
	}
}

func TestLegacyMigration(t *testing.T) {
	t.Run(legacyHeader, func(t *testing.T) { testMigration(t, legacyHeader, `{"email":"sample","doc":"one\r\ntwo"}`) })
	t.Run(pbkdf2Header, func(t *testing.T) {
		testMigration(t, pbkdf2Header, `{"Entries":{"email":"sample","doc":"one\r\ntwo"},"Imported":true}`)
	})
}

func testMigration(t *testing.T, version, payload string) {
	v := openTest(t, t.TempDir())
	prefix := append([]byte(version), make([]byte, saltSize)...)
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
	data = gcm.Seal(data, nonce, []byte(payload), prefix)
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
		t.Fatal("file changed after a wrong passphrase")
	}
	if err = v.Unlock("0123"); err != nil {
		t.Fatal(err)
	}
	v.Lock()
	if err = v.Unlock("0123"); err != nil {
		t.Fatal(err)
	}
	if s, _ := v.Get("email"); s.Password != "sample" {
		t.Fatal("lost an entry")
	}
	if e, _ := v.Get("doc"); e != (Entry{Notes: "one\r\ntwo"}) {
		t.Fatalf("document migrated wrongly: %+v", e)
	}
	if v.imported != (version == pbkdf2Header) {
		t.Fatal("lost the import flag")
	}
	if data, _ := os.ReadFile(v.path); !bytes.HasPrefix(data, []byte(header)) {
		t.Fatal("format not upgraded")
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
	data := g.Seal(append([]byte(localHeader), nonce...), nonce, []byte(`{"Entries":{"email":"value","other":"key"},"Imported":true}`), prefix)
	if err = os.WriteFile(v.path, data, 0600); err != nil {
		t.Fatal(err)
	}
	if err = v.Setup("correct long passphrase"); err == nil {
		t.Fatal("migrated without the key")
	}
	if err = os.WriteFile(filepath.Join(dir, "vault.key"), key, 0600); err != nil {
		t.Fatal(err)
	}
	if err = v.Setup("correct long passphrase"); err != nil {
		t.Fatal(err)
	}
	if !v.imported {
		t.Fatal("lost the import flag")
	}
	v.Lock()
	if err = v.Setup("wrong long passphrase"); err == nil {
		t.Fatal("passphrase replaced")
	}
	if err = v.Unlock("wrong long passphrase"); !errors.Is(err, ErrUnlock) {
		t.Fatal(err)
	}
	if err = v.Delete("email"); err == nil {
		t.Fatal("deleted while locked")
	}
	if err = v.Unlock("correct long passphrase"); err != nil {
		t.Fatal(err)
	}
	if err = v.Delete("email"); err != nil {
		t.Fatal(err)
	}
	if err = v.Unlock("correct long passphrase"); err != nil {
		t.Fatal(err)
	}
	if _, ok := v.Get("email"); ok {
		t.Fatal("delete not persisted")
	}
	if val, _ := v.Get("other"); val.Password != "key" {
		t.Fatal("lost another entry")
	}
}

func TestChangePassphrase(t *testing.T) {
	const first, second = "first long passphrase", "second long passphrase"
	dir := t.TempDir()
	v := openTest(t, dir)
	for _, bad := range []string{"123456", "ñññññññ", "            "} {
		if v.Setup(bad) == nil {
			t.Fatalf("accepted %q", bad)
		}
	}
	if v.ChangePassphrase(second) == nil {
		t.Fatal("changed while locked")
	}
	if err := v.Setup(first); err != nil {
		t.Fatal(err)
	}
	if err := v.Put("", "email", Entry{Password: "value"}); err != nil {
		t.Fatal(err)
	}
	if ok, err := v.Verify(second); err != nil || ok {
		t.Fatal("verified a wrong passphrase", err)
	}
	if ok, err := v.Verify(first); err != nil || !ok {
		t.Fatal("rejected the correct passphrase", err)
	}

	// A failed save must leave both the file and the session on the old key.
	path := v.path
	v.path = filepath.Join(dir, "missing", "vault.bin")
	if v.ChangePassphrase(second) == nil {
		t.Fatal("save failure not reported")
	}
	v.path = path
	if ok, _ := v.Verify(first); !ok {
		t.Fatal("key not restored")
	}

	if err := v.ChangePassphrase(second); err != nil {
		t.Fatal(err)
	}
	if err := v.Unlock(first); !errors.Is(err, ErrUnlock) {
		t.Fatal("the old passphrase still works", err)
	}
	if err := v.Unlock(second); err != nil {
		t.Fatal(err)
	}
	if s, _ := v.Get("email"); s.Password != "value" {
		t.Fatal("lost an entry")
	}
}

func TestGenerate(t *testing.T) {
	seen := map[string]bool{}
	for range 500 {
		s := Generate(MinGenerated)
		if len(s) != MinGenerated || !hasEveryClass(s) || seen[s] {
			t.Fatalf("invalid or repeated password: %q", s)
		}
		seen[s] = true
	}
	if len(Generate(1)) != MinGenerated || len(Generate(1000)) != MaxGenerated {
		t.Fatal("length out of range")
	}
}

func TestPutAndSearch(t *testing.T) {
	v := openTest(t, t.TempDir())
	if err := v.Setup("correct long passphrase"); err != nil {
		t.Fatal(err)
	}
	full := Entry{Username: "ana", Password: "p", URL: "https://telephony.example", Notes: "a\nb"}
	if err := v.Put("", "Café", full); err != nil {
		t.Fatal(err)
	}
	if err := v.Put("", "Bank", Entry{Username: "Ana"}); err != nil {
		t.Fatal(err)
	}
	if v.Put("", "Bank", full) == nil || v.Put("Café", "Bank", full) == nil {
		t.Fatal("overwrote another entry")
	}
	if v.Put("", "empty", Entry{}) == nil || v.Put("", " ", full) == nil || v.Put("missing", "x", full) == nil {
		t.Fatal("accepted an invalid entry")
	}
	path := v.path
	v.path = filepath.Join(filepath.Dir(path), "missing", "vault.bin")
	if v.Put("Café", "Mobile", full) == nil {
		t.Fatal("save failure not reported")
	}
	v.path = path
	for query, want := range map[string][]string{
		"": {"Bank", "Café"}, "CAFE": {"Café"}, "ana": {"Bank", "Café"},
		"ana example": {"Café"}, "nothing": {},
	} {
		if got := v.Search(query); !slices.Equal(got, want) {
			t.Fatalf("%q: %q", query, got)
		}
	}
	if err := v.Put("Café", "Mobile", full); err != nil {
		t.Fatal(err)
	}
	if err := v.Unlock("correct long passphrase"); err != nil {
		t.Fatal(err)
	}
	if e, _ := v.Get("Mobile"); e != full || len(v.Search("")) != 2 {
		t.Fatalf("not renamed: %+v", e)
	}
}

func TestImportCSV(t *testing.T) {
	dir := t.TempDir()
	v := openTest(t, dir)
	if err := v.Setup("correct long passphrase"); err != nil {
		t.Fatal(err)
	}
	if err := v.Put("", "site.example", Entry{Password: "mine"}); err != nil {
		t.Fatal(err)
	}
	path := filepath.Join(dir, "chrome.csv")
	load := func(text string) (int, int, error) {
		if err := os.WriteFile(path, []byte(text), 0600); err != nil {
			t.Fatal(err)
		}
		return v.ImportCSV(path)
	}
	for _, bad := range []string{"", "url,username,password\na,b,c\n", "name,url,username,password\na,b,c,d\nbroken,b\n"} {
		if _, _, err := load(bad); err == nil || len(v.Search("")) != 1 {
			t.Fatalf("imported an invalid CSV: %q", bad)
		}
	}
	const good = "\ufeffname,url,username,password,note\r\n" +
		"site.example,https://site.example/,ana,\"a,\"\"b\",\"one\ntwo\"\r\n" +
		"site.example,https://site.example/,luis,c,\r\n" +
		"site.example,https://site.example/,luis,c,\r\n" +
		",https://other.example/x,,d,\r\n"
	if added, skipped, err := load(good); err != nil || added != 3 || skipped != 1 {
		t.Fatal(added, skipped, err)
	}
	if added, skipped, err := load(good); err != nil || added != 0 || skipped != 4 {
		t.Fatal("import duplicated entries", added, skipped, err)
	}
	if e, _ := v.Get("site.example"); e.Password != "mine" {
		t.Fatal("changed an existing entry")
	}
	want := Entry{"ana", "a,\"b", "https://site.example/", "one\ntwo"}
	if e, _ := v.Get("site.example (ana)"); e != want {
		t.Fatalf("%+v", e)
	}
	if e, _ := v.Get("other.example"); e.Password != "d" {
		t.Fatalf("%+v", e)
	}
}
