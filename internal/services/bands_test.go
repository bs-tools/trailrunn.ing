package services_test

import (
	"testing"

	"connectrpc.com/connect/v2"
	plansv1 "github.com/bs-tools/trailrunn.ing/internal/gen/plans/v1"
	"google.golang.org/protobuf/types/known/fieldmaskpb"
)

func TestBands(t *testing.T) {
	t.Parallel()
	e := newEnv(t)
	ctx := t.Context()

	exercises, err := e.exercises.CreateExercises(ctx, plansv1.CreateExercisesRequest_builder{
		Exercises: []*plansv1.Exercise{plansv1.Exercise_builder{
			Name: "Lateral band walk", Equipment: []plansv1.Equipment{plansv1.Equipment_EQUIPMENT_MINI_BAND},
		}.Build()},
	}.Build())
	if err != nil {
		t.Fatal(err)
	}
	walkID := exercises.GetExercises()[0].GetId()
	plan, err := e.plans.CreateTrainingPlan(ctx, plansv1.CreateTrainingPlanRequest_builder{
		Plan: plansv1.TrainingPlan_builder{Name: "Bands", StartDate: "2026-11-02", EndDate: "2026-11-30"}.Build(),
	}.Build())
	if err != nil {
		t.Fatal(err)
	}
	// The logs keep the weights on top of the main one too.
	ankles := []*plansv1.AddedWeight{plansv1.AddedWeight_builder{
		Equipment: plansv1.Equipment_EQUIPMENT_ANKLE_WEIGHTS, Weight: pounds(3), Count: 2,
	}.Build()}
	strength := func(band string) *plansv1.StrengthWorkout {
		return plansv1.StrengthWorkout_builder{Exercises: []*plansv1.PlannedExercise{
			plansv1.PlannedExercise_builder{
				ExerciseId: walkID, Sets: 2, Reps: 12, Band: band,
				Weight: pounds(10), WeightEquipment: plansv1.Equipment_EQUIPMENT_DUMBBELLS, WeightCount: 1, AddedWeights: ankles,
			}.Build(),
		}}.Build()
	}
	setHome := func(equipment plansv1.Equipment, bands ...*plansv1.Band) (*plansv1.SetHomeEquipmentResponse, error) {
		return e.exercises.SetHomeEquipment(ctx, plansv1.SetHomeEquipmentRequest_builder{
			Equipment: []*plansv1.OwnedEquipment{
				plansv1.OwnedEquipment_builder{Equipment: equipment, Bands: bands}.Build(),
				plansv1.OwnedEquipment_builder{Equipment: plansv1.Equipment_EQUIPMENT_DUMBBELLS}.Build(),
				plansv1.OwnedEquipment_builder{Equipment: plansv1.Equipment_EQUIPMENT_ANKLE_WEIGHTS}.Build(),
			},
		}.Build())
	}
	green := plansv1.Band_builder{Name: "Green"}.Build()
	red := plansv1.Band_builder{Name: "Red", Resistance: pounds(15), MaxResistance: pounds(35)}.Build()

	// Without bands listed, any band is taken to be at home.
	if _, err := setHome(plansv1.Equipment_EQUIPMENT_MINI_BAND); err != nil {
		t.Fatal(err)
	}
	workouts, err := e.plans.CreateWorkouts(ctx, plansv1.CreateWorkoutsRequest_builder{
		PlanId:   plan.GetPlan().GetId(),
		Workouts: []*plansv1.Workout{plansv1.Workout_builder{Date: "2026-11-05", Strength: strength("Blue")}.Build()},
	}.Build())
	if err != nil {
		t.Fatal(err)
	}
	workout := workouts.GetWorkouts()[0]
	if got := workout.GetStrength(); got.GetExercises()[0].GetBand() != "Blue" || len(got.GetEquipmentIssues()) != 0 {
		t.Errorf("got %v, want the blue band without issues", got)
	}

	// Bands keep the order given, which is from the lightest.
	home, err := setHome(plansv1.Equipment_EQUIPMENT_MINI_BAND, green, red)
	if err != nil {
		t.Fatalf("SetHomeEquipment with bands: %v", err)
	}
	if got := home.GetEquipment()[1].GetBands(); len(got) != 2 || got[0].GetName() != "Green" || got[0].HasResistance() ||
		got[1].GetResistance().GetValue() != 15 || got[1].GetMaxResistance().GetValue() != 35 {
		t.Errorf("unexpected bands %v", got)
	}
	for name, bands := range map[string][]*plansv1.Band{
		"no name":             {plansv1.Band_builder{Resistance: pounds(5)}.Build()},
		"same name":           {green, plansv1.Band_builder{Name: "green "}.Build()},
		"max without a least": {plansv1.Band_builder{Name: "Red", MaxResistance: pounds(5)}.Build()},
		"max below the least": {plansv1.Band_builder{Name: "Red", Resistance: pounds(10), MaxResistance: pounds(5)}.Build()},
	} {
		if _, err := setHome(plansv1.Equipment_EQUIPMENT_MINI_BAND, bands...); connect.CodeOf(err) != connect.CodeInvalidArgument {
			t.Errorf("%s: got %v, want an invalid argument", name, err)
		}
	}
	_, err = setHome(plansv1.Equipment_EQUIPMENT_BENCH, green)
	wantCode(t, err, connect.CodeInvalidArgument)

	// A band the user doesn't have is an issue, which lists those they do.
	got, err := e.plans.GetWorkout(ctx, plansv1.GetWorkoutRequest_builder{Id: workout.GetId()}.Build())
	if err != nil {
		t.Fatal(err)
	}
	if issues := got.GetWorkout().GetStrength().GetEquipmentIssues(); len(issues) != 1 ||
		issues[0].GetEquipment() != plansv1.Equipment_EQUIPMENT_MINI_BAND || len(issues[0].GetBands()) != 2 {
		t.Errorf("got issues %v, want one with the two bands", issues)
	}
	updated, err := e.plans.UpdateWorkout(ctx, plansv1.UpdateWorkoutRequest_builder{
		Workout:    plansv1.Workout_builder{Id: workout.GetId(), Strength: strength("green")}.Build(),
		UpdateMask: &fieldmaskpb.FieldMask{Paths: []string{"strength"}},
	}.Build())
	if err != nil {
		t.Fatal(err)
	}
	if issues := updated.GetWorkout().GetStrength().GetEquipmentIssues(); len(issues) != 0 {
		t.Errorf("got issues %v with a band the user has", issues)
	}

	// The history has the band of each set, and the one planned.
	if _, err := e.plans.SetStrengthLog(ctx, plansv1.SetStrengthLogRequest_builder{
		WorkoutId: workout.GetId(),
		Log: plansv1.StrengthLog_builder{Exercises: []*plansv1.LoggedExercise{
			plansv1.LoggedExercise_builder{ExerciseId: walkID, Sets: []*plansv1.LoggedSet{
				plansv1.LoggedSet_builder{Reps: 12, Band: "Green", Effort: plansv1.ExerciseEffort_EXERCISE_EFFORT_TOO_EASY}.Build(),
				plansv1.LoggedSet_builder{
					Reps: 10, Band: "Red", AddedWeights: ankles,
					Weight: pounds(15), WeightEquipment: plansv1.Equipment_EQUIPMENT_KETTLEBELL, WeightCount: 1,
				}.Build(),
			}}.Build(),
		}}.Build(),
	}.Build()); err != nil {
		t.Fatalf("SetStrengthLog: %v", err)
	}
	history, err := e.exercises.ListExerciseHistory(ctx, plansv1.ListExerciseHistoryRequest_builder{ExerciseIds: []string{walkID}}.Build())
	if err != nil {
		t.Fatal(err)
	}
	if len(history.GetEntries()) != 1 {
		t.Fatalf("got %d entries, want 1", len(history.GetEntries()))
	}
	entry := history.GetEntries()[0]
	if planned, sets := entry.GetPlanned().GetAddedWeights(), entry.GetLogged().GetSets(); len(planned) != 1 ||
		len(sets[0].GetAddedWeights()) != 0 || len(sets[1].GetAddedWeights()) != 1 || sets[1].GetAddedWeights()[0].GetCount() != 2 ||
		entry.GetPlanned().GetWeightCount() != 1 || sets[1].GetWeightCount() != 1 || sets[1].GetWeightEquipment() != plansv1.Equipment_EQUIPMENT_KETTLEBELL {
		t.Errorf("got history %v, want ankle weights planned and in the second set", entry)
	}
	if sets := entry.GetLogged().GetSets(); entry.GetPlanned().GetBand() != "green" || len(sets) != 2 || sets[0].GetBand() != "Green" || sets[1].GetBand() != "Red" {
		t.Errorf("unexpected history %v", entry)
	}
}
