package geo

import (
	"slices"
	"testing"
)

func TestWithoutNullIsland(t *testing.T) {
	squamish := []Point{{Lat: 49.7016, Lng: -123.1558}, {Lat: 49.7017, Lng: -123.1559}}
	for _, tc := range []struct {
		name         string
		points, want []Point
	}{
		{"before a fix", append([]Point{{}, {}}, squamish...), squamish},
		{"lost mid-track", []Point{squamish[0], {}, squamish[1]}, squamish},
		{"none missing", squamish, squamish},
		// A track near (0, 0) may pass through it.
		{"near (0, 0)", []Point{{}, {Lat: 0.001}}, []Point{{}, {Lat: 0.001}}},
		{"only (0, 0)", []Point{{}}, []Point{{}}},
		{"empty", nil, nil},
	} {
		if got := WithoutNullIsland(tc.points); !slices.Equal(got, tc.want) {
			t.Errorf("%s: got %v, want %v", tc.name, got, tc.want)
		}
	}
}
