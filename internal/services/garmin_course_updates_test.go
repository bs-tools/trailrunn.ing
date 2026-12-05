package services_test

import (
	"context"
	"fmt"
	"maps"
	"slices"
	"testing"
	"time"

	"github.com/bs-tools/trailrunn.ing/internal/garmin"
	garminv1 "github.com/bs-tools/trailrunn.ing/internal/gen/garmin/v1"
	plansv1 "github.com/bs-tools/trailrunn.ing/internal/gen/plans/v1"
	routesv1 "github.com/bs-tools/trailrunn.ing/internal/gen/routes/v1"
	"google.golang.org/protobuf/types/known/fieldmaskpb"
)

// TestGarminCourseUpdates checks that a run's route is only put on Garmin
// shortly before the run, and that changes to it update its course in
// place, as watches keep the courses they synced even once they're deleted.
func TestGarminCourseUpdates(t *testing.T) {
	t.Parallel()
	e := newEnv(t)
	ctx := context.Background()
	created, err := e.routes.CreateRoute(ctx, routesv1.CreateRouteRequest_builder{
		Name:      "Hill loop",
		Waypoints: routesv1.Waypoints_builder{Waypoints: latLngs(0, 0, 0.01, 0)}.Build(),
	}.Build())
	if err != nil {
		t.Fatalf("CreateRoute: %v", err)
	}
	routeID := created.GetRoute().GetId()
	today := time.Now().UTC().Truncate(24 * time.Hour)
	day := func(days int) string { return today.AddDate(0, 0, days).Format(time.DateOnly) }
	plan, err := e.plans.CreateTrainingPlan(ctx, plansv1.CreateTrainingPlanRequest_builder{
		Plan: plansv1.TrainingPlan_builder{Name: "Build", StartDate: day(0), EndDate: day(60)}.Build(),
	}.Build())
	if err != nil {
		t.Fatal(err)
	}
	run := baseRun()
	run.SetRouteId(routeID)
	workouts, err := e.plans.CreateWorkouts(ctx, plansv1.CreateWorkoutsRequest_builder{
		PlanId:   plan.GetPlan().GetId(),
		Workouts: []*plansv1.Workout{plansv1.Workout_builder{Date: day(5), Title: "Hills", Run: run}.Build()},
	}.Build())
	if err != nil {
		t.Fatalf("CreateWorkouts: %v", err)
	}
	workoutID := workouts.GetWorkouts()[0].GetId()
	e.connectGarmin(garmin.PermissionWorkoutImport, garmin.PermissionCourseImport)
	sync := func() {
		t.Helper()
		if _, err := e.garminAPI.SyncGarmin(ctx, garminv1.SyncGarminRequest_builder{}.Build()); err != nil {
			t.Fatalf("SyncGarmin: %v", err)
		}
	}
	moveRun := func(days int) {
		t.Helper()
		if _, err := e.plans.UpdateWorkout(ctx, plansv1.UpdateWorkoutRequest_builder{
			Workout:    plansv1.Workout_builder{Id: workoutID, Date: day(days)}.Build(),
			UpdateMask: &fieldmaskpb.FieldMask{Paths: []string{"date"}},
		}.Build()); err != nil {
			t.Fatalf("UpdateWorkout: %v", err)
		}
	}
	editRoute := func(lat float64) {
		t.Helper()
		if _, err := e.routes.UpdateRoute(ctx, routesv1.UpdateRouteRequest_builder{
			Id:        routeID,
			Waypoints: routesv1.Waypoints_builder{Waypoints: latLngs(0, 0, lat, 0)}.Build(),
		}.Build()); err != nil {
			t.Fatalf("UpdateRoute: %v", err)
		}
	}
	// courseIDs returns the IDs of the courses on Garmin.
	courseIDs := func() []int64 {
		e.garmin.mu.Lock()
		defer e.garmin.mu.Unlock()
		return slices.Sorted(maps.Keys(e.garmin.courses))
	}
	// courseLat returns the latitude the course ends at.
	courseLat := func(id int64) float64 {
		e.garmin.mu.Lock()
		defer e.garmin.mu.Unlock()
		points := e.garmin.courses[id].GeoPoints
		return points[len(points)-1].Latitude
	}

	// A run five days off doesn't have its course on Garmin yet, while its
	// route may still change.
	sync()
	if ids := courseIDs(); len(ids) != 0 {
		t.Fatalf("got courses %v for a run 5 days off, want none yet", ids)
	}
	// Two days before, the course is put on Garmin.
	moveRun(2)
	sync()
	ids := courseIDs()
	if len(ids) != 1 {
		t.Fatalf("got courses %v for a run in 2 days, want its course", ids)
	}
	id := ids[0]

	// A change to the route updates the course in place, keeping its ID.
	editRoute(0.012)
	sync()
	if got := courseIDs(); fmt.Sprint(got) != fmt.Sprint([]int64{id}) || courseLat(id) < 0.0119 || e.garmin.courseUpdates != 1 {
		t.Errorf("got courses %v after editing the route, %d updates, want course %d updated", got, e.garmin.courseUpdates, id)
	}

	// A course the user deleted in Garmin Connect is created again.
	e.garmin.mu.Lock()
	delete(e.garmin.courses, id)
	e.garmin.mu.Unlock()
	editRoute(0.013)
	sync()
	ids = courseIDs()
	if len(ids) != 1 || ids[0] == id || courseLat(ids[0]) < 0.0129 {
		t.Fatalf("got courses %v after the user deleted it, want it created again", ids)
	}
	id = ids[0]

	// If Garmin won't update a course, it's deleted and created again.
	e.garmin.mu.Lock()
	e.garmin.rejectCourseEdits = true
	e.garmin.mu.Unlock()
	editRoute(0.014)
	sync()
	ids = courseIDs()
	if len(ids) != 1 || ids[0] == id || courseLat(ids[0]) < 0.0139 {
		t.Fatalf("got courses %v when Garmin rejects updates, want it replaced", ids)
	}
	id = ids[0]
	e.garmin.mu.Lock()
	e.garmin.rejectCourseEdits = false
	e.garmin.mu.Unlock()

	// When the run moves further off, its course stays as it is, without
	// the route's changes, until the run comes close again.
	moveRun(6)
	editRoute(0.015)
	sync()
	if got := courseIDs(); fmt.Sprint(got) != fmt.Sprint([]int64{id}) || courseLat(id) > 0.0141 {
		t.Errorf("got courses %v ending at %v for a run 6 days off, want course %d kept as it was", got, courseLat(id), id)
	}
	moveRun(1)
	sync()
	if got := courseIDs(); fmt.Sprint(got) != fmt.Sprint([]int64{id}) || courseLat(id) < 0.0149 {
		t.Errorf("got courses %v for a run tomorrow, want course %d updated", got, id)
	}
}
