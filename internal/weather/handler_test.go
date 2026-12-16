package weather_test

import (
	"encoding/json"
	"errors"
	"net/http"
	"net/http/httptest"
	"os"
	"strings"
	"sync"
	"testing"

	"github.com/chubin/wttr.in/internal/assets"
	"github.com/chubin/wttr.in/internal/cache"
	"github.com/chubin/wttr.in/internal/defs"
	"github.com/chubin/wttr.in/internal/domain"
	"github.com/chubin/wttr.in/internal/formatter"
	"github.com/chubin/wttr.in/internal/options"
	"github.com/chubin/wttr.in/internal/query"
	"github.com/chubin/wttr.in/internal/renderer"
	v1 "github.com/chubin/wttr.in/internal/renderer/v1"
	v2 "github.com/chubin/wttr.in/internal/renderer/v2"
	v4 "github.com/chubin/wttr.in/internal/renderer/v4"
	"github.com/chubin/wttr.in/internal/translate"
	"github.com/chubin/wttr.in/internal/weather"
)

// Places the fakes know, with a temperature of their own.
var places = map[string]struct {
	latitude, longitude float64
	temperature         string
}{
	"Kyiv": {50.45, 30.52, "61"},
	"Lviv": {49.84, 24.03, "72"},
}

// fakeWeather gives the weather fixture with the temperature of the place at
// the coordinates, and remembers the latitudes it was asked for.
type fakeWeather struct {
	raw   []byte
	mu    sync.Mutex
	asked []float64
}

func (f *fakeWeather) GetWeather(latitude, _ float64, _ string) ([]byte, error) {
	f.mu.Lock()
	f.asked = append(f.asked, latitude)
	f.mu.Unlock()
	var data map[string]any
	if err := json.Unmarshal(f.raw, &data); err != nil {
		return nil, err
	}
	for _, place := range places {
		if place.latitude == latitude {
			current := data["current_condition"].([]any)[0].(map[string]any)
			current["temp_C"], current["FeelsLikeC"] = place.temperature, place.temperature
		}
	}

	return json.Marshal(data)
}

// fakeLocator finds the places it knows, else Berlin, and remembers what it
// was asked for.
type fakeLocator struct {
	mu    sync.Mutex
	asked []string
}

func (l *fakeLocator) GetLocation(s string) (*domain.Location, error) {
	l.mu.Lock()
	defer l.mu.Unlock()
	l.asked = append(l.asked, s)
	name, _, _ := strings.Cut(s, ",")
	place, ok := places[name]
	if !ok {
		return &domain.Location{Name: name, Latitude: 52.52, Longitude: 13.40}, nil
	}

	return &domain.Location{Name: name, Latitude: place.latitude, Longitude: place.longitude}, nil
}

// fakeIP locates every client in Kyiv, or nowhere.
type fakeIP struct{ unknown bool }

func (f fakeIP) GetIPData(string) (*domain.IPData, error) {
	if f.unknown {
		return nil, errors.New("unknown IP")
	}

	return &domain.IPData{City: "Kyiv", Region: "Kyiv City", CountryCode: "UA", Latitude: "50.45", Longitude: "30.52"}, nil
}

type noLog struct{}

func (noLog) Log(*http.Request) error { return nil }

type noUplink struct{}

func (noUplink) Route(*options.Options, *http.Request, *domain.IPData, *domain.Location) (bool, *domain.CacheEntry, error) {
	return false, nil, nil
}

type fakes struct {
	weather *fakeWeather
	locator *fakeLocator
}

func newService(t *testing.T) (*weather.WeatherService, *fakeLocator) {
	t.Helper()
	service, f := newServiceWithIP(t, fakeIP{})

	return service, f.locator
}

