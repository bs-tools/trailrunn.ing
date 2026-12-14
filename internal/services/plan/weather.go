package plan

import (
	"context"
	"errors"
	"fmt"
	"math"
	"slices"
	"sync"
	"time"

	"connectrpc.com/connect/v2"
	"github.com/bs-tools/trailrunn.ing/internal/authn"
	"github.com/bs-tools/trailrunn.ing/internal/avalanche"
	geov1 "github.com/bs-tools/trailrunn.ing/internal/gen/geo/v1"
	plansv1 "github.com/bs-tools/trailrunn.ing/internal/gen/plans/v1"
	"github.com/bs-tools/trailrunn.ing/internal/geo"
	"github.com/bs-tools/trailrunn.ing/internal/mapdata"
	"github.com/bs-tools/trailrunn.ing/internal/plans"
	"github.com/bs-tools/trailrunn.ing/internal/routes"
	"github.com/bs-tools/trailrunn.ing/internal/services/route"
	"github.com/bs-tools/trailrunn.ing/internal/store"
	"github.com/jackc/pgx/v5/pgtype"
	"google.golang.org/protobuf/types/known/timestamppb"
)

// WeatherSource forecasts the weather.
type WeatherSource interface {
	HourlyForecast(ctx context.Context, point geo.Point, start, end time.Time) ([]mapdata.Weather, error)
}

// RouteSource gets the user's routes, for where workouts start.
type RouteSource interface {
	GetRoute(ctx context.Context, userID, routeID pgtype.UUID) (*routes.Route, error)
}

// ActivitySource finds where the user's activities start, for workouts
// without a route, and links workouts to their activities.
type ActivitySource interface {
	LatestStartPoint(ctx context.Context, userID pgtype.UUID) (geo.Point, bool, error)
	LinkWorkouts(ctx context.Context, userID pgtype.UUID) error
}

const (
	// The daytime hours a workout's weather is summarized for, in local
	// time: from the start of the first to the end of the last.
	daytimeFirstHour = 6
	daytimeLastHour  = 20
	// How many days ahead workouts have a forecast.
	maxWeatherDaysAhead = mapdata.MaxForecastDays - 1
)

// weatherWindow returns the first and last date with a forecast. It starts
// a day before today in UTC, as that can still be today for the user.
func weatherWindow() (time.Time, time.Time) {
	today := time.Now().UTC().Truncate(24 * time.Hour)
	return today.AddDate(0, 0, -1), today.AddDate(0, 0, maxWeatherDaysAhead)
}

func (s *Service) ListWorkoutWeather(ctx context.Context, req *plansv1.ListWorkoutWeatherRequest) (*plansv1.ListWorkoutWeatherResponse, error) {
	userID, ok := authn.GetUserID(ctx)
	if !ok {
		return nil, connect.NewError(connect.CodeUnauthenticated, "")
	}
	start, err := store.ParseDate(req.GetStartDate())
	if err != nil {
		return nil, invalidArgument("invalid start_date: %v", err)
	}
	end, err := store.ParseDate(req.GetEndDate())
	if err != nil {
		return nil, invalidArgument("invalid end_date: %v", err)
	}
	if end.Before(start) {
		return nil, invalidArgument("end_date must not be before start_date")
	}
	first, last := weatherWindow()
	start, end = latest(start, first), earliest(end, last)
	if end.Before(start) {
		return plansv1.ListWorkoutWeatherResponse_builder{}.Build(), nil
	}
	workouts, err := s.plans.ListUserWorkouts(ctx, userID, start, end)
	if err != nil {
		return nil, s.toConnectError(ctx, err, "failed to list workouts")
	}
	weather, err := s.workoutWeather(ctx, userID, workouts, false)
	if err != nil {
		return nil, err
	}
	return plansv1.ListWorkoutWeatherResponse_builder{Weather: weather}.Build(), nil
}

