package v1

import (
	"encoding/json"
	"os"
	"path/filepath"
	"regexp"
	"strings"
	"testing"

	"github.com/clipperhouse/displaywidth"

	"github.com/chubin/wttr.in/internal/localization"
	"github.com/chubin/wttr.in/internal/options"
)

var ansiRe = regexp.MustCompile(`\x1b\[[0-9;]*m`)

func stripANSI(s string) string { return ansiRe.ReplaceAllString(s, "") }

// jsonLocalizer is a minimal localization.Localizer backed by a JSON map of
// translation keys, sufficient for printDay layout tests.
type jsonLocalizer struct {
	texts map[string]string
}

func (l jsonLocalizer) Text(lang, key string) string                    { return l.texts[key] }
func (l jsonLocalizer) Condition(lang string, code int) string          { return "" }
func (l jsonLocalizer) ConditionByName(lang, englishName string) string { return "" }
func (l jsonLocalizer) File(lang, name string) (string, error)          { return "", os.ErrNotExist }

func loadV1Texts(t *testing.T, langDir string) map[string]string {
	t.Helper()
	data, err := os.ReadFile(filepath.Join("..", "..", "..", "share", "translations", langDir, "v1.json"))
	if err != nil {
		t.Fatalf("read v1.json: %v", err)
	}
	var m map[string]string
	if err := json.Unmarshal(data, &m); err != nil {
		t.Fatalf("parse v1.json: %v", err)
	}
	return m
}

func testWeather() weather {
	mk := func(hour int, desc string) cond {
		c := cond{
			Time:           hour,
			TempC:          8,
			FeelsLikeC:     7,
			PrecipMM:       0.1,
			VisibleDistKM:  10,
			WeatherCode:    116,
			Winddir16Point: "E",
			WindspeedKmph:  6,
			WindGustKmph:   10,
		}
		c.WeatherDesc = append(c.WeatherDesc, struct{ Value string }{Value: desc})
		return c
	}
	return weather{
		Date: "2026-12-08",
		Hourly: []cond{
			mk(900, "Patchy rain nearby"),
			mk(1200, "Patchy rain nearby"),
			mk(1800, "Patchy rain nearby"),
			mk(2200, "Patchy rain nearby"),
		},
	}
}

// runeCols returns the display columns of the given box-drawing runes.
func runeCols(s string, chars string) [][2]int {
	var out [][2]int
	cum := 0
	for _, c := range s {
		if strings.ContainsRune(chars, c) {
			out = append(out, [2]int{cum, 0})
		}
		cum += displaywidth.String(string(c))
	}
	return out
}

// TestPrintDayRowsAligned verifies that every line produced by printDay has
// the same terminal display width, so the box-drawing borders line up even
// when the localized date string is wider than the 13-column slot (e.g. the
// Chinese date "12月08日星期二" is 14 columns wide).
func TestPrintDayRowsAligned(t *testing.T) {
	cases := []struct {
		name string
		lang string
		dir  string
	}{
		{"en-wide", "en", "en"},
		{"zh-wide", "zh", "zh"},
		{"zh-cn-wide", "zh-cn", "zh-cn"},
	}
	for _, narrow := range []bool{false, true} {
		for _, tc := range cases {
			name := tc.name
			if narrow {
				name += "-narrow"
			}
			t.Run(name, func(t *testing.T) {
				l10n := localization.New(jsonLocalizer{texts: loadV1Texts(t, tc.dir)}, &options.Options{Lang: tc.lang})
				opts := &options.Options{Lang: tc.lang, Narrow: narrow}
				r := NewV1Renderer()
				lines, err := r.printDay(testWeather(), opts, l10n)
				if err != nil {
					t.Fatalf("printDay: %v", err)
				}
				if len(lines) == 0 {
					t.Fatal("no lines produced")
				}
				// Compare only the table frame rows (starting with a box
				// char); the floating decoration line above the date and
				// content rows with ANSI colors are not frame rows.
				want := -1
				for i, line := range lines {
					if !strings.ContainsRune("┌│├└", rune(line[0])) {
						continue
					}
					got := displaywidth.String(stripANSI(line))
					if want == -1 {
						want = got
						continue
					}
					if got != want {
						t.Errorf("line %d width = %d, want %d (row 0)\nline: %q", i, got, want, stripANSI(line))
					}
				}

				// Decoration alignment: the ┌…┐ line above the table and the
				// └…┬…┘ box in the names row must span EXACTLY the date text
				// cell (between ┤ and ├ on the date row).
				clean := make([]string, len(lines))
				for i, l := range lines {
					clean[i] = stripANSI(l)
				}
				var dateStart, dateEnd int
				var dateLine, decoLine, namesLine string
				for _, l := range clean {
					if i := strings.Index(l, "┤"); i >= 0 && dateLine == "" {
						dateLine = l
						end := i + len("┤") // ┤ is 3 bytes; don't slice mid-rune
						j := end + strings.Index(l[end:], "├")
						dateStart = runeCols(l, "┤")[0][0] + 1
						dateEnd = dateStart + displaywidth.String(l[end:j]) - 1
					} else if strings.HasPrefix(l, " ") && strings.Contains(l, "┌") && decoLine == "" {
						decoLine = l
					} else if strings.Contains(l, "└") && strings.Contains(l, "┬") && !strings.HasPrefix(l, "└") && namesLine == "" {
						namesLine = l
					}
				}
				if dateLine == "" || decoLine == "" || namesLine == "" {
					t.Fatalf("missing lines: date=%q deco=%q names=%q", dateLine, decoLine, namesLine)
				}
				dCols := runeCols(decoLine, "┌┐")
				if dCols[0][0] != dateStart-1 || dCols[1][0] != dateEnd+1 {
					t.Errorf("top decoration spans [%d,%d], date text spans [%d,%d]\ndeco:  %q\ndata:  %q",
						dCols[0][0], dCols[1][0], dateStart, dateEnd, decoLine, dateLine)
				}
				bCols := runeCols(namesLine, "└┘")
				if len(bCols) < 2 || bCols[0][0] != dateStart-1 || bCols[len(bCols)-1][0] != dateEnd+1 {
					t.Errorf("bottom box spans [%d,%d], date text spans [%d,%d]\nnames: %q\ndata:  %q",
						bCols[0][0], bCols[len(bCols)-1][0], dateStart, dateEnd, namesLine, dateLine)
				}
			})
		}
	}
}
