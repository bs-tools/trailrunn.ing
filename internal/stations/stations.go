// Package stations gets the latest readings of weather stations in the
// mountains, and lists the webcams and station pages worth checking before
// a ski tour. Forecast models smooth the mountains into a grid kilometers
// wide, so a station's snow depth and wind on a ridge says more about the
// snow there than the model does.
package stations

import (
	"cmp"
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"slices"
	"strings"
	"sync"
	"time"

	"github.com/bs-tools/trailrunn.ing/internal/geo"
)

// Station is a weather station's latest readings. A reading it doesn't
// measure, or didn't send, is nil.
type Station struct {
	ID, Name string
	// Source is who publishes the station, like "Snower", and URL its page.
	Source, URL string
	Location    geo.Point
	ObserveTime time.Time
	// The snow depth, and how it changed in the last 24 hours and 7 days,
	// in centimeters.
	SnowDepthCM, SnowChange24HoursCM, SnowChange7DaysCM *float64
	AirTemperatureCelsius, SurfaceTemperatureCelsius    *float64
	WindSpeedKMH                                        *float64
	// Where the wind comes from, in degrees clockwise from north.
	WindDirectionDegrees *int
}

// SnowerURL is the base URL of Snower's public API.
const SnowerURL = "https://app.snower.fi"

// snowerPublicURL is Snower's public map of its stations, linked as each
// station's page, as stations have no pages of their own.
const snowerPublicURL = "https://app.snower.fi/public"

// userAgent identifies the application to the stations' publishers.
const userAgent = "trail-tools/0.1 (+https://github.com/bs-tools/trailrunn.ing)"

const (
	// maxResponseBytes bounds what is read of a response: Snower's list of
	// all its stations is about 30 kB.
	maxResponseBytes = 1 << 20
	// cacheTTL is how long the stations' readings are kept. Stations send
	// readings about every half hour.
	cacheTTL = 10 * time.Minute
	// staleAfter is how old readings can be and still be shown: a station
	// that stopped sending says nothing about today's snow.
	staleAfter = 48 * time.Hour
	// metersPerSecondToKMH converts Snower's wind speeds, in meters per
	// second as in Finland, where it comes from.
	metersPerSecondToKMH = 3.6
)

// Snower gets the readings of Snower's public stations, which measure the
// snow depth with a laser or ultrasound sensor, and some the weather.
type Snower struct {
	baseURL string
	client  *http.Client
	nowFn   func() time.Time

	mu       sync.Mutex
	stations []Station
	expires  time.Time
}

// NewSnower creates a client of Snower's API at baseURL, usually SnowerURL.
func NewSnower(baseURL string, client *http.Client) *Snower {
	return &Snower{baseURL: strings.TrimSuffix(baseURL, "/"), client: client, nowFn: time.Now}
}

type snowerDevices struct {
	Devices []struct {
		ID     string  `json:"permanent_id"`
		Name   string  `json:"name"`
		Lat    float64 `json:"lat"`
		Lon    float64 `json:"lon"`
		Values *struct {
			SnowDepthCM   *float64 `json:"snow_depth_cm"`
			Delta24Hours  *float64 `json:"delta_24h"`
			Delta7Days    *float64 `json:"delta_7d"`
			Temperature   *float64 `json:"temperature"`
			SurfaceTemp   *float64 `json:"surface_temp"`
			WindSpeed     *float64 `json:"wind_speed"`
			WindDirection *float64 `json:"wind_direction"`
			Time          string   `json:"ts"`
		} `json:"values"`
	} `json:"devices"`
}

