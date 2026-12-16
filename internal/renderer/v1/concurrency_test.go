package v1

import (
	"fmt"
	"strings"
	"sync"
	"testing"

	"github.com/chubin/wttr.in/internal/assets"
	"github.com/chubin/wttr.in/internal/domain"
	"github.com/chubin/wttr.in/internal/localization"
	"github.com/chubin/wttr.in/internal/options"
	"github.com/chubin/wttr.in/internal/translate"
)

// pausingLocalizer stops the render in lang when it asks for the morning
// caption, after it has chosen the slots of the day, until resume is closed.
type pausingLocalizer struct {
	localization.Localizer
	lang           string
	once           *sync.Once
	paused, resume chan struct{}
}

func (l pausingLocalizer) Text(lang, key string) string {
	if lang == l.lang && key == "CAPTION_MORNING" {
		l.once.Do(func() {
			close(l.paused)
			<-l.resume
		})
	}
	return l.Localizer.Text(lang, key)
}

func dayQuery(t *testing.T, lang string, narrow bool) domain.Query {
	return domain.Query{
		Weather:  slotWeather(t),
		Location: &domain.Location{Name: "Kyiv"},
		Options:  &options.Options{Lang: lang, NoTerminal: true, CurrentPlusToday: true, Narrow: narrow},
	}
}

// TestRender_OverlappingRequests checks that a request rendered while the
// shared renderer serves another language keeps its own direction.
func TestRender_OverlappingRequests(t *testing.T) {
	localizer := translate.NewBundle(assets.FS)
	for _, tc := range []struct {
		first, second string
		noonLeft      bool
	}{
		{"en", "ar", true},
		{"ar", "en", false},
	} {
		t.Run(tc.first+" then "+tc.second, func(t *testing.T) {
			first := dayQuery(t, tc.first, true)
			want, err := NewV1Renderer().Render(first, localizer)
			if err != nil {
				t.Fatal(err)
			}

			r := NewV1Renderer()
			l := pausingLocalizer{localizer, tc.first, &sync.Once{}, make(chan struct{}), make(chan struct{})}
			type result struct {
				out domain.RenderOutput
				err error
			}
			done := make(chan result, 1)
			go func() {
				out, err := r.Render(first, l)
				done <- result{out, err}
			}()
			select {
			case <-l.paused:
			case res := <-done:
				t.Fatalf("the %s render did not ask for its captions: %v", tc.first, res.err)
			}

			second := dayQuery(t, tc.second, false)
			second.Options.CurrentPlusToday, second.Options.CurrentOnly = false, true
			if _, err := r.Render(second, l); err != nil {
				t.Error(err)
			}
			close(l.resume)

			res := <-done
			if res.err != nil {
				t.Fatal(res.err)
			}
			got := string(res.out.Content)
			noon, night := strings.Index(got, slotDescriptions["1200"]), strings.Index(got, slotDescriptions["2100"])
			if noon < 0 || night < 0 || (noon < night) != tc.noonLeft {
				t.Errorf("noon (12:00) at %d, night (21:00) at %d, noon on the left: %v", noon, night, tc.noonLeft)
			}
			for _, time := range []string{"900", "1800"} {
				if strings.Contains(got, slotDescriptions[time]) {
					t.Errorf("the narrow day shows the entry of %s", time)
				}
			}
			if got != string(want.Content) {
				t.Errorf("got\n%s\nwant\n%s", got, want.Content)
			}
		})
	}
}

// TestRender_Concurrent renders the days of several languages at once with
// one renderer and compares each with the same day rendered alone.
func TestRender_Concurrent(t *testing.T) {
	localizer := translate.NewBundle(assets.FS)
	r := NewV1Renderer()

	type request struct {
		query domain.Query
		want  string
	}
	var requests []request
	for _, lang := range []string{"en", "uk", "ar", "he", "fa"} {
		for _, narrow := range []bool{false, true} {
			query := dayQuery(t, lang, narrow)
			out, err := r.Render(query, localizer)
			if err != nil {
				t.Fatal(err)
			}
			requests = append(requests, request{query, string(out.Content)})
		}
	}

	var wg sync.WaitGroup
	for range 20 {
		for _, req := range requests {
			wg.Add(1)
			go func() {
				defer wg.Done()
				out, err := r.Render(req.query, localizer)
				name := fmt.Sprintf("%s narrow=%v", req.query.Options.Lang, req.query.Options.Narrow)
				if err != nil {
					t.Errorf("%s: %v", name, err)
				} else if got := string(out.Content); got != req.want {
					t.Errorf("%s: got\n%s\nwant\n%s", name, got, req.want)
				}
			}()
		}
	}
	wg.Wait()
}
