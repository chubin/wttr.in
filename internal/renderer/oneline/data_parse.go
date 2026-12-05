package oneline

import (
	"encoding/json"
	"fmt"
	"math"
	"strconv"
	"time"

	"github.com/chubin/wttr.in/internal/domain"
)

// ParsedCurrentCondition is a normalized, ready-to-use view of current weather
// extracted from the WorldWeatherOnline-style JSON response
type ParsedCurrentCondition struct {
	// Core weather values
	ConditionCode  string // "116", "248", etc.
	WeatherDesc    string // "Partly cloudy" (translated if lang_xx present)
	TempC          float64
	TempF          float64
	FeelsLikeC     float64
	FeelsLikeF     float64
	HighC          float64
	HighF          float64
	LowC           float64
	LowF           float64
	DewPointC      float64
	DewPointF      float64
	Humidity       int     // 0–100
	PrecipMM       float64 // mm in last period (usually 1h or 3h)
	PrecipInches   float64 // mm in last period (usually 1h or 3h)
	ChanceOfRain   int     // 0–100 %
	PressureHpa    int
	UVIndex        int
	WindKmph       float64
	WindMiles      float64
	WindDir16Point string // "NNW", "S", etc.
	WindDirDegree  int    // 0–359

	// Location & time info
	LocationName     string
	ObservationLocal time.Time // parsed from "localObsDateTime"

	// Optional / derived
	CloudCover   int
	VisibilityKm float64
}

// parseCurrentCondition extracts and normalizes current weather data
// from the raw JSON bytes returned by the upstream weather service.
func ParseCurrentCondition(raw []byte) (*ParsedCurrentCondition, error) {
	var full domain.Weather
	if err := json.Unmarshal(raw, &full); err != nil {
		return nil, fmt.Errorf("invalid weather JSON: %w", err)
	}

	if len(full.CurrentCondition) == 0 {
		return nil, fmt.Errorf("response missing current_condition array")
	}
	cc := full.CurrentCondition[0]

	// ── Parse numeric fields with safe defaults ────────────────────────────────
	tempC, _ := strconv.ParseFloat(cc.TempC, 64)
	tempF, _ := strconv.ParseFloat(cc.TempF, 64)
	feelsC, _ := strconv.ParseFloat(cc.FeelsLikeC, 64)
	feelsF, _ := strconv.ParseFloat(cc.FeelsLikeF, 64)

	humidity, _ := strconv.Atoi(cc.Humidity)
	precipMM, _ := strconv.ParseFloat(cc.PrecipMM, 64)
	precipInches, _ := strconv.ParseFloat(cc.PrecipInches, 64)
	pressure, _ := strconv.Atoi(cc.Pressure)
	uv, _ := strconv.Atoi(cc.UVIndex)
	windKmph, _ := strconv.ParseFloat(cc.WindspeedKmph, 64)
	windMiles, _ := strconv.ParseFloat(cc.WindspeedMiles, 64)
	windDeg, _ := strconv.Atoi(cc.WinddirDegree)

	cloud, _ := strconv.Atoi(cc.Cloudcover)
	visKm, _ := strconv.ParseFloat(cc.Visibility, 64)

	// ── Description (prefer translated lang_xx if present) ─────────────────────
	desc := ""
	if len(cc.WeatherDesc) > 0 {
		desc = cc.WeatherDesc[0].Value
	}

	// Try to find any lang_ field (lang_ru, lang_de, etc.)
	for _, v := range cc.WeatherDesc { // actually it's []ValueItem, but we check parent
		// Note: real code might need to look at the full map or use a lang prefix search
		// For simplicity we take the first description (usually English or requested lang)
		if desc == "" && len(v.Value) > 0 {
			desc = v.Value
		}
	}

	// ── Observation time ───────────────────────────────────────────────────────
	obsTime, err := time.Parse("2006-01-02 15:04", cc.LocalObsDateTime)
	if err != nil {
		obsTime = time.Now().UTC() // fallback
	}

	dewC, dewF, ok := dewPointFromHourly(full, obsTime)
	if !ok {
		dewC = dewPointMagnus(tempC, humidity)
		dewF = dewC*9/5 + 32
	}

	// The first forecast day contains today's high and low temperatures.
	var highC, highF, lowC, lowF float64
	if len(full.Weather) > 0 {
		day := full.Weather[0]
		highC, _ = strconv.ParseFloat(day.MaxTempC, 64)
		highF, _ = strconv.ParseFloat(day.MaxTempF, 64)
		lowC, _ = strconv.ParseFloat(day.MinTempC, 64)
		lowF, _ = strconv.ParseFloat(day.MinTempF, 64)
	}

	// ── Location fallback ──────────────────────────────────────────────────────
	locName := "?"
	if len(full.Request) > 0 {
		locName = full.Request[0].Query
	}
	if len(full.NearestArea) > 0 && len(full.NearestArea[0].AreaName) > 0 {
		locName = full.NearestArea[0].AreaName[0].Value
	}

	return &ParsedCurrentCondition{
		ConditionCode:    cc.WeatherCode,
		WeatherDesc:      desc,
		TempC:            tempC,
		TempF:            tempF,
		FeelsLikeC:       feelsC,
		FeelsLikeF:       feelsF,
		HighC:            highC,
		HighF:            highF,
		LowC:             lowC,
		LowF:             lowF,
		DewPointC:        dewC,
		DewPointF:        dewF,
		Humidity:         humidity,
		PrecipMM:         precipMM,
		PrecipInches:     precipInches,
		ChanceOfRain:     0, // often comes from hourly → can be filled later if needed
		PressureHpa:      pressure,
		UVIndex:          uv,
		WindKmph:         windKmph,
		WindMiles:        windMiles,
		WindDir16Point:   cc.Winddir16Point,
		WindDirDegree:    windDeg,
		CloudCover:       cloud,
		VisibilityKm:     visKm,
		LocationName:     locName,
		ObservationLocal: obsTime,
	}, nil
}