func (s *Service) GetWorkoutWeather(ctx context.Context, req *plansv1.GetWorkoutWeatherRequest) (*plansv1.GetWorkoutWeatherResponse, error) {
	userID, ok := authn.GetUserID(ctx)
	if !ok {
		return nil, connect.NewError(connect.CodeUnauthenticated, "")
	}
	workoutID, err := store.StringToUUID(req.GetWorkoutId())
	if err != nil {
		return nil, invalidArgument("invalid workout ID: %v", err)
	}
	workout, err := s.plans.GetWorkout(ctx, userID, workoutID)
	if err != nil {
		return nil, s.toConnectError(ctx, err, "failed to get workout")
	}
	if first, last := weatherWindow(); workout.Date.Before(first) || workout.Date.After(last) {
		return plansv1.GetWorkoutWeatherResponse_builder{}.Build(), nil
	}
	weather, err := s.workoutWeather(ctx, userID, []*plans.Workout{workout}, true)
	if err != nil {
		return nil, err
	}
	resp := plansv1.GetWorkoutWeatherResponse_builder{}
	if len(weather) > 0 {
		resp.Weather = weather[0]
	}
	return resp.Build(), nil
}

// indoors reports whether a workout doesn't need a forecast: rest days,
// strength training, recovery work and indoor rides.
func indoors(w *plans.Workout) bool {
	return w.Type == plans.WorkoutTypeRest || w.Type == plans.WorkoutTypeStrength || w.Type == plans.WorkoutTypeRecovery || w.IsIndoorRide()
}

// weatherLocation is where a workout's forecast is for.
type weatherLocation struct {
	point  geo.Point
	source plansv1.WeatherLocationSource
}

