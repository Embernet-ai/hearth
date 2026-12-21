// Package companyzone is the one place Hearth decides what clock a person reads. The company is in Cleveland, so every time on
// every page, in every report and in every digest is Eastern, America/New_York, with daylight saving read from the zone and never
// a fixed offset. What is stored stays UTC: this only sets the zone times are shown and counted in.
package companyzone

import (
	"fmt"
	"os"
	"strings"
	"time"
	_ "time/tzdata"
)

// Default is the company's zone.
const Default = "America/New_York"

// Env names the variable that can set a different zone for another company's install. Empty means Default.
const Env = "HEARTH_TIMEZONE"

// Load is the zone named by the environment, Default when it names none.
func Load(getenv func(string) string) (*time.Location, error) {
	name := strings.TrimSpace(getenv(Env))
	if name == "" {
		name = Default
	}
	loc, err := time.LoadLocation(name)
	if err != nil {
		return nil, fmt.Errorf("%s=%q is not a time zone, use a name like %s: %w", Env, name, Default, err)
	}
	return loc, nil
}

// Apply makes the company zone the process's local zone, which is what the calendar, the day grids, the digests and every page
// format and count days in. Pods run on UTC, so without this every page reads Zulu.
func Apply() (*time.Location, error) {
	loc, err := Load(os.Getenv)
	if err != nil {
		return nil, err
	}
	time.Local = loc
	return loc, nil
}
