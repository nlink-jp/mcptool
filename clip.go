package mcptool

import (
	"strings"
	"unicode/utf8"
)

const maxEchoBytes = 64

// clip prepares a peer-supplied name for a message (design §1): at most
// maxEchoBytes, never cut inside a character, control characters and invalid
// bytes replaced by '?'.
func clip(s string) string { return clipTo(s, maxEchoBytes) }

func clipTo(s string, max int) string {
	var b strings.Builder
	for _, r := range s {
		if r == utf8.RuneError || r < 0x20 || r == 0x7f || (r >= 0x80 && r < 0xa0) {
			r = '?'
		}
		if b.Len()+utf8.RuneLen(r) > max {
			break
		}
		b.WriteRune(r)
	}
	return b.String()
}