// workoutWeather forecasts the weather of the days of workouts, except
// those indoors or without a location. hourly includes the forecast for
// each hour of the daytime.
func (s *Service) workoutWeather(ctx context.Context, userID pgtype.UUID, workouts []*plans.Workout, hourly bool) ([]*plansv1.WorkoutWeather, error) {
	// Workouts at the same location share a forecast.
	type group struct {
		location   weatherLocation
		first      time.Time
		last       time.Time
		byLocalDay map[string][]mapdata.Weather
	}
	var groups []*group
	groupOf := make(map[*plans.Workout]*group, len(workouts))
	var fallback *weatherLocation
	// The paths of the workouts' routes, for where they start and how much
	// of them is in forest, by route ID. Workouts often share a route.
	paths := make(map[pgtype.UUID][]geo.Point)
	// Whether the routes are mostly paved, for road or trail shoes.
	paved := make(map[pgtype.UUID]bool)
	for _, w := range workouts {
		if indoors(w) {
			continue
		}
		path, err := s.routePath(ctx, userID, w.RouteID, paths, paved)
		if err != nil {
			return nil, err
		}
		location, ok, err := s.workoutLocation(ctx, userID, w, path, &fallback)
		if err != nil {
			return nil, err
		}
		if !ok {
			continue
		}
		var g *group
		for _, other := range groups {
			if other.location.point.Lat == location.point.Lat && other.location.point.Lng == location.point.Lng {
				g = other
				break
			}
		}
		if g == nil {
			g = &group{location: location, first: w.Date, last: w.Date}
			groups = append(groups, g)
		}
		g.first, g.last = earliest(g.first, w.Date), latest(g.last, w.Date)
		groupOf[w] = g
	}
	for _, g := range groups {
		hours, err := s.weather.HourlyForecast(ctx, g.location.point, g.first, g.last)
		if err != nil {
			s.report.Report(ctx, "Failed to get weather forecast", err)
			return nil, connect.NewError(connect.CodeUnavailable, "the weather forecast is unavailable, try again later")
		}
		g.byLocalDay = byLocalDay(hours)
	}
	var result []*plansv1.WorkoutWeather_builder
	var windyWorkouts []windy
	var tours []skiTour
	for _, w := range workouts {
		g := groupOf[w]
		if g == nil {
			continue
		}
		date := store.FormatDate(w.Date)
		all := g.byLocalDay[date]
		daytime := slices.DeleteFunc(slices.Clone(all), func(h mapdata.Weather) bool { return !isDaytime(h) })
		if len(daytime) == 0 {
			continue
		}
		b := plansv1.WorkoutWeather_builder{
			WorkoutId:      store.UUIDToString(w.ID),
			Date:           date,
			Location:       geov1.LatLng_builder{Lat: g.location.point.Lat, Lng: g.location.point.Lng}.Build(),
			LocationSource: g.location.source,
			Day:            summarizeDay(daytime),
		}
		during, start, end := duringWorkout(w, all)
		// The amounts of the run's fueling plan, for what carries them.
		var fueling *plans.FuelAmounts
		// Gusts are checked during the workout if its time is known, and
		// otherwise during the daytime it could be done in.
		if gusts := b.Day.GetMaxWindGustsKmh(); len(during) == 0 && gusts >= highWindGustsKmh {
			windyWorkouts = append(windyWorkouts, windy{index: len(result), location: g.location, gusts: gusts, path: paths[w.RouteID]})
		}
		if len(during) > 0 {
			b.Workout = summarizeDay(during)
			if gusts := b.Workout.GetMaxWindGustsKmh(); gusts >= highWindGustsKmh {
				windyWorkouts = append(windyWorkouts, windy{index: len(result), location: g.location, during: true, gusts: gusts, path: paths[w.RouteID]})
			}
			b.WorkoutStartTime = timestamppb.New(start)
			b.WorkoutEndTime = timestamppb.New(end)
			// Fueling is adjusted for the hottest it feels during the run.
			if w.RunFueling != nil {
				hottest := during[0].ApparentTemperature
				for _, h := range during[1:] {
					hottest = math.Max(hottest, h.ApparentTemperature)
				}
				if amounts, ok := w.FuelAmounts(&hottest); ok {
					b.Fueling = fuelAmountsToProto(amounts)
					fueling = &amounts
				}
			}
		}
		if hourly {
			// What to wear and carry, for the workout's hours if they're
			// known. Without a start time, its fueling has no forecast.
			gearHours, timeKnown := during, len(during) > 0
			if !timeKnown {
				gearHours = daytime
				if amounts, ok := w.FuelAmounts(nil); ok {
					fueling = &amounts
				}
			}
			if advice, ok := gearAdvice(w, gearHours, timeKnown, paved[w.RouteID], fueling); ok {
				b.Gear = gearAdviceToProto(advice)
			}
			// The daytime, and the hours of the workout outside it, like
			// an early start.
			for _, h := range all {
				if isDaytime(h) || slices.ContainsFunc(during, func(d mapdata.Weather) bool { return d.Time.Equal(h.Time) }) {
					b.Hours = append(b.Hours, hourToProto(h))
				}
			}
		}
		if w.CrossTrainingSport == plans.CrossTrainingSportSkiTouring {
			tour := skiTour{index: len(result), workout: w, point: g.location.point, date: date, hours: during, hourly: hourly}
			if len(during) == 0 {
				tour.hours = daytime
			}
			if path := paths[w.RouteID]; len(path) > 0 {
				tour.highPoint, tour.climbs = highPoint(path)
				tour.startMeters = path[0].Ele
			}
			tours = append(tours, tour)
		}
		result = append(result, &b)
	}
	warnings := s.windWarnings(ctx, windyWorkouts)
	if err := s.addSkiTourForecasts(ctx, userID, tours, result); err != nil {
		return nil, err
	}
	built := make([]*plansv1.WorkoutWeather, len(result))
	for i, b := range result {
		if warning := warnings[i]; warning != nil {
			b.Warnings = append(b.Warnings, warning)
		}
		built[i] = b.Build()
	}
	return built, nil
}

// SetAvalanches sets where the avalanche forecasts of ski tours come from.
// Without it, they have none.
func (s *Service) SetAvalanches(avalanches route.Avalanches) {
	s.avalanches = avalanches
}

