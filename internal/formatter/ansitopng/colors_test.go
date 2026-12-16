package ansitopng

import (
	"bytes"
	"image/color"
	"image/png"
	"testing"

	"github.com/rcarmo/go-te/pkg/te"
)

func TestTrueColorFromANSI(t *testing.T) {
	got := colorFromANSI(te.Color{Mode: te.ColorTrueColor, Name: "1c2a50"}, false)
	if want := (color.RGBA{0x1c, 0x2a, 0x50, 255}); got != want {
		t.Errorf("24-bit colour: %v, want %v", got, want)
	}
}

// pngColors renders ANSI text and returns the colours of its pixels.
func pngColors(t *testing.T, text string) map[color.RGBA]bool {
	t.Helper()
	out, err := RenderANSI(text, NewPNGOptions())
	if err != nil {
		t.Fatalf("RenderANSI: %v", err)
	}
	img, err := png.Decode(bytes.NewReader(out))
	if err != nil {
		t.Fatal(err)
	}
	found := map[color.RGBA]bool{}
	b := img.Bounds()
	for y := b.Min.Y; y < b.Max.Y; y++ {
		for x := b.Min.X; x < b.Max.X; x++ {
			r, g, bl, _ := img.At(x, y).RGBA()
			found[color.RGBA{uint8(r >> 8), uint8(g >> 8), uint8(bl >> 8), 255}] = true
		}
	}

	return found
}

// TestRenderANSITrueColor draws 24-bit colours with an ASCII letter and a
// space, which every font has, the built-in one too: the test does not depend
// on the fonts build.sh puts into the assets. The stems of H fill whole pixels,
// so its colour is there unblended.
func TestRenderANSITrueColor(t *testing.T) {
	found := pngColors(t, "\033[38;2;28;42;80m\033[48;2;243;239;228mH\033[48;2;95;135;215m \033[0m")
	for _, want := range []color.RGBA{{28, 42, 80, 255}, {243, 239, 228, 255}, {95, 135, 215, 255}} {
		if !found[want] {
			t.Errorf("PNG has no pixel of %v", want)
		}
	}
}

// TestRenderANSITrueColorHalfBlock draws the half block of the v4 pictures,
// which needs the DejaVu font of the assets.
func TestRenderANSITrueColorHalfBlock(t *testing.T) {
	fontMu.RLock()
	font := fontFiles["default"]
	fontMu.RUnlock()
	if font == "" {
		t.Skip("DejaVuSansMono.ttf is not in the assets (see build.sh)")
	}
	found := pngColors(t, "\033[38;2;28;42;80m\033[48;2;243;239;228m▀\033[0m")
	for _, want := range []color.RGBA{{28, 42, 80, 255}, {243, 239, 228, 255}} {
		if !found[want] {
			t.Errorf("PNG has no pixel of %v", want)
		}
	}
}
