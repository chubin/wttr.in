package v4

import (
	"math"
	"strconv"
	"strings"
	"time"

	"github.com/chubin/wttr.in/internal/domain"
)

// skyOf maps a WorldWeatherOnline weather code to the sky a scene paints.
// Thunder is painted as its rain or snow; fog as an overcast sky with haze.
//
//nolint:cyclop // a lookup table
func skyOf(code int) (sky, bool) {
	switch code {
	case 113:
		return skyClear, false
	case 116:
		return skyPartly, false
	case 119:
		return skyCloudy, false
	case 122:
		return skyOvercast, false
	case 143, 149, 248, 260:
		return skyOvercast, true
	case 176, 263, 266:
		return skyDrizzle, false
	case 200, 293, 296, 353, 386:
		return skyRain, false
	case 299, 302, 305, 308, 356, 359, 389:
		return skyHeavy, false
	case 182, 185, 281, 284, 311, 314, 317, 320, 350, 362, 365, 374, 377:
		return skySleet, false
	case 179, 227, 230, 323, 326, 329, 332, 335, 338, 368, 371, 392, 395:
		return skySnow, false
	default:
		return skyCloudy, false
	}
}

var moonPhases = map[string]int{
	"new moon":        0,
	"waxing crescent": 1,
	"first quarter":   2,
	"waxing gibbous":  3,
	"full moon":       4,
	"waning gibbous":  5,
	"last quarter":    6,
	"third quarter":   6,
	"waning crescent": 7,
}

// moonPhaseOf reads the phase from the astronomy data of a day, falling back
// to the mean lunar cycle at local noon of that date.
func moonPhaseOf(astronomy []domain.Astronomy, date string) int {
	if len(astronomy) > 0 {
		if phase, ok := moonPhases[strings.ToLower(strings.TrimSpace(astronomy[0].MoonPhase))]; ok {
			return phase
		}
	}
	day, err := time.Parse("2006-01-02", date)
	if err != nil {
		return 0
	}

	return moonPhaseAt(day.Add(12 * time.Hour).Unix())
}

// clockMinutes parses "06:49 AM" into minutes since midnight.
func clockMinutes(s string) (int, bool) {
	t, err := time.Parse("03:04 PM", strings.TrimSpace(s))
	if err != nil {
		return 0, false
	}

	return minutesOf(t), true
}

// isDayAt tells whether the sun is up at a time of the day, in minutes since
// midnight. Near the poles the sun may only rise or only set on a date, set
// after midnight, or do neither; then the season decides between polar day and
// polar night. Without astronomy data 06:00..18:00 counts as day.
func isDayAt(day domain.WeatherDay, latitude float64, minutes int) bool {
	const defaultRise, defaultSet = 6 * 60, 18 * 60

	if len(day.Astronomy) == 0 {
		return minutes >= defaultRise && minutes < defaultSet
	}
	rise, rises := clockMinutes(day.Astronomy[0].Sunrise)
	set, sets := clockMinutes(day.Astronomy[0].Sunset)
	switch {
	case rises && sets && rise <= set:
		return minutes >= rise && minutes < set
	case rises && sets:
		return minutes >= rise || minutes < set
	case rises:
		return minutes >= rise
	case sets:
		return minutes < set
	}
	if date, err := time.Parse("2006-01-02", day.Date); err == nil && latitude != 0 && day.Astronomy[0].Sunrise != "" {
		return isSummer(date, latitude)
	}

	return minutes >= defaultRise && minutes < defaultSet
}

// isSummer tells whether a date is between the spring and the autumn equinox
// of its hemisphere.
func isSummer(date time.Time, latitude float64) bool {
	const marchEquinox, septemberEquinox = 80, 266 // days of the year

	north := date.YearDay() >= marchEquinox && date.YearDay() < septemberEquinox

	return north == (latitude > 0)
}

// hourlyMinutes parses an hourly time such as "0", "900" or "2100". A time
// outside the day is taken as midnight.
func hourlyMinutes(s string) int {
	n := atoi(s)
	if n < 0 || n > 2359 || n%100 > 59 {
		return 0
	}

	return n/100*60 + n%100
}

