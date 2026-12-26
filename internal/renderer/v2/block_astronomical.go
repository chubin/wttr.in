// internal/renderer/v2/block_astronomical.go
package v2

import (
	"math"
	"strings"
	"time"

	"github.com/kixorz/suncalc"

	"github.com/chubin/wttr.in/internal/domain"
	"github.com/chubin/wttr.in/internal/options"
	"github.com/chubin/wttr.in/internal/renderer/oneline"
)

// Altitude of the sun (in degrees) at sunrise/sunset and at civil dawn/dusk.
const (
	sunriseAltitude   = -0.833
	civilDawnAltitude = -6.0
)

// drawAstronomical draws the moon phases and the day line for the three days of the forecast.
func drawAstronomical(loc *domain.Location, opts *options.Options) string {
	return drawAstronomicalAt(loc, opts, time.Now())
}

func drawAstronomicalAt(loc *domain.Location, opts *options.Options, now time.Time) string {
	if loc == nil || (loc.Latitude == 0 && loc.Longitude == 0) {
		return ""
	}

	var timeline strings.Builder
	var moonLine strings.Builder

	// City's timezone for correct day start
	locTZ := time.UTC
	if loc.TimeZone != "" {
		if tz, err := time.LoadLocation(loc.TimeZone); err == nil {
			locTZ = tz
		}
	}

	// Columns are hours of the local clock, the same as in drawTimeScale.
	year, month, day := now.In(locTZ).Date()

	for interval := 0; interval < 72; interval++ {
		current := time.Date(year, month, day, interval, 0, 0, 0, locTZ)

		ctx := &oneline.RenderContext{
			Location: loc,
			Options:  opts,
			Now:      current,
		}

		timeline.WriteString(dayLineChar(current, loc.Latitude, loc.Longitude))

		// === Moon phase (exact spacing from Python) ===
		if interval == 0 || interval == 23 || interval == 47 || interval == 69 {
			moonLine.WriteString(oneline.RenderMoonPhaseEmoji(ctx))
		} else if interval%3 == 0 {
			if interval != 24 && interval != 28 {
				moonLine.WriteString("   ")
			} else {
				moonLine.WriteString(" ")
			}
		}
	}

	return moonLine.String() + "\n" + timeline.String() + "\n\n"
}

// dayLineChar returns "━" when the sun is up, "─" during the civil twilight, and " " at night.
func dayLineChar(t time.Time, lat, lon float64) string {
	altitude := suncalc.GetPosition(t, lat, lon).Altitude * 180 / math.Pi

	switch {
	case altitude >= sunriseAltitude:
		return "━"
	case altitude >= civilDawnAltitude:
		return "─"
	default:
		return " "
	}
}
