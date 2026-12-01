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

	// RotationAnchors returns each team's rotation anchors, sorted
	// by FromIndex.  Teams whose roster size never changed have none
	// and rotate plainly over their current roster.
	RotationAnchors(ctx context.Context) (map[uint][]RotationAnchor, error)
}

// RotationAnchor pins a team's driver rotation from one point onward.
// A team's competitive matches are numbered 0, 1, 2, ... across every
// non-Exhibition phase in phase order (the rotation index); from index
// FromIndex until the next anchor, match j is driven by
// Drivers[(Start + j - FromIndex) mod len(Drivers)].
//
// Anchors are what make a mid-phase roster change safe: without them
// the rotation is j mod N over the current roster, so changing N would
// recompute every match, past ones included, and skip the driver who
// was due.  Each size change records an anchor at the match it takes
// effect from, starting on whoever was due there, and carries the
// roster as it stood from then on, so earlier matches keep showing the
// driver who actually drove under the number they had at the time.
type RotationAnchor struct {
	FromIndex int
	Start     int
	Drivers   []Driver
}

// RotationIndex is the 0-based index of the driver up for rotation
// index j, within the roster in force at j.  liveN is the size of the
// team's current roster, which is what applies when there are no
// anchors.  It returns -1 when there is no driver to name.
func RotationIndex(j, liveN int, anchors []RotationAnchor) int {
	if j < 0 {
		return -1
	}
	a := anchorAt(j, anchors)
	if a == nil {
		if liveN <= 0 {
			return -1
		}
		return j % liveN
	}
	n := len(a.Drivers)
	if n == 0 {
		return -1
	}
	return ((a.Start+j-a.FromIndex)%n + n) % n
}

// DriverAt is the driver up for rotation index j.  The epoch of the
// latest anchor reads the live roster, so renaming a driver shows on
// every match still to come; older epochs read the anchor's own
// snapshot, which is what was printed for them at the time.
func DriverAt(j int, live []Driver, anchors []RotationAnchor) *Driver {
	i := RotationIndex(j, len(live), anchors)
	if i < 0 {
		return nil
	}
	roster := live
	if a := anchorAt(j, anchors); a != nil && a != &anchors[len(anchors)-1] {
		roster = a.Drivers
	}
	if len(roster) == 0 {
		return nil
	}
	d := roster[i%len(roster)]
	return &d
}

// anchorAt is the latest anchor at or before j, or nil.
func anchorAt(j int, anchors []RotationAnchor) *RotationAnchor {
	var found *RotationAnchor
	for i := range anchors {
		if anchors[i].FromIndex <= j {
			found = &anchors[i]
		}
	}
	return found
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
