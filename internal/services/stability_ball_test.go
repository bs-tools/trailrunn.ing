package services_test

import (
	"strings"
	"testing"

	plansv1 "github.com/bs-tools/trailrunn.ing/internal/gen/plans/v1"
)

func TestStabilityBall(t *testing.T) {
	t.Parallel()
	e := newEnv(t)
	ctx := t.Context()

	exercises, err := e.exercises.CreateExercises(ctx, plansv1.CreateExercisesRequest_builder{
		Exercises: []*plansv1.Exercise{plansv1.Exercise_builder{
			Name: "Hamstring curl on a ball", Equipment: []plansv1.Equipment{plansv1.Equipment_EQUIPMENT_STABILITY_BALL},
		}.Build()},
	}.Build())
	if err != nil {
		t.Fatalf("CreateExercises: %v", err)
	}
	plan, err := e.plans.CreateTrainingPlan(ctx, plansv1.CreateTrainingPlanRequest_builder{
		Plan: plansv1.TrainingPlan_builder{Name: "Ball", StartDate: "2026-11-02", EndDate: "2026-11-30"}.Build(),
	}.Build())
	if err != nil {
		t.Fatal(err)
	}
	workouts, err := e.plans.CreateWorkouts(ctx, plansv1.CreateWorkoutsRequest_builder{
		PlanId: plan.GetPlan().GetId(),
		Workouts: []*plansv1.Workout{plansv1.Workout_builder{
			Date: "2026-11-05",
			Strength: plansv1.StrengthWorkout_builder{Exercises: []*plansv1.PlannedExercise{
				plansv1.PlannedExercise_builder{ExerciseId: exercises.GetExercises()[0].GetId(), Sets: 3, Reps: 10}.Build(),
			}}.Build(),
		}.Build()},
	}.Build())
	if err != nil {
		t.Fatal(err)
	}
	issues := func(equipment *plansv1.OwnedEquipment) []*plansv1.EquipmentIssue {
		t.Helper()
		if _, err := e.exercises.SetHomeEquipment(ctx, plansv1.SetHomeEquipmentRequest_builder{
			Equipment: []*plansv1.OwnedEquipment{equipment},
		}.Build()); err != nil {
			t.Fatalf("SetHomeEquipment: %v", err)
		}
		got, err := e.plans.GetWorkout(ctx, plansv1.GetWorkoutRequest_builder{Id: workouts.GetWorkouts()[0].GetId()}.Build())
		if err != nil {
			t.Fatal(err)
		}
		return got.GetWorkout().GetStrength().GetEquipmentIssues()
	}

	// A medicine ball isn't one to put the feet on.
	got := issues(plansv1.OwnedEquipment_builder{Equipment: plansv1.Equipment_EQUIPMENT_MEDICINE_BALL}.Build())
	if len(got) != 1 || got[0].GetEquipment() != plansv1.Equipment_EQUIPMENT_STABILITY_BALL ||
		!strings.Contains(got[0].GetDescription(), "needs a stability ball") {
		t.Errorf("got issues %v, want the stability ball", got)
	}
	if got := issues(plansv1.OwnedEquipment_builder{
		Equipment: plansv1.Equipment_EQUIPMENT_STABILITY_BALL, Notes: "65 cm",
	}.Build()); len(got) != 0 {
		t.Errorf("got issues %v with a ball at home, want none", got)
	}
	home, err := e.exercises.GetHomeEquipment(ctx, &plansv1.GetHomeEquipmentRequest{})
	if err != nil {
		t.Fatal(err)
	}
	if got := home.GetEquipment(); len(got) != 1 || got[0].GetEquipment() != plansv1.Equipment_EQUIPMENT_STABILITY_BALL || got[0].GetNotes() != "65 cm" {
		t.Errorf("got home equipment %v, want the ball with its note", got)
	}
}
