package v4

import (
	"strings"
	"testing"
	"time"

	"github.com/chubin/wttr.in/internal/domain"
)

func TestPaint_SkyChangesOnEveryRow(t *testing.T) {
	p := paint(moment{sky: skyClear, isDay: true, hour: 12})
	// Column 31 holds nothing but sky down to row 21.
	for y := 1; y <= 21; y++ {
		if p.pixels[y][31] == p.pixels[y-1][31] {
			t.Errorf("rows %d and %d share colour %06x", y-1, y, p.pixels[y][31])
		}
	}
	if p.pixels[0][31] != 0x558cd2 || p.pixels[10][31] != 0x79a9df || p.pixels[21][31] != 0xa6cdec {
		t.Errorf("day sky stops: %06x %06x %06x", p.pixels[0][31], p.pixels[10][31], p.pixels[21][31])
	}
}

func TestPaint_SunFollowsTheTimeOfDay(t *testing.T) {
	for _, tc := range []struct {
		hour   int
		cx, cy int
	}{{7, 6, 12}, {9, 6, 12}, {12, 10, 6}, {18, 25, 12}} {
		p := paint(moment{sky: skyClear, isDay: true, hour: tc.hour})
		if p.pixels[tc.cy][tc.cx] != 0xffd35c {
			t.Errorf("hour %d: no sun at (%d, %d)", tc.hour, tc.cx, tc.cy)
		}
		if p.pixels[tc.cy][tc.cx+5] != 0xffe598 {
			t.Errorf("hour %d: no ray at (%d, %d)", tc.hour, tc.cx+5, tc.cy)
		}
	}
}

func TestPaint_OvercastHidesSunMoonAndStars(t *testing.T) {
	day := paint(moment{sky: skyOvercast, isDay: true, hour: 12})
	night := paint(moment{sky: skyRain, isDay: false, hour: 23, moonPhase: 4})
	for y := range sceneHeight {
		for x := range sceneWidth {
			switch day.pixels[y][x] {
			case 0xffd35c, 0xffe598:
				t.Fatalf("sun visible at (%d, %d) under overcast", x, y)
			}
			switch night.pixels[y][x] {
			case 0xf4ebc9, 0xdce1ff:
				t.Fatalf("moon or star visible at (%d, %d) under rain", x, y)
			}
		}
	}
}

func TestPaint_MoonPhases(t *testing.T) {
	litColumns := func(phase int) []bool {
		p := paint(moment{sky: skyClear, isDay: false, hour: 23, moonPhase: phase})
		cols := make([]bool, 7)
		for dx := -3; dx <= 3; dx++ {
			cols[dx+3] = p.pixels[7][8+dx] == 0xf4ebc9
		}
		return cols
	}
	want := map[int]string{
		0: ".......", 1: ".....##", 2: "...####", 3: "..#####",
		4: "#######", 5: "#####..", 6: "####...", 7: "##.....",
	}
	for phase, pattern := range want {
		got := ""
		for _, lit := range litColumns(phase) {
			if lit {
				got += "#"
			} else {
				got += "."
			}
		}
		if got != pattern {
			t.Errorf("phase %d: lit columns %s, want %s", phase, got, pattern)
		}
	}
}

func TestPaint_CloudsByCover(t *testing.T) {
	for _, tc := range []struct {
		m    moment
		want int
	}{
		{moment{sky: skyClear}, 0},
		{moment{sky: skyPartly, cloudCover: 20}, 1},
		{moment{sky: skyPartly, cloudCover: 60}, 2},
		{moment{sky: skyCloudy}, 3},
		{moment{sky: skyOvercast}, 4},
		{moment{sky: skySnow}, 4},
	} {
		if got := tc.m.clouds(); got != tc.want {
			t.Errorf("%+v: %d clouds, want %d", tc.m, got, tc.want)
		}
	}
}

func TestPaint_PrecipitationAndGround(t *testing.T) {
	count := func(p picture, color uint32) int {
		n := 0
		for y := range sceneHeight {
			for x := range sceneWidth {
				if p.pixels[y][x] == color {
					n++
				}
			}
		}
		return n
	}
	drops := []int{}
	for _, s := range []sky{skyDrizzle, skyRain, skyHeavy} {
		drops = append(drops, count(paint(moment{sky: s, isDay: true, hour: 12}), 0x7fb7ef))
	}
	if !(drops[0] > 0 && drops[0] < drops[1] && drops[1] < drops[2]) {
		t.Errorf("drizzle, rain and heavy rain drops: %v", drops)
	}
	snow := paint(moment{sky: skySnow, isDay: true, hour: 12})
	if count(snow, 0xf5f6fa) == 0 || snow.pixels[22][0] != 0xc9d3db {
		t.Errorf("snow: flakes %d, ground %06x", count(snow, 0xf5f6fa), snow.pixels[22][0])
	}
	sleet := paint(moment{sky: skySleet, isDay: true, hour: 12})
	if count(sleet, 0xf5f6fa) == 0 || count(sleet, 0x7fb7ef) == 0 {
		t.Errorf("sleet paints both rain and snow")
	}
	grass := paint(moment{sky: skyClear, isDay: true, hour: 12})
	if grass.pixels[22][0] != 0x527742 || grass.pixels[23][0] != 0x3e6038 {
		t.Errorf("day ground: %06x %06x", grass.pixels[22][0], grass.pixels[23][0])
	}
}