func atoi(s string) int {
	n, err := strconv.Atoi(strings.TrimSpace(s))
	if err != nil {
		return 0
	}

	return n
}

// value is a number of the weather data, which may be missing.
type value struct {
	n     float64
	known bool
}

// maxValue bounds the numbers taken from the weather data, far above any
// weather, so that they always fit into an int.
const maxValue = 1e9

// valueOf parses a number of the weather data. Anything but a finite number in
// bounds is missing.
func valueOf(s string) value {
	n, err := strconv.ParseFloat(strings.TrimSpace(s), 64)
	if err != nil || math.IsNaN(n) || math.IsInf(n, 0) || math.Abs(n) > maxValue {
		return value{}
	}

	return value{n: n, known: true}
}

// or is the value, else the other one.
func (v value) or(other value) value {
	if v.known {
		return v
	}

	return other
}

// convert is the value in another unit: times a factor, plus an offset.
func (v value) convert(factor, offset float64) value {
	return value{n: v.n*factor + offset, known: v.known}
}

func (v value) int() int {
	return int(math.Round(v.n))
}

// reading is what a card writes under its picture.
type reading struct {
	desc      string
	tempC     value
	feelsC    value
	tempF     value
	feelsF    value
	windKmph  value
	windMiles value
	gustKmph  value
	gustMiles value
	windDir   string
	precipMM  value
	precipIn  value
	chance    value // of rain or snow, missing for the current condition
}

// Conversions between the units of the weather data.
const (
	kmPerMile  = 1.609344
	mmPerInch  = 25.4
	fahrenheit = 1.8 // degrees Fahrenheit in a degree Celsius
	freezingF  = 32
)

// complete fills a value missing in one unit from the other one, so that the
// picture and the text use the same numbers.
func (r reading) complete() reading {
	r.tempC = r.tempC.or(r.tempF.convert(1/fahrenheit, -freezingF/fahrenheit))
	r.tempF = r.tempF.or(r.tempC.convert(fahrenheit, freezingF))
	r.feelsC = r.feelsC.or(r.feelsF.convert(1/fahrenheit, -freezingF/fahrenheit))
	r.feelsF = r.feelsF.or(r.feelsC.convert(fahrenheit, freezingF))
	r.windKmph = r.windKmph.or(r.windMiles.convert(kmPerMile, 0))
	r.windMiles = r.windMiles.or(r.windKmph.convert(1/kmPerMile, 0))
	r.gustKmph = r.gustKmph.or(r.gustMiles.convert(kmPerMile, 0))
	r.gustMiles = r.gustMiles.or(r.gustKmph.convert(1/kmPerMile, 0))
	r.precipMM = r.precipMM.or(r.precipIn.convert(mmPerInch, 0))
	r.precipIn = r.precipIn.or(r.precipMM.convert(1/mmPerInch, 0))

	return r
}

// sceneOf is the scene of a card: its sky from the weather code and the time,
// the rest from the reading under it.
func sceneOf(code, cloudCover, humidity string, r reading, isDay bool, minutes int, day domain.WeatherDay) moment {
	kind, fog := skyOf(valueOf(code).int())

	return moment{
		sky:        kind,
		fog:        fog,
		cloudCover: valueOf(cloudCover).int(),
		humidity:   valueOf(humidity).int(),
		windKmph:   r.windKmph.n,
		isDay:      isDay,
		hour:       minutes / 60,
		moonPhase:  moonPhaseOf(day.Astronomy, day.Date),
	}
}

func description(desc, langXX []domain.ValueItem) string {
	if len(langXX) > 0 && langXX[0].Value != "" {
		return strings.TrimSpace(langXX[0].Value)
	}
	if len(desc) > 0 {
		return strings.TrimSpace(desc[0].Value)
	}

	return ""
}

