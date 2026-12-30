package plan

import (
	"context"
	"fmt"
	"slices"

	"connectrpc.com/connect/v2"
	"github.com/bs-tools/trailrunn.ing/internal/authn"
	plansv1 "github.com/bs-tools/trailrunn.ing/internal/gen/plans/v1"
	"github.com/bs-tools/trailrunn.ing/internal/plans"
	"github.com/bs-tools/trailrunn.ing/internal/store"
	"github.com/jackc/pgx/v5/pgtype"
)

func (s *Service) SetStrengthLog(ctx context.Context, req *plansv1.SetStrengthLogRequest) (*plansv1.SetStrengthLogResponse, error) {
	userID, workout, err := s.getStrengthWorkout(ctx, req.GetWorkoutId())
	if err != nil {
		return nil, err
	}
	log, err := strengthLogFromProto(req.GetLog())
	if err != nil {
		return nil, err
	}
	ids := make([]pgtype.UUID, len(log.Exercises))
	for i, e := range log.Exercises {
		ids[i] = e.ExerciseID
	}
	exercises, err := s.plans.FindExercises(ctx, userID, ids)
	if err != nil {
		return nil, s.toConnectError(ctx, err, "failed to check exercises")
	}
	for i, e := range log.Exercises {
		if exercises[e.ExerciseID] == nil {
			return nil, invalidArgument("exercises[%d]: exercise %s does not exist", i, store.UUIDToString(e.ExerciseID))
		}
		if !exercises[e.ExerciseID].EachSide && slices.ContainsFunc(e.Sets, func(set plans.LoggedSet) bool {
			return set.LeftReps > 0 || set.LeftHoldSeconds > 0
		}) {
			return nil, invalidArgument("exercises[%d]: %s isn't done on each side, so its sets can't have left_reps or left_hold_seconds",
				i, exercises[e.ExerciseID].Name)
		}
	}
	if err := s.plans.SetStrengthLog(ctx, userID, workout, log); err != nil {
		return nil, s.toConnectError(ctx, err, "failed to save strength log")
	}
	// The activity may have synced before the workout was done, e.g. when
	// the log is saved after the watch's activity.
	if !workout.CompletedActivityID.Valid {
		if err := s.activities.LinkWorkouts(ctx, userID); err != nil {
			s.report.Report(ctx, "Failed to link a strength workout to its activity, leaving it to the next sync", err)
		}
	}
	updated, err := s.plans.GetWorkout(ctx, userID, workout.ID)
	if err != nil {
		return nil, s.toConnectError(ctx, err, "failed to get workout")
	}
	return plansv1.SetStrengthLogResponse_builder{Workout: s.workoutProto(updated)}.Build(), nil
}

func (s *Service) DeleteStrengthLog(ctx context.Context, req *plansv1.DeleteStrengthLogRequest) (*plansv1.DeleteStrengthLogResponse, error) {
	userID, ok := authn.GetUserID(ctx)
	if !ok {
		return nil, connect.NewError(connect.CodeUnauthenticated, "")
	}
	workoutID, err := store.StringToUUID(req.GetWorkoutId())
	if err != nil {
		return nil, invalidArgument("invalid workout ID: %v", err)
	}
	if err := s.plans.DeleteStrengthLog(ctx, userID, workoutID); err != nil {
		return nil, s.toConnectError(ctx, err, "failed to delete strength log")
	}
	return plansv1.DeleteStrengthLogResponse_builder{}.Build(), nil
}

// getStrengthWorkout gets one of the authenticated user's strength workouts
// by ID.
func (s *Service) getStrengthWorkout(ctx context.Context, id string) (pgtype.UUID, *plans.Workout, error) {
	userID, ok := authn.GetUserID(ctx)
	if !ok {
		return pgtype.UUID{}, nil, connect.NewError(connect.CodeUnauthenticated, "")
	}
	workoutID, err := store.StringToUUID(id)
	if err != nil {
		return pgtype.UUID{}, nil, invalidArgument("invalid workout ID: %v", err)
	}
	workout, err := s.plans.GetWorkout(ctx, userID, workoutID)
	if err != nil {
		return pgtype.UUID{}, nil, s.toConnectError(ctx, err, "failed to get workout")
	}
	if workout.Type != plans.WorkoutTypeStrength {
		return pgtype.UUID{}, nil, connect.NewError(connect.CodeFailedPrecondition, fmt.Sprintf("workout %s is not a strength workout; only strength workouts have logs", id))
	}
	return userID, workout, nil
}

// checkLoggedUnchanged refuses changes to what a logged strength workout
// planned, its exercises and groups, or to its kind, which would hide its
// log: the plan would silently stop matching what was done.
func checkLoggedUnchanged(existing, updated *plans.Workout) error {
	if existing.Type != plans.WorkoutTypeStrength || existing.Log == nil {
		return nil
	}
	if updated.Type != plans.WorkoutTypeStrength {
		return connect.NewError(connect.CodeFailedPrecondition,
			"the strength workout was already done and logged, and making it another kind of workout would hide its log; "+
				"create a new workout instead, or set allow_logged_changes if the user asked for exactly this")
	}
	if !slices.EqualFunc(existing.Exercises, updated.Exercises, samePlannedExercise) {
		return connect.NewError(connect.CodeFailedPrecondition,
			"the strength workout was already done and logged, so changing its exercises or groups would make the plan differ from what was done; "+
				"plan the change in a new workout instead, or set allow_logged_changes if the user asked to correct this one")
	}
	return nil
}

// samePlannedExercise reports whether two planned exercises are planned
// the same, ignoring what's read with them from the exercise library.
func samePlannedExercise(a, b *plans.PlannedExercise) bool {
	return a.ExerciseID == b.ExerciseID &&
		a.Group == b.Group &&
		a.GroupKind == b.GroupKind &&
		a.Sets == b.Sets &&
		a.Reps == b.Reps &&
		a.HoldSeconds == b.HoldSeconds &&
		a.LeftReps == b.LeftReps &&
		a.LeftHoldSeconds == b.LeftHoldSeconds &&
		a.Weight == b.Weight &&
		a.WeightEquipment == b.WeightEquipment &&
		a.WeightCount == b.WeightCount &&
		a.Band == b.Band &&
		slices.Equal(a.AddedWeights, b.AddedWeights) &&
		a.RestSeconds == b.RestSeconds &&
		a.Tempo == b.Tempo &&
		a.TargetEffort == b.TargetEffort &&
		a.Notes == b.Notes
}
