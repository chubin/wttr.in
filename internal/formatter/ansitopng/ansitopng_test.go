package ansitopng

import (
	"bytes"
	"image/png"
	"strings"
	"testing"
)

// A text longer than the default screen must not lose its first lines.
func TestRenderANSI_LongText(t *testing.T) {
	const lines = ROWS + 63

	out, err := RenderANSI(strings.Repeat("\033[31mx\033[0m\n", lines), NewPNGOptions())
	if err != nil {
		t.Fatal(err)
	}
	img, err := png.Decode(bytes.NewReader(out))
	if err != nil {
		t.Fatal(err)
	}
	if got := img.Bounds().Dy(); got < lines*CHAR_HEIGHT {
		t.Errorf("PNG is %d pixels high, want at least %d", got, lines*CHAR_HEIGHT)
	}
}

func TestScreenRows(t *testing.T) {
	for _, tc := range []struct {
		name, text string
		want       int
	}{
		{"short", "a\nb\n", ROWS},
		{"long", strings.Repeat("a\n", 200), 202},
		{"limited", strings.Repeat("\n", 100000), MAX_ROWS},
		{"wrapped", strings.Repeat(strings.Repeat("a", COLS+1)+"\n", 100), 202},
		{"colours take no columns", strings.Repeat("\033[38;2;1;2;3m"+strings.Repeat("a", COLS)+"\n", 100), 102},
	} {
		if got := screenRows(tc.text); got != tc.want {
			t.Errorf("%s: %d rows, want %d", tc.name, got, tc.want)
		}
	}
}

// Coloured spaces at the end of a line are drawn, plain ones are cut off.
func TestRenderANSI_ColoredSpaces(t *testing.T) {
	for text, columns := range map[string]int{
		"x  ":                               1,
		"x\033[48;2;243;239;228m  \033[0m ": 3,
	} {
		out, err := RenderANSI(text, NewPNGOptions())
		if err != nil {
			t.Fatal(err)
		}
		img, err := png.Decode(bytes.NewReader(out))
		if err != nil {
			t.Fatal(err)
		}
		if got := img.Bounds().Dx(); got != columns*CHAR_WIDTH {
			t.Errorf("%q: PNG is %d pixels wide, want %d", text, got, columns*CHAR_WIDTH)
		}
	}
}
