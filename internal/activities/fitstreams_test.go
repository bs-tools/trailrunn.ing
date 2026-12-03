package activities

import (
	"slices"
	"testing"
	"time"

	"github.com/bs-tools/trailrunn.ing/internal/fit"
	"github.com/bs-tools/trailrunn.ing/internal/geo"
	"github.com/jackc/pgx/v5/pgtype"
)

// Watches record before the GPS has a fix and the heart rate monitor has a
// reading; those records take the first values rather than zeros, which
// would start the track at latitude and longitude 0.
func TestStreamsFromFITBeforeFirstValues(t *testing.T) {
	start := time.Date(2026, 11, 30, 8, 0, 0, 0, time.UTC)
	a := &fit.Activity{Records: []fit.Record{
		{Time: start, HasDistance: true},
		{Time: start.Add(time.Second), HasDistance: true, DistanceMeters: 1, HasHeartRate: true, HeartRateBPM: 95},
		{
			Time: start.Add(2 * time.Second), HasDistance: true, DistanceMeters: 3, HasHeartRate: true, HeartRateBPM: 97,
			HasPosition: true, Lat: 49.7016, Lng: -123.1558, HasAltitude: true, AltitudeMeters: 12,
		},
		{
			Time: start.Add(3 * time.Second), HasDistance: true, DistanceMeters: 6, HasHeartRate: true, HeartRateBPM: 99,
			HasPosition: true, Lat: 49.70163, Lng: -123.15583, HasAltitude: true, AltitudeMeters: 13,
		},
	}}
	streams, bounds := StreamsFromFIT(a, true)
	for _, tc := range []struct {
		name      string
		got, want []float64
	}{
		{"lat", streams.GetLat(), []float64{49.7016, 49.7016, 49.7016, 49.70163}},
		{"lng", streams.GetLng(), []float64{-123.1558, -123.1558, -123.1558, -123.15583}},
		{"altitude", streams.GetAltitudeMeters(), []float64{12, 12, 12, 13}},
		{"heart rate", streams.GetHeartrateBpm(), []float64{95, 95, 97, 99}},
		// The distance is zero until it's first recorded.
		{"distance", streams.GetDistanceMeters(), []float64{0, 1, 3, 6}},
	} {
		if !slices.Equal(tc.got, tc.want) {
			t.Errorf("%s = %v, want %v", tc.name, tc.got, tc.want)
		}
	}
	if bounds == nil || bounds.MinLat != 49.7016 || bounds.MaxLng != -123.1558 {
		t.Errorf("bounds = %+v, want the track's", bounds)
	}
	if track := trackFromStreams(streams); track == "" || track[:2] == "??" {
		t.Errorf("track %q starts at (0, 0)", track)
	}
}

// Strava's summary polylines keep positions at (0, 0) recorded before the GPS
// had a fix; they're left out of the stored track and its bounds.
func TestUpsertActivityParamsNullIsland(t *testing.T) {
	track := []geo.Point{{Lat: 49.62516, Lng: -123.18629}, {Lat: 49.62617, Lng: -123.1873}}
	params := upsertActivityParams(pgtype.UUID{}, &ActivitySummary{
		SummaryPolyline: geo.EncodePolyline(append([]geo.Point{{}, {}}, track...)),
	})
	if want := geo.EncodePolyline(track); params.SummaryPolyline != want {
		t.Errorf("summary polyline = %q, want %q", params.SummaryPolyline, want)
	}
	if params.MinLat.Float64 != 49.62516 || params.MaxLng.Float64 != -123.18629 {
		t.Errorf("bounds = %v %v %v %v, want the track's", params.MinLat, params.MaxLat, params.MinLng, params.MaxLng)
	}
}
