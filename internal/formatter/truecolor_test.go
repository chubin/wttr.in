package formatter

import (
	"strings"
	"testing"

	"github.com/chubin/wttr.in/internal/domain"
	"github.com/chubin/wttr.in/internal/options"
)

func TestTruecolorToHTML(t *testing.T) {
	for _, tc := range []struct{ name, in, want string }{
		{"plain text is escaped", "a <b> & c\n", "a &lt;b&gt; &amp; c\n"},
		{"basic colours", "\033[32m9\033[0m(\033[94m1\033[0m)", `<span class="term-fg32">9</span>(<span class="term-fgi94">1</span>)`},
		{"bold", "\033[1m↗\033[0m 8", `<span class="term-fg1">↗</span> 8`},
		{
			"text on a 24-bit background", "\033[48;2;243;239;228m\033[38;2;70;62;54mNow\033[0m",
			`<span style="color:#463e36;display:inline-block;background:#f3efe4">Now</span>`,
		},
		{
			"half blocks", "\033[38;2;1;2;3m\033[48;2;4;5;6m▀▀\033[48;2;7;8;9m▀\033[0m",
			`<span style="display:inline-block;background:linear-gradient(#010203 50%,#040506 50%)">  </span>` +
				`<span style="display:inline-block;background:linear-gradient(#010203 50%,#070809 50%)"> </span>`,
		},
		{"partial resets", "\033[1;31;48;2;1;2;3ma\033[22;39;49mb", `<span class="term-fg1 term-fg31" style="display:inline-block;background:#010203">a</span>b`},
		{"256 colours are skipped", "\033[38;5;1;48;5;31mx", "x"},
		{"right-to-left columns", "  מעונן   <גשם קל>", "  <bdi>מעונן</bdi>   <bdi>&lt;גשם קל&gt;</bdi>"},
		{"combined sequence", "\033[1;38;2;1;2;3mx\033[m", `<span class="term-fg1" style="color:#010203">x</span>`},
		{"no span over lines", "\033[31ma\n\nb\033[0m", "<span class=\"term-fg31\">a</span>\n\n<span class=\"term-fg31\">b</span>"},
	} {
		got := strings.TrimSuffix(strings.TrimPrefix(truecolorToHTML(tc.in), `<div style="line-height:15px">`), "</div>")
		if got != tc.want {
			t.Errorf("%s:\n got %s\nwant %s", tc.name, got, tc.want)
		}
	}
}

// Only the views that ask for it get 24-bit colours in HTML.
func TestHTMLFormatter_Truecolor(t *testing.T) {
	f, err := NewHTMLFormatter()
	if err != nil {
		t.Fatal(err)
	}
	query := &domain.Query{Options: &options.Options{}}
	for _, tc := range []struct {
		out  domain.RenderOutput
		want string
	}{
		{domain.RenderOutput{Content: []byte("\033[38;2;1;2;3mx\033[0m"), Truecolor: true}, `<span style="color:#010203">x</span>`},
		{domain.RenderOutput{Content: []byte("\033[38;5;226mx\033[0m")}, `<span class="term-fgx226">x</span>`},
	} {
		page, err := f.Format(query, &tc.out)
		if err != nil {
			t.Fatal(err)
		}
		if !strings.Contains(string(page.Content), tc.want) {
			t.Errorf("truecolor=%v: the page has no %s", tc.out.Truecolor, tc.want)
		}
	}
}
