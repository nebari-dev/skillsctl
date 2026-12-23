package cmd

import (
	"io"
	"path"
	"strconv"
	"strings"
	"unicode"
	"unicode/utf8"
)

// safeWriter makes characters visible that a terminal would act on or hide.
// Names, descriptions, skill content and error messages come from the registry,
// and could otherwise erase lines, change the window title or reorder text.
//
// Every Write must hold whole characters, which fmt and tabwriter guarantee.
type safeWriter struct {
	w io.Writer
}

func (s safeWriter) Write(p []byte) (int, error) {
	if _, err := io.WriteString(s.w, escapeHidden(string(p))); err != nil {
		return 0, err
	}
	return len(p), nil
}

func escapeHidden(s string) string {
	s = strings.ReplaceAll(s, "\r\n", "\n")
	var b strings.Builder
	prev := '\n' // the last character, or a line break if that was escaped
	for i := 0; i < len(s); {
		r, size := utf8.DecodeRuneInString(s[i:])
		char := s[i : i+size]
		if (isHidden(r) && !isJoined(prev, r, s[i+size:])) || (r == utf8.RuneError && size == 1) {
			quoted := strconv.QuoteToASCII(char)
			char, r = quoted[1:len(quoted)-1], '\n'
		}
		b.WriteString(char)
		prev = r
		i += size
	}
	return b.String()
}

func isHidden(r rune) bool {
	if r == '\n' || r == '\t' {
		return false
	}
	switch r {
	case '\u2800', '\U0001D159', '\U00016FE4': // letters and symbols that are blank
		return true
	}
	return unicode.In(r, unicode.Cc, unicode.Cf, unicode.Zl, unicode.Zp,
		unicode.Variation_Selector, unicode.Other_Default_Ignorable_Code_Point)
}

// isJoined reports whether r is an invisible character that emoji and several
// scripts need between prev and rest. Only one is let through at a time, and
// only after something visible, because they can carry hidden text.
func isJoined(prev, r rune, rest string) bool {
	const textStyle, emojiStyle, keycap = '\ufe0e', '\ufe0f', "\u20e3"
	visible := prev > unicode.MaxASCII && unicode.IsGraphic(prev) && !unicode.IsSpace(prev) && !isHidden(prev)
	switch r {
	case textStyle, emojiStyle:
		return visible || (strings.ContainsRune("0123456789#*", prev) && strings.HasPrefix(rest, keycap))
	case '\u200c', '\u200d':
		return visible || prev == emojiStyle
	}
	return false
}

// oneLine keeps a value on its own line, so that it cannot look like another
// field or table row.
func oneLine(s string) string {
	return escapeHidden(strings.Join(strings.Fields(s), " "))
}

// fileName returns the path that installing an archive entry writes to. It is
// quoted if spaces or special characters could make it look like another path.
func fileName(entry string) string {
	name := path.Clean(entry)
	if strings.ContainsFunc(name, isHidden) {
		return strconv.QuoteToASCII(name)
	}
	if quoted := strconv.Quote(name); quoted != `"`+name+`"` || oneLine(name) != name {
		return quoted
	}
	return name
}
