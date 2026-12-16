package v4

import (
	"bytes"
	"flag"
	"os"
	"path/filepath"
	"regexp"
	"strings"
	"testing"

	"github.com/chubin/wttr.in/internal/assets"
	"github.com/chubin/wttr.in/internal/domain"
	"github.com/chubin/wttr.in/internal/options"
	"github.com/chubin/wttr.in/internal/translate"
)

var update = flag.Bool("update", false, "update golden files")

// The weather of the v1 tests: Heideck, 2026-04-03.
const weatherFile = "../v1/testdata/weather.json"

var heideck = domain.Location{
	Name:        "Heideck",
	Country:     "Deutschland",
	CountryCode: "DE",
	Latitude:    49.1336509,
	Longitude:   11.124544,
	FullAddress: "Heideck, Landkreis Roth, Bayern, 91180, Deutschland",
}

func TestRenderer_Render(t *testing.T) {
	raw, err := os.ReadFile(weatherFile)
	if err != nil {
		t.Fatalf("failed to load weather data: %v", err)
	}
	weather := domain.WeatherRaw(raw)
	localizer := translate.NewBundle(assets.FS)

	cases := []struct {
		golden string
		opts   options.Options
	}{
		{"current_color", options.Options{Lang: "en", CurrentOnly: true, Quiet: true}},
		{"narrow_color", options.Options{Lang: "en", CurrentPlusToday: true, Narrow: true}},
		{"three_days", options.Options{Lang: "en", NoTerminal: true}},
		{"narrow", options.Options{Lang: "en", Narrow: true, NoTerminal: true}},
		{"imperial", options.Options{Lang: "en", CurrentPlusToday: true, UseImperial: true, NoTerminal: true}},
		{"wind_ms", options.Options{Lang: "en", CurrentPlusToday: true, UseMsForWind: true, NoTerminal: true}},
		{"dumb", options.Options{Lang: "en", CurrentPlusToday: true, Dumb: true, NoTerminal: true}},
		{"ukrainian", options.Options{Lang: "uk", CurrentPlusToday: true, NoTerminal: true}},
		{"hebrew", options.Options{Lang: "he", CurrentPlusToday: true, NoTerminal: true}},
	}
	for _, tc := range cases {
		t.Run(tc.golden, func(t *testing.T) {
			opts := tc.opts
			location := heideck
			out, err := NewV4Renderer().Render(domain.Query{Options: &opts, Location: &location, Weather: &weather}, localizer)
			if err != nil {
				t.Fatalf("Render failed: %v", err)
			}
			path := filepath.Join("testdata", tc.golden+".txt")
			if *update {
				if err := os.WriteFile(path, out.Content, 0o644); err != nil {
					t.Fatal(err)
				}
				return
			}
			want, err := os.ReadFile(path)
			if err != nil {
				t.Fatalf("failed to read golden file %s: %v", path, err)
			}
			if !bytes.Equal(out.Content, want) {
				t.Errorf("output differs from %s; run go test ./internal/renderer/v4 -update and review the diff", path)
			}
			if opts.NoTerminal && bytes.Contains(out.Content, []byte("\033[")) {
				t.Errorf("output without a terminal contains escape sequences")
			}
			if !opts.NoTerminal {
				if !out.Truecolor || !bytes.Contains(out.Content, []byte("\033[38;2;")) {
					t.Errorf("colour output is not marked or written as 24-bit colour")
				}
			}
		})
	}
}

func renderLines(t *testing.T, opts options.Options) []string {
	t.Helper()
	raw, err := os.ReadFile(weatherFile)
	if err != nil {
		t.Fatal(err)
	}
	weather := domain.WeatherRaw(raw)
	out, err := NewV4Renderer().Render(domain.Query{Options: &opts, Location: &heideck, Weather: &weather}, translate.NewBundle(assets.FS))
	if err != nil {
		t.Fatal(err)
	}

	return strings.Split(string(out.Content), "\n")
}