// skiTour is a ski tour that gets an avalanche forecast, and the forecast
// at its high point.
type skiTour struct {
	// The index of the workout's forecast.
	index int
	// The workout.
	workout *plans.Workout
	// Where the avalanche forecast is for: the workout's weather location.
	// Forecast areas are tens of kilometers wide, so the start of a tour
	// is in the same one as the rest of it.
	point geo.Point
	// The workout's date, YYYY-MM-DD.
	date string
	// The hours of the workout, or of the daytime for a workout without a
	// start time, which are checked against the user's touring limits.
	hours []mapdata.Weather
	// Whether the forecast includes each hour, as for GetWorkoutWeather.
	hourly bool
	// The highest point of the tour's route, with its elevation, and
	// whether it's at least minHighPointClimbMeters above the start, so it
	// gets a forecast of its own. False for tours without a route.
	highPoint geo.Point
	climbs    bool
	// The elevation of the route's start in meters, with highPoint.
	startMeters float64
}

// minHighPointClimbMeters is how far a ski tour's route must climb above
// its start for its high point to get a forecast of its own. Less than
// that, the weather up there is the trailhead's, and the forecast would
// only cost a request.
const minHighPointClimbMeters = 100

// highPoint returns the highest point of a route's path, and whether it's
// at least minHighPointClimbMeters above the path's start. Points without
// an elevation are skipped.
func highPoint(path []geo.Point) (geo.Point, bool) {
	if len(path) == 0 || math.IsNaN(path[0].Ele) {
		return geo.Point{}, false
	}
	high := path[0]
	for _, p := range path[1:] {
		if !math.IsNaN(p.Ele) && p.Ele > high.Ele {
			high = p
		}
	}
	return high, high.Ele-path[0].Ele >= minHighPointClimbMeters
}

// thinSnowCM is the modeled snow depth below which the start of a ski tour
// is taken to be too thin to skin on: rocks, logs and brush stick through
// less than about 30 cm, and skins and bases get torn up.
const thinSnowCM = 30

// addSkiTourForecasts adds the avalanche forecasts of ski tours to their
// weather, with a warning if the danger is High or above on their day, the
// forecast at the high points of their routes, a warning if the snow at
// their start is thin, and a verdict from checking them against the user's
// touring limits, if they have any. Forecasts are fetched at once, as each
// can be a request to Avalanche Canada or Open-Meteo. Without one, as
// outside the avalanche forecast areas or when it's unavailable, the
// weather goes without.
func (s *Service) addSkiTourForecasts(ctx context.Context, userID pgtype.UUID, tours []skiTour, result []*plansv1.WorkoutWeather_builder) error {
	if len(tours) == 0 {
		return nil
	}
	forecasts := make([]*avalanche.Forecast, len(tours))
	highHours := make([][]mapdata.Weather, len(tours))
	var limits *plans.TouringLimits
	var limitsErr error
	var wg sync.WaitGroup
	wg.Go(func() {
		limits, limitsErr = s.plans.GetTouringLimits(ctx, userID)
	})
	for i, tour := range tours {
		if s.avalanches != nil {
			wg.Go(func() {
				f, err := s.avalanches.Forecast(ctx, tour.point)
				if err != nil {
					s.report.Report(ctx, "Failed to get an avalanche forecast, forecasting a ski tour without it", err)
					return
				}
				forecasts[i] = f
			})
		}
		if tour.climbs {
			wg.Go(func() {
				day := tour.workout.Date
				hours, err := s.weather.HourlyForecast(ctx, tour.highPoint, day, day)
				if err != nil {
					s.report.Report(ctx, "Failed to get the weather at a ski tour's high point, forecasting it without", err)
					return
				}
				highHours[i] = hours
			})
		}
	}
	wg.Wait()
	if limitsErr != nil {
		return s.toConnectError(ctx, limitsErr, "failed to get touring limits")
	}
	for i, tour := range tours {
		b := result[tour.index]
		conditions := touringConditions(tour.hours)
		if f := forecasts[i]; f != nil {
			b.AvalancheForecast = route.AvalancheForecastToProto(f)
			if day, ok := f.Day(tour.date); ok {
				conditions.Avalanche = &day
				if message := f.Warning(day); message != "" {
					b.Warnings = append(b.Warnings, plansv1.WeatherWarning_builder{
						Kind:               plansv1.WeatherWarningKind_WEATHER_WARNING_KIND_AVALANCHE_DANGER,
						Message:            message,
						MaxAvalancheDanger: route.AvalancheDangerToProto(day.Max()),
					}.Build())
				}
			}
		}
		// The tour's hours at the high point, if it has a forecast there.
		var high []mapdata.Weather
		if hours := highHours[i]; hours != nil {
			var weather *plansv1.HighPointWeather
			weather, high = highPointWeather(tour, hours)
			b.HighPoint = weather
			// The tour is checked against the worst of the start and the
			// high point: the wind is usually strongest up high, and more
			// snow usually falls there.
			up := touringConditions(high)
			conditions.MaxWindGustsKMH = max(conditions.MaxWindGustsKMH, up.MaxWindGustsKMH)
			conditions.MaxFreezingLevelMeters = max(conditions.MaxFreezingLevelMeters, up.MaxFreezingLevelMeters)
			conditions.SnowfallPast72HoursCM = max(conditions.SnowfallPast72HoursCM, up.SnowfallPast72HoursCM)
		}
		if b.Gear != nil {
			addGearPhases(b.Gear, tour, high)
		}
		if warning := thinSnowWarning(tour, high); warning != nil {
			b.Warnings = append(b.Warnings, warning)
		}
		if limits != nil && !limits.Empty() {
			b.TouringVerdict = route.TouringVerdictToProto(limits.Evaluate(conditions))
		}
	}
	return nil
}

