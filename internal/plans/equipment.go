package plans

import (
	"cmp"
	"context"
	"encoding/json"
	"fmt"
	"slices"
	"strings"

	"github.com/bs-tools/trailrunn.ing/internal/plans/internal/gen"
	"github.com/bs-tools/trailrunn.ing/internal/store"
	"github.com/jackc/pgx/v5/pgtype"
)

// EquipmentIssue is equipment an exercise of a strength workout needs that
// the user doesn't have at home.
type EquipmentIssue struct {
	// The index of the exercise in the workout's exercises.
	ExerciseIndex int
	Equipment     Equipment
	// For a weight the user doesn't have, the closest weights of the
	// equipment they have, lighter and heavier. Nil if they don't have the
	// equipment at all.
	ClosestWeights []Weight
	Description    string
	// For a band the user doesn't have, the names of those they do.
	Bands []string
}

// equipmentNames are how descriptions name equipment, as in "needs a
// bench".
var equipmentNames = map[Equipment]string{
	"dumbbells":          "dumbbells",
	"kettlebell":         "a kettlebell",
	"barbell":            "a barbell",
	"squat_rack":         "a squat rack",
	"medicine_ball":      "a medicine ball",
	"bench":              "a bench",
	"step":               "a step or box",
	"mat":                "a mat",
	"resistance_band":    "a resistance band",
	"mini_band":          "a mini band",
	"pull_up_bar":        "a pull-up bar",
	"suspension_trainer": "a suspension trainer",
	"foam_roller":        "a foam roller",
	"sliders":            "sliders",
	"balance_board":      "a balance board",
	"jump_rope":          "a jump rope",
	"ankle_weights":      "ankle weights",
	"slant_board":        "a slant board",
	"yoga_blocks":        "yoga blocks",
	"strap":              "a stretching strap",
	"stability_ball":     "a stability ball",
}

// weightedName names weighted equipment of a weight, as in "planned with
// 10 kg dumbbells".
func weightedName(e Equipment, w Weight) string {
	switch e {
	case EquipmentDumbbells:
		return w.String() + " dumbbells"
	case EquipmentMedicineBall:
		return "a " + w.String() + " medicine ball"
	case EquipmentBarbell:
		return "a " + w.String() + " barbell"
	case EquipmentAnkleWeights:
		return w.String() + " ankle weights"
	default:
		return "a " + w.String() + " kettlebell"
	}
}

// GetHomeEquipment gets the equipment the user has at home.
func (r *Repository) GetHomeEquipment(ctx context.Context, userID pgtype.UUID) (*HomeEquipment, error) {
	rows, err := r.q.GetHomeEquipment(ctx, userID)
	if err != nil {
		return nil, fmt.Errorf("failed to get home equipment: %w", err)
	}
	return homeEquipmentFromDB(rows)
}

// SetHomeEquipment replaces the equipment the user has at home.
func (r *Repository) SetHomeEquipment(ctx context.Context, userID pgtype.UUID, equipment []OwnedEquipment) (*HomeEquipment, error) {
	data, err := json.Marshal(nonNilEquipment(equipment))
	if err != nil {
		return nil, fmt.Errorf("failed to encode home equipment: %w", err)
	}
	row, err := r.q.SetHomeEquipment(ctx, &gen.SetHomeEquipmentParams{UserID: userID, Equipment: data})
	if err != nil {
		return nil, fmt.Errorf("failed to set home equipment: %w", err)
	}
	return homeEquipmentFromDB([]*gen.HomeEquipment{row})
}

func nonNilEquipment(equipment []OwnedEquipment) []OwnedEquipment {
	if equipment == nil {
		return []OwnedEquipment{}
	}
	return equipment
}

func homeEquipmentFromDB(rows []*gen.HomeEquipment) (*HomeEquipment, error) {
	if len(rows) == 0 {
		return &HomeEquipment{}, nil
	}
	home := &HomeEquipment{UpdateTime: rows[0].UpdateTime.Time}
	if err := json.Unmarshal(rows[0].Equipment, &home.Equipment); err != nil {
		return nil, fmt.Errorf("failed to decode home equipment: %w", err)
	}
	return home, nil
}

// queueHomeEquipment queues reading the user's home equipment into home.
func queueHomeEquipment(ctx context.Context, b *store.Batch, userID pgtype.UUID, home **HomeEquipment) {
	b.Read(func(db store.Querier) error {
		rows, err := gen.New(db).GetHomeEquipment(ctx, userID)
		if err != nil {
			return err
		}
		*home, err = homeEquipmentFromDB(rows)
		return err
	})
}

// Bands returns the user's bands, from the lightest of each kind.
func (h *HomeEquipment) Bands() []Band {
	var bands []Band
	for _, e := range h.Equipment {
		bands = append(bands, e.Bands...)
	}
	return bands
}