func TestRenderer_FitsEightyColumns(t *testing.T) {
	for _, opts := range []options.Options{{Lang: "en"}, {Lang: "en", Narrow: true}, {Lang: "he"}} {
		opts.NoCity = true // the address line has no limit
		for i, line := range renderLines(t, opts) {
			if w := width(line); w > reportWidth || w > 80 {
				t.Errorf("%s, narrow=%v: line %d is %d columns wide", opts.Lang, opts.Narrow, i+1, w)
			}
		}
	}
}

func TestRenderer_NarrowShowsDayAndNight(t *testing.T) {
	report := strings.Join(renderLines(t, options.Options{Lang: "en", Narrow: true, NoTerminal: true}), "\n")
	for caption, want := range map[string]int{"Morning 09:00": 0, "Noon 12:00": 3, "Evening 18:00": 0, "Night 21:00": 3} {
		if got := strings.Count(report, caption); got != want {
			t.Errorf("%d cards %q, want %d", got, caption, want)
		}
	}
}

func TestRenderer_Hourly(t *testing.T) {
	report := strings.Join(renderLines(t, options.Options{Lang: "en", View: "v4h", CurrentPlusToday: true, NoTerminal: true}), "\n")
	at := -1
	for _, caption := range []string{"00:00", "03:00", "06:00", "09:00", "12:00", "15:00", "18:00", "21:00"} {
		next := strings.Index(report, caption)
		if next <= at || strings.Count(report, caption) != 1 {
			t.Errorf("no single card %s after the previous one", caption)
		}
		at = next
	}
}

// Right to left, the first card of a row and every text are at the right edge.
func TestRenderer_RightToLeft(t *testing.T) {
	lines := renderLines(t, options.Options{Lang: "he", CurrentPlusToday: true, NoTerminal: true})
	if w := width(lines[0]); w != reportWidth || !strings.HasPrefix(strings.TrimSpace(lines[0]), "Heideck ") {
		t.Errorf("header is %d columns wide: %q", w, lines[0])
	}
	found := false
	for _, line := range lines {
		if morning, noon := strings.Index(line, "09:00"), strings.Index(line, "12:00"); morning >= 0 && noon >= 0 {
			found = true
			if morning < noon {
				t.Errorf("morning is left of noon: %q", line)
			}
		}
	}
	if !found {
		t.Errorf("no row with morning and noon")
	}
}

func TestRenderer_InvertedColors(t *testing.T) {
	plain := painter{opts: &options.Options{}}
	inverted := painter{opts: &options.Options{InvertedColors: true}}
	if want := bg(0x463e36) + fg(0xf3efe4) + "x\033[0m"; inverted.frame("x") != want {
		t.Errorf("inverted frame: %q", inverted.frame("x"))
	}
	scene := paint(moment{sky: skyClear, isDay: true, hour: 12})
	frames := strings.NewReplacer(plain.frame("  "), "", inverted.frame("  "), "")
	if frames.Replace(plain.sceneRows(scene)[3]) != frames.Replace(inverted.sceneRows(scene)[3]) {
		t.Errorf("the photo itself must stay the same")
	}
}

func TestTempColor(t *testing.T) {
	dark := painter{opts: &options.Options{}}
	light := painter{opts: &options.Options{InvertedColors: true}}
	for _, tc := range []struct {
		celsius     int
		dark, light uint32
	}{
		{-30, 0xd700ff, 0x000000}, {-15, 0xd75fff, 0x00005f}, {-3, 0x00ffff, 0x0000ff}, {0, 0x00ffd7, 0x008787},
		{9, 0x00ff00, 0x00af00}, {10, 0x5fff00, 0x00af5f}, {24, 0xffff00, 0x878700}, {36, 0xff5f00, 0x5f0000}, {37, 0xff0000, 0xff0000},
	} {
		if got := dark.tempColor(tc.celsius); got != tc.dark {
			t.Errorf("%d: %06x, want %06x", tc.celsius, got, tc.dark)
		}
		if got := light.tempColor(tc.celsius); got != tc.light {
			t.Errorf("%d inverted: %06x, want %06x", tc.celsius, got, tc.light)
		}
	}
}

func TestRenderer_NoData(t *testing.T) {
	empty := domain.WeatherRaw(`{"current_condition": [], "weather": []}`)
	for _, weather := range []*domain.WeatherRaw{nil, &empty} {
		if _, err := NewV4Renderer().Render(domain.Query{Weather: weather}, translate.NewBundle(assets.FS)); err == nil {
			t.Errorf("expected an error without weather data")
		}
	}
}

