package weather_test

import (
	"encoding/json"
	"errors"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"testing"

	"github.com/chubin/wttr.in/internal/assets"
	"github.com/chubin/wttr.in/internal/cache"
	"github.com/chubin/wttr.in/internal/defs"
	"github.com/chubin/wttr.in/internal/domain"
	"github.com/chubin/wttr.in/internal/formatter"
	"github.com/chubin/wttr.in/internal/ip"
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

func TestWeatherHandler_LocationByIP(t *testing.T) {
	for _, tc := range []struct{ url, host, want string }{
		{"/", "wttr.in", "Kyiv, Kyiv City, UA"},
		{"/v4/", "wttr.in", "Kyiv, Kyiv City, UA"},
		{"/v4h/", "wttr.in", "Kyiv, Kyiv City, UA"},
		{"/v1/", "wttr.in", "Kyiv, Kyiv City, UA"},
		{"/", "v4.wttr.in", "Kyiv, Kyiv City, UA"},
		{"/v4/Lviv", "wttr.in", "Lviv"},
		{"/Lviv", "v4.wttr.in", "Lviv"},
	} {
		service, locator := newService(t)
		r := httptest.NewRequest(http.MethodGet, tc.url, nil)
		r.Host = tc.host
		r.Header.Set("User-Agent", "curl/8.0")
		w := httptest.NewRecorder()
		service.WeatherHandler(w, r)
		if w.Code != http.StatusOK {
			t.Errorf("%s%s: status %d: %s", tc.host, tc.url, w.Code, w.Body)
			continue
		}
		if len(locator.asked) != 1 || locator.asked[0] != tc.want {
			t.Errorf("%s%s: located %q, want %q", tc.host, tc.url, locator.asked, tc.want)
		}
		name, _, _ := strings.Cut(tc.want, ",")
		if !strings.Contains(w.Body.String(), name) {
			t.Errorf("%s%s: no %q in the report", tc.host, tc.url, name)
		}
	}
}

// TestWeatherHandler_LocationPriority checks that a location given in the
// request wins over the IP, on every path, and that the IP is used otherwise:
// the place asked of the geocoder, the coordinates asked of the weather source,
// the name in the header and the temperature shown all have to agree.
func TestWeatherHandler_LocationPriority(t *testing.T) {
	for _, tc := range []struct {
		host, url string
		unknownIP bool
		asked     string // of the geocoder
		place     string // its name in the report, its weather
	}{
		{"wttr.in", "/v4/Lviv?T", false, "Lviv", "Lviv"},
		{"wttr.in", "/v4/?location=Lviv&T", false, "Lviv", "Lviv"},
		{"v4.wttr.in", "/?location=Lviv&T", false, "Lviv", "Lviv"},
		{"wttr.in", "/?format=v4&location=Lviv&T", false, "Lviv", "Lviv"},
		{"wttr.in", "/?location=Lviv&T", false, "Lviv", "Lviv"},
		{"wttr.in", "/?T", false, "Kyiv, Kyiv City, UA", "Kyiv"},
		{"wttr.in", "/v4/?T", false, "Kyiv, Kyiv City, UA", "Kyiv"},
		{"wttr.in", "/v4h/?T", false, "Kyiv, Kyiv City, UA", "Kyiv"},
		{"v4.wttr.in", "/?T", false, "Kyiv, Kyiv City, UA", "Kyiv"},
		{"v4h.wttr.in", "/?T", false, "Kyiv, Kyiv City, UA", "Kyiv"},
		{"wttr.in", "/v1/?T", false, "Kyiv, Kyiv City, UA", "Kyiv"},
		{"wttr.in", "/?T", true, "Berlin", "Berlin"},
		{"wttr.in", "/v4/?T", true, "Berlin", "Berlin"},
		{"wttr.in", "/?location=Lviv&T", true, "Lviv", "Lviv"},
	} {
		name := tc.host + tc.url
		service, f := newServiceWithIP(t, fakeIP{unknown: tc.unknownIP})
		r := httptest.NewRequest(http.MethodGet, tc.url, nil)
		r.Host = tc.host
		r.Header.Set("User-Agent", "curl/8.0")
		w := httptest.NewRecorder()
		service.WeatherHandler(w, r)
		if w.Code != http.StatusOK {
			t.Errorf("%s: status %d: %s", name, w.Code, w.Body)
			continue
		}
		if len(f.locator.asked) != 1 || f.locator.asked[0] != tc.asked {
			t.Errorf("%s: geocoder asked %q, want %q", name, f.locator.asked, tc.asked)
		}
		place, known := places[tc.place]
		if !known {
			continue // Berlin: no weather of its own
		}
		if len(f.weather.asked) != 1 || f.weather.asked[0] != place.latitude {
			t.Errorf("%s: weather asked at %v, want %v", name, f.weather.asked, place.latitude)
		}
		body := w.Body.String()
		header, _, _ := strings.Cut(strings.TrimLeft(body, " "), "\n")
		if !strings.Contains(header, tc.place) {
			t.Errorf("%s: header %q, want %s", name, header, tc.place)
		}
		if !strings.Contains(body, place.temperature+" °C") {
			t.Errorf("%s: no %s °C of %s in:\n%s", name, place.temperature, tc.place, body)
		}
	}
}

// TestWeatherHandler_PagesKeepTheIP checks that the service pages still locate
// the client by the IP.
func TestWeatherHandler_PagesKeepTheIP(t *testing.T) {
	for _, url := range []string{"/:help", "/:translation", "/:bash.function"} {
		service, f := newServiceWithIP(t, fakeIP{})
		w := get(t, service, url)
		if w.Code != http.StatusOK {
			t.Errorf("%s: status %d: %s", url, w.Code, w.Body)
		}
		if len(f.locator.asked) != 1 || f.locator.asked[0] != "Kyiv, Kyiv City, UA" {
			t.Errorf("%s: geocoder asked %q", url, f.locator.asked)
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

// ipFunc is an IP locator answering as the function does.
type ipFunc func() (*domain.IPData, error)

func (f ipFunc) GetIPData(string) (*domain.IPData, error) { return f() }

// TestWeatherHandler_IPFallback checks which answers of the IP locators are
// used to find the client: only an answer without an error that has a city or
// both coordinates; else the next locator, and at last Berlin. The country of
// an answer without a place still chooses the units.
func TestWeatherHandler_IPFallback(t *testing.T) {
	failed := func(data *domain.IPData) ipFunc {
		return func() (*domain.IPData, error) { return data, errors.New("not found") }
	}
	found := func(data *domain.IPData) ipFunc {
		return func() (*domain.IPData, error) { return data, nil }
	}
	kyiv := &domain.IPData{City: "Kyiv", Region: "Kyiv City", CountryCode: "UA", Latitude: "50.45", Longitude: "30.52"}
	usOnly := &domain.IPData{CountryCode: "US"}
	laCoordinates := &domain.IPData{Latitude: "34.05", Longitude: "-118.25"}
	laCity := &domain.IPData{City: "Los Angeles", Region: "California"}
	for _, tc := range []struct {
		name       string
		locators   []weather.IPLocator
		url        string
		country    string // X-Client-Country-Code
		asked      string // of the geocoder
		latitude   float64
		fahrenheit bool
	}{
		{"nil and error", []weather.IPLocator{failed(nil)}, "/?T", "", "Berlin", 52.52, false},
		{"empty data and error", []weather.IPLocator{failed(&domain.IPData{})}, "/v4/?T", "", "Berlin", 52.52, false},
		{"data and error", []weather.IPLocator{failed(kyiv)}, "/v4h/?T", "", "Berlin", 52.52, false},
		{"nil without error", []weather.IPLocator{found(nil)}, "/?T", "", "Berlin", 52.52, false},
		{"empty data without error", []weather.IPLocator{found(&domain.IPData{})}, "/?T", "", "Berlin", 52.52, false},
		{"second locator", []weather.IPLocator{failed(&domain.IPData{}), found(kyiv)}, "/v4/?T", "", "Kyiv, Kyiv City, UA", 50.45, false},
		{"first without a place", []weather.IPLocator{found(&domain.IPData{CountryCode: "UA"}), found(kyiv)}, "/?T", "", "Kyiv, Kyiv City, UA", 50.45, false},
		{"coordinates only", []weather.IPLocator{found(&domain.IPData{Latitude: "49.84", Longitude: "24.03"})}, "/?T", "", "49.84,24.03", 52.52, false},
		{"zero coordinates", []weather.IPLocator{found(&domain.IPData{Latitude: "0", Longitude: "0"})}, "/?T", "", "0,0", 52.52, false},
		{"one coordinate", []weather.IPLocator{found(&domain.IPData{Latitude: "49.84"})}, "/?T", "", "Berlin", 52.52, false},
		{"missing coordinates", []weather.IPLocator{found(&domain.IPData{Latitude: "-1000", Longitude: "-1000"})}, "/?T", "", "Berlin", 52.52, false},
		{"country without a place", []weather.IPLocator{found(&domain.IPData{CountryCode: "US"})}, "/v4/?T", "", "Berlin", 52.52, true},
		{"country header without IP data", []weather.IPLocator{failed(nil)}, "/v4/?T", "US", "Berlin", 52.52, true},
		{"country header with IP data", []weather.IPLocator{found(kyiv)}, "/v4/?T", "US", "Kyiv, Kyiv City, US", 50.45, true},
		{"location given, IP unknown", []weather.IPLocator{failed(&domain.IPData{})}, "/v4/Lviv?T", "", "Lviv", 49.84, false},
		// The country of one answer and the place of another one.
		{"country, then coordinates, v4", []weather.IPLocator{found(usOnly), found(laCoordinates)}, "/v4/?T", "", "34.05,-118.25", 52.52, true},
		{"country, then coordinates, v1", []weather.IPLocator{found(usOnly), found(laCoordinates)}, "/?T", "", "34.05,-118.25", 52.52, true},
		{"country, then city", []weather.IPLocator{found(usOnly), found(laCity)}, "/v4/?T", "", "Los Angeles, California, US", 52.52, true}, // the country known goes with the city
		{"empty, then country", []weather.IPLocator{found(&domain.IPData{}), found(usOnly)}, "/v4/?T", "", "Berlin", 52.52, true},
		{"country, then a place with its own", []weather.IPLocator{found(usOnly), found(kyiv)}, "/v4/?T", "", "Kyiv, Kyiv City, UA", 50.45, false},
		{"country, then coordinates, location given, v4", []weather.IPLocator{found(usOnly), found(laCoordinates)}, "/v4/Lviv?T", "", "Lviv", 49.84, true},
		{"country, then coordinates, location given, v1", []weather.IPLocator{found(usOnly), found(laCoordinates)}, "/Lviv?0T", "", "Lviv", 49.84, true},
		{"country, then coordinates, metric asked", []weather.IPLocator{found(usOnly), found(laCoordinates)}, "/v4/Lviv?mT", "", "Lviv", 49.84, false},
		{"metric client, imperial asked", []weather.IPLocator{found(kyiv)}, "/v4/Lviv?uT", "", "Lviv", 49.84, true},
		{"country, then coordinates, header", []weather.IPLocator{found(usOnly), found(laCoordinates)}, "/v4/?T", "UA", "34.05,-118.25", 52.52, false},
		{"page, IP unknown", []weather.IPLocator{failed(nil)}, "/:help", "", ":help", 0, false}, // as before: a page needs no place
	} {
		service, f := newServiceWithIP(t, fakeIP{})
		service.IPLocators = tc.locators
		r := httptest.NewRequest(http.MethodGet, tc.url, nil)
		r.Header.Set("User-Agent", "curl/8.0")
		if tc.country != "" {
			r.Header.Set("X-Client-Country-Code", tc.country)
		}
		w := httptest.NewRecorder()
		service.WeatherHandler(w, r)
		if w.Code != http.StatusOK {
			t.Errorf("%s: status %d: %s", tc.name, w.Code, w.Body)
			continue
		}
		if len(f.locator.asked) != 1 || f.locator.asked[0] != tc.asked {
			t.Errorf("%s: geocoder asked %q, want %q", tc.name, f.locator.asked, tc.asked)
		}
		if tc.latitude == 0 {
			continue // a page: no weather
		}
		if len(f.weather.asked) != 1 || f.weather.asked[0] != tc.latitude {
			t.Errorf("%s: weather asked at %v, want %v", tc.name, f.weather.asked, tc.latitude)
		}
		if strings.Contains(w.Body.String(), "°F") != tc.fahrenheit {
			t.Errorf("%s: Fahrenheit %v, want %v", tc.name, !tc.fahrenheit, tc.fahrenheit)
		}
	}
}

// TestWeatherHandler_EmptyIPCache checks the fallback with the IP cache of the
// service, which answers an unknown IP with empty data and an error.
func TestWeatherHandler_EmptyIPCache(t *testing.T) {
	for _, tc := range []struct{ url, asked string }{
		{"/", "Berlin"}, {"/v4/", "Berlin"}, {"/v4h/", "Berlin"}, {"/v4/Lviv", "Lviv"},
	} {
		cache, err := ip.NewCache(&ip.Config{IPCacheDB: ":memory:", IPCache: t.TempDir()})
		if err != nil {
			t.Fatal(err)
		}
		service, f := newServiceWithIP(t, fakeIP{})
		service.IPLocators = []weather.IPLocator{ip.NewIPCacheLocator(cache)}
		w := get(t, service, tc.url)
		if w.Code != http.StatusOK {
			t.Errorf("%s: status %d: %s", tc.url, w.Code, w.Body)
		}
		if len(f.locator.asked) != 1 || f.locator.asked[0] != tc.asked {
			t.Errorf("%s: geocoder asked %q, want %q", tc.url, f.locator.asked, tc.asked)
		}
	}
}

// TestWeatherHandler_CountryOfAnotherLocator checks with the IP cache of the
// service that the country found by one locator still chooses the units when
// the cache gives the place without a country.
func TestWeatherHandler_CountryOfAnotherLocator(t *testing.T) {
	for _, tc := range []struct {
		url, asked string
		fahrenheit bool
	}{
		{"/Lviv?0T", "Lviv", true},
		{"/v4/Lviv?T", "Lviv", true},
		{"/v4/?T", "34.05,-118.25", true},
		{"/v4/Lviv?mT", "Lviv", false},
	} {
		dir := t.TempDir()
		if err := os.WriteFile(filepath.Join(dir, "192.0.2.1"), []byte(";;;;34.05;-118.25"), 0o600); err != nil {
			t.Fatal(err)
		}
		cache, err := ip.NewCache(&ip.Config{IPCacheDB: ":memory:", IPCache: dir})
		if err != nil {
			t.Fatal(err)
		}
		service, f := newServiceWithIP(t, fakeIP{})
		service.IPLocators = []weather.IPLocator{
			ipFunc(func() (*domain.IPData, error) { return &domain.IPData{CountryCode: "US"}, nil }),
			ip.NewIPCacheLocator(cache),
		}
		w := get(t, service, tc.url)
		if w.Code != http.StatusOK {
			t.Errorf("%s: status %d: %s", tc.url, w.Code, w.Body)
			continue
		}
		if len(f.locator.asked) != 1 || f.locator.asked[0] != tc.asked {
			t.Errorf("%s: geocoder asked %q, want %q", tc.url, f.locator.asked, tc.asked)
		}
		if strings.Contains(w.Body.String(), "°F") != tc.fahrenheit {
			t.Errorf("%s: Fahrenheit %v, want %v", tc.url, !tc.fahrenheit, tc.fahrenheit)
		}
	}
}
