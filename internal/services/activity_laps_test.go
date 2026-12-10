package services_test

import (
	"context"
	"testing"
	"time"

	"github.com/bs-tools/trailrunn.ing/internal/activities"
	activitiesv1 "github.com/bs-tools/trailrunn.ing/internal/gen/activities/v1"
	plansv1 "github.com/bs-tools/trailrunn.ing/internal/gen/plans/v1"
	"github.com/bs-tools/trailrunn.ing/internal/geo"
	"github.com/bs-tools/trailrunn.ing/internal/store"
	"google.golang.org/protobuf/types/known/fieldmaskpb"
)

// lapsDetail is Strava's detailed activity of a structured run of 10 km in
// an hour: a 3 km warm-up, 4 km hard and a 3 km cool-down.
const lapsDetail = `{"id": 4343, "laps": [
	{"start_date": "2026-09-07T08:00:00Z", "elapsed_time": 1080, "moving_time": 1080, "distance": 3000,
	 "average_speed": 2.78, "max_speed": 3.1, "average_heartrate": 131, "max_heartrate": 138, "total_elevation_gain": 0},
	{"start_date": "2026-09-07T08:18:00Z", "elapsed_time": 1440, "moving_time": 1440, "distance": 4000,
	 "average_speed": 2.78, "average_heartrate": 165, "max_heartrate": 172, "total_elevation_gain": 50},
	{"start_date": "2026-09-07T08:42:00Z", "elapsed_time": 1080, "moving_time": 1080, "distance": 3000,
	 "average_speed": 2.78, "average_heartrate": 128}
]}`

// createLappedActivity stores a run of 10 km in an hour with Strava's laps,
// climbing 50 m in its fourth to seventh kilometers.
func (e *env) createLappedActivity() string {
	e.t.Helper()
	ctx := context.Background()
	id, _, err := e.activities.UpsertActivity(ctx, e.userID, &activities.ActivitySummary{
		StravaID:           4343,
		Name:               "Track session",
		SportType:          "Run",
		StartTime:          tripStart,
		StartDateLocal:     time.Date(2026, 9, 7, 0, 0, 0, 0, time.UTC),
		Timezone:           "America/Vancouver",
		DistanceMeters:     10000,
		MovingTimeSeconds:  3600,
		ElapsedTimeSeconds: 3600,
		SummaryPolyline:    geo.EncodePolyline([]geo.Point{{Lat: 0, Lng: 0}, {Lat: 0.09, Lng: 0}}),
		RawJSON:            []byte("{}"),
	})
	if err != nil {
		e.t.Fatal(err)
	}
	streams := &activitiesv1.ActivityStreams{}
	for i := range 101 {
		distance := float64(i) * 100
		altitude := 100.0
		switch {
		case distance >= 7000:
			altitude = 150
		case distance > 3000:
			altitude = 100 + (distance-3000)/80
		}
		streams.SetTimeSeconds(append(streams.GetTimeSeconds(), int32(i*36)))
		streams.SetDistanceMeters(append(streams.GetDistanceMeters(), distance))
		streams.SetLat(append(streams.GetLat(), float64(i)*0.0009))
		streams.SetLng(append(streams.GetLng(), 0))
		streams.SetAltitudeMeters(append(streams.GetAltitudeMeters(), altitude))
		streams.SetHeartrateBpm(append(streams.GetHeartrateBpm(), 150))
	}
	detail := &activities.Detail{RawJSON: []byte(lapsDetail)}
	if err := e.activities.StoreActivityDetail(ctx, e.userID, id, 4343, detail, streams, &geo.Bounds{MaxLat: 0.09}); err != nil {
		e.t.Fatal(err)
	}
	return store.UUIDToString(id)
}

