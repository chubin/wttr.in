package weather

import (
	"net/http"
	"net/http/httptest"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/chubin/wttr.in/internal/domain"
	"github.com/chubin/wttr.in/internal/formatter"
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
