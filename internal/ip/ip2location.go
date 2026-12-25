package ip

import (
	"errors"
	"fmt"
	"net/netip"
	"strconv"

	"github.com/chubin/wttr.in/internal/domain"
	ip2location "github.com/ip2location/ip2location-go/v9"
)

// Messages returned by ip2location-go in the record fields instead of data.
const (
	ip2locationNotSupported = "This parameter is unavailable for selected data file. Please upgrade the data file."
	ip2locationNoIPv6       = "IPv6 address missing in IPv4 BIN."
	ip2locationInvalidIP    = "Invalid IP address."
	ip2locationInvalidFile  = "Invalid database file."
)

// IPLocatorIP2Location is an implementation of IPLocator using an IP2Location BIN database,
// for example the IP2Location LITE DB11 database.
type IPLocatorIP2Location struct {
	db             *ip2location.DB
	hasCoordinates bool
}

// NewIPLocatorIP2Location creates a new IPLocator using the given IP2Location BIN file.
// Call Close() when you're done with it (or use it as a long-lived service component).
func NewIPLocatorIP2Location(dbPath string) (*IPLocatorIP2Location, error) {
	db, err := ip2location.OpenDB(dbPath)
	if err != nil {
		return nil, fmt.Errorf("failed to open IP2Location database: %w", err)
	}

	return &IPLocatorIP2Location{
		db:             db,
		hasCoordinates: ip2locationHasCoordinates(db.PackageVersion()),
	}, nil
}

// Close releases the underlying database reader resources.
func (l *IPLocatorIP2Location) Close() error {
	if l.db != nil {
		l.db.Close()
	}

	return nil
}

// GetIPData implements the IPLocator interface.
func (l *IPLocatorIP2Location) GetIPData(ipStr string) (*domain.IPData, error) {
	if _, err := netip.ParseAddr(ipStr); err != nil {
		return nil, fmt.Errorf("invalid IP address: %w", err)
	}

	record, err := l.db.Get_all(ipStr)
	if err != nil {
		return nil, fmt.Errorf("lookup failed: %w", err)
	}

	// Private, reserved and otherwise unallocated addresses are reported as "-".
	countryCode := ip2locationField(record.Country_short)
	if len(countryCode) != 2 {
		return nil, errors.New("no geolocation data found for this IP")
	}

	data := &domain.IPData{
		IP:          ipStr,
		CountryCode: countryCode,
		Country:     ip2locationField(record.Country_long),
		Region:      ip2locationField(record.Region),
		City:        ip2locationField(record.City),
	}

	// Databases without coordinates (for example DB3) leave Latitude and Longitude empty,
	// as cache entries without coordinates do.
	if l.hasCoordinates {
		data.Latitude = strconv.FormatFloat(float64(record.Latitude), 'f', 6, 64)
		data.Longitude = strconv.FormatFloat(float64(record.Longitude), 'f', 6, 64)
	}

	// Without a city or coordinates there is nothing to resolve a location from,
	// so let the next locator try.
	if data.City == "" && data.Latitude == "" {
		return nil, errors.New("no geolocation data found for this IP")
	}

	return data, nil
}

// ip2locationField returns the field value, or an empty string when the database
// has no value for it ("-") or does not contain the field.
func ip2locationField(s string) string {
	switch s {
	case "", "-", ip2locationNotSupported, ip2locationNoIPv6, ip2locationInvalidIP, ip2locationInvalidFile:
		return ""
	}

	return s
}

// ip2locationHasCoordinates reports whether a database type (as returned by
// DB.PackageVersion) contains latitude and longitude: DB5, DB6 and DB8 and above.
func ip2locationHasCoordinates(dbType string) bool {
	n, err := strconv.Atoi(dbType)
	if err != nil {
		return false
	}

	return n == 5 || n == 6 || n >= 8
}
