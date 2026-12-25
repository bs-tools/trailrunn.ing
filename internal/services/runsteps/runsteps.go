// Package runsteps converts the steps of structured runs to the API, for
// the services that show them: the plan service's workouts, and the
// activity service's laps matched to the steps they were.
package runsteps

import (
	plansv1 "github.com/bs-tools/trailrunn.ing/internal/gen/plans/v1"
	"github.com/bs-tools/trailrunn.ing/internal/plans"
)

// Kinds are the API's run step kinds and the stored ones.
var Kinds = map[plansv1.RunStepKind]plans.RunStepKind{
	plansv1.RunStepKind_RUN_STEP_KIND_WARM_UP:   plans.RunStepWarmUp,
	plansv1.RunStepKind_RUN_STEP_KIND_RUN:       plans.RunStepRun,
	plansv1.RunStepKind_RUN_STEP_KIND_RECOVERY:  plans.RunStepRecovery,
	plansv1.RunStepKind_RUN_STEP_KIND_REST:      plans.RunStepRest,
	plansv1.RunStepKind_RUN_STEP_KIND_COOL_DOWN: plans.RunStepCoolDown,
}

// References are the API's heart rate references and the stored ones.
var References = map[plansv1.HeartRateReference]plans.HeartRateReference{
	plansv1.HeartRateReference_HEART_RATE_REFERENCE_UNSPECIFIED:         plans.HeartRateBPM,
	plansv1.HeartRateReference_HEART_RATE_REFERENCE_AEROBIC_THRESHOLD:   plans.HeartRateAerobicThreshold,
	plansv1.HeartRateReference_HEART_RATE_REFERENCE_ANAEROBIC_THRESHOLD: plans.HeartRateAnaerobicThreshold,
}

// HeartRateToProto converts a heart rate target, nil for none.
func HeartRateToProto(t *plans.HeartRateTarget) *plansv1.HeartRateTarget {
	if t == nil {
		return nil
	}
	return plansv1.HeartRateTarget_builder{
		Reference:   referenceToProto(t.Reference),
		LowBpm:      t.LowBPM,
		HighBpm:     t.HighBPM,
		LowZone:     t.LowZone,
		HighZone:    t.HighZone,
		CeilingOnly: t.CeilingOnly,
	}.Build()
}

// StepToProto converts a step of a run.
func StepToProto(st plans.RunStep) *plansv1.RunStep {
	sb := plansv1.RunStep_builder{
		Kind:            kindToProto(st.Kind),
		DurationSeconds: st.DurationSeconds,
		DistanceMeters:  st.DistanceMeters,
		Notes:           st.Notes,
	}
	sb.HeartRate = HeartRateToProto(st.HeartRate)
	if st.Pace != nil {
		sb.Pace = plansv1.PaceTarget_builder{
			FastSecondsPerKilometer: st.Pace.FastSecondsPerKilometer,
			SlowSecondsPerKilometer: st.Pace.SlowSecondsPerKilometer,
		}.Build()
	}
	return sb.Build()
}

// BlocksToProto converts a run's blocks.
func BlocksToProto(blocks []plans.RunBlock) []*plansv1.RunBlock {
	result := make([]*plansv1.RunBlock, len(blocks))
	for i, b := range blocks {
		steps := make([]*plansv1.RunStep, len(b.Steps))
		for j, st := range b.Steps {
			steps[j] = StepToProto(st)
		}
		result[i] = plansv1.RunBlock_builder{Repeats: int32(b.Repeats), Steps: steps}.Build()
	}
	return result
}

func kindToProto(kind plans.RunStepKind) plansv1.RunStepKind {
	for k, v := range Kinds {
		if v == kind {
			return k
		}
	}
	return plansv1.RunStepKind_RUN_STEP_KIND_UNSPECIFIED
}

func referenceToProto(reference plans.HeartRateReference) plansv1.HeartRateReference {
	for k, v := range References {
		if v == reference {
			return k
		}
	}
	return plansv1.HeartRateReference_HEART_RATE_REFERENCE_UNSPECIFIED
}
