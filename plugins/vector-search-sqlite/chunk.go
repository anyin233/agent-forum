package sqlite_vector_search

import (
	"crypto/sha256"
	"encoding/hex"
	"strings"
)

// splitChunks cuts text into pieces of at most size runes that overlap by
// overlap runes. A cut prefers the last line break in the final third of the
// piece. Pieces are produced left to right, so appending to a thread leaves
// every earlier piece except the last unchanged and its vector reusable.
func splitChunks(text string, size, overlap int) []string {
	r := []rune(strings.TrimSpace(text))
	if len(r) == 0 {
		return nil
	}
	var out []string
	for start := 0; ; {
		end := start + size
		if end >= len(r) {
			return append(out, string(r[start:]))
		}
		for i := end; i > start+size*2/3; i-- {
			if r[i-1] == '\n' {
				end = i
				break
			}
		}
		out = append(out, string(r[start:end]))
		start = end - overlap
	}
}

func digest(parts ...string) string {
	h := sha256.New()
	for _, p := range parts {
		h.Write([]byte(p))
		h.Write([]byte{0})
	}
	return hex.EncodeToString(h.Sum(nil))
}
