package geo

import (
	"context"
	"fmt"
	"sync"
	"time"

	"connectrpc.com/connect/v2"
	"github.com/bs-tools/trailrunn.ing/internal/authn"
	"github.com/bs-tools/trailrunn.ing/internal/avalanche"
	geov1 "github.com/bs-tools/trailrunn.ing/internal/gen/geo/v1"
	"github.com/bs-tools/trailrunn.ing/internal/geo"
	"github.com/bs-tools/trailrunn.ing/internal/stations"
	"google.golang.org/protobuf/types/known/timestamppb"
)

// Stations gets the latest readings of weather stations, e.g. a
// stations.Snower.
type Stations interface {
	Stations(ctx context.Context) ([]stations.Station, error)
}

// MountainReports gets the trip reports of the Mountain Information
// Network, e.g. an avalanche.Client.
type MountainReports interface {
	Reports(ctx context.Context, from, to string) ([]avalanche.Report, error)
	ReportDetails(ctx context.Context, id string) (avalanche.ReportDetails, error)
}

// SetConditions sets where weather stations' readings and trip reports come
// from. Without them, there are none, only the webcams.
func (s *Service) SetConditions(st Stations, reports MountainReports) {
	s.stations, s.reports = st, reports
}

const (
	defaultConditionsRadiusMeters = 30000
	maxConditionsRadiusMeters     = 100000
	defaultReportDays             = 14
	// maxReports bounds the reports listed, and maxReportDetails those
	// whose comments are fetched, one request each, concurrently.
	maxReports       = 20
	maxReportDetails = 10
)

// conditionsRequest checks a request's location and radius.
func conditionsRequest(ctx context.Context, location *geov1.LatLng, radius float64) (geo.Point, float64, error) {
	if _, ok := authn.GetUserID(ctx); !ok {
		return geo.Point{}, 0, connect.NewError(connect.CodeUnauthenticated, "")
	}
	if location == nil {
		return geo.Point{}, 0, connect.NewError(connect.CodeInvalidArgument, "location is required")
	}
	lat, lng := location.GetLat(), location.GetLng()
	if lat < -90 || lat > 90 || lng < -180 || lng > 180 {
		return geo.Point{}, 0, connect.NewError(connect.CodeInvalidArgument, "location must have a latitude between -90 and 90 and a longitude between -180 and 180")
	}
	switch {
	case radius == 0:
		radius = defaultConditionsRadiusMeters
	case radius < 0 || radius > maxConditionsRadiusMeters:
		return geo.Point{}, 0, connect.NewError(connect.CodeInvalidArgument,
			fmt.Sprintf("radius_meters must be from 0 to %d, or 0 for %d", maxConditionsRadiusMeters, defaultConditionsRadiusMeters))
	}
	return geo.Point{Lat: lat, Lng: lng}, radius, nil
}

func (s *Service) ListWeatherStations(ctx context.Context, req *geov1.ListWeatherStationsRequest) (*geov1.ListWeatherStationsResponse, error) {
	point, radius, err := conditionsRequest(ctx, req.GetLocation(), req.GetRadiusMeters())
	if err != nil {
		return nil, err
	}
	resp := geov1.ListWeatherStationsResponse_builder{}
	webcams, distances := stations.Near(stations.Webcams, func(w stations.Webcam) geo.Point { return w.Location }, point, radius)
	for i, w := range webcams {
		resp.Webcams = append(resp.Webcams, geov1.Webcam_builder{
			Name:            w.Name,
			Description:     w.Description,
			Url:             w.URL,
			Source:          w.Source,
			Location:        latLng(w.Location.Lat, w.Location.Lng),
			ElevationMeters: w.ElevationMeters,
			DistanceMeters:  distances[i],
			Station:         w.Station,
		}.Build())
	}
	if s.stations == nil {
		return resp.Build(), nil
	}
	all, err := s.stations.Stations(ctx)
	if err != nil {
		// The webcams are still worth showing without the readings.
		s.report.Report(ctx, "Failed to get weather stations", err)
		return resp.Build(), nil
	}
	near, distances := stations.Near(all, func(st stations.Station) geo.Point { return st.Location }, point, radius)
	if len(near) == 0 {
		return resp.Build(), nil
	}
	points := make([]geo.Point, len(near))
	for i, st := range near {
		points[i] = st.Location
	}
	elevations, err := s.mapData.Elevations(ctx, points)
	if err != nil {
		s.report.Report(ctx, "Failed to look up the elevations of weather stations", err)
		elevations = make([]float64, len(near))
	}
	for i, st := range near {
		b := geov1.WeatherStation_builder{
			Name:                      st.Name,
			Source:                    st.Source,
			Url:                       st.URL,
			Location:                  latLng(st.Location.Lat, st.Location.Lng),
			ElevationMeters:           elevations[i],
			DistanceMeters:            distances[i],
			ObserveTime:               timestamppb.New(st.ObserveTime),
			SnowDepthCm:               st.SnowDepthCM,
			SnowChange_24HoursCm:      st.SnowChange24HoursCM,
			SnowChange_7DaysCm:        st.SnowChange7DaysCM,
			AirTemperatureCelsius:     st.AirTemperatureCelsius,
			SurfaceTemperatureCelsius: st.SurfaceTemperatureCelsius,
			WindSpeedKmh:              st.WindSpeedKMH,
		}
		if st.WindDirectionDegrees != nil {
			d := int32(*st.WindDirectionDegrees)
			b.WindDirectionDegrees = &d
		}
		resp.Stations = append(resp.Stations, b.Build())
	}
	return resp.Build(), nil
}

