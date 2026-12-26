// Package sanitize cleans the texts that a target or a records backend gave. A clean text
// has no escape sequence, no control character except tab and line feed, and is valid
// UTF-8. The engine cleans everything that it returns except the logs of the services, so
// that no front end has to.
package sanitize

import (
	"strings"
	"unicode/utf8"
)

const escapeCharacter = 0x1b

// Text removes the escape sequences of a text, and replaces its other unsafe
// characters with U+FFFD.
func Text(text string) string {
	if !strings.ContainsFunc(text, isUnsafeCharacter) && utf8.ValidString(text) {
		return text
	}

	var cleanedText strings.Builder
	for i := 0; i < len(text); {
		character, size := utf8.DecodeRuneInString(text[i:])
		if character == escapeCharacter {
			i += measureEscapeSequence(text[i:])
			continue
		}
		// An invalid byte is decoded as U+FFFD too.
		if isUnsafeCharacter(character) {
			character = utf8.RuneError
		}
		cleanedText.WriteRune(character)
		i += size
	}
	return cleanedText.String()
}

// isUnsafeCharacter is true for a control character except tab and line feed, and
// for a format character of Unicode that moves or reorders text on a terminal.
func isUnsafeCharacter(character rune) bool {
	switch {
	case character == '\t' || character == '\n':
		return false
	case character < 0x20, character == 0x7f, character >= 0x80 && character < 0xa0:
		return true
	case character == 0x2028, character == 0x2029:
		return true
	case character >= 0x202a && character <= 0x202e, character >= 0x2066 && character <= 0x2069:
		return true
	case character == 0x200e, character == 0x200f, character == 0x061c:
		return true
	}
	return false
}

// measureEscapeSequence returns the length of the escape sequence that a text
// starts with: a CSI (ESC [) goes to its final byte, an OSC (ESC ]) to its
// terminator, any other has two bytes.
func measureEscapeSequence(text string) int {
	if len(text) < 2 {
		return len(text)
	}
	switch text[1] {
	case '[':
		for i := 2; i < len(text); i++ {
			if text[i] >= 0x40 && text[i] <= 0x7e {
				return i + 1
			}
		}
		return len(text)
	case ']':
		for i := 2; i < len(text); i++ {
			if text[i] == 0x07 {
				return i + 1
			}
			if text[i] == escapeCharacter && i+1 < len(text) && text[i+1] == '\\' {
				return i + 2
			}
		}
		return len(text)
	}
	return 2
}
