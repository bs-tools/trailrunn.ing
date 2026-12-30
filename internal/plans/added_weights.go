package plans

import (
	"encoding/json"
	"fmt"
	"math"
	"strings"
)

// AddedWeight is a weight used on top of an exercise's main one, e.g. ankle
// weights with a dumbbell in one hand.
type AddedWeight struct {
	Equipment Equipment
	// Of one of them.
	Weight Weight
	// How many are used at once.
	Count int32
}

// singularWeights name one of the weights that come in pairs.
var singularWeights = map[Equipment]string{
	EquipmentDumbbells:    "dumbbell",
	EquipmentKettlebell:   "kettlebell",
	EquipmentBarbell:      "barbell",
	EquipmentMedicineBall: "medicine ball",
	EquipmentAnkleWeights: "ankle weight",
}

// String names the weights, e.g. "15 lb dumbbell" or "2 × 2 lb ankle
// weights".
func (w AddedWeight) String() string {
	name := w.Weight.String() + " " + singularWeights[w.Equipment]
	if w.Count > 1 {
		return fmt.Sprintf("%d × %ss", w.Count, name)
	}
	return name
}

// countOf returns how many of the main weight are used: as said, or one of
// those that are used alone. It returns 0 if that isn't known.
func countOf(equipment Equipment, count int32) int32 {
	if count == 0 {
		switch equipment {
		case EquipmentBarbell, EquipmentKettlebell, EquipmentMedicineBall:
			return 1
		}
	}
	return count
}

// TotalWeight returns the total of the weights an exercise is planned with,
// in the unit of the main one, e.g. 19 lb for a 15 lb dumbbell and two 2 lb
// ankle weights. If the plan doesn't say how many of the weight are used,
// it's the weight of one.
func (e *PlannedExercise) TotalWeight() Weight {
	if e.Weight.Value == 0 {
		return Weight{}
	}
	total := e.Weight.Value * float64(max(1, countOf(e.WeightEquipment, e.WeightCount)))
	for _, added := range e.AddedWeights {
		value := added.Weight.Value
		if added.Weight.Unit != e.Weight.Unit {
			value = added.Weight.Kilograms() / Weight{Value: 1, Unit: e.Weight.Unit}.Kilograms()
		}
		total += value * float64(added.Count)
	}
	return Weight{Value: math.Round(total*100) / 100, Unit: e.Weight.Unit}
}

// WeightsNote names the weights that make up an exercise's total, for
// watches, which show only the total, e.g. "15 lb dumbbell + 2 × 2 lb ankle
// weights". Empty if the total is of a single weight.
func (e *PlannedExercise) WeightsNote() string {
	if e.TotalWeight() == e.Weight {
		return ""
	}
	parts := []string{AddedWeight{Equipment: e.WeightEquipment, Weight: e.Weight, Count: e.WeightCount}.String()}
	for _, added := range e.AddedWeights {
		parts = append(parts, added.String())
	}
	return strings.Join(parts, " + ")
}

// addedWeightsToDB returns added weights as stored, empty for none.
func addedWeightsToDB(weights []AddedWeight) string {
	if len(weights) == 0 {
		return ""
	}
	data, err := json.Marshal(weights)
	if err != nil {
		// The weights are plain values, which always marshal.
		panic(fmt.Sprintf("marshaling added weights: %v", err))
	}
	return string(data)
}

// addedWeightsFromDB returns added weights from the database.
func addedWeightsFromDB(data []byte) []AddedWeight {
	if len(data) == 0 {
		return nil
	}
	var weights []AddedWeight
	if err := json.Unmarshal(data, &weights); err != nil {
		return nil
	}
	return weights
}
