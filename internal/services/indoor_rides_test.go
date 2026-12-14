package services_test

import (
	"context"
	"net/http"
	"strings"
	"testing"
	"time"

	"connectrpc.com/connect/v2"
	"github.com/bs-tools/trailrunn.ing/internal/activities"
	plansv1 "github.com/bs-tools/trailrunn.ing/internal/gen/plans/v1"
	"github.com/bs-tools/trailrunn.ing/internal/store"
)

func TestIndoorRides(t *testing.T) {
	t.Parallel()
	e := newEnv(t)
	ctx := context.Background()

	plan, err := e.plans.CreateTrainingPlan(ctx, plansv1.CreateTrainingPlanRequest_builder{
		Plan: plansv1.TrainingPlan_builder{Name: "Winter", StartDate: "2027-01-01", EndDate: "2027-01-31"}.Build(),
	}.Build())
	if err != nil {
		t.Fatal(err)
	}
	indoor := plansv1.CrossTrainingSport_CROSS_TRAINING_SPORT_INDOOR_CYCLING
	intervals := []*plansv1.RideBlock{
		plansv1.RideBlock_builder{Steps: []*plansv1.RideStep{plansv1.RideStep_builder{
			Kind: plansv1.RideStepKind_RIDE_STEP_KIND_WARM_UP, DurationSeconds: 600, PowerPercentFtp: 45, EndPowerPercentFtp: 70,
		}.Build()}}.Build(),
		plansv1.RideBlock_builder{Repeats: 3, Steps: []*plansv1.RideStep{
			plansv1.RideStep_builder{Kind: plansv1.RideStepKind_RIDE_STEP_KIND_RIDE, DurationSeconds: 480, PowerPercentFtp: 90, CadenceRpm: 90}.Build(),
			plansv1.RideStep_builder{Kind: plansv1.RideStepKind_RIDE_STEP_KIND_RECOVERY, DurationSeconds: 240, PowerPercentFtp: 55}.Build(),
		}}.Build(),
	}
	created, err := e.plans.CreateWorkouts(ctx, plansv1.CreateWorkoutsRequest_builder{
		PlanId: plan.GetPlan().GetId(),
		Workouts: []*plansv1.Workout{
			plansv1.Workout_builder{Date: "2027-01-02", Title: "Easy spin", CrossTraining: plansv1.CrossTrainingWorkout_builder{
				Sport: indoor, TargetDurationSeconds: 45 * 60,
			}.Build()}.Build(),
			plansv1.Workout_builder{Date: "2027-01-03", Title: "Sweet spot", CrossTraining: plansv1.CrossTrainingWorkout_builder{
				Sport: indoor, Blocks: intervals,
			}.Build()}.Build(),
		},
	}.Build())
	if err != nil {
		t.Fatalf("CreateWorkouts: %v", err)
	}
	easy, hard := created.GetWorkouts()[0], created.GetWorkouts()[1]
	if got := hard.GetCrossTraining().GetBlocks(); len(got) != 2 || got[1].GetRepeats() != 3 || got[1].GetSteps()[0].GetCadenceRpm() != 90 {
		t.Errorf("got blocks %v, want the warm-up and 3 intervals", got)
	}
	// 10 minutes of warm-up and 3 x 12 minutes.
	if got := hard.GetCrossTraining().GetTargetDurationSeconds(); got != 46*60 {
		t.Errorf("got the structured ride's duration %d s, want its steps' 2760 s", got)
	}
	if got := easy.GetCrossTraining().GetBlocks(); len(got) != 0 {
		t.Errorf("got blocks %v for the easy ride, want the default", got)
	}

	// The easy ride downloads as the default zone 2 ride for its duration,
	// the structured one with its intervals written out.
	resp, body := e.get("/workouts/"+easy.GetId()+".zwo", e.token)
	if resp.StatusCode != http.StatusOK || resp.Header.Get("Content-Disposition") != `attachment; filename="Easy-spin.zwo"` {
		t.Fatalf("got %d %q, want the Zwift workout", resp.StatusCode, resp.Header.Get("Content-Disposition"))
	}
	if !strings.Contains(string(body), `<SteadyState Duration="1800" Power="0.65" Cadence="85">`) {
		t.Errorf("got the easy ride\n%s\nwant 30 minutes at 65%% of FTP between the warm-up and cool-down", body)
	}
	if _, body := e.get("/workouts/"+hard.GetId()+".zwo", e.token); strings.Count(string(body), `Power="0.9"`) != 3 {
		t.Errorf("got\n%s\nwant 3 intervals at 90%% of FTP", body)
	}
	if resp, _ := e.get("/workouts/"+easy.GetId()+".zwo", e.otherToken); resp.StatusCode != http.StatusNotFound {
		t.Errorf("another user got %d, want 404", resp.StatusCode)
	}

	// Blocks are only for indoor rides, and steps need a duration and a
	// power.
	for name, ct := range map[string]*plansv1.CrossTrainingWorkout{
		"blocks on other cross-training": plansv1.CrossTrainingWorkout_builder{Blocks: intervals}.Build(),
		"no duration": plansv1.CrossTrainingWorkout_builder{Sport: indoor, Blocks: []*plansv1.RideBlock{plansv1.RideBlock_builder{Steps: []*plansv1.RideStep{
			plansv1.RideStep_builder{Kind: plansv1.RideStepKind_RIDE_STEP_KIND_RIDE, PowerPercentFtp: 65}.Build(),
		}}.Build()}}.Build(),
		"power too high": plansv1.CrossTrainingWorkout_builder{Sport: indoor, Blocks: []*plansv1.RideBlock{plansv1.RideBlock_builder{Steps: []*plansv1.RideStep{
			plansv1.RideStep_builder{Kind: plansv1.RideStepKind_RIDE_STEP_KIND_RIDE, DurationSeconds: 60, PowerPercentFtp: 400}.Build(),
		}}.Build()}}.Build(),
	} {
		_, err := e.plans.CreateWorkouts(ctx, plansv1.CreateWorkoutsRequest_builder{
			PlanId:   plan.GetPlan().GetId(),
			Workouts: []*plansv1.Workout{plansv1.Workout_builder{Date: "2027-01-04", Title: "Ride", CrossTraining: ct}.Build()},
		}.Build())
		if connect.CodeOf(err) != connect.CodeInvalidArgument {
			t.Errorf("%s: got %v, want an invalid argument", name, err)
		}
	}

	// A virtual ride from Zwift on Strava completes the day's ride.
	id, _, err := e.activities.UpsertActivity(ctx, e.userID, &activities.ActivitySummary{
		StravaID: 8001, Name: "Zwift - Watopia", SportType: "VirtualRide", StartTime: time.Date(2027, 1, 2, 18, 0, 0, 0, time.UTC),
		StartDateLocal: time.Date(2027, 1, 2, 0, 0, 0, 0, time.UTC), Timezone: "UTC", RawJSON: []byte("{}"),
	})
	if err != nil {
		t.Fatal(err)
	}
	got, err := e.plans.GetWorkout(ctx, plansv1.GetWorkoutRequest_builder{Id: easy.GetId()}.Build())
	if err != nil {
		t.Fatal(err)
	}
	if got.GetWorkout().GetCompletedActivityId() != store.UUIDToString(id) {
		t.Errorf("the ride is completed by %q, want the virtual ride", got.GetWorkout().GetCompletedActivityId())
	}
}
