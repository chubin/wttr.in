package weather

import (
	"testing"

	"github.com/chubin/wttr.in/internal/domain"
	"github.com/chubin/wttr.in/internal/options"
)

func TestReduceColors(t *testing.T) {
	const truecolor, reduced, plain = "\033[38;2;95;135;215mx\033[0m", "\033[38;5;68mx\033[0m", "x"
	for _, tc := range []struct {
		name string
		keep bool
		opts options.Options
		want string
	}{
		{"other views", false, options.Options{Output: "text"}, reduced},
		{"kept in a terminal", true, options.Options{Output: "text"}, truecolor},
		{"kept in PNG", true, options.Options{Output: "png"}, truecolor},
		{"kept in HTML", true, options.Options{Output: "html"}, truecolor},
		{"no terminal", true, options.Options{NoTerminal: true}, plain},
	} {
		got := string(reduceColors(domain.RenderOutput{Content: []byte(truecolor), Truecolor: tc.keep}, &tc.opts))
		if got != tc.want {
			t.Errorf("%s: %q, want %q", tc.name, got, tc.want)
		}
	}
}
