package vault

import (
	"bytes"
	"encoding/csv"
	"errors"
	"fmt"
	"io"
	"net/url"
	"os"
	"strings"
	"unicode"
	"unicode/utf8"
)

// ImportCSV adds the passwords exported by Chrome in a single write, so a bad
// file imports nothing. Rows identical to a stored entry are skipped, and
// existing entries are never changed.
func (v *Vault) ImportCSV(path string) (added, skipped int, err error) {
	if v.entries == nil {
		return 0, 0, errLocked
	}
	f, err := os.Open(path)
	if err != nil {
		return 0, 0, err
	}
	defer f.Close()
	data, err := io.ReadAll(io.LimitReader(f, maxFile+1))
	if err != nil {
		return 0, 0, err
	}
	defer clear(data)
	if len(data) > maxFile || !utf8.Valid(data) {
		return 0, 0, errors.New("the file is too large or not valid UTF-8")
	}
	rows, err := csv.NewReader(bytes.NewReader(bytes.TrimPrefix(data, []byte("\ufeff")))).ReadAll()
	if err != nil {
		return 0, 0, fmt.Errorf("invalid CSV: %w", err)
	}
	if len(rows) == 0 {
		return 0, 0, errors.New("the CSV is empty")
	}
	columns := map[string]int{}
	for i, title := range rows[0] {
		columns[strings.ToLower(strings.TrimSpace(title))] = i
	}
	for _, title := range []string{"name", "url", "username", "password"} {
		if _, ok := columns[title]; !ok {
			return 0, 0, fmt.Errorf("not a Chrome CSV: missing column %q", title)
		}
	}
	get := func(row []string, title string) string {
		if i, ok := columns[title]; ok { // Older exports have no "note".
			return row[i]
		}
		return ""
	}

	seen := make(map[Entry]bool, len(v.entries))
	for _, e := range v.entries {
		seen[e] = true
	}
	if len(rows) == 1 {
		return 0, 0, nil
	}
	err = v.change(func(entries map[string]Entry) error {
		for _, row := range rows[1:] {
			e := Entry{
				Username: get(row, "username"),
				Password: get(row, "password"),
				URL:      get(row, "url"),
				Notes:    get(row, "note"),
			}
			if e == (Entry{}) || seen[e] {
				skipped++
				continue
			}
			seen[e] = true
			name := csvName(get(row, "name"), e.URL)
			// Chrome repeats the site name for each account.
			if _, taken := entries[name]; taken && e.Username != "" {
				name = csvName(name+" ("+e.Username+")", "")
			}
			entries[freeName(entries, name)] = e
			added++
		}
		return nil
	})
	if err != nil {
		return 0, 0, err
	}
	return added, skipped, nil
}

func csvName(name, address string) string {
	clean := func(s string) string {
		return strings.TrimSpace(strings.Map(func(r rune) rune {
			if unicode.IsControl(r) {
				return ' '
			}
			return r
		}, s))
	}
	if name = clean(name); name != "" {
		return name
	}
	if u, err := url.Parse(address); err == nil && u.Host != "" {
		return clean(u.Host)
	}
	return "Unnamed"
}
