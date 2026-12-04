package services_test

import (
	"context"
	"errors"
	"strings"
	"testing"
	"time"

	"github.com/bs-tools/trailrunn.ing/internal/avalanche"
	geov1 "github.com/bs-tools/trailrunn.ing/internal/gen/geo/v1"
	"github.com/bs-tools/trailrunn.ing/internal/geo"
	"github.com/bs-tools/trailrunn.ing/internal/stations"
)

// fakeStations has a station on Paul Ridge, above Squamish, and one in
// Finland.
type fakeStations struct{}

func (fakeStations) Stations(context.Context) ([]stations.Station, error) {
	depth, change := 69.0, 35.0
	return []stations.Station{
		{
			Name: "Paul Ridge", Source: "Snower", URL: "https://app.snower.fi/public", Location: geo.Point{Lat: 49.7687, Lng: -123.0306},
			ObserveTime: time.Now().Add(-time.Hour), SnowDepthCM: &depth, SnowChange24HoursCM: &change,
		},
		{Name: "Aittakuru", Source: "Snower", Location: geo.Point{Lat: 67.03, Lng: 27.22}, ObserveTime: time.Now()},
	}, nil
}

// fakeReports has a report near Squamish, one at Joffre Lakes, about 80 km
// away, whose details fail, and one in the Rockies.
type fakeReports struct{}

func (fakeReports) Reports(_ context.Context, from, to string) ([]avalanche.Report, error) {
	if from >= to {
		return nil, errors.New("bad range")
	}
	now := time.Now()
	return []avalanche.Report{
		{ID: "near", Title: "Paul Ridge laps", Time: now.Add(-24 * time.Hour), Location: geo.Point{Lat: 49.78, Lng: -123.02}, Kinds: []string{"quick"}, URL: "https://avalanche.ca/x/near"},
		{ID: "joffre", Title: "Aussie Couloir", Time: now.Add(-48 * time.Hour), Location: geo.Point{Lat: 50.337, Lng: -122.447}, URL: "https://avalanche.ca/x/joffre"},
		{ID: "rockies", Title: "Bow Summit", Time: now.Add(-72 * time.Hour), Location: geo.Point{Lat: 51.7, Lng: -116.5}},
	}, nil
}

func (fakeReports) ReportDetails(_ context.Context, id string) (avalanche.ReportDetails, error) {
	if id == "joffre" {
		return avalanche.ReportDetails{}, errors.New("unavailable")
	}
	return avalanche.ReportDetails{Comment: "Boot-top powder on north aspects.", SnowConditions: []string{"Deep powder"}}, nil
}

func TestWeatherStationsAndReports(t *testing.T) {
	t.Parallel()
	e := newEnv(t)
	ctx := context.Background()
	squamish := geov1.LatLng_builder{Lat: 49.75, Lng: -123.05}.Build()

	got, err := e.geo.ListWeatherStations(ctx, geov1.ListWeatherStationsRequest_builder{Location: squamish}.Build())
	if err != nil {
		t.Fatalf("ListWeatherStations: %v", err)
	}
	st := got.GetStations()
	if len(st) != 1 || st[0].GetName() != "Paul Ridge" || st[0].GetSnowDepthCm() != 69 || !st[0].HasSnowChange_24HoursCm() ||
		st[0].HasAirTemperatureCelsius() || st[0].GetDistanceMeters() < 1000 || st[0].GetDistanceMeters() > 5000 {
		t.Errorf("got stations %v, want Paul Ridge's readings", st)
	}
	if len(got.GetWebcams()) != len(stations.Webcams) {
		t.Errorf("got %d webcams, want all %d in the Sea to Sky", len(got.GetWebcams()), len(stations.Webcams))
	}

	reports, err := e.geo.ListMountainReports(ctx, geov1.ListMountainReportsRequest_builder{Location: squamish, RadiusMeters: 100000}.Build())
	if err != nil {
		t.Fatalf("ListMountainReports: %v", err)
	}
	r := reports.GetReports()
	if len(r) != 2 || r[0].GetId() != "near" || r[0].GetComment() != "Boot-top powder on north aspects." ||
		r[1].GetId() != "joffre" || r[1].GetComment() != "" || r[1].GetUrl() == "" {
		t.Errorf("got reports %v, want the two within 100 km, the one whose details failed without a comment", r)
	}
	// The default radius of 30 km leaves out Joffre Lakes.
	reports, err = e.geo.ListMountainReports(ctx, geov1.ListMountainReportsRequest_builder{Location: squamish}.Build())
	if err != nil || len(reports.GetReports()) != 1 {
		t.Errorf("got %v, %v, want only the near report", reports.GetReports(), err)
	}

	for name, req := range map[string]*geov1.ListMountainReportsRequest{
		"no location": geov1.ListMountainReportsRequest_builder{}.Build(),
		"too far":     geov1.ListMountainReportsRequest_builder{Location: squamish, RadiusMeters: 200000}.Build(),
		"too long":    geov1.ListMountainReportsRequest_builder{Location: squamish, Days: 60}.Build(),
	} {
		if _, err := e.geo.ListMountainReports(ctx, req); err == nil || !strings.Contains(err.Error(), "invalid_argument") {
			t.Errorf("%s: got %v, want invalid argument", name, err)
		}
	}
}
