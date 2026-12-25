package ip_test

import (
	"os"
	"strconv"
	"testing"

	"github.com/stretchr/testify/require"

	. "github.com/chubin/wttr.in/internal/ip"
)

// The lookup tests need an IP2Location LITE DB11 BIN file, which is not part of
// the repository. Set IP2LOCATION_DB11 to its path to run them, for example:
//
//	IP2LOCATION_DB11=/wttr.in/data/IP2LOCATION-LITE-DB11.IPV6.BIN go test ./internal/ip/
func ip2locationTestDB(t *testing.T) string {
	t.Helper()

	path := os.Getenv("IP2LOCATION_DB11")
	if path == "" {
		t.Skip("IP2LOCATION_DB11 is not set")
	}

	return path
}

func TestIP2LocationLookup(t *testing.T) {
	locator, err := NewIPLocatorIP2Location(ip2locationTestDB(t))
	require.NoError(t, err)
	defer locator.Close()

	data, err := locator.GetIPData("8.8.8.8")
	require.NoError(t, err)
	require.Equal(t, "8.8.8.8", data.IP)
	require.Equal(t, "US", data.CountryCode)
	require.Equal(t, "United States of America", data.Country)
	require.NotEmpty(t, data.Region)
	require.NotEmpty(t, data.City)
	require.NotEmpty(t, data.Latitude)
	require.NotEmpty(t, data.Longitude)

	lat, err := strconv.ParseFloat(data.Latitude, 64)
	require.NoError(t, err)
	require.InDelta(t, 37.38, lat, 0.5)
}

func TestIP2LocationNoData(t *testing.T) {
	locator, err := NewIPLocatorIP2Location(ip2locationTestDB(t))
	require.NoError(t, err)
	defer locator.Close()

	for _, ip := range []string{"127.0.0.1", "10.0.0.1", "192.168.1.1"} {
		_, err := locator.GetIPData(ip)
		require.Error(t, err, ip)
	}

	_, err = locator.GetIPData("not-an-ip")
	require.Error(t, err)
}

func TestIP2LocationMissingFile(t *testing.T) {
	t.Parallel()

	_, err := NewIPLocatorIP2Location("does-not-exist.BIN")
	require.Error(t, err)
}
