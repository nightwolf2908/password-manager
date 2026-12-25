package vault

import (
	"crypto/rand"
	"strings"
)

const (
	MinGenerated     = 8
	MaxGenerated     = 64
	DefaultGenerated = 20
)

var classes = []string{
	"abcdefghijklmnopqrstuvwxyz",
	"ABCDEFGHIJKLMNOPQRSTUVWXYZ",
	"0123456789",
	"!@#$%&*()-_=+[]{}?",
}

// Generate returns a uniformly random password containing every character class.
// The length is clamped to the supported range.
func Generate(length int) string {
	length = min(MaxGenerated, max(MinGenerated, length))
	alphabet := strings.Join(classes, "")
	// Bytes at or above limit are discarded to avoid modulo bias.
	limit := 256 - 256%len(alphabet)
	for {
		out := make([]byte, 0, length)
		buf := make([]byte, length)
		for len(out) < length {
			rand.Read(buf)
			for _, b := range buf {
				if int(b) < limit && len(out) < length {
					out = append(out, alphabet[int(b)%len(alphabet)])
				}
			}
		}
		if hasEveryClass(string(out)) {
			return string(out)
		}
	}
}

func hasEveryClass(s string) bool {
	for _, class := range classes {
		if !strings.ContainsAny(s, class) {
			return false
		}
	}
	return true
}