func TestActivityLapsAndSplits(t *testing.T) {
	t.Parallel()
	e := newEnv(t)
	ctx := context.Background()
	activityID := e.createLappedActivity()

	get := func() *activitiesv1.GetActivityResponse {
		t.Helper()
		resp, err := e.activity.GetActivity(ctx, activitiesv1.GetActivityRequest_builder{
			Id: activityID, IncludeStreams: true, IncludeLaps: true, MaxStreamPoints: 101,
		}.Build())
		if err != nil {
			t.Fatalf("GetActivity: %v", err)
		}
		return resp
	}

	// Without a planned workout, the laps are Strava's, with what the
	// streams say of them.
	resp := get()
	laps := resp.GetLaps()
	if len(laps) != 3 {
		t.Fatalf("got %d laps, want 3", len(laps))
	}
	warmUp, hard, coolDown := laps[0], laps[1], laps[2]
	if warmUp.GetStartSeconds() != 0 || warmUp.GetElapsedTimeSeconds() != 1080 || warmUp.GetDistanceMeters() != 3000 ||
		warmUp.GetAverageHeartrateBpm() != 131 || warmUp.GetStartDistanceMeters() != 0 || warmUp.HasPlannedStep() {
		t.Errorf("unexpected warm-up lap %v", warmUp)
	}
	if hard.GetStartSeconds() != 1080 || hard.GetStartDistanceMeters() != 3000 || hard.GetElevationGainMeters() != 50 ||
		hard.GetGradeAdjustedSpeedMps() <= hard.GetAverageSpeedMps() {
		t.Errorf("unexpected hard lap %v: want it to start at 3 km, and its grade-adjusted speed faster for the climb", hard)
	}
	if coolDown.GetStartDistanceMeters() != 7000 || !approx(coolDown.GetGradeAdjustedSpeedMps(), coolDown.GetAverageSpeedMps(), 0.01) {
		t.Errorf("unexpected cool-down lap %v", coolDown)
	}
	splits := resp.GetSplits()
	if len(splits) != 10 {
		t.Fatalf("got %d splits, want 10", len(splits))
	}
	for i, s := range splits {
		if s.GetDistanceMeters() != 1000 || s.GetElapsedTimeSeconds() != 360 || s.GetStartDistanceMeters() != float64(i)*1000 ||
			s.GetAverageHeartrateBpm() != 150 {
			t.Errorf("unexpected split %d: %v", i, s)
		}
	}
	if gap := resp.GetStreams().GetGradeAdjustedVelocityMps(); len(gap) != 101 || gap[50] <= gap[10] {
		t.Errorf("got grade-adjusted speeds %v, want them faster on the climb", gap)
	}

	// A structured run the activity completed gives each lap its step.
	plan, err := e.plans.CreateTrainingPlan(ctx, plansv1.CreateTrainingPlanRequest_builder{
		Plan: plansv1.TrainingPlan_builder{Name: "Build", StartDate: "2026-09-01", EndDate: "2026-09-30"}.Build(),
	}.Build())
	if err != nil {
		t.Fatal(err)
	}
	run := plansv1.RunWorkout_builder{
		Intensity: plansv1.RunIntensity_RUN_INTENSITY_HARD,
		Blocks: []*plansv1.RunBlock{
			plansv1.RunBlock_builder{Steps: []*plansv1.RunStep{plansv1.RunStep_builder{
				Kind:      plansv1.RunStepKind_RUN_STEP_KIND_WARM_UP,
				HeartRate: plansv1.HeartRateTarget_builder{LowBpm: 120, HighBpm: 140}.Build(),
			}.Build()}}.Build(),
			plansv1.RunBlock_builder{Steps: []*plansv1.RunStep{plansv1.RunStep_builder{
				Kind:           plansv1.RunStepKind_RUN_STEP_KIND_RUN,
				DistanceMeters: 4000,
				Pace:           plansv1.PaceTarget_builder{FastSecondsPerKilometer: 330, SlowSecondsPerKilometer: 360}.Build(),
			}.Build()}}.Build(),
			// The aerobic threshold is unknown without a lactate test.
			plansv1.RunBlock_builder{Steps: []*plansv1.RunStep{plansv1.RunStep_builder{
				Kind: plansv1.RunStepKind_RUN_STEP_KIND_COOL_DOWN,
				HeartRate: plansv1.HeartRateTarget_builder{
					Reference: plansv1.HeartRateReference_HEART_RATE_REFERENCE_AEROBIC_THRESHOLD, LowBpm: -30, HighBpm: -15,
				}.Build(),
			}.Build()}}.Build(),
		},
	}.Build()
	created, err := e.plans.CreateWorkouts(ctx, plansv1.CreateWorkoutsRequest_builder{
		PlanId:   plan.GetPlan().GetId(),
		Workouts: []*plansv1.Workout{plansv1.Workout_builder{Date: "2026-09-07", Title: "Track session", Run: run}.Build()},
	}.Build())
	if err != nil {
		t.Fatalf("CreateWorkouts: %v", err)
	}
	if _, err := e.plans.UpdateWorkout(ctx, plansv1.UpdateWorkoutRequest_builder{
		Workout:    plansv1.Workout_builder{Id: created.GetWorkouts()[0].GetId(), CompletedActivityId: activityID}.Build(),
		UpdateMask: &fieldmaskpb.FieldMask{Paths: []string{"completed_activity_id"}},
	}.Build()); err != nil {
		t.Fatalf("UpdateWorkout: %v", err)
	}
	laps = get().GetLaps()
	warmUp, hard, coolDown = laps[0], laps[1], laps[2]
	if warmUp.GetPlannedStep().GetKind() != plansv1.RunStepKind_RUN_STEP_KIND_WARM_UP ||
		warmUp.GetTargetLowHeartRateBpm() != 120 || warmUp.GetTargetHighHeartRateBpm() != 140 {
		t.Errorf("unexpected warm-up lap %v", warmUp)
	}
	if hard.GetPlannedStep().GetPace().GetFastSecondsPerKilometer() != 330 || hard.GetTargetLowHeartRateBpm() != 0 {
		t.Errorf("unexpected hard lap %v", hard)
	}
	if coolDown.GetPlannedStep().GetKind() != plansv1.RunStepKind_RUN_STEP_KIND_COOL_DOWN || coolDown.GetTargetLowHeartRateBpm() != 0 {
		t.Errorf("unexpected cool-down lap %v: want its step, without a target relative to an unknown threshold", coolDown)
	}

	// Laps and splits are left out unless asked for.
	resp, err = e.activity.GetActivity(ctx, activitiesv1.GetActivityRequest_builder{Id: activityID}.Build())
	if err != nil {
		t.Fatalf("GetActivity: %v", err)
	}
	if len(resp.GetLaps()) != 0 || len(resp.GetSplits()) != 0 || resp.HasStreams() {
		t.Errorf("got laps, splits or streams without asking: %v", resp)
	}
}
