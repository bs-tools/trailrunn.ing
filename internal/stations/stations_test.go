package stations

import (
	"context"
	"net/http"
	"net/http/httptest"
	"testing"
	"time"

	"github.com/bs-tools/trailrunn.ing/internal/geo"
)

const devicesJSON = `{"area":null,"devices":[
 {"permanent_id":"SNW-1","name":"Paul Ridge","lat":49.76868,"lon":-123.03055,
  "values":{"snow_depth_cm":69.4,"delta_24h":35.1,"delta_7d":18.8,"temperature":null,"surface_temp":-5.4,
   "wind_speed":5.0,"wind_direction":225,"ts":"2026-12-04T06:00:34.832999+00:00"}},
 {"permanent_id":"SNW-2","name":"Stopped","lat":67.0,"lon":27.2,
  "values":{"snow_depth_cm":19.4,"ts":"2026-11-01T06:00:00+00:00"}},
 {"permanent_id":"SNW-3","name":"No values","lat":67.0,"lon":27.2}
]}`

func TestSnowerStations(t *testing.T) {
	t.Parallel()
	requests := 0
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		requests++
		if r.URL.Path != "/api/v1/public/devices" {
			http.NotFound(w, r)
			return
		}
		_, _ = w.Write([]byte(devicesJSON))
	}))
	t.Cleanup(srv.Close)
	s := NewSnower(srv.URL, srv.Client())
	s.nowFn = func() time.Time { return time.Date(2026, 12, 4, 7, 0, 0, 0, time.UTC) }

	got, err := s.Stations(context.Background())
	if err != nil {
		t.Fatalf("Stations: %v", err)
	}
	// The stopped station and the one without readings are left out.
	if len(got) != 1 {
		t.Fatalf("got %d stations, want 1: %+v", len(got), got)
	}
	st := got[0]
	if st.Name != "Paul Ridge" || st.Source != "Snower" || *st.SnowDepthCM != 69.4 || *st.SnowChange24HoursCM != 35.1 ||
		*st.SurfaceTemperatureCelsius != -5.4 || st.AirTemperatureCelsius != nil {
		t.Errorf("got %+v", st)
	}
	// Wind is in meters per second.
	if *st.WindSpeedKMH != 18 || *st.WindDirectionDegrees != 225 {
		t.Errorf("got wind %v km/h from %v, want 18 from 225", *st.WindSpeedKMH, *st.WindDirectionDegrees)
	}
	if _, err := s.Stations(context.Background()); err != nil || requests != 1 {
		t.Errorf("second call: %v after %d requests, want it cached", err, requests)
	}
}

func TestNear(t *testing.T) {
	t.Parallel()
	squamish := geo.Point{Lat: 49.7016, Lng: -123.1558}
	webcams, distances := Near(Webcams, func(w Webcam) geo.Point { return w.Location }, squamish, 30000)
	if len(webcams) != len(Webcams) {
		t.Fatalf("got %d webcams near Squamish, want all %d", len(webcams), len(Webcams))
	}
	for i := 1; i < len(distances); i++ {
		if distances[i] < distances[i-1] {
			t.Errorf("distances %v aren't in order", distances)
		}
	}
	if webcams, _ := Near(Webcams, func(w Webcam) geo.Point { return w.Location }, geo.Point{Lat: 51.3, Lng: -117.5}, 30000); len(webcams) != 0 {
		t.Errorf("got %d webcams at Rogers Pass, want none", len(webcams))
	}
}
