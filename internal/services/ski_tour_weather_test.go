package services_test

import (
	"context"
	"strings"
	"testing"
	"time"

	geov1 "github.com/bs-tools/trailrunn.ing/internal/gen/geo/v1"
	plansv1 "github.com/bs-tools/trailrunn.ing/internal/gen/plans/v1"
	routesv1 "github.com/bs-tools/trailrunn.ing/internal/gen/routes/v1"
)

func TestSkiTourWeather(t *testing.T) {
	t.Parallel()
	e := newEnv(t)
	ctx := context.Background()
	today := time.Now().UTC().Truncate(24 * time.Hour)
	day := func(days int) string {
		return today.AddDate(0, 0, days).Format(time.DateOnly)
	}

	// The user tours with up to 30 cm of new snow.
	if _, err := e.plans.SetTouringLimits(ctx, plansv1.SetTouringLimitsRequest_builder{Limits: plansv1.TouringLimits_builder{
		MaxSnowfallPast_72HoursCm: new(30.0),
	}.Build()}.Build()); err != nil {
		t.Fatalf("SetTouringLimits: %v", err)
	}

	// Three ski tours: one up a route from 1000 m to a summit at 1600 m,
	// where the fake forecasts deep snow, one from a location in the
	// valley, and one on a route that starts in deep snow at 2000 m and
	// barely climbs.
	createRoute := func(name string, coords ...float64) string {
		t.Helper()
		route, err := e.routes.CreateRoute(ctx, routesv1.CreateRouteRequest_builder{
			Name:      name,
			Waypoints: routesv1.Waypoints_builder{Waypoints: latLngs(coords...)}.Build(),
		}.Build())
		if err != nil {
			t.Fatalf("CreateRoute: %v", err)
		}
		return route.GetRoute().GetId()
	}
	summit := createRoute("Summit", 1, 0, 1.3, 0, 1.6, 0, 1.3, 0, 1, 0)
	flat := createRoute("Plateau", 2, 0, 2.05, 0)
	plan, err := e.plans.CreateTrainingPlan(ctx, plansv1.CreateTrainingPlanRequest_builder{
		Plan: plansv1.TrainingPlan_builder{Name: "Winter", StartDate: day(0), EndDate: day(10)}.Build(),
	}.Build())
	if err != nil {
		t.Fatalf("CreateTrainingPlan: %v", err)
	}
	skiTour := func(routeID string) *plansv1.CrossTrainingWorkout {
		return plansv1.CrossTrainingWorkout_builder{Sport: plansv1.CrossTrainingSport_CROSS_TRAINING_SPORT_SKI_TOURING, RouteId: routeID}.Build()
	}
	created, err := e.plans.CreateWorkouts(ctx, plansv1.CreateWorkoutsRequest_builder{
		PlanId: plan.GetPlan().GetId(),
		Workouts: []*plansv1.Workout{
			plansv1.Workout_builder{Date: day(1), Title: "Summit", StartTime: "08:00", CrossTraining: skiTour(summit)}.Build(),
			plansv1.Workout_builder{Date: day(1), Title: "Valley", CrossTraining: skiTour(""), Location: geov1.LatLng_builder{Lat: 0.5, Lng: 0}.Build()}.Build(),
			plansv1.Workout_builder{Date: day(2), Title: "Plateau", CrossTraining: skiTour(flat)}.Build(),
		},
	}.Build())
	if err != nil {
		t.Fatalf("CreateWorkouts: %v", err)
	}
	ids := created.GetWorkouts()
	list, err := e.plans.ListWorkoutWeather(ctx, plansv1.ListWorkoutWeatherRequest_builder{StartDate: day(0), EndDate: day(3)}.Build())
	if err != nil {
		t.Fatalf("ListWorkoutWeather: %v", err)
	}
	byID := make(map[string]*plansv1.WorkoutWeather)
	for _, w := range list.GetWeather() {
		byID[w.GetWorkoutId()] = w
	}
	thinSnow := func(w *plansv1.WorkoutWeather) *plansv1.WeatherWarning {
		for _, warning := range w.GetWarnings() {
			if warning.GetKind() == plansv1.WeatherWarningKind_WEATHER_WARNING_KIND_THIN_SNOW {
				return warning
			}
		}
		return nil
	}

	// The summit tour is forecast at its high point too, with the deep snow
	// there, during the tour and the daytime.
	tour := byID[ids[0].GetId()]
	high := tour.GetHighPoint()
	if !approx(high.GetElevationMeters(), 1600, 1) || !approx(high.GetLocation().GetLat(), 1.6, 1e-3) {
		t.Errorf("got high point %v at %v m, want the summit at 1600 m", high.GetLocation(), high.GetElevationMeters())
	}
	if high.GetDay().GetMaxSnowDepthCm() != 120 || high.GetWorkout().GetMaxSnowDepthCm() != 120 || len(high.GetHours()) != 0 {
		t.Errorf("got high point weather %v, want 120 cm of snow during the day and the tour, without hours", high)
	}
	// The snow at the start is thin, but deep at the summit.
	warning := thinSnow(tour)
	if warning.GetSnowDepthCm() != 25 || !strings.Contains(warning.GetMessage(), "only 25 cm deep at the start") ||
		!strings.Contains(warning.GetMessage(), "120 cm deep at the high point (1600 m)") {
		t.Errorf("got thin snow warning %v, want 25 cm at the start and 120 cm at the summit", warning)
	}
	// The snow line is between the start's 25 cm and the summit's 120.
	if line := high.GetSnowLineMeters(); !high.HasSnowLineMeters() || line <= 0 || line >= 1600 {
		t.Errorf("got snow line %v (set %v), want between the start and the summit", line, high.HasSnowLineMeters())
	}
	// The 35 cm of new snow at the summit is over the user's limit, though
	// the start only had 12.
	if got := tour.GetTouringVerdict(); got.GetLevel() != geov1.TouringVerdictLevel_TOURING_VERDICT_LEVEL_NO_GO {
		t.Errorf("got verdict %v, want no-go for the new snow at the summit", got)
	}

	// The valley tour has no route, so no high point, and thin snow.
	valley := byID[ids[1].GetId()]
	if valley.HasHighPoint() || !strings.Contains(thinSnow(valley).GetMessage(), "carry your skis until the snow gets deeper") {
		t.Errorf("got high point %v and warnings %v for the valley tour, want none and thin snow", valley.GetHighPoint(), valley.GetWarnings())
	}
	// The plateau tour starts in deep snow, and doesn't climb enough to be
	// forecast up high.
	plateau := byID[ids[2].GetId()]
	if plateau.HasHighPoint() || thinSnow(plateau) != nil {
		t.Errorf("got high point %v and warnings %v for the plateau tour, want neither", plateau.GetHighPoint(), plateau.GetWarnings())
	}

	// The workout's own forecast has the hours at the summit too.
	got, err := e.plans.GetWorkoutWeather(ctx, plansv1.GetWorkoutWeatherRequest_builder{WorkoutId: ids[0].GetId()}.Build())
	if err != nil {
		t.Fatalf("GetWorkoutWeather: %v", err)
	}
	if hours := got.GetWeather().GetHighPoint().GetHours(); len(hours) != len(got.GetWeather().GetHours()) || len(hours) == 0 {
		t.Errorf("got %d hours at the summit, want %d as at the start", len(hours), len(got.GetWeather().GetHours()))
	}
	// The gear is split into the phases of the day, dressed for the summit
	// on top.
	if phases := got.GetWeather().GetGear().GetPhases(); len(phases) != 3 || phases[0].GetName() != "Ascent" ||
		!strings.Contains(phases[1].GetConditions(), "at 1600 m") || len(phases[2].GetLayers()) == 0 {
		t.Errorf("got gear phases %v, want the ascent, transitions at 1600 m and descents", phases)
	}
}