func TestPaint_WindAndHaze(t *testing.T) {
	calm := paint(moment{sky: skyClear, isDay: true, hour: 12, windKmph: 21})
	windy := paint(moment{sky: skyClear, isDay: true, hour: 12, windKmph: 22})
	if calm.pixels[16][25] == 0xd4dde4 || windy.pixels[16][25] != 0xd4dde4 {
		t.Errorf("wind streaks start at 6 m/s (22 km/h)")
	}
	dry := paint(moment{sky: skyClear, isDay: true, hour: 12, humidity: 50})
	humid := paint(moment{sky: skyClear, isDay: true, hour: 12, humidity: 92})
	foggy := paint(moment{sky: skyOvercast, fog: true, isDay: true, hour: 12})
	if dry.pixels[21][0] == humid.pixels[21][0] {
		t.Errorf("humidity 92%% adds haze")
	}
	if foggy.pixels[21][0] == paint(moment{sky: skyOvercast, isDay: true, hour: 12}).pixels[21][0] {
		t.Errorf("fog adds haze")
	}
}

func TestSkyOf(t *testing.T) {
	for code, want := range map[int]sky{
		113: skyClear, 116: skyPartly, 119: skyCloudy, 122: skyOvercast,
		266: skyDrizzle, 296: skyRain, 299: skyHeavy, 302: skyHeavy, 308: skyHeavy, 317: skySleet, 338: skySnow,
		389: skyHeavy, 395: skySnow, 999: skyCloudy,
	} {
		if got, _ := skyOf(code); got != want {
			t.Errorf("code %d: sky %d, want %d", code, got, want)
		}
	}
	if _, fog := skyOf(248); !fog {
		t.Errorf("code 248 is fog")
	}
}

func TestDayAndMoonFromAstronomy(t *testing.T) {
	astro := []domain.Astronomy{{Sunrise: "06:49 AM", Sunset: "07:49 PM", MoonPhase: "Waning Gibbous"}}
	day := domain.WeatherDay{Astronomy: astro, Date: "2026-04-03"}
	at := func(minutes int) bool { return isDayAt(day, 49, minutes) }
	if at(6*60+48) || !at(6*60+49) || !at(19*60+48) || at(19*60+49) {
		t.Errorf("day is from sunrise to sunset")
	}
	if got := moonPhaseOf(astro, "2026-04-03"); got != 5 {
		t.Errorf("waning gibbous is phase 5, got %d", got)
	}
	// Without a phase name the mean cycle decides: 2000-01-06 was a new moon.
	if got := moonPhaseOf(nil, "2000-01-06"); got != 0 {
		t.Errorf("2000-01-06: phase %d, want 0", got)
	}
}

func TestDaySlots(t *testing.T) {
	for _, tc := range []struct {
		times  string
		narrow bool
		want   string
	}{
		{"0 300 600 900 1200 1500 1800 2100", false, "900 1200 1800 2100"},
		{"0 300 600 900 1200 1500 1800 2100", true, "- 1200 - 2100"},
		{"1800", false, "- - 1800 -"},
		{"1000 1100", false, "1000 1100 - -"},
		{"1030", false, "1030 - - -"},
		{"1030", true, "- 1030 - -"},
		{"", false, "- - - -"},
	} {
		var hourly []domain.Hourly
		for _, time := range strings.Fields(tc.times) {
			hourly = append(hourly, domain.Hourly{Time: time})
		}
		got := []string{}
		for _, h := range daySlots(hourly, tc.narrow) {
			if h == nil {
				got = append(got, "-")
			} else {
				got = append(got, h.Time)
			}
		}
		if strings.Join(got, " ") != tc.want {
			t.Errorf("slots of %q: %v, want %s", tc.times, got, tc.want)
		}
	}
}

func TestSkyOf_SnowAndSleet(t *testing.T) {
	for code, want := range map[int]sky{179: skySnow, 320: skySleet, 182: skySleet, 227: skySnow} {
		if got, _ := skyOf(code); got != want {
			t.Errorf("skyOf(%d) = %v, want %v", code, got, want)
		}
	}
}