// dewPointFromHourly picks DewPointC/DewPointF from the hourly slot
// closest to the observation time. current_condition has no dew point field.
func dewPointFromHourly(full domain.Weather, obs time.Time) (float64, float64, bool) {
	var (
		bestC, bestF float64
		bestDelta    time.Duration
		found        bool
	)
	for _, day := range full.Weather {
		for _, h := range day.Hourly {
			ht, ok := parseHourlyTime(day.Date, h.Time)
			if !ok {
				continue
			}
			c, errC := strconv.ParseFloat(h.DewPointC, 64)
			f, errF := strconv.ParseFloat(h.DewPointF, 64)
			if errC != nil || errF != nil {
				continue
			}
			delta := ht.Sub(obs)
			if delta < 0 {
				delta = -delta
			}
			if !found || delta < bestDelta {
				found = true
				bestDelta = delta
				bestC, bestF = c, f
			}
		}
	}
	return bestC, bestF, found
}

func parseHourlyTime(date, hhmm string) (time.Time, bool) {
	n, err := strconv.Atoi(hhmm)
	if err != nil {
		return time.Time{}, false
	}
	hour := n / 100
	min := n % 100
	if hour < 0 || hour > 23 || min < 0 || min > 59 {
		return time.Time{}, false
	}
	t, err := time.Parse("2006-01-02 15:04", fmt.Sprintf("%s %02d:%02d", date, hour, min))
	if err != nil {
		return time.Time{}, false
	}
	return t, true
}

// dewPointMagnus estimates dew point in °C from temperature and relative humidity.
func dewPointMagnus(tempC float64, humidity int) float64 {
	rh := float64(humidity)
	if rh < 1 {
		rh = 1
	}
	if rh > 100 {
		rh = 100
	}
	const a, b = 17.625, 243.04
	gamma := math.Log(rh/100) + (a*tempC)/(b+tempC)
	return (b * gamma) / (a - gamma)
}
