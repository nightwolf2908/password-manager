package vault

import (
	"slices"
	"strings"
	"unicode"

	"golang.org/x/text/unicode/norm"
)

// fold ignores case and accents.
func fold(s string) string {
	return strings.Map(func(r rune) rune {
		if unicode.Is(unicode.Mn, r) {
			return -1
		}
		return unicode.ToLower(r)
	}, norm.NFD.String(s))
}

// Search returns the sorted names of the entries whose name, username or URL
// contain every word of the query. An empty query matches everything.
func (v *Vault) Search(query string) []string {
	words := strings.Fields(fold(query))
	names := make([]string, 0, len(v.entries))
	for name, e := range v.entries {
		text := fold(name + "\n" + e.Username + "\n" + e.URL)
		if !slices.ContainsFunc(words, func(w string) bool { return !strings.Contains(text, w) }) {
			names = append(names, name)
		}
	}
	slices.Sort(names)
	return names
}