func TestLocalClock(t *testing.T) {
	now := time.Date(2026, 12, 10, 15, 18, 0, 0, time.UTC)
	kyiv := &domain.Location{TimeZone: "Europe/Kyiv"}
	for _, tc := range []struct {
		cc   domain.CurrentCondition
		loc  *domain.Location
		want int
	}{
		{domain.CurrentCondition{LocalObsDateTime: "2026-04-03 10:37 PM", ObservationTime: "08:37 PM"}, kyiv, 22*60 + 37},
		{domain.CurrentCondition{ObservationTime: "02:48 PM"}, kyiv, 17*60 + 18},
	} {
		if got, ok := localClock(tc.cc, tc.loc, now); !ok || got != tc.want {
			t.Errorf("%+v: %d (%v), want %d", tc.cc, got, ok, tc.want)
		}
	}
	// Without a zone the observation time, which is in UTC, must not be shown as
	// the local one; the longitude still tells day from night.
	utc := domain.CurrentCondition{ObservationTime: "02:48 PM"}
	tokyo := &domain.Location{Latitude: 35.7, Longitude: 139.7}
	if got, ok := localClock(utc, tokyo, now); ok || got != 36 {
		t.Errorf("Tokyo without a zone: %d (%v), want about 00:36 and not exact", got, ok)
	}
	if got, ok := localClock(utc, nil, now); ok || got != 12*60 {
		t.Errorf("no place: %d (%v), want noon and not exact", got, ok)
	}
}

func TestIsDayNearThePoles(t *testing.T) {
	const noSunrise, noSunset = "No sunrise", "No sunset"
	for _, tc := range []struct {
		name         string
		rise, set    string
		date         string
		latitude     float64
		night, noon  bool // at 01:00 and 12:00
		late, latest bool // at 22:00 and 23:59
	}{
		{"polar night", noSunrise, noSunset, "2026-12-12", 78.2, false, false, false, false},
		{"polar day", noSunrise, noSunset, "2026-06-21", 78.2, true, true, true, true},
		{"southern polar day", noSunrise, noSunset, "2026-12-12", -77.8, true, true, true, true},
		{"southern polar night", noSunrise, noSunset, "2026-06-21", -77.8, false, false, false, false},
		{"sunset after midnight", "02:30 AM", "12:30 AM", "2026-05-20", 69.6, false, true, true, true},
		{"rises and stays up", "01:30 AM", noSunset, "2026-05-21", 69.6, false, true, true, true},
		{"sets for the winter", noSunrise, "12:10 PM", "2026-11-26", 69.6, true, true, false, false},
		{"unknown latitude", noSunrise, noSunset, "2026-12-12", 0, false, true, false, false},
		{"no data", "", "", "2026-12-12", 50, false, true, false, false},
	} {
		day := domain.WeatherDay{Date: tc.date, Astronomy: []domain.Astronomy{{Sunrise: tc.rise, Sunset: tc.set}}}
		got := [4]bool{}
		for i, minutes := range []int{60, 12 * 60, 22 * 60, 23*60 + 59} {
			got[i] = isDayAt(day, tc.latitude, minutes)
		}
		if want := [4]bool{tc.night, tc.noon, tc.late, tc.latest}; got != want {
			t.Errorf("%s: day at 01:00, 12:00, 22:00 and 23:59 is %v, want %v", tc.name, got, want)
		}
	}
}

func TestHourlyMinutes(t *testing.T) {
	for in, want := range map[string]int{"0": 0, "900": 540, "2130": 1290, "-300": 0, "99999": 0, "970": 0, "x": 0} {
		if got := hourlyMinutes(in); got != want {
			t.Errorf("hourlyMinutes(%q) = %d, want %d", in, got, want)
		}
	}
}

func TestCards_WindSameInSceneAndText(t *testing.T) {
	for _, h := range []domain.Hourly{
		{Time: "1200", WindspeedKmph: "32"},
		{Time: "1200", WindspeedKmph: "32.0"},
		{Time: "1200", WindspeedMiles: "20"},
	} {
		m, r := hourlyCard(h, domain.WeatherDay{}, 50)
		if r.windKmph.int() != 32 || m.windKmph != r.windKmph.n {
			t.Errorf("%+v: text %v km/h, scene %v km/h", h, r.windKmph, m.windKmph)
		}
		calm := m
		calm.windKmph = 0
		if paint(m).pixels == paint(calm).pixels {
			t.Errorf("%+v: no wind in the picture", h)
		}
	}
}

func TestValueOf(t *testing.T) {
	for in, want := range map[string]value{
		"7": {7, true}, " 7.5 ": {7.5, true}, "-3": {-3, true},
		"": {}, "x": {}, "NaN": {}, "nan": {}, "Inf": {}, "-Inf": {}, "+Infinity": {}, "1e400": {}, "1e300": {},
	} {
		if got := valueOf(in); got != want {
			t.Errorf("valueOf(%q) = %v, want %v", in, got, want)
		}
	}
}
