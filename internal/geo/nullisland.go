package geo

import "math"

// nullIslandDegrees is how far from latitude and longitude 0, in degrees of
// latitude and longitude together, a track must reach for its points at
// exactly (0, 0) to be taken for missing positions. A track near (0, 0) may
// really pass through it, but one elsewhere can't jump there and back.
const nullIslandDegrees = 1

// IsNullIsland reports whether p is at exactly latitude and longitude 0,
// where devices and services put positions they don't have, like those
// recorded before the GPS had a fix.
func IsNullIsland(p Point) bool {
	return p.Lat == 0 && p.Lng == 0
}

// FarFromNullIsland reports whether a position is far enough from (0, 0)
// that a track through it can't really pass through (0, 0) too.
func FarFromNullIsland(lat, lng float64) bool {
	return math.Abs(lat)+math.Abs(lng) >= nullIslandDegrees
}

// WithoutNullIsland returns points without those at exactly (0, 0), unless
// the track is near there anyway. Drawn, such a point is a line across the
// world from the track to the Gulf of Guinea. It returns points itself when
// there are none to remove.
func WithoutNullIsland(points []Point) []Point {
	far, missing := false, false
	for _, p := range points {
		missing = missing || IsNullIsland(p)
		far = far || FarFromNullIsland(p.Lat, p.Lng)
	}
	if !missing || !far {
		return points
	}
	kept := make([]Point, 0, len(points))
	for _, p := range points {
		if !IsNullIsland(p) {
			kept = append(kept, p)
		}
	}
	return kept
}