// addGearPhases adds what to have on in each phase of a ski tour to its
// gear advice, from the weather of its hours at the start, and at the
// high point, if it has a forecast there.
func addGearPhases(gear *plansv1.GearAdvice, tour skiTour, high []mapdata.Weather) {
	start := phaseWeather(tour.hours)
	top := start
	if len(high) > 0 {
		top = phaseWeather(high)
		top.ElevationMeters = tour.highPoint.Ele
	}
	advice := gearAdviceFromProto(gear)
	var phases []*plansv1.GearPhase
	for _, p := range plans.SkiTourPhases(advice, tour.workout.Gear, start, top) {
		phases = append(phases, plansv1.GearPhase_builder{
			Name:       p.Name,
			Conditions: p.Conditions,
			Layers:     gearItemsToProto(p.Layers),
		}.Build())
	}
	gear.SetPhases(phases)
}

// phaseWeather summarizes hours of the forecast for dressing a phase of a
// ski tour.
func phaseWeather(hours []mapdata.Weather) plans.PhaseWeather {
	w := plans.PhaseWeather{MinApparentCelsius: math.Inf(1)}
	for _, h := range hours {
		w.MinApparentCelsius = math.Min(w.MinApparentCelsius, h.ApparentTemperature)
		w.MaxGustsKMH = math.Max(w.MaxGustsKMH, h.WindGustsKMH)
		w.Precipitation = w.Precipitation || h.SnowfallCM >= 1 ||
			h.PrecipitationProbability >= rainLikelyPercent || h.PrecipitationMM >= rainLikelyMM
	}
	if math.IsInf(w.MinApparentCelsius, 1) {
		w.MinApparentCelsius = 0
	}
	return w
}