// bandIssue returns the issue with the band of an exercise, if the user has
// listed their bands and it isn't one of them.
func bandIssue(index int, e *PlannedExercise, bands []Band) *EquipmentIssue {
	names := make([]string, len(bands))
	for i, b := range bands {
		if strings.EqualFold(b.Name, e.Band) {
			return nil
		}
		names[i] = b.Name
	}
	issue := &EquipmentIssue{
		ExerciseIndex: index,
		Equipment:     EquipmentResistanceBand,
		Bands:         names,
		Description:   fmt.Sprintf("%s is planned with the band %q, and yours are %s", e.ExerciseName, e.Band, strings.Join(names, ", ")),
	}
	if i := slices.IndexFunc(e.ExerciseEquipment, Equipment.Banded); i >= 0 {
		issue.Equipment = e.ExerciseEquipment[i]
	}
	return issue
}

// Equipment returns the equipment the exercise is done with: the exercise's
// own, with what its weights are in place of the weights it lists, if said.
func (e *PlannedExercise) Equipment() []Equipment {
	if e.WeightEquipment == "" {
		return e.ExerciseEquipment
	}
	equipment := []Equipment{e.WeightEquipment}
	for _, added := range e.AddedWeights {
		equipment = append(equipment, added.Equipment)
	}
	for _, own := range e.ExerciseEquipment {
		if !own.Weighted() {
			equipment = append(equipment, own)
		}
	}
	return equipment
}

// weightOf returns the weight of a kind of equipment the exercise is done
// with: an added one, or else the main one.
func (e *PlannedExercise) weightOf(equipment Equipment) Weight {
	for _, added := range e.AddedWeights {
		if added.Equipment == equipment {
			return added.Weight
		}
	}
	return e.Weight
}

// anyWeightOwned reports whether the plan doesn't say which of the
// exercise's weights its weight is, and the user has it in one of them: an
// exercise with a dumbbell and ankle weights doesn't need both to weigh as
// much.
func (e *PlannedExercise) anyWeightOwned(owned map[Equipment]OwnedEquipment) bool {
	return e.WeightEquipment == "" && slices.ContainsFunc(e.ExerciseEquipment, func(kind Equipment) bool {
		have, ok := owned[kind]
		return ok && kind.Weighted() && (len(have.Weights) == 0 || slices.ContainsFunc(have.Weights, e.Weight.Same))
	})
}

// EquipmentIssues returns the exercises the user lacks the equipment or the
// weights for. It returns none if the user hasn't said what they have, as
// they may have everything.
func EquipmentIssues(exercises []*PlannedExercise, home *HomeEquipment) []EquipmentIssue {
	if home == nil || home.UpdateTime.IsZero() {
		return nil
	}
	owned := map[Equipment]OwnedEquipment{}
	for _, e := range home.Equipment {
		owned[e.Equipment] = e
	}
	bands := home.Bands()
	var issues []EquipmentIssue
	for i, e := range exercises {
		// Without bands listed, the user may have any, like weights.
		checkBand := e.Band != "" && len(bands) > 0
		if checkBand {
			if issue := bandIssue(i, e, bands); issue != nil {
				issues = append(issues, *issue)
			}
		}
		weightChecked := e.anyWeightOwned(owned)
		for _, needed := range e.Equipment() {
			// The band planned is what's needed, whichever kind it is.
			if checkBand && needed.Banded() {
				continue
			}
			have, ok := owned[needed]
			if !ok {
				issues = append(issues, EquipmentIssue{
					ExerciseIndex: i,
					Equipment:     needed,
					Description:   fmt.Sprintf("%s needs %s, which you don't have at home", e.ExerciseName, equipmentNames[needed]),
				})
				continue
			}
			// Equipment without weights listed is taken to come in any
			// weight, like adjustable dumbbells.
			weight := e.weightOf(needed)
			if !needed.Weighted() || weight.Value == 0 || len(have.Weights) == 0 || weightChecked {
				continue
			}
			if slices.ContainsFunc(have.Weights, weight.Same) {
				continue
			}
			// The weight is of one of the kinds, so it's one issue.
			weightChecked = e.WeightEquipment == ""
			closest := closestWeights(weight, have.Weights)
			names := make([]string, len(closest))
			for j, w := range closest {
				names[j] = w.String()
			}
			issues = append(issues, EquipmentIssue{
				ExerciseIndex:  i,
				Equipment:      needed,
				ClosestWeights: closest,
				Description: fmt.Sprintf("%s is planned with %s, and you have %s ones", e.ExerciseName,
					weightedName(needed, weight), strings.Join(names, " and ")),
			})
		}
	}
	return issues
}

// closestWeights returns the heaviest of weights lighter than w and the
// lightest heavier, if any.
func closestWeights(w Weight, weights []Weight) []Weight {
	var lighter, heavier *Weight
	for _, other := range weights {
		switch {
		case other.Kilograms() < w.Kilograms():
			if lighter == nil || other.Kilograms() > lighter.Kilograms() {
				lighter = &other
			}
		case heavier == nil || other.Kilograms() < heavier.Kilograms():
			heavier = &other
		}
	}
	var result []Weight
	for _, c := range []*Weight{lighter, heavier} {
		if c != nil {
			result = append(result, *c)
		}
	}
	return result
}

// SortWeights sorts weights from the lightest.
func SortWeights(weights []Weight) {
	slices.SortFunc(weights, func(a, b Weight) int { return cmp.Compare(a.Kilograms(), b.Kilograms()) })
}
