package uplink

import (
	"net/http/httptest"
	"testing"

	"github.com/chubin/wttr.in/internal/options"
)

func TestRoute_LocalViews(t *testing.T) {
	processor := NewUplinkProcessor(&Config{})
	for _, view := range []string{"v1", "v2", "v4", "v4h"} {
		for _, target := range []string{"/Kyiv", "/Kyiv.png"} {
			routed, _, err := processor.Route(&options.Options{View: view}, httptest.NewRequest("GET", target, nil), nil, nil)
			if routed || err != nil {
				t.Errorf("%s %s: routed to the uplink (%v, %v)", view, target, routed, err)
			}
		}
	}
}