// highPointWeather returns the weather at a ski tour's high point from the
// forecast there, and the hours of the tour in it: during the workout, or
// the daytime if it has no start time. It returns nil for a forecast
// without daytime hours on the tour's day.
func highPointWeather(tour skiTour, hours []mapdata.Weather) (*plansv1.HighPointWeather, []mapdata.Weather) {
	all := byLocalDay(hours)[tour.date]
	daytime := slices.DeleteFunc(slices.Clone(all), func(h mapdata.Weather) bool { return !isDaytime(h) })
	if len(daytime) == 0 {
		return nil, nil
	}
	b := plansv1.HighPointWeather_builder{
		Location:        geov1.LatLng_builder{Lat: tour.highPoint.Lat, Lng: tour.highPoint.Lng}.Build(),
		ElevationMeters: tour.highPoint.Ele,
		Day:             summarizeDay(daytime),
	}
	during, _, _ := duringWorkout(tour.workout, all)
	if len(during) > 0 {
		b.Workout = summarizeDay(during)
	}
	if tour.hourly {
		// The same hours as at the start: the daytime, and the hours of
		// the workout outside it.
		for _, h := range all {
			if isDaytime(h) || slices.ContainsFunc(during, func(d mapdata.Weather) bool { return d.Time.Equal(h.Time) }) {
				b.Hours = append(b.Hours, hourToProto(h))
			}
		}
	}
	tourHours := during
	if len(tourHours) == 0 {
		tourHours = daytime
	}
	if len(tour.hours) > 0 {
		b.SnowLineMeters = snowLine(tour.hours[0].SnowDepthMeters*100, tour.startMeters, tourHours[0].SnowDepthMeters*100, tour.highPoint.Ele)
	}
	return b.Build(), tourHours
}

// snowLine estimates the elevation from which the snow is thinSnowCM deep,
// from its depth at the start of a tour and at its high point, taken to
// deepen evenly with elevation between them. It returns 0 if the snow is
// that deep at the start, and nil if it isn't even at the high point.
func snowLine(startCM, startMeters, highCM, highMeters float64) *float64 {
	var meters float64
	switch {
	case startCM >= thinSnowCM:
	case highCM < thinSnowCM || highCM <= startCM:
		return nil
	default:
		meters = startMeters + (highMeters-startMeters)*(thinSnowCM-startCM)/(highCM-startCM)
	}
	return &meters
}

// thinSnowWarning warns that the snow at the start of a ski tour is too
// thin to skin on, at the first of its hours, saying how deep it is at the
// high point from its hours there, if any. It returns nil if the snow is
// deep enough.
func thinSnowWarning(tour skiTour, high []mapdata.Weather) *plansv1.WeatherWarning {
	if len(tour.hours) == 0 {
		return nil
	}
	depthCM := tour.hours[0].SnowDepthMeters * 100
	if depthCM >= thinSnowCM {
		return nil
	}
	var message string
	if depthCM < 1 {
		message = "No snow is forecast on the ground at the start of the tour."
	} else {
		message = fmt.Sprintf("The snow is forecast to be only %.0f cm deep at the start of the tour, too thin to skin on.", depthCM)
	}
	switch {
	case len(high) == 0:
		message += " Expect to carry your skis until the snow gets deeper."
	case high[0].SnowDepthMeters*100 >= thinSnowCM:
		message += fmt.Sprintf(" It's %.0f cm deep at the high point (%.0f m), so expect to carry your skis until the snow gets deeper.", high[0].SnowDepthMeters*100, tour.highPoint.Ele)
	default:
		message += fmt.Sprintf(" It's only %.0f cm deep at the high point (%.0f m) too, so there may not be enough snow for this tour: consider one higher up.", high[0].SnowDepthMeters*100, tour.highPoint.Ele)
	}
	message += " The snow model's grid is kilometers wide, so check recent trip reports."
	return plansv1.WeatherWarning_builder{
		Kind:        plansv1.WeatherWarningKind_WEATHER_WARNING_KIND_THIN_SNOW,
		Message:     message,
		SnowDepthCm: depthCM,
	}.Build()
}

// touringConditions returns the weather of a tour's hours to check against
// the user's touring limits: the strongest gusts, the highest freezing
// level, and the snow of the 72 hours before the first hour.
func touringConditions(hours []mapdata.Weather) plans.TouringConditions {
	var c plans.TouringConditions
	if len(hours) > 0 {
		c.SnowfallPast72HoursCM = hours[0].SnowfallPast72HoursCM
	}
	for _, h := range hours {
		c.MaxWindGustsKMH = max(c.MaxWindGustsKMH, h.WindGustsKMH)
		c.MaxFreezingLevelMeters = max(c.MaxFreezingLevelMeters, h.FreezingLevelMeters)
	}
	return c
}

