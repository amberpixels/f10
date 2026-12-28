package day

import (
	"os"
	"strings"
	"time"
)

// LocalZone is the IANA name of the machine's zone, which time.Local never
// gives. It is TZ when that names a zone, else what /etc/localtime links
// to, else UTC.
func LocalZone() string {
	if tz := strings.TrimPrefix(os.Getenv("TZ"), ":"); tz != "" {
		if _, err := time.LoadLocation(tz); err == nil && tz != "Local" {
			return tz
		}
	}

	if link, err := os.Readlink("/etc/localtime"); err == nil {
		if _, name, ok := strings.Cut(link, "zoneinfo/"); ok {
			if _, err := time.LoadLocation(name); err == nil {
				return name
			}
		}
	}

	return "UTC"
}

// Location is the zone a Day's date is read in: its own when it names one
// this machine knows, else the machine's.
func Location(zone string) *time.Location {
	if zone != "" {
		if loc, err := time.LoadLocation(zone); err == nil {
			return loc
		}
	}

	return time.Local
}
