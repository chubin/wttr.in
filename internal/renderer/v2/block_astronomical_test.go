package v2

import (
	"strings"
	"testing"
	"time"

	"github.com/chubin/wttr.in/internal/domain"
	"github.com/chubin/wttr.in/internal/options"
)

func TestDrawAstronomicalDayLine(t *testing.T) {
	london := domain.Location{Latitude: 51.5085, Longitude: -0.1257, TimeZone: "Europe/London"}
	tokyo := domain.Location{Latitude: 35.6895, Longitude: 139.6917, TimeZone: "Asia/Tokyo"}
	denver := domain.Location{Latitude: 39.7392, Longitude: -104.9847, TimeZone: "America/Denver"}
	newYork := domain.Location{Latitude: 40.7143, Longitude: -74.006, TimeZone: "America/New_York"}
	tromso := domain.Location{Latitude: 69.6489, Longitude: 18.9551, TimeZone: "Europe/Oslo"}

	tests := []struct {
		name     string
		location domain.Location
		now      time.Time
		// One string per day, one character per hour of the local clock.
		want [3]string
	}{
		{
			name:     "UTC",
			location: london,
			now:      time.Date(2026, 12, 21, 12, 0, 0, 0, time.UTC),
			want: [3]string{
				"        ─━━━━━━━─       ",
				"        ─━━━━━━━─       ",
				"        ─━━━━━━━─       ",
			},
		},
		{
			name:     "east of UTC",
			location: tokyo,
			now:      time.Date(2026, 11, 10, 20, 0, 0, 0, time.UTC),
			want: [3]string{
				"      ─━━━━━━━━━━─      ",
				"      ─━━━━━━━━━━─      ",
				"      ─━━━━━━━━━━─      ",
			},
		},
		{
			name:     "west of UTC",
			location: denver,
			now:      time.Date(2026, 12, 21, 3, 0, 0, 0, time.UTC),
			want: [3]string{
				"       ─━━━━━━━━━─      ",
				"       ─━━━━━━━━━─      ",
				"       ─━━━━━━━━━─      ",
			},
		},
		{
			name:     "daylight saving time starts on the second day",
			location: newYork,
			now:      time.Date(2026, 3, 7, 17, 0, 0, 0, time.UTC),
			want: [3]string{
				"      ─━━━━━━━━━━━─     ",
				"       ─━━━━━━━━━━━─    ",
				"       ─━━━━━━━━━━━─    ",
			},
		},
		{
			name:     "polar night",
			location: tromso,
			now:      time.Date(2026, 12, 21, 12, 0, 0, 0, time.UTC),
			want: [3]string{
				"          ────          ",
				"          ────          ",
				"          ────          ",
			},
		},
		{
			name:     "midnight sun",
			location: tromso,
			now:      time.Date(2026, 6, 21, 12, 0, 0, 0, time.UTC),
			want: [3]string{
				"━━━━━━━━━━━━━━━━━━━━━━━━",
				"━━━━━━━━━━━━━━━━━━━━━━━━",
				"━━━━━━━━━━━━━━━━━━━━━━━━",
			},
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			out := drawAstronomicalAt(&tt.location, &options.Options{}, tt.now)

			got := strings.Split(out, "\n")[1]
			if want := strings.Join(tt.want[:], ""); got != want {
				t.Errorf("day line:\n got |%s|\nwant |%s|", got, want)
			}
		})
	}
}