func newServiceWithIP(t *testing.T, ip fakeIP) (*weather.WeatherService, fakes) {
	t.Helper()
	raw, err := os.ReadFile("../renderer/v1/testdata/weather.json")
	if err != nil {
		t.Fatal(err)
	}
	optionDefs, err := defs.LoadDefsFromAssets()
	if err != nil {
		t.Fatal(err)
	}
	html, err := formatter.NewHTMLFormatter()
	if err != nil {
		t.Fatal(err)
	}
	f := fakes{weather: &fakeWeather{raw: raw}, locator: &fakeLocator{}}
	service := weather.NewWeatherService(
		f.weather,
		f.locator,
		[]weather.IPLocator{ip},
		query.NewQueryParser(optionDefs),
		cache.NewNoOpCacher(),
		noLog{},
		noUplink{},
		map[string]weather.Renderer{
			"v1":   v1.NewV1Renderer(),
			"v2":   v2.NewV2Renderer(),
			"v4":   v4.NewV4Renderer(),
			"v4h":  v4.NewV4Renderer(),
			"j1":   &renderer.J1Renderer{},
			"j2":   &renderer.J2Renderer{},
			"page": renderer.NewPageRenderer(),
		},
		map[string]weather.Formatter{
			"text": &formatter.TextFormatter{},
			"html": html,
			"png":  formatter.NewPNGFormatter(),
			"json": &formatter.JSONFormatter{},
		},
		translate.NewBundle(assets.FS),
	)

	return service, f
}

func get(t *testing.T, service *weather.WeatherService, url string) *httptest.ResponseRecorder {
	t.Helper()
	r := httptest.NewRequest(http.MethodGet, url, nil)
	r.Header.Set("User-Agent", "curl/8.0")
	w := httptest.NewRecorder()
	service.WeatherHandler(w, r)

	return w
}

func TestWeatherHandler_JSONOfPictureViews(t *testing.T) {
	service, _ := newService(t)
	for _, url := range []string{
		"/v4/Kyiv.json",
		"/v4h/Kyiv.json",
		"/Kyiv?format=v4h&output=json",
		"/v4/Kyiv?output=json",
		"/v1/Kyiv.json",
		"/Kyiv.json",
		"/v2/Kyiv.json",
	} {
		w := get(t, service, url)
		if w.Code != http.StatusOK {
			t.Errorf("%s: status %d: %s", url, w.Code, w.Body)
			continue
		}
		if ct := w.Header().Get("Content-Type"); !strings.HasPrefix(ct, "application/json") {
			t.Errorf("%s: Content-Type %q", url, ct)
		}
		if !json.Valid(w.Body.Bytes()) || !strings.Contains(w.Body.String(), `"current_condition"`) {
			t.Errorf("%s: not the weather data in JSON: %.80q", url, w.Body)
		}
	}
}

func TestWeatherHandler_PictureViewsStayText(t *testing.T) {
	service, _ := newService(t)
	for _, url := range []string{"/v4/Kyiv", "/v4h/Kyiv", "/Kyiv?format=v4", "/v1/Kyiv"} {
		w := get(t, service, url)
		if ct := w.Header().Get("Content-Type"); w.Code != http.StatusOK || !strings.HasPrefix(ct, "text/plain") {
			t.Errorf("%s: status %d, Content-Type %q", url, w.Code, ct)
		}
	}
}

// TestWeatherHandler_ForceAnsiOverJSON checks that A keeps a terminal view in
// the terminal, while JSON views stay JSON.
func TestWeatherHandler_ForceAnsiOverJSON(t *testing.T) {
	service, _ := newService(t)
	for _, tc := range []struct {
		url        string
		json, ansi bool
	}{
		{"/Kyiv.json?A", false, true},
		{"/v4/Kyiv.json?A", false, true},
		{"/v4/Kyiv?A&output=json", false, true},
		{"/v4h/Kyiv?A", false, true},
		{"/v2/Kyiv?A", false, true},
		{"/Kyiv?format=j1&A", true, false},
		{"/Kyiv?format=j2&A", true, false},
		{"/v4/Kyiv.json", true, false},
	} {
		w := get(t, service, tc.url)
		body := w.Body.String()
		ct := w.Header().Get("Content-Type")
		if w.Code != http.StatusOK {
			t.Errorf("%s: status %d: %s", tc.url, w.Code, body)
			continue
		}
		if wantJSONType := tc.json && !strings.Contains(tc.url, "A"); strings.HasPrefix(ct, "application/json") != wantJSONType {
			t.Errorf("%s: Content-Type %q", tc.url, ct)
		}
		if json.Valid(w.Body.Bytes()) != tc.json {
			t.Errorf("%s: valid JSON %v, want %v: %.80q", tc.url, !tc.json, tc.json, body)
		}
		if strings.Contains(body, "\033[") != tc.ansi {
			t.Errorf("%s: ANSI %v, want %v: %.80q", tc.url, !tc.ansi, tc.ansi, body)
		}
	}
}
