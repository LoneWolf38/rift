package tui

import (
	"unicode"
	"unicode/utf8"
)

// sentence turns an error into status-line text: Go errors start in lowercase, the
// status line starts with a capital.
func sentence(err error) string {
	text := err.Error()
	r, size := utf8.DecodeRuneInString(text)
	return string(unicode.ToUpper(r)) + text[size:]
}
