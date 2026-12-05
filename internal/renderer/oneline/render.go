package oneline

import (
	"fmt"
	"log"
	"math"
	"strconv"
	"time"
)

// ──────────────────────────────────────────────────────────────────────────────
// All render functions — same signature
// ──────────────────────────────────────────────────────────────────────────────

func RenderConditionFullName(ctx *RenderContext) string {
	if ctx.Options.Lang == "en" {
		return ctx.Data.WeatherDesc
	}

	query := fmt.Sprintf(".current_condition[0].lang_%s[0].value", "xx")

	val, err := GetStringValue(ctx.DataRaw, query)
	if err != nil {
		log.Printf("[ERR: renderConditionFullName: %s]", err)
		return ctx.Data.WeatherDesc
	}

	return val
}

func RenderConditionCode(ctx *RenderContext) string {
	return ctx.Data.ConditionCode
}

func RenderTemperature(ctx *RenderContext) string {
	var val float64
	var unit string
	if usesImperialUnits(ctx) {
		val, unit = ctx.Data.TempF, "°F"
	} else {
		val, unit = ctx.Data.TempC, "°C"
	}
	return formatSignedDegrees(val, unit)
}

func RenderFeelsLike(ctx *RenderContext) string {
	var val float64
	var unit string
	if usesImperialUnits(ctx) {
		val, unit = ctx.Data.FeelsLikeF, "°F"
	} else {
		val, unit = ctx.Data.FeelsLikeC, "°C"
	}
	return formatSignedDegrees(val, unit)
}

func RenderHighTemperature(ctx *RenderContext) string {
	if usesImperialUnits(ctx) {
		return formatSignedDegrees(ctx.Data.HighF, "°F")
	}
	return formatSignedDegrees(ctx.Data.HighC, "°C")
}

func RenderLowTemperature(ctx *RenderContext) string {
	if usesImperialUnits(ctx) {
		return formatSignedDegrees(ctx.Data.LowF, "°F")
	}
	return formatSignedDegrees(ctx.Data.LowC, "°C")
}

func RenderDewPoint(ctx *RenderContext) string {
	var val float64
	var unit string
	if usesImperialUnits(ctx) {
		val, unit = ctx.Data.DewPointF, "°F"
	} else {
		val, unit = ctx.Data.DewPointC, "°C"
	}
	return formatSignedDegrees(val, unit)
}

func RenderWind(ctx *RenderContext) string {
	var dir string

	dirIndex := getWindDirectionIndex(ctx.Data.WindDirDegree)
	dumb := ctx.Options.Dumb
	useWi := ctx.Options.View == "v2n" || ctx.Options.View == "v2d"

	if dumb {
		dir = WindDirectionDumb[dirIndex]
	} else if useWi {
		dir = WindDirectionWi[dirIndex]
	} else {
		dir = WindDirection[dirIndex]
	}

	var speed float64
	var unit string
	switch {
	case ctx.Options.UseMsForWind:
		speed = ctx.Data.WindKmph / 3.6
		unit = "m/s"
	case usesImperialUnits(ctx):
		speed = ctx.Data.WindMiles
		unit = "mph"
	default:
		speed = ctx.Data.WindKmph
		unit = "km/h"
	}

	return fmt.Sprintf("%s%.0f%s", dir, math.Round(speed), unit)
}

func RenderHumidity(ctx *RenderContext) string {
	return fmt.Sprintf("%d%%", ctx.Data.Humidity)
}

func RenderPrecipitation(ctx *RenderContext) string {
	if usesImperialUnits(ctx) {
		return fmt.Sprintf("%.2f in", ctx.Data.PrecipInches)
	}
	return fmt.Sprintf("%.1fmm", ctx.Data.PrecipMM)
}

func usesImperialUnits(ctx *RenderContext) bool {
	return ctx != nil && ctx.Options != nil && (ctx.Options.UseImperial || ctx.Options.UseUscs)
}

func RenderPrecipChance(ctx *RenderContext) string {
	if ctx.Data.ChanceOfRain == 0 {
		return ""
	}
	return fmt.Sprintf("%d%%", ctx.Data.ChanceOfRain)
}

func RenderPressure(ctx *RenderContext) string {
	return fmt.Sprintf("%dhPa", ctx.Data.PressureHpa)
}

func RenderUVIndex(ctx *RenderContext) string {
	return strconv.Itoa(ctx.Data.UVIndex)
}

func RenderLocation(ctx *RenderContext) string {
	if ctx.Location != nil {
		return ctx.Location.Name
	}
	if ctx.Data.LocationName != "" {
		return ctx.Data.LocationName
	}
	return "?"
}

func RenderSunrise(ctx *RenderContext) string {
	// implement with geo + date
	return sunriseTime(ctx) // stub or real impl
}

func RenderSunset(ctx *RenderContext) string {
	return sunsetTime(ctx)
}

func RenderDawn(ctx *RenderContext) string {
	return dawnTime(ctx)
}

func RenderDusk(ctx *RenderContext) string {
	return duskTime(ctx)
}

func RenderSolarNoon(ctx *RenderContext) string {
	return solarNoonTime(ctx)
}

func RenderLocalTime(ctx *RenderContext) string {
	// Start with UTC as default
	loc := time.UTC
	if ctx.Location.TimeZone != "" {
		tz, err := time.LoadLocation(ctx.Location.TimeZone)
		if err == nil {
			loc = tz
		}
	}

	// Convert the time to the specified timezone
	localTime := ctx.Now.In(loc)
	return localTime.Format("15:04:05-0700")
}

func RenderTimezone(ctx *RenderContext) string {
	if ctx.Location != nil && ctx.Location.TimeZone != "" {
		return ctx.Location.TimeZone
	}
	return "UTC"
}

// renderConditionPlain implements the %x placeholder
// Returns a very simple plain-text (ASCII-like) representation of the weather condition
func RenderConditionPlain(ctx *RenderContext) string {
	if ctx == nil || ctx.Data == nil || ctx.Data.ConditionCode == "" {
		return "?"
	}

	// Step 1: Get symbolic name from code (e.g. "116" → "PartlyCloudy")
	symbolicName, ok := WWOCodeToName[ctx.Data.ConditionCode]
	if !ok {
		return "?"
	}

	// Step 2: Look up the plain ASCII-style symbol
	plainSymbol, exists := WeatherSymbolPlain[symbolicName]
	if !exists {
		return "?"
	}

	return plainSymbol
}

func getWindDirectionIndex(degree int) int {
	degreeFloat := float64(degree)
	normalizedDegree := math.Mod(degreeFloat+22.5, 360.0)
	if normalizedDegree < 0 {
		normalizedDegree += 360.0
	}
	return int(normalizedDegree / 45.0)
}

// formatSignedDegrees rounds val to a whole degree and prefixes positive values
// with "+", like the v1 renderer. Values that round to zero (including "-0"
// from the upstream data, or e.g. -0.3) are rendered as "0", not "+-0" or "-0".
func formatSignedDegrees(val float64, unit string) string {
	r := math.Round(val)
	if r == 0 {
		r = 0 // normalize negative zero
	}
	sign := ""
	if r > 0 {
		sign = "+"
	}
	return fmt.Sprintf("%s%.0f%s", sign, r, unit)
}