// routePath returns the path of a route, nil for no route or a route that
// was deleted, keeping the paths it got in paths.
func (s *Service) routePath(ctx context.Context, userID, routeID pgtype.UUID, paths map[pgtype.UUID][]geo.Point, paved map[pgtype.UUID]bool) ([]geo.Point, error) {
	if !routeID.Valid {
		return nil, nil
	}
	if path, ok := paths[routeID]; ok {
		return path, nil
	}
	route, err := s.routes.GetRoute(ctx, userID, routeID)
	switch {
	case errors.Is(err, store.ErrNotFound):
		paths[routeID] = nil
		return nil, nil
	case err != nil:
		return nil, s.toConnectError(ctx, err, "failed to get route")
	}
	path, _ := route.Path()
	paths[routeID] = path
	if distance := route.Stats.DistanceMeters; distance > 0 {
		paved[routeID] = route.Stats.TerrainMeters[geo.TerrainPaved]/distance >= pavedShare
	}
	return path, nil
}

// workoutLocation returns where a workout's forecast is for: its location,
// the start of its route's path, or else where the user's most recent
// activity started, which is looked up once and kept in fallback. It returns
// false if there is none of them.
func (s *Service) workoutLocation(ctx context.Context, userID pgtype.UUID, w *plans.Workout, path []geo.Point, fallback **weatherLocation) (weatherLocation, bool, error) {
	if w.Location != nil {
		return weatherLocation{point: *w.Location, source: plansv1.WeatherLocationSource_WEATHER_LOCATION_SOURCE_WORKOUT_LOCATION}, true, nil
	}
	if len(path) > 0 {
		return weatherLocation{point: path[0], source: plansv1.WeatherLocationSource_WEATHER_LOCATION_SOURCE_ROUTE_START}, true, nil
	}
	if *fallback == nil {
		point, ok, err := s.activities.LatestStartPoint(ctx, userID)
		if err != nil {
			return weatherLocation{}, false, s.toConnectError(ctx, err, "failed to get latest activity")
		}
		location := weatherLocation{point: point}
		if ok {
			location.source = plansv1.WeatherLocationSource_WEATHER_LOCATION_SOURCE_LATEST_ACTIVITY
		}
		*fallback = &location
	}
	if (*fallback).source == plansv1.WeatherLocationSource_WEATHER_LOCATION_SOURCE_UNSPECIFIED {
		return weatherLocation{}, false, nil
	}
	return **fallback, true, nil
}

// daytimeByLocalDay groups the daytime hours of a forecast by their local
// date, as YYYY-MM-DD. Each hour is placed with its own UTC offset rather
// than one for the whole forecast: a forecast spans 16 days, and after a
// daylight saving time transition within it a single offset would shift
// every later day by an hour, dropping an hour at one end of the daytime and
// adding one from the night at the other.
func byLocalDay(hours []mapdata.Weather) map[string][]mapdata.Weather {
	result := make(map[string][]mapdata.Weather)
	for _, h := range hours {
		day := localTime(h).Format(time.DateOnly)
		result[day] = append(result[day], h)
	}
	return result
}

// localTime returns the local time of an hour as a time whose UTC fields
// are the local ones: shifting the UTC time by the offset doesn't need the
// time zone.
func localTime(h mapdata.Weather) time.Time {
	return h.Time.UTC().Add(h.UTCOffset)
}

// isDaytime reports whether an hour is in the daytime the day's weather
// summarizes.
func isDaytime(h mapdata.Weather) bool {
	hour := localTime(h).Hour()
	return hour >= daytimeFirstHour && hour <= daytimeLastHour
}

// defaultWorkoutDuration is how long a workout is taken to last if its time
// can't be estimated: without a target duration or distance.
const defaultWorkoutDuration = time.Hour

