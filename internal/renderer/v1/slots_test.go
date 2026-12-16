package v1

import (
	"encoding/json"
	"fmt"
	"regexp"
	"strings"
	"testing"
	"unicode/utf8"

	"github.com/chubin/wttr.in/internal/assets"
	"github.com/chubin/wttr.in/internal/domain"
	"github.com/chubin/wttr.in/internal/localization"
	"github.com/chubin/wttr.in/internal/options"
	"github.com/chubin/wttr.in/internal/translate"
)

// slotDescriptions gives every three-hourly entry of a day its own
// description, so that a column can be traced back to its entry.
var slotDescriptions = map[string]string{"900": "Cond0900", "1200": "Cond1200", "1800": "Cond1800", "2100": "Cond2100"}

func slotWeather(t *testing.T) *domain.WeatherRaw {
	t.Helper()
	hourly := []map[string]any{}
	for _, time := range []string{"0", "300", "600", "900", "1200", "1500", "1800", "2100"} {
		desc, ok := slotDescriptions[time]
		if !ok {
			desc = "Other" + time
		}
		hourly = append(hourly, map[string]any{
			"time": time, "tempC": "5", "tempF": "41", "FeelsLikeC": "5", "FeelsLikeF": "41",
			"weatherCode": "113", "weatherDesc": []map[string]string{{"value": desc}},
		})
	}
	raw, err := json.Marshal(map[string]any{
		"current_condition": []map[string]any{{"temp_C": "5", "weatherCode": "113", "weatherDesc": []map[string]string{{"value": "Now"}}}},
		"weather":           []map[string]any{{"date": "2026-04-03", "hourly": hourly}},
	})
	if err != nil {
		t.Fatal(err)
	}
	weather := domain.WeatherRaw(raw)

	return &weather
}

var ansi = regexp.MustCompile("\033\\[[0-9;]*m")

// column is the column of a byte offset in a line, counted in runes.
func column(line string, offset int) int {
	return utf8.RuneCountInString(line[:offset])
}

// TestPrintDay_CaptionsMatchTheirData checks, for every language direction and
// both layouts, that the entry under each caption is the one of its time.
func TestPrintDay_CaptionsMatchTheirData(t *testing.T) {
	localizer := translate.NewBundle(assets.FS)
	captionTimes := map[string]string{
		"CAPTION_MORNING": "900", "CAPTION_NOON": "1200", "CAPTION_EVENING": "1800", "CAPTION_NIGHT": "2100",
	}
	for _, lang := range []string{"en", "he", "fa", "ar"} {
		for _, narrow := range []bool{false, true} {
			t.Run(fmt.Sprintf("%s narrow=%v", lang, narrow), func(t *testing.T) {
				opts := &options.Options{Lang: lang, NoTerminal: true, CurrentPlusToday: true, Narrow: narrow}
				out, err := NewV1Renderer().Render(domain.Query{Options: opts, Location: &domain.Location{Name: "Kyiv"}, Weather: slotWeather(t)}, localizer)
				if err != nil {
					t.Fatal(err)
				}
				lines := strings.Split(ansi.ReplaceAllString(string(out.Content), ""), "\n")
				l10n := localizerText(localizer, opts)

				// Columns are 31 runes wide; the line of captions and the
				// lines of the entries share them.
				shown := 0
				for key, time := range captionTimes {
					caption := l10n(key)
					captionColumn := -1
					for _, line := range lines {
						if i := strings.Index(line, caption); i >= 0 && strings.Contains(line, "└──────┬──────┘") {
							captionColumn = column(line, i) / 31
						}
					}
					dataColumn := -1
					for _, line := range lines {
						if i := strings.Index(line, slotDescriptions[time]); i >= 0 {
							dataColumn = column(line, i) / 31
						}
					}
					if captionColumn < 0 && dataColumn < 0 {
						continue // a slot the narrow layout leaves out
					}
					shown++
					if captionColumn != dataColumn {
						t.Errorf("%s (%q) is in column %d, its entry of %s in column %d:\n%s",
							key, caption, captionColumn, time, dataColumn, out.Content)
					}
					if narrow && (key == "CAPTION_MORNING" || key == "CAPTION_EVENING") {
						t.Errorf("narrow layout shows %s", key)
					}
				}
				if want := map[bool]int{false: 4, true: 2}[narrow]; shown != want {
					t.Errorf("%d slots shown, want %d", shown, want)
				}
			})
		}
	}
}

// TestPrintDay_NarrowOrder checks that a narrow day has noon first in the
// reading order: on the left, or on the right in a right-to-left language.
func TestPrintDay_NarrowOrder(t *testing.T) {
	localizer := translate.NewBundle(assets.FS)
	for lang, noonLeft := range map[string]bool{"en": true, "uk": true, "he": false, "fa": false, "ar": false} {
		opts := &options.Options{Lang: lang, NoTerminal: true, CurrentPlusToday: true, Narrow: true}
		out, err := NewV1Renderer().Render(domain.Query{Options: opts, Location: &domain.Location{Name: "Kyiv"}, Weather: slotWeather(t)}, localizer)
		if err != nil {
			t.Fatal(err)
		}
		s := string(out.Content)
		noon, night := strings.Index(s, slotDescriptions["1200"]), strings.Index(s, slotDescriptions["2100"])
		if noon < 0 || night < 0 || (noon < night) != noonLeft {
			t.Errorf("%s: noon at %d, night at %d, noon on the left: %v\n%s", lang, noon, night, noonLeft, s)
		}
	}
}

func localizerText(localizer localization.Localizer, opts *options.Options) func(string) string {
	return localization.New(localizer, opts).Text
}
