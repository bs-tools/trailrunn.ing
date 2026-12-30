package plans

import (
	"strings"
	"testing"
	"time"
)

func TestBarbellEquipmentIssues(t *testing.T) {
	t.Parallel()
	lb := func(v float64) Weight { return Weight{Value: v, Unit: Pounds} }
	deadlift := func(w Weight) *PlannedExercise {
		return &PlannedExercise{ExerciseName: "Romanian deadlift", ExerciseEquipment: []Equipment{EquipmentBarbell}, Weight: w}
	}
	// An adjustable barbell comes in steps, which planned weights must
	// match, like a kettlebell's.
	adjustable := &HomeEquipment{UpdateTime: time.Now(), Equipment: []OwnedEquipment{
		{Equipment: EquipmentBarbell, Weights: []Weight{lb(20), lb(30), lb(40), lb(50), lb(60)}},
	}}
	if issues := EquipmentIssues([]*PlannedExercise{deadlift(lb(50))}, adjustable); len(issues) != 0 {
		t.Errorf("got issues %+v for a weight the barbell sets to, want none", issues)
	}
	issues := EquipmentIssues([]*PlannedExercise{deadlift(lb(55))}, adjustable)
	if len(issues) != 1 || len(issues[0].ClosestWeights) != 2 || issues[0].ClosestWeights[0] != lb(50) || issues[0].ClosestWeights[1] != lb(60) ||
		!strings.Contains(issues[0].Description, "a 55 lb barbell") {
		t.Errorf("got issues %+v, want 55 lb missing, between 50 and 60 lb", issues)
	}
	// A bar with plates has no weights listed, and loads to any weight.
	plates := &HomeEquipment{UpdateTime: time.Now(), Equipment: []OwnedEquipment{{Equipment: EquipmentBarbell}}}
	if issues := EquipmentIssues([]*PlannedExercise{deadlift(lb(55))}, plates); len(issues) != 0 {
		t.Errorf("got issues %+v for a bar with plates, want none", issues)
	}
}

func TestAnkleWeightEquipmentIssues(t *testing.T) {
	t.Parallel()
	lb := func(v float64) Weight { return Weight{Value: v, Unit: Pounds} }
	abduction := func(w Weight) *PlannedExercise {
		return &PlannedExercise{
			ExerciseName: "Side-lying hip abduction", ExerciseEquipment: []Equipment{Equipment("mat"), EquipmentAnkleWeights}, Weight: w,
		}
	}
	// Adjustable cuffs take pouches out, in fixed steps, like a
	// kettlebell's.
	cuffs := &HomeEquipment{UpdateTime: time.Now(), Equipment: []OwnedEquipment{
		{Equipment: Equipment("mat")},
		{Equipment: EquipmentAnkleWeights, Weights: []Weight{lb(1), lb(2), lb(3), lb(4), lb(5)}},
	}}
	if issues := EquipmentIssues([]*PlannedExercise{abduction(lb(2))}, cuffs); len(issues) != 0 {
		t.Errorf("got issues %+v for a load the cuffs set to, want none", issues)
	}
	issues := EquipmentIssues([]*PlannedExercise{abduction(lb(2.5))}, cuffs)
	if len(issues) != 1 || len(issues[0].ClosestWeights) != 2 || issues[0].ClosestWeights[0] != lb(2) || issues[0].ClosestWeights[1] != lb(3) ||
		!strings.Contains(issues[0].Description, "2.5 lb ankle weights") {
		t.Errorf("got issues %+v, want 2.5 lb missing, between 2 and 3 lb", issues)
	}
	// Cuffs without weights listed are taken as any weight.
	anyWeight := &HomeEquipment{UpdateTime: time.Now(), Equipment: []OwnedEquipment{{Equipment: Equipment("mat")}, {Equipment: EquipmentAnkleWeights}}}
	if issues := EquipmentIssues([]*PlannedExercise{abduction(lb(2.5))}, anyWeight); len(issues) != 0 {
		t.Errorf("got issues %+v for cuffs without weights, want none", issues)
	}
}

func TestWeightEquipmentIssues(t *testing.T) {
	t.Parallel()
	kettlebells := &HomeEquipment{
		UpdateTime: time.Now(),
		Equipment:  []OwnedEquipment{{Equipment: EquipmentKettlebell, Weights: []Weight{{Value: 16, Unit: Kilograms}}}},
	}
	planned := func(weight Equipment, own ...Equipment) []*PlannedExercise {
		return []*PlannedExercise{{
			ExerciseName: "Goblet squat", ExerciseEquipment: own,
			Weight: Weight{Value: 16, Unit: Kilograms}, WeightEquipment: weight,
		}}
	}
	// The plan's kettlebell takes the place of the exercise's dumbbells.
	if issues := EquipmentIssues(planned(EquipmentKettlebell, EquipmentDumbbells), kettlebells); len(issues) != 0 {
		t.Errorf("got issues %v with the planned kettlebell at home", issues)
	}
	// What the plan needs is checked, though the exercise lists nothing.
	if issues := EquipmentIssues(planned(EquipmentDumbbells), kettlebells); len(issues) != 1 || issues[0].Equipment != EquipmentDumbbells {
		t.Errorf("got issues %v, want the dumbbells", issues)
	}
}