// duringWorkout returns the hours of a day that overlap the workout, from
// the start of its start window to the end of the window plus its expected
// duration, and when that period starts and ends. It returns no hours for
// workouts without a start time.
func duringWorkout(w *plans.Workout, hours []mapdata.Weather) (during []mapdata.Weather, start, end time.Time) {
	if w.StartTime == "" || len(hours) == 0 {
		return nil, time.Time{}, time.Time{}
	}
	clock, err := time.Parse("15:04", w.StartTime)
	if err != nil {
		return nil, time.Time{}, time.Time{}
	}
	duration := w.ExpectedDuration()
	if duration == 0 {
		duration = defaultWorkoutDuration
	}
	// In the shifted local time of the hours.
	localStart := time.Date(w.Date.Year(), w.Date.Month(), w.Date.Day(), clock.Hour(), clock.Minute(), 0, 0, time.UTC)
	localEnd := localStart.Add(time.Duration(w.StartWindowMinutes)*time.Minute + duration)
	for _, h := range hours {
		hourStart := localTime(h)
		if hourStart.Add(time.Hour).After(localStart) && hourStart.Before(localEnd) {
			during = append(during, h)
		}
	}
	if len(during) == 0 {
		return nil, time.Time{}, time.Time{}
	}
	// Back to real instants, with the offset of the first hour.
	offset := during[0].UTCOffset
	return during, localStart.Add(-offset), localEnd.Add(-offset)
}

// summarizeDay summarizes the weather of the hours of a day.
func summarizeDay(hours []mapdata.Weather) *plansv1.DayWeather {
	b := plansv1.DayWeather_builder{
		MinTemperatureCelsius: math.Inf(1),
		MaxTemperatureCelsius: math.Inf(-1),
	}
	if len(hours) > 0 {
		b.SnowfallPast_72HoursCm = hours[0].SnowfallPast72HoursCM
	}
	for _, h := range hours {
		b.MinTemperatureCelsius = min(b.MinTemperatureCelsius, h.TemperatureCelsius)
		b.MaxTemperatureCelsius = max(b.MaxTemperatureCelsius, h.TemperatureCelsius)
		b.MaxPrecipitationProbability = max(b.MaxPrecipitationProbability, int32(h.PrecipitationProbability))
		b.PrecipitationMm += h.PrecipitationMM
		b.SnowfallCm += h.SnowfallCM
		b.MaxWindSpeedKmh = max(b.MaxWindSpeedKmh, h.WindSpeedKMH)
		b.MaxWindGustsKmh = max(b.MaxWindGustsKmh, h.WindGustsKMH)
		b.MaxSnowDepthCm = max(b.MaxSnowDepthCm, h.SnowDepthMeters*100)
		// A freezing level of 0 is taken as missing, so it doesn't hide
		// the lowest real level of the day.
		if h.FreezingLevelMeters > 0 && (b.MinFreezingLevelMeters == 0 || h.FreezingLevelMeters < b.MinFreezingLevelMeters) {
			b.MinFreezingLevelMeters = h.FreezingLevelMeters
		}
		// Higher WMO codes are more severe weather.
		b.WeatherCode = max(b.WeatherCode, int32(h.WeatherCode))
	}
	b.Description = mapdata.WeatherDescription(int(b.WeatherCode))
	return b.Build()
}

func hourToProto(h mapdata.Weather) *plansv1.HourWeather {
	return plansv1.HourWeather_builder{
		Time:                       timestamppb.New(h.Time),
		TemperatureCelsius:         h.TemperatureCelsius,
		ApparentTemperatureCelsius: h.ApparentTemperature,
		PrecipitationProbability:   int32(h.PrecipitationProbability),
		PrecipitationMm:            h.PrecipitationMM,
		WeatherCode:                int32(h.WeatherCode),
		WindSpeedKmh:               h.WindSpeedKMH,
		WindGustsKmh:               h.WindGustsKMH,
		WindDirectionDegrees:       int32(h.WindDirectionDegrees),
		IsDay:                      h.IsDay,
		SnowfallCm:                 h.SnowfallCM,
		FreezingLevelMeters:        h.FreezingLevelMeters,
		SnowDepthCm:                h.SnowDepthMeters * 100,
	}.Build()
}

func earliest(a, b time.Time) time.Time {
	if b.Before(a) {
		return b
	}
	return a
}

func latest(a, b time.Time) time.Time {
	if b.After(a) {
		return b
	}
	return a
}