// Stations returns the latest readings of all of Snower's public stations
// that sent readings in the last two days. It lists them all in one
// request, a few dozen worldwide, so they're cached together.
func (s *Snower) Stations(ctx context.Context) ([]Station, error) {
	s.mu.Lock()
	if s.stations != nil && s.nowFn().Before(s.expires) {
		defer s.mu.Unlock()
		return s.stations, nil
	}
	s.mu.Unlock()

	req, err := http.NewRequestWithContext(ctx, http.MethodGet, s.baseURL+"/api/v1/public/devices", nil)
	if err != nil {
		return nil, fmt.Errorf("failed to create request: %w", err)
	}
	req.Header.Set("User-Agent", userAgent)
	req.Header.Set("Accept", "application/json")
	resp, err := s.client.Do(req)
	if err != nil {
		return nil, fmt.Errorf("failed to get Snower stations: %w", err)
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		return nil, fmt.Errorf("failed to get Snower stations: status %d", resp.StatusCode)
	}
	var devices snowerDevices
	if err := json.NewDecoder(io.LimitReader(resp.Body, maxResponseBytes)).Decode(&devices); err != nil {
		return nil, fmt.Errorf("failed to decode Snower stations: %w", err)
	}
	now := s.nowFn()
	stations := []Station{}
	for _, d := range devices.Devices {
		v := d.Values
		if v == nil {
			continue
		}
		observed, err := time.Parse(time.RFC3339Nano, v.Time)
		if err != nil || now.Sub(observed) > staleAfter {
			continue
		}
		st := Station{
			ID:                        d.ID,
			Name:                      d.Name,
			Source:                    "Snower",
			URL:                       snowerPublicURL,
			Location:                  geo.Point{Lat: d.Lat, Lng: d.Lon},
			ObserveTime:               observed,
			SnowDepthCM:               v.SnowDepthCM,
			SnowChange24HoursCM:       v.Delta24Hours,
			SnowChange7DaysCM:         v.Delta7Days,
			AirTemperatureCelsius:     v.Temperature,
			SurfaceTemperatureCelsius: v.SurfaceTemp,
		}
		if v.WindSpeed != nil {
			kmh := *v.WindSpeed * metersPerSecondToKMH
			st.WindSpeedKMH = &kmh
		}
		if v.WindDirection != nil {
			degrees := int(*v.WindDirection)
			st.WindDirectionDegrees = &degrees
		}
		stations = append(stations, st)
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	s.stations, s.expires = stations, now.Add(cacheTTL)
	return stations, nil
}

// Webcam is a webcam, or the page of a weather station whose readings
// aren't available through an API.
type Webcam struct {
	Name, Description, URL, Source string
	Location                       geo.Point
	ElevationMeters                float64
	// Whether it's a station's page, rather than a webcam.
	Station bool
}

// Webcams are the webcams and station pages of the Sea to Sky corridor,
// from Squamish to Whistler, where most of the app's ski tours are: the
// ones Zenith Mountain Guides list for their trips. Their locations are
// approximate, to a kilometer or so, which does for sorting by distance.
var Webcams = []Webcam{
	{
		Name:            "Tantalus Range",
		Description:     "Looks north from the Serratus–Tantalus col at 2050 m, near the Haberl hut",
		URL:             "https://webcams.zenith.matzerpiez.com/webcams/tantalus-serratus-col-north",
		Source:          "Zenith Mountain Guides",
		Location:        geo.Point{Lat: 49.8222, Lng: -123.2722},
		ElevationMeters: 2050,
	},
	{
		Name:            "Exit Gully",
		Description:     "Looks north west from 1600 m on Sky Pilot, above the Sea to Sky Gondola",
		URL:             "https://webcams.zenith.matzerpiez.com/webcams/sky-pilot-exit-gully-north-west",
		Source:          "Zenith Mountain Guides",
		Location:        geo.Point{Lat: 49.6775, Lng: -123.1290},
		ElevationMeters: 1600,
	},
	{
		Name:            "Exit Gully weather station",
		Description:     "Temperature, wind and snow at 1600 m on Sky Pilot. Exposed to the wind, and often rimed",
		URL:             "https://www.licor.cloud/dashboards/public/1cbe7853-62cd-4bf0-b844-11c12d633446/true",
		Source:          "Zenith Mountain Guides",
		Location:        geo.Point{Lat: 49.6775, Lng: -123.1290},
		ElevationMeters: 1600,
		Station:         true,
	},
	{
		Name:        "Zenith snow and weather",
		Description: "Zenith Mountain Guides' snow observations and weather for the Sea to Sky",
		URL:         "https://snow.zenithguides.ca",
		Source:      "Zenith Mountain Guides",
		Location:    geo.Point{Lat: 49.7016, Lng: -123.1558},
		Station:     true,
	},
}

// Near returns the items within radiusMeters of a point, the nearest first,
// with their distances.
func Near[T any](items []T, location func(T) geo.Point, point geo.Point, radiusMeters float64) ([]T, []float64) {
	type near struct {
		item     T
		distance float64
	}
	var found []near
	for _, item := range items {
		if d := geo.Distance(point, location(item)); d <= radiusMeters {
			found = append(found, near{item, d})
		}
	}
	slices.SortStableFunc(found, func(a, b near) int { return cmp.Compare(a.distance, b.distance) })
	result, distances := make([]T, len(found)), make([]float64, len(found))
	for i, f := range found {
		result[i], distances[i] = f.item, f.distance
	}
	return result, distances
}
