package v1

import (
	"strings"

	"github.com/chubin/wttr.in/internal/domain"
)

// ConvertWeather converts domain.Weather to v1.resp
func ConvertWeather(w domain.Weather) resp {
	r := resp{}

	// Current condition
	if len(w.CurrentCondition) > 0 {
		cc := w.CurrentCondition[0]
		r.Data.Cur = []cond{convertCondFromCurrent(cc)}
	}

	// Request
	if len(w.Request) > 0 {
		r.Data.Req = []loc{
			{
				Query: w.Request[0].Query,
				Type:  w.Request[0].Type,
			},
		}
	}

	// Weather days
	for _, wd := range w.Weather {
		day := weather{
			Date:     wd.Date,
			MaxtempC: parseInt(wd.MaxTempC),
			MintempC: parseInt(wd.MinTempC),
		}

		// Astronomy
		if len(wd.Astronomy) > 0 {
			a := wd.Astronomy[0]
			day.Astronomy = []astro{
				{
					Moonrise: a.Moonrise,
					Moonset:  a.Moonset,
					Sunrise:  a.Sunrise,
					Sunset:   a.Sunset,
				},
			}
		}

		// Hourly
		for _, h := range wd.Hourly {
			day.Hourly = append(day.Hourly, convertCondFromHourly(h))
		}

		r.Data.Weather = append(r.Data.Weather, day)
	}

	return r
}

// getTranslatedDesc returns the best available translation (lang_xx first, then English)
func getTranslatedDesc(weatherDesc, langXX []domain.ValueItem, fallback string) string {
	if len(langXX) > 0 && langXX[0].Value != "" {
		return langXX[0].Value
	}
	if len(weatherDesc) > 0 && weatherDesc[0].Value != "" {
		return weatherDesc[0].Value
	}
	return fallback
}

// Code 113 covers both Sunny and Clear. Use the original description before
// localization, since the provider already distinguishes day from night.
func isClearNight(code string, desc []domain.ValueItem) bool {
	return code == "113" && len(desc) > 0 && strings.EqualFold(strings.TrimSpace(desc[0].Value), "Clear")
}

// Helper: convert current_condition
func convertCondFromCurrent(cc domain.CurrentCondition) cond {
	return cond{
		clearNight:     isClearNight(cc.WeatherCode, cc.WeatherDesc),
		FeelsLikeC:     parseInt(cc.FeelsLikeC),
		PrecipMM:       parseFloat32(cc.PrecipMM),
		TempC2:         parseInt(cc.TempC),
		VisibleDistKM:  parseInt(cc.Visibility),
		WeatherCode:    parseInt(cc.WeatherCode),
		WindspeedKmph:  parseInt(cc.WindspeedKmph),
		Winddir16Point: cc.Winddir16Point,
		WeatherDesc:    convertValueItems([]domain.ValueItem{{Value: getTranslatedDesc(cc.WeatherDesc, cc.LangXX, "Unknown")}}),
	}
}

// Helper: convert hourly
func convertCondFromHourly(h domain.Hourly) cond {
	return cond{
		clearNight:     isClearNight(h.WeatherCode, h.WeatherDesc),
		ChanceOfRain:   h.ChanceOfRain,
		FeelsLikeC:     parseInt(h.FeelsLikeC),
		PrecipMM:       parseFloat32(h.PrecipMM),
		TempC:          parseInt(h.TempC),
		Time:           parseInt(h.Time),
		VisibleDistKM:  parseInt(h.Visibility),
		WeatherCode:    parseInt(h.WeatherCode),
		WindGustKmph:   parseInt(h.WindGustKmph),
		WindspeedKmph:  parseInt(h.WindspeedKmph),
		Winddir16Point: h.Winddir16Point,
		WeatherDesc:    convertValueItems([]domain.ValueItem{{Value: getTranslatedDesc(h.WeatherDesc, h.LangXX, "Unknown")}}),
	}
}

func convertValueItems(items []domain.ValueItem) []struct{ Value string } {
	result := make([]struct{ Value string }, len(items))
	for i, item := range items {
		result[i].Value = item.Value
	}
	return result
}
