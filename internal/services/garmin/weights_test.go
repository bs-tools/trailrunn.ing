package garmin

import (
	"reflect"
	"testing"

	"github.com/bs-tools/trailrunn.ing/internal/fit"
	"github.com/bs-tools/trailrunn.ing/internal/plans"
)

func TestSetWeights(t *testing.T) {
	t.Parallel()
	pounds := func(value float64) plans.Weight { return plans.Weight{Value: value, Unit: plans.Pounds} }
	cuffs := []plans.AddedWeight{{Equipment: plans.EquipmentAnkleWeights, Weight: pounds(2), Count: 2}}
	planned := &plans.PlannedExercise{
		Reps: 12, Weight: pounds(15), WeightEquipment: plans.EquipmentDumbbells, WeightCount: 1, AddedWeights: cuffs,
	}
	for name, test := range map[string]struct {
		recorded float64
		want     plans.Weight
		added    []plans.AddedWeight
	}{
		"the total planned":     {19, pounds(15), cuffs},
		"the main weight alone": {15, pounds(15), cuffs},
		"a heavier total":       {24, pounds(20), cuffs},
		"lighter than the rest": {3, pounds(3), nil},
	} {
		set := loggedSet(planned, fit.Set{Reps: 12, WeightKilograms: pounds(test.recorded).Kilograms(), Pounds: true})
		if set.Weight != test.want || set.WeightCount != 1 || !reflect.DeepEqual(set.AddedWeights, test.added) {
			t.Errorf("%s: got %+v, want %v with %v", name, set, test.want, test.added)
		}
	}
	// The total of two dumbbells is of both.
	pair := &plans.PlannedExercise{Reps: 8, Weight: pounds(20), WeightEquipment: plans.EquipmentDumbbells, WeightCount: 2}
	if set := loggedSet(pair, fit.Set{Reps: 8, WeightKilograms: pounds(50).Kilograms(), Pounds: true}); set.Weight != pounds(25) || set.WeightCount != 2 {
		t.Errorf("got %+v for 50 lb of two dumbbells, want 25 lb each", set)
	}
}
