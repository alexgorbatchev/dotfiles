package shell

import (
	"fmt"
	"regexp"
	"strings"
)

// shellSafe matches a word no POSIX shell reinterprets.
var shellSafe = regexp.MustCompile(`^[A-Za-z0-9_@%+=:,./-]+$`)

// Quote returns word as one POSIX shell word. A word holding an ASCII control
// byte is written byte by byte in $'...' form, so any byte sequence, valid UTF-8 or
// not, reads back unchanged; every other word is single-quoted.
func Quote(word string) string {
	if shellSafe.MatchString(word) {
		return word
	}
	if !strings.ContainsFunc(word, isASCIIControl) {
		return "'" + strings.ReplaceAll(word, "'", `'\''`) + "'"
	}
	var b strings.Builder
	b.WriteString("$'")
	for i := 0; i < len(word); i++ {
		switch c := word[i]; {
		case c == '\\' || c == '\'':
			b.WriteByte('\\')
			b.WriteByte(c)
		case c == '\n':
			b.WriteString(`\n`)
		case c == '\t':
			b.WriteString(`\t`)
		case c < 0x20 || c == 0x7f:
			fmt.Fprintf(&b, `\x%02x`, c)
		default:
			b.WriteByte(c)
		}
	}
	b.WriteByte('\'')
	return b.String()
}

func isASCIIControl(r rune) bool { return r < 0x20 || r == 0x7f }

// QuotePowerShell returns word as a literal PowerShell argument. Single-quoted
// strings preserve dollar signs, backticks and backslashes; ASCII apostrophes
// and all Unicode single-quote delimiters recognized by PowerShell are doubled.
func QuotePowerShell(word string) string {
	var b strings.Builder
	b.Grow(len(word) + 2)
	b.WriteByte('\'')
	for _, r := range word {
		switch r {
		case '\'', '\u2018', '\u2019', '\u201a', '\u201b':
			b.WriteRune(r)
			b.WriteRune(r)
		default:
			b.WriteRune(r)
		}
	}
	b.WriteByte('\'')
	return b.String()
}
