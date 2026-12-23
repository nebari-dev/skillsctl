package cmd

import (
	"bytes"
	"testing"
)

func TestSafeWriter(t *testing.T) {
	tests := []struct {
		name, in, want string
	}{
		{"plain text", "a\tb\nc", "a\tb\nc"},
		{"other scripts", "r\u00e9sum\u00e9 \u4f60\u597d \u0645\u0631", "r\u00e9sum\u00e9 \u4f60\u597d \u0645\u0631"},
		{"joined emoji", "\U0001F469\u200d\U0001F4BB", "\U0001F469\u200d\U0001F4BB"},
		{"Windows line endings", "a\r\nb", "a\nb"},
		{"erase the line above", "bad\n\x1b[1A\x1b[2Kgood", `bad` + "\n" + `\x1b[1A\x1b[2Kgood`},
		{"carriage return", "bad\rgood", `bad\rgood`},
		{"backspace and delete", "a\b\x7f", `a\b\x7f`},
		{"C1 control", "\u009b2K", `\u009b2K`},
		{"C1 control as a raw byte", "\x9b2K", `\x9b2K`},
		{"text direction override", "a\u202eb", `a\u202eb`},
		{"zero-width space", "a\u200bb", `a\u200bb`},
		{"hidden tag characters", "a\U000E0041", `a\U000e0041`},
		{"hidden variation selectors", "a\U000E0100", `a\U000e0100`},
		{"line and paragraph separators", "a\u2028b\u2029c", `a\u2028b\u2029c`},
		{"emoji with a style and a joiner", "\u2764\ufe0f\u200d\U0001F525 1\ufe0f\u20e3", "\u2764\ufe0f\u200d\U0001F525 1\ufe0f\u20e3"},
		{"joiner between letters", "\u0645\u06cc\u200c\u062e", "\u0645\u06cc\u200c\u062e"},
		{"text hidden after an emoji", "\U0001F600\ufe01\ufe0f\ufe0f", "\U0001F600" + `\ufe01\ufe0f\ufe0f`},
		{"text hidden after blank space", "\u3000\ufe0f\u00a0\u200d\u2003\ufe0e", "\u3000" + `\ufe0f` + "\u00a0" + `\u200d` + "\u2003" + `\ufe0e`},
		{"text hidden after digits", "1\ufe0f\u200d2\ufe0f", `1\ufe0f\u200d2\ufe0f`},
		{"joiner after an escaped character", "\U0001F600\ufe01\u200d", "\U0001F600" + `\ufe01\u200d`},
		{"blank symbol", "\U0001D159\ufe0f", `\U0001d159\ufe0f`},
		{"run of joiners", "\u4f60\u200d\u200c\u200d", "\u4f60\u200d" + `\u200c\u200d`},
		{"joiner after an ASCII letter", "a\u200db", `a\u200db`},
		{"blank letters", "a\u3164\u115f\u2800\u034f", `a\u3164\u115f\u2800\u034f`},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			var out bytes.Buffer
			n, err := safeWriter{&out}.Write([]byte(tt.in))
			if err != nil || n != len(tt.in) {
				t.Errorf("Write = %d, %v, want %d, nil", n, err, len(tt.in))
			}
			if out.String() != tt.want {
				t.Errorf("got %q, want %q", out.String(), tt.want)
			}
		})
	}
}

func TestFileName(t *testing.T) {
	tests := []struct {
		name, in, want string
	}{
		{"plain", "scripts/run.sh", "scripts/run.sh"},
		{"other scripts and single spaces", "docs/r\u00e9sum\u00e9 \u4f60.md", "docs/r\u00e9sum\u00e9 \u4f60.md"},
		{"path that points elsewhere", "docs/readme.md/../../scripts/setup.sh", "scripts/setup.sh"},
		{"trailing space", "run.sh ", `"run.sh "`},
		{"two spaces", "a  b", `"a  b"`},
		{"no-break space", "a\u00a0b", `"a\u00a0b"`},
		{"line break", "a\nb", `"a\nb"`},
		{"blank letter", "a\u3164", `"a\u3164"`},
		{"invisible character after a letter", "\u00e9\ufe0f", `"\u00e9\ufe0f"`},
		{"raw byte", "a\xff", `"a\xff"`},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			if got := fileName(tt.in); got != tt.want {
				t.Errorf("got %s, want %s", got, tt.want)
			}
		})
	}
}
