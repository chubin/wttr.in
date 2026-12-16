package formatter

import (
	"fmt"
	"html"
	"regexp"
	"strconv"
	"strings"
	"unicode"
)

var (
	sgr       = regexp.MustCompile("\033\\[([0-9;]*)m")
	columnGap = regexp.MustCompile(" {2,}")
)

// textStyle is what the SGR sequences read so far have switched on.
type textStyle struct {
	bold   bool
	code   int    // a basic foreground colour: 30..37 or 90..97
	fg, bg string // 24-bit colours as #rrggbb
}

// apply changes the style by the parameters of one SGR sequence. It knows the
// resets, bold, the basic foreground colours and the 24-bit colours; colours
// of the 256-colour palette are skipped.
func (s *textStyle) apply(params string) {
	codes := strings.Split(params, ";")
	for i := 0; i < len(codes); i++ {
		code, _ := strconv.Atoi(codes[i]) // an empty parameter is a reset
		switch {
		case code == 0:
			*s = textStyle{}
		case code == 1:
			s.bold = true
		case code >= 30 && code <= 37, code >= 90 && code <= 97:
			s.code, s.fg = code, ""
		case code == 22:
			s.bold = false
		case code == 39:
			s.code, s.fg = 0, ""
		case code == 49:
			s.bg = ""
		case (code == 38 || code == 48) && i+2 < len(codes) && codes[i+1] == "5":
			i += 2
		case (code == 38 || code == 48) && i+4 < len(codes) && codes[i+1] == "2":
			color := hexColor(codes[i+2 : i+5])
			if code == 38 {
				s.code, s.fg = 0, color
			} else {
				s.bg = color
			}
			i += 4
		}
	}
}

func hexColor(channels []string) string {
	color := "#"
	for _, channel := range channels {
		v, _ := strconv.Atoi(channel)
		color += fmt.Sprintf("%02x", min(max(v, 0), 255))
	}

	return color
}

// wrap puts a text with this style into a span. Half blocks become spaces on
// a two-colour background: that fills the whole line height in every font,
// while the glyphs would leave gaps between the lines.
func (s *textStyle) wrap(text string) string {
	var classes, css []string
	if s.bold {
		classes = append(classes, "term-fg1")
	}
	if s.code >= 90 {
		classes = append(classes, fmt.Sprintf("term-fgi%d", s.code))
	} else if s.code > 0 {
		classes = append(classes, fmt.Sprintf("term-fg%d", s.code))
	}

	switch blocks := strings.Count(text, "▀"); {
	case s.fg != "" && s.bg != "" && blocks > 0 && blocks*len("▀") == len(text):
		text = strings.Repeat(" ", blocks)
		css = append(css, "display:inline-block", fmt.Sprintf("background:linear-gradient(%s 50%%,%s 50%%)", s.fg, s.bg))
	default:
		if s.fg != "" {
			css = append(css, "color:"+s.fg)
		}
		if s.bg != "" {
			css = append(css, "display:inline-block", "background:"+s.bg)
		}
	}

	text = isolate(text)
	if len(classes) == 0 && len(css) == 0 {
		return text
	}
	attributes := ""
	if len(classes) > 0 {
		attributes += ` class="` + strings.Join(classes, " ") + `"`
	}
	if len(css) > 0 {
		attributes += ` style="` + strings.Join(css, ";") + `"`
	}

	return "<span" + attributes + ">" + text + "</span>"
}

// isolate escapes a text. A browser reorders right-to-left text, and would
// take texts in neighbouring columns as one run and swap them, so every column
// with such text, up to a gap of two spaces, is put into an element of its own.
func isolate(text string) string {
	var out strings.Builder
	pos := 0
	write := func(column string) {
		if strings.IndexFunc(column, isRightToLeft) < 0 {
			out.WriteString(html.EscapeString(column))
			return
		}
		out.WriteString("<bdi>" + html.EscapeString(column) + "</bdi>")
	}
	for _, gap := range columnGap.FindAllStringIndex(text, -1) {
		write(text[pos:gap[0]])
		out.WriteString(text[gap[0]:gap[1]])
		pos = gap[1]
	}
	write(text[pos:])

	return out.String()
}

func isRightToLeft(r rune) bool {
	return unicode.In(r, unicode.Hebrew, unicode.Arabic)
}

// truecolorToHTML converts a report with 24-bit colours, which the buildkite
// converter does not support, into HTML for a block with preserved spaces.
func truecolorToHTML(content string) string {
	var (
		out   strings.Builder
		style textStyle
	)

	// A span must not reach over the end of a line.
	write := func(text string) {
		for i, line := range strings.Split(text, "\n") {
			if i > 0 {
				out.WriteString("\n")
			}
			if line != "" {
				out.WriteString(style.wrap(line))
			}
		}
	}

	pos := 0
	for _, m := range sgr.FindAllStringSubmatchIndex(content, -1) {
		write(content[pos:m[0]])
		style.apply(content[m[2]:m[3]])
		pos = m[1]
	}
	write(content[pos:])

	// A line height of whole pixels keeps the rows of a picture without gaps.
	return `<div style="line-height:15px">` + out.String() + "</div>"
}