func (s *Service) ListMountainReports(ctx context.Context, req *geov1.ListMountainReportsRequest) (*geov1.ListMountainReportsResponse, error) {
	point, radius, err := conditionsRequest(ctx, req.GetLocation(), req.GetRadiusMeters())
	if err != nil {
		return nil, err
	}
	days := int(req.GetDays())
	switch {
	case days == 0:
		days = defaultReportDays
	case days < 0 || days > avalanche.MaxReportDays:
		return nil, connect.NewError(connect.CodeInvalidArgument,
			fmt.Sprintf("days must be from 0 to %d, or 0 for %d", avalanche.MaxReportDays, defaultReportDays))
	}
	if s.reports == nil {
		return geov1.ListMountainReportsResponse_builder{}.Build(), nil
	}
	// The API's dates are UTC days; a day more than asked covers the
	// reports of today wherever the user is.
	now := time.Now().UTC()
	to := now.AddDate(0, 0, 1).Format(time.DateOnly)
	from := now.AddDate(0, 0, -days).Format(time.DateOnly)
	all, err := s.reports.Reports(ctx, from, to)
	if err != nil {
		s.report.Report(ctx, "Failed to list trip reports", err)
		return nil, connect.NewError(connect.CodeUnavailable,
			"trip reports are unavailable, try again later or read them on avalanche.ca/map").WithCause(err)
	}
	var reports []avalanche.Report
	var distances []float64
	for _, r := range all {
		if d := geo.Distance(point, r.Location); d <= radius {
			reports = append(reports, r)
			distances = append(distances, d)
			if len(reports) == maxReports {
				break
			}
		}
	}
	// The comments of the most recent reports, fetched together. A report
	// whose details fail still lists its title and link.
	details := make([]avalanche.ReportDetails, len(reports))
	var wg sync.WaitGroup
	for i := range min(len(reports), maxReportDetails) {
		wg.Go(func() {
			d, err := s.reports.ReportDetails(ctx, reports[i].ID)
			if err != nil {
				s.report.Report(ctx, "Failed to get a trip report", err)
				return
			}
			details[i] = d
		})
	}
	wg.Wait()
	resp := geov1.ListMountainReportsResponse_builder{}
	for i, r := range reports {
		resp.Reports = append(resp.Reports, geov1.MountainReport_builder{
			Id:               r.ID,
			Title:            r.Title,
			Author:           r.Author,
			ObserveTime:      timestamppb.New(r.Time),
			Location:         latLng(r.Location.Lat, r.Location.Lng),
			DistanceMeters:   distances[i],
			Region:           r.Region,
			ObservationKinds: r.Kinds,
			Comment:          details[i].Comment,
			SnowConditions:   details[i].SnowConditions,
			Url:              r.URL,
			PhotoCount:       int32(r.PhotoCount),
			PhotoUrl:         details[i].PhotoURL,
		}.Build())
	}
	return resp.Build(), nil
}
