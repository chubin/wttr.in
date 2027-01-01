package weather

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/chubin/wttr.in/internal/domain"
	"github.com/chubin/wttr.in/internal/formatter"
	"github.com/chubin/wttr.in/internal/localization"
	"github.com/chubin/wttr.in/internal/options"
)

// testCacher is an in-memory Cacher used by the weather cache tests.
// internal/cache imports this package, so its LRU cacher cannot be imported
// here without creating an import cycle.
type testCacher struct {
	mu    sync.Mutex
	store map[string]domain.CacheEntry
}

func newTestCacher() *testCacher {
	return &testCacher{store: make(map[string]domain.CacheEntry)}
}

func (c *testCacher) Get(key string) *domain.CacheEntry {
	c.mu.Lock()
	defer c.mu.Unlock()
	entry, ok := c.store[key]
	if !ok {
		return nil
	}
	return &entry
}

func (c *testCacher) Set(key string, entry domain.CacheEntry) {
	c.mu.Lock()
	defer c.mu.Unlock()
	c.store[key] = entry
}

func (c *testCacher) SetInProgressIfNotExists(string) bool { return true }

func (c *testCacher) IsInProgress(string) bool { return false }

func (c *testCacher) WaitForCompletion(string, time.Duration) (*domain.CacheEntry, error) {
	return nil, nil
}

func (c *testCacher) Remove(key string) {
	c.mu.Lock()
	defer c.mu.Unlock()
	delete(c.store, key)
}

func (c *testCacher) Close() error { return nil }

func TestMakeWeatherCacheKey(t *testing.T) {
	const want = "weather:wwo:52.5200:13.4050"
	if got := MakeWeatherCacheKey(52.52003, 13.404954); got != want {
		t.Fatalf("MakeWeatherCacheKey() = %q, want %q", got, want)
	}
	if other := MakeWeatherCacheKey(52.52, 13.4); other == want {
		t.Fatalf("MakeWeatherCacheKey() conflates distinct locations: %q", other)
	}
}

func TestCachedWeatherClientSharesCacheAcrossLanguages(t *testing.T) {
	const payload = `{"current_condition":[{"temp_C":"20"}]}`

	var (
		mu       sync.Mutex
		requests []string
	)
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		mu.Lock()
		requests = append(requests, r.URL.RequestURI())
		mu.Unlock()
		w.Header().Set("Content-Type", "application/json")
		_, _ = w.Write([]byte(payload))
	}))
	defer srv.Close()

	raw := NewWeatherClient(&WWOConfig{
		BaseURL: srv.URL + "/{lat},{lon}?format=j1&lang={lang}",
		Key:     "test-key",
	})
	cached := NewCachedWeatherClient(raw, newTestCacher(), time.Minute)

	de, err := cached.GetWeather(52.52, 13.405, "de")
	if err != nil {
		t.Fatalf("GetWeather(de): %v", err)
	}
	en, err := cached.GetWeather(52.52, 13.405, "en")
	if err != nil {
		t.Fatalf("GetWeather(en): %v", err)
	}

	if string(de) != string(en) {
		t.Fatalf("payloads differ between languages: de=%q en=%q", de, en)
	}

	mu.Lock()
	defer mu.Unlock()
	if len(requests) != 1 {
		t.Fatalf("upstream requests = %d (%v), want 1 shared fetch", len(requests), requests)
	}
	if !strings.Contains(requests[0], "lang=en") {
		t.Fatalf("upstream request %q does not use canonical lang=en", requests[0])
	}
}

type fakeQueryParser struct{}

func (fakeQueryParser) Parse(_ context.Context, r *http.Request, _ *options.Options) (*options.Options, error) {
	lang := r.URL.Query().Get("lang")
	if lang == "" {
		lang = "en"
	}
	return &options.Options{Location: "Berlin", Lang: lang, View: "j1", Output: "json"}, nil
}

func (p fakeQueryParser) MustParse(ctx context.Context, r *http.Request, ipOpts *options.Options) *options.Options {
	opts, err := p.Parse(ctx, r, ipOpts)
	if err != nil {
		panic(err)
	}
	return opts
}

type fakeLocator struct{}

func (fakeLocator) GetLocation(string) (*domain.Location, error) {
	return &domain.Location{Name: "Berlin", Latitude: 52.52, Longitude: 13.405}, nil
}

type fakeIPLocator struct{}

func (fakeIPLocator) GetIPData(string) (*domain.IPData, error) {
	return &domain.IPData{CountryCode: "DE"}, nil
}

type fakeUplink struct{}

func (fakeUplink) Route(
	*options.Options, *http.Request, *domain.IPData, *domain.Location,
) (bool, *domain.CacheEntry, error) {
	return false, nil, nil
}

type fakeLocalizer struct{}

func (fakeLocalizer) Text(string, string) string { return "" }

func (fakeLocalizer) Condition(string, int) string { return "Unknown" }

func (fakeLocalizer) ConditionByName(lang, englishName string) string {
	if lang == "de" && englishName == "Clear" {
		return "Klar"
	}
	return englishName
}

