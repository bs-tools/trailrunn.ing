package activity

import (
	"context"
	"errors"
	"math"

	"github.com/bs-tools/trailrunn.ing/internal/activities"
	activitiesv1 "github.com/bs-tools/trailrunn.ing/internal/gen/activities/v1"
	"github.com/bs-tools/trailrunn.ing/internal/lactate"
	"github.com/bs-tools/trailrunn.ing/internal/plans"
	"github.com/bs-tools/trailrunn.ing/internal/services/runsteps"
	"github.com/bs-tools/trailrunn.ing/internal/store"
	"github.com/jackc/pgx/v5/pgtype"
)

// WorkoutRepository gets the planned workout an activity completed, to
// match its laps with the steps of a structured run.
type WorkoutRepository interface {
	GetWorkoutByActivity(ctx context.Context, userID, activityID pgtype.UUID) (*plans.Workout, error)
}

// splitMeters is the length of the splits.
const splitMeters = 1000

var lapIntensities = map[activities.LapIntensity]activitiesv1.LapIntensity{
	activities.LapIntensityUnknown:  activitiesv1.LapIntensity_LAP_INTENSITY_UNSPECIFIED,
	activities.LapIntensityActive:   activitiesv1.LapIntensity_LAP_INTENSITY_ACTIVE,
	activities.LapIntensityRest:     activitiesv1.LapIntensity_LAP_INTENSITY_REST,
	activities.LapIntensityWarmUp:   activitiesv1.LapIntensity_LAP_INTENSITY_WARM_UP,
	activities.LapIntensityCoolDown: activitiesv1.LapIntensity_LAP_INTENSITY_COOL_DOWN,
	activities.LapIntensityRecovery: activitiesv1.LapIntensity_LAP_INTENSITY_RECOVERY,
	activities.LapIntensityInterval: activitiesv1.LapIntensity_LAP_INTENSITY_INTERVAL,
}

// plannedWorkout gets the workout an activity completed, nil if none did.
func (s *Service) plannedWorkout(ctx context.Context, userID, activityID pgtype.UUID) (*plans.Workout, error) {
	if s.workouts == nil {
		return nil, nil
	}
	w, err := s.workouts.GetWorkoutByActivity(ctx, userID, activityID)
	if errors.Is(err, store.ErrNotFound) {
		return nil, nil
	}
	return w, err
}

// RunSteps returns the steps of a structured run in the order they're run,
// each block's steps as many times as it's repeated.
func RunSteps(blocks []plans.RunBlock) []plans.RunStep {
	var steps []plans.RunStep
	for _, b := range blocks {
		for range max(b.Repeats, 1) {
			steps = append(steps, b.Steps...)
		}
	}
	return steps
}

// MatchSteps returns the step of a structured run each of an activity's
// laps was, or nil if they don't match. A watch following the run ends a
// lap at each step, so the laps match the steps one to one, with possibly
// one more lap after the end, until the watch was stopped. Other laps, like
// one each kilometer, can't be matched.
func MatchSteps(laps int, steps []plans.RunStep) []plans.RunStep {
	if len(steps) == 0 || (laps != len(steps) && laps != len(steps)+1) {
		return nil
	}
	return steps
}

// lapsToProto converts an activity's laps, with what its streams say of
// each, if it has them, and the step of the planned run each was, if they
// match.
func lapsToProto(laps []activities.Lap, analyzer *activities.Analyzer, steps []plans.RunStep, t lactate.HeartRateThresholds) []*activitiesv1.ActivityLap {
	steps = MatchSteps(len(laps), steps)
	result := make([]*activitiesv1.ActivityLap, len(laps))
	for i, l := range laps {
		b := activitiesv1.ActivityLap_builder{
			StartSeconds:        int32(l.StartOffset.Seconds()),
			ElapsedTimeSeconds:  int32(math.Round(l.ElapsedTime.Seconds())),
			MovingTimeSeconds:   int32(math.Round(l.MovingTime.Seconds())),
			DistanceMeters:      l.DistanceMeters,
			AverageSpeedMps:     l.AverageSpeedMPS,
			MaxSpeedMps:         l.MaxSpeedMPS,
			AverageHeartrateBpm: l.AverageHeartRateBPM,
			MaxHeartrateBpm:     l.MaxHeartRateBPM,
			ElevationGainMeters: l.ElevationGainMeters,
			ElevationLossMeters: l.ElevationLossMeters,
			Intensity:           lapIntensities[l.Intensity],
		}
		if analyzer != nil {
			start := l.StartOffset.Seconds()
			st := analyzer.Stretch(start, start+l.ElapsedTime.Seconds())
			b.StartDistanceMeters = round(st.StartDistanceMeters, 1)
			b.GradeAdjustedSpeedMps = round(st.GradeAdjustedSpeedMPS, 3)
			// Strava doesn't say how much a lap descended.
			if l.ElevationLossMeters == 0 {
				b.ElevationLossMeters = round(st.ElevationLossMeters, 1)
			}
			if l.ElevationGainMeters == 0 {
				b.ElevationGainMeters = round(st.ElevationGainMeters, 1)
			}
			if b.AverageSpeedMps == 0 {
				b.AverageSpeedMps = round(st.AverageSpeedMPS, 3)
			}
		}
		if i < len(steps) {
			step := steps[i]
			b.PlannedStep = runsteps.StepToProto(step)
			if step.HeartRate != nil {
				if low, high, ok := step.HeartRate.Resolve(t.AerobicBPM, t.AnaerobicBPM, t.MaxBPM); ok {
					b.TargetLowHeartRateBpm, b.TargetHighHeartRateBpm = low, high
				}
			}
		}
		result[i] = b.Build()
	}
	return result
}

// splitsToProto converts an activity's splits.
func splitsToProto(splits []activities.Stretch) []*activitiesv1.ActivitySplit {
	result := make([]*activitiesv1.ActivitySplit, len(splits))
	for i, st := range splits {
		result[i] = activitiesv1.ActivitySplit_builder{
			StartSeconds:          int32(math.Round(st.StartSeconds)),
			ElapsedTimeSeconds:    int32(math.Round(st.ElapsedSeconds)),
			MovingTimeSeconds:     int32(math.Round(st.MovingSeconds)),
			DistanceMeters:        round(st.DistanceMeters, 1),
			StartDistanceMeters:   round(st.StartDistanceMeters, 1),
			AverageSpeedMps:       round(st.AverageSpeedMPS, 3),
			GradeAdjustedSpeedMps: round(st.GradeAdjustedSpeedMPS, 3),
			AverageHeartrateBpm:   round(st.AverageHeartRateBPM, 1),
			ElevationGainMeters:   round(st.ElevationGainMeters, 1),
			ElevationLossMeters:   round(st.ElevationLossMeters, 1),
		}.Build()
	}
	return result
}

// round rounds a value to decimals, so responses don't carry noise digits.
func round(v float64, decimals int) float64 {
	scale := math.Pow(10, float64(decimals))
	return math.Round(v*scale) / scale
}

// hasHeartRateTarget reports whether any step has a heart rate target, so
// the user's thresholds are only read when needed.
func hasHeartRateTarget(steps []plans.RunStep) bool {
	for _, st := range steps {
		if st.HeartRate != nil {
			return true
		}
	}
	return false
}