// A colour is written only where it changes, which keeps the default colour
// report far below one escape pair per cell.
func TestRenderer_ColorsOnlyWhereTheyChange(t *testing.T) {
	opts := options.Options{Lang: "en"}
	p := painter{opts: &opts}
	rows := p.sceneRows(paint(moment{sky: skyOvercast, isDay: true, hour: 12}))
	if got := strings.Count(rows[0], "\033[38;2;"); got != 3 { // the scene and both frame sides
		t.Errorf("a plain sky row sets the foreground %d times, want 3", got)
	}
	cells := 0
	for _, row := range rows {
		cells += strings.Count(row, "▀")
		if width(row) != cardWidth {
			t.Errorf("row is %d columns wide, want %d", width(row), cardWidth)
		}
	}
	if want := sceneWidth * sceneHeight / 2; cells != want {
		t.Errorf("%d cells, want %d", cells, want)
	}
}

func TestRenderer_HebrewInBrowser(t *testing.T) {
	opts := options.Options{Lang: "he", NoTerminal: true, Output: "html", CurrentPlusToday: true, Narrow: true}
	out := strings.Join(renderLines(t, opts), "\n")
	for _, want := range []string{"תחזית מזג האוויר: Heideck", "\u05d9\u05b0\ufb4b\u05dd 12:00"} {
		if !strings.Contains(out, want) {
			t.Errorf("no %q in:\n%s", want, out)
		}
	}
}

func TestRenderer_ArabicCaptionsInTheirSlots(t *testing.T) {
	want := map[string]string{"09:00": "ﺎﻠﺼﺑﺎﺣ", "12:00": "ﺎﻠﻈﻫﺭ", "18:00": "ﺎﻠﻤﺳﺍﺀ", "21:00": "ﺎﻠﻠﻴﻟ"}
	for _, output := range []string{"text", "html", "png"} {
		lines := renderLines(t, options.Options{Lang: "ar", NoTerminal: true, Output: output})
		for clock, caption := range want {
			found := false
			for _, line := range lines {
				for _, column := range regexp.MustCompile(" {2,}").Split(line, -1) {
					if strings.Contains(column, clock) {
						found = true
						if !strings.Contains(column, caption) {
							t.Errorf("%s: %q has no %q", output, column, caption)
						}
					}
				}
			}
			if !found {
				t.Errorf("%s: no card at %s", output, clock)
			}
		}
	}
}

func TestRenderer_MissingValues(t *testing.T) {
	weather := domain.WeatherRaw(`{"current_condition": [{"temp_C": "7", "weatherCode": "113",
		"windspeedKmph": "NaN", "windspeedMiles": "Inf", "precipMM": "-Inf", "precipInches": "1e400"}], "weather": []}`)
	for _, tc := range []struct {
		opts options.Options
		want []string
	}{
		{options.Options{Lang: "en", NoTerminal: true}, []string{"7 °C", "— km/h", "— mm"}},
		{options.Options{Lang: "en", NoTerminal: true, UseImperial: true}, []string{"45 °F", "— mph", "— in"}},
	} {
		query := domain.Query{Weather: &weather, Options: &tc.opts}
		out, err := NewV4Renderer().Render(query, translate.NewBundle(assets.FS))
		if err != nil {
			t.Fatal(err)
		}
		for _, want := range tc.want {
			if !strings.Contains(string(out.Content), want) {
				t.Errorf("no %q in:\n%s", want, out.Content)
			}
		}
	}
}

func TestRenderer_CurrentWithoutForecast(t *testing.T) {
	weather := domain.WeatherRaw(`{"current_condition": [{"temp_C": "7", "FeelsLikeC": "7", "weatherCode": "113"}], "weather": []}`)
	out, err := NewV4Renderer().Render(domain.Query{Weather: &weather}, translate.NewBundle(assets.FS))
	if err != nil || !strings.Contains(string(out.Content), "°C") {
		t.Errorf("no current photo without a forecast: %v", err)
	}
}