// localClock is the local time of day of the current condition: its local
// observation time, else the time now in the zone of the place. Without both
// it is a guess, the mean solar time at the longitude or else noon: good
// enough to choose day or night, but not to be shown as the time (false).
func localClock(cc domain.CurrentCondition, loc *domain.Location, now time.Time) (int, bool) {
	if obs, err := time.Parse("2006-01-02 03:04 PM", strings.TrimSpace(cc.LocalObsDateTime)); err == nil {
		return minutesOf(obs), true
	}
	if loc != nil && loc.TimeZone != "" {
		if zone, err := time.LoadLocation(loc.TimeZone); err == nil {
			return minutesOf(now.In(zone)), true
		}
	}
	if loc != nil && (loc.Latitude != 0 || loc.Longitude != 0) {
		const minutesPerDegree = 4

		return minutesOf(now.UTC().Add(time.Duration(loc.Longitude*minutesPerDegree) * time.Minute)), false
	}

	return 12 * 60, false
}

func minutesOf(t time.Time) int {
	return t.Hour()*60 + t.Minute()
}

func currentCard(cc domain.CurrentCondition, today domain.WeatherDay, latitude float64, minutes int) (moment, reading) {
	r := reading{
		desc:      description(cc.WeatherDesc, cc.LangXX),
		tempC:     valueOf(cc.TempC),
		feelsC:    valueOf(cc.FeelsLikeC),
		tempF:     valueOf(cc.TempF),
		feelsF:    valueOf(cc.FeelsLikeF),
		windKmph:  valueOf(cc.WindspeedKmph),
		windMiles: valueOf(cc.WindspeedMiles),
		windDir:   cc.Winddir16Point,
		precipMM:  valueOf(cc.PrecipMM),
		precipIn:  valueOf(cc.PrecipInches),
	}.complete()
	m := sceneOf(cc.WeatherCode, cc.Cloudcover, cc.Humidity, r, isDayAt(today, latitude, minutes), minutes, today)

	return m, r
}

func hourlyCard(h domain.Hourly, day domain.WeatherDay, latitude float64) (moment, reading) {
	minutes := hourlyMinutes(h.Time)
	chance := valueOf(h.ChanceOfRain)
	if snow := valueOf(h.ChanceOfSnow); snow.known && (!chance.known || snow.n > chance.n) {
		chance = snow
	}
	r := reading{
		desc:      description(h.WeatherDesc, h.LangXX),
		tempC:     valueOf(h.TempC),
		feelsC:    valueOf(h.FeelsLikeC),
		tempF:     valueOf(h.TempF),
		feelsF:    valueOf(h.FeelsLikeF),
		windKmph:  valueOf(h.WindspeedKmph),
		windMiles: valueOf(h.WindspeedMiles),
		gustKmph:  valueOf(h.WindGustKmph),
		gustMiles: valueOf(h.WindGustMiles),
		windDir:   h.Winddir16Point,
		precipMM:  valueOf(h.PrecipMM),
		precipIn:  valueOf(h.PrecipInches),
		chance:    chance,
	}.complete()
	m := sceneOf(h.WeatherCode, h.Cloudcover, h.Humidity, r, isDayAt(day, latitude, minutes), minutes, day)

	return m, r
}

// slotMinutes are the times of day of the four cards of a day: morning,
// noon, evening and night, as in the v1 view.
var slotMinutes = [4]int{9 * 60, 12 * 60, 18 * 60, 22 * 60}

// The slots a narrow report shows.
const (
	slotNoon  = 1
	slotNight = 3
)

// slotDistance is how far from its slot an entry may be. The data is mostly
// three-hourly, so 22:00 takes 21:00.
const slotDistance = 90

// daySlots picks for each slot the closest hourly entry, if one is near enough
// and not taken by another slot; else the slot is nil. A narrow report fills
// only the slots it shows.
func daySlots(hourly []domain.Hourly, narrow bool) [len(slotMinutes)]*domain.Hourly {
	var slots [len(slotMinutes)]*domain.Hourly
	taken := make([]bool, len(hourly))
	for i, target := range slotMinutes {
		if narrow && i != slotNoon && i != slotNight {
			continue
		}
		best, bestDistance := -1, slotDistance+1
		for j, h := range hourly {
			if distance := abs(hourlyMinutes(h.Time) - target); !taken[j] && distance < bestDistance {
				best, bestDistance = j, distance
			}
		}
		if best >= 0 {
			taken[best] = true
			slots[i] = &hourly[best]
		}
	}

	return slots
}

func abs(n int) int {
	if n < 0 {
		return -n
	}

	return n
}
