package modules

import "testing"

func roster(names ...string) []Driver {
	out := make([]Driver, 0, len(names))
	for i, n := range names {
		out = append(out, Driver{Number: i + 1, Name: DriverDisplayName(i+1, n), Named: n != ""})
	}
	return out
}

func TestRotationIndexNoAnchors(t *testing.T) {
	for _, tc := range []struct{ j, n, want int }{
		{0, 5, 0}, {4, 5, 4}, {5, 5, 0}, {7, 5, 2}, {3, 0, -1}, {-1, 5, -1},
	} {
		if got := RotationIndex(tc.j, tc.n, nil); got != tc.want {
			t.Errorf("RotationIndex(%d, %d, nil) = %d, want %d", tc.j, tc.n, got, tc.want)
		}
	}
}

// TestDriverAtAcrossADeactivation walks the case the anchors exist
// for: five drivers, seven matches played (#1 #2 #3 #4 #5 #1 #2), #3
// due, and #2 (Bo) deactivated from match index 7.  Wristband numbers
// never change; Bo is simply skipped from then on.
func TestDriverAtAcrossADeactivation(t *testing.T) {
	before := roster("Ann", "Bo", "Cy", "Di", "Ed")
	after := []Driver{before[0], before[2], before[3], before[4]}
	anchors := []RotationAnchor{
		{FromIndex: 0, Start: 0, Drivers: before},
		{FromIndex: 7, Start: 1, Drivers: after},
	}
	for _, tc := range []struct {
		j      int
		number int
		name   string
	}{
		{0, 1, "Ann"},
		{1, 2, "Bo"}, // a played match keeps the driver who drove it
		{6, 2, "Bo"},
		{7, 3, "Cy"}, // the driver who was due drives
		{8, 4, "Di"},
		{9, 5, "Ed"},
		{10, 1, "Ann"},
		{11, 3, "Cy"}, // Bo's turn is skipped
	} {
		d := DriverAt(tc.j, after, anchors)
		if d == nil || d.Number != tc.number || d.Name != tc.name {
			t.Errorf("DriverAt(%d) = %+v, want #%d %s", tc.j, d, tc.number, tc.name)
		}
	}
}

// TestDriverAtLiveEpoch verifies the latest epoch reads the live roster
// (a rename shows on matches to come) while older epochs keep their
// snapshot.
func TestDriverAtLiveEpoch(t *testing.T) {
	anchors := []RotationAnchor{
		{FromIndex: 0, Start: 0, Drivers: roster("", "")},
		{FromIndex: 2, Start: 0, Drivers: roster("", "", "")},
	}
	live := roster("", "Renamed", "")
	if d := DriverAt(3, live, anchors); d == nil || d.Name != "Renamed" {
		t.Errorf("latest epoch driver = %+v, want the live name", d)
	}
	if d := DriverAt(1, live, anchors); d == nil || d.Name != "Driver #2" {
		t.Errorf("older epoch driver = %+v, want the snapshot's Driver #2", d)
	}
	if d := DriverAt(0, nil, nil); d != nil {
		t.Errorf("no roster yielded %+v, want nil", d)
	}
}