func (fakeLocalizer) File(string, string) (string, error) { return "", nil }

type rawWeatherRenderer struct{}

func (rawWeatherRenderer) Render(q domain.Query, _ localization.Localizer) (domain.RenderOutput, error) {
	if q.Weather == nil {
		return domain.RenderOutput{}, nil
	}
	return domain.RenderOutput{Content: *q.Weather}, nil
}

// TestWeatherServiceSharesWeatherAcrossLanguages is the end-to-end regression
// test for issue #1289: fetching the same location with different lang values
// must use one upstream weather payload (same temperature) while presentation
// stays localized (lang_xx translated for non-English).
func TestWeatherServiceSharesWeatherAcrossLanguages(t *testing.T) {
	const payload = `{"current_condition":[{"temp_C":"20","weatherCode":"113","weatherDesc":[{"value":"Clear"}]}],"nearest_area":[{"areaName":[{"value":"Berlin"}]}]}`

	var (
		mu       sync.Mutex
		requests []string
	)
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		mu.Lock()
		requests = append(requests, r.URL.RequestURI())
		mu.Unlock()
		_, _ = w.Write([]byte(payload))
	}))
	defer srv.Close()

	raw := NewWeatherClient(&WWOConfig{
		BaseURL: srv.URL + "/{lat},{lon}?format=j1&lang={lang}",
		Key:     "test-key",
	})
	svc := &WeatherService{
		Weatherer:       NewCachedWeatherClient(raw, newTestCacher(), time.Minute),
		Locator:         fakeLocator{},
		IPLocators:      []IPLocator{fakeIPLocator{}},
		QueryParser:     fakeQueryParser{},
		Cacher:          newTestCacher(),
		UplinkProcessor: fakeUplink{},
		RendererMap:     map[string]Renderer{"j1": rawWeatherRenderer{}},
		FormatterMap:    map[string]Formatter{"json": &formatter.JSONFormatter{}},
		Localizer:       fakeLocalizer{},
	}

	bodyFor := func(lang string) []byte {
		t.Helper()
		r := httptest.NewRequest(http.MethodGet, "/Berlin?lang="+lang+"&format=j1", nil)
		entry, err := svc.computeResponse(context.Background(), r, &TimeTracker{})
		if err != nil {
			t.Fatalf("computeResponse(%s): %v", lang, err)
		}
		return entry.Body
	}

	deBody := bodyFor("de")
	enBody := bodyFor("en")

	type condition struct {
		TempC       string `json:"temp_C"`
		WeatherDesc []struct {
			Value string `json:"value"`
		} `json:"weatherDesc"`
		LangXX []struct {
			Value string `json:"value"`
		} `json:"lang_xx"`
	}
	decode := func(body []byte) condition {
		t.Helper()
		var resp struct {
			CurrentCondition []condition `json:"current_condition"`
		}
		if err := json.Unmarshal(body, &resp); err != nil {
			t.Fatalf("decode response: %v", err)
		}
		if len(resp.CurrentCondition) == 0 {
			t.Fatalf("response missing current_condition: %s", body)
		}
		return resp.CurrentCondition[0]
	}

	de := decode(deBody)
	en := decode(enBody)

	if de.TempC != en.TempC {
		t.Fatalf("temperature differs by language: de=%q en=%q", de.TempC, en.TempC)
	}
	if len(en.LangXX) != 0 {
		t.Fatalf("English payload unexpectedly carries lang_xx: %+v", en.LangXX)
	}
	if len(de.LangXX) != 1 || de.LangXX[0].Value != "Klar" {
		t.Fatalf("German payload lang_xx = %+v, want Klar", de.LangXX)
	}

	mu.Lock()
	defer mu.Unlock()
	if len(requests) != 1 {
		t.Fatalf("upstream requests = %d (%v), want 1 shared fetch", len(requests), requests)
	}
	if !strings.Contains(requests[0], "lang=en") {
		t.Fatalf("upstream request %q does not use canonical lang=en", requests[0])
	}
}

func TestSelectFormatterJSONContentType(t *testing.T) {
	s := &WeatherService{
		FormatterMap: map[string]Formatter{
			"text": &formatter.TextFormatter{},
			"json": &formatter.JSONFormatter{},
		},
	}

	out, err := s.selectFormatter("json").Format(nil, &domain.RenderOutput{Content: []byte(`{"ok":true}`)})
	if err != nil {
		t.Fatalf("json formatter: %v", err)
	}
	if !strings.HasPrefix(out.ContentType, "application/json") {
		t.Fatalf("Content-Type = %q, want application/json", out.ContentType)
	}

	textOut, err := s.selectFormatter("text").Format(nil, &domain.RenderOutput{Content: []byte("ok")})
	if err != nil {
		t.Fatalf("text formatter: %v", err)
	}
	if !strings.HasPrefix(textOut.ContentType, "text/plain") {
		t.Fatalf("Content-Type = %q, want text/plain", textOut.ContentType)
	}
}
