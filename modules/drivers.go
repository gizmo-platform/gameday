package modules

import (
	"context"
	"fmt"
	"sync"
)

// Driver is one entry of a team's driver roster as other modules see
// it: the driver's roster number (1..N, which is also the rotation
// order) and the name to display.  Name always carries a value: when
// no name was supplied it is DriverDisplayName's "Driver #N" fallback,
// and Named reports whether the operator supplied one, so a printout
// can show "#3" alone rather than "#3 Driver #3".
type Driver struct {
	Number int
	Name   string
	Named  bool
}

// DriverDisplayName is the one spelling of a driver's display name:
// the supplied name, or "Driver #N" when none was given.  Callers pass
// an already-trimmed name.
func DriverDisplayName(number int, name string) string {
	if name != "" {
		return name
	}
	return fmt.Sprintf("Driver #%d", number)
}

// DriverRoster is the optional capability a module provides when it
// keeps per-team driver rosters (BEST does).  Teams with no roster are
// absent from the map.  Each team's drivers come in rotation order,
// which is roster-number order.
type DriverRoster interface {
	TeamDrivers(ctx context.Context) (map[uint][]Driver, error)
}

var (
	driverRosterMu sync.RWMutex
	driverRoster   DriverRoster
)

// RegisterDriverRoster installs the process-wide driver roster
// provider; nil clears it.  A provider module registers from its New()
// rather than init(), like a tie-breaker, so the roster only resolves
// while that module is loaded.  The provider is read through this
// registry rather than ModuleDeps because the consumer (game) is
// constructed before the provider (BEST, which depends on game), so
// game's deps can never contain it.  The most recent registration
// wins, so a process that constructs the provider more than once (as
// tests do, one database each) reads the newest one.
func RegisterDriverRoster(r DriverRoster) {
	driverRosterMu.Lock()
	defer driverRosterMu.Unlock()
	driverRoster = r
}

// GetDriverRoster returns the registered driver roster provider, if
// any.
func GetDriverRoster() (DriverRoster, bool) {
	driverRosterMu.RLock()
	defer driverRosterMu.RUnlock()
	return driverRoster, driverRoster != nil
}
