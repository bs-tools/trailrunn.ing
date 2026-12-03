package strava

import (
	"slices"
	"testing"

	"github.com/bs-tools/trailrunn.ing/internal/strava"
)

// Strava keeps the positions at (0, 0) that watches record before the GPS has
// a fix; they take the first fix, so the track and its bounds start there.
func TestStreamsFromStravaBeforeFix(t *testing.T) {
	streams, bounds := streamsFromStrava(&strava.Streams{
		Time:   []int32{0, 1, 2, 3},
		LatLng: [][2]float64{{0, 0}, {0, 0}, {49.62516, -123.18629}, {49.62517, -123.1863}},
	}, true)
	if want := []float64{49.62516, 49.62516, 49.62516, 49.62517}; !slices.Equal(streams.GetLat(), want) {
		t.Errorf("lat = %v, want %v", streams.GetLat(), want)
	}
	if want := []float64{-123.18629, -123.18629, -123.18629, -123.1863}; !slices.Equal(streams.GetLng(), want) {
		t.Errorf("lng = %v, want %v", streams.GetLng(), want)
	}
	if bounds == nil || bounds.MinLat != 49.62516 || bounds.MaxLng != -123.18629 {
		t.Errorf("bounds = %+v, want the track's", bounds)
	}
}
