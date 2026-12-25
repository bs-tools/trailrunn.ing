package plan

import (
	"fmt"

	plansv1 "github.com/bs-tools/trailrunn.ing/internal/gen/plans/v1"
	"github.com/bs-tools/trailrunn.ing/internal/plans"
	"github.com/bs-tools/trailrunn.ing/internal/services/runsteps"
)

const (
	// maxRunBlocks and maxRunSteps bound a structured run. Garmin takes 100
	// steps, counting each repeat as one too, which 50 steps in 20 blocks
	// stay within.
	maxRunBlocks = 20
	maxRunSteps  = 50
	maxRepeats   = 50
	// maxStepSeconds and maxStepMeters bound a step's duration.
	maxStepSeconds = 6 * 3600
	maxStepMeters  = 100_000
	// The heart rates and paces a target may have.
	minHeartRateBPM, maxHeartRateBPM = 40, 230
	maxThresholdOffsetBPM            = 80
	minSecondsPerKilometer           = 120
	maxSecondsPerKilometer           = 1200
	maxRunStepNotesLength            = 200
)

var (
	runStepKinds        = runsteps.Kinds
	heartRateReferences = runsteps.References
)

// runBlocksFromProto validates a run's blocks.
func runBlocksFromProto(blocks []*plansv1.RunBlock) ([]plans.RunBlock, error) {
	if len(blocks) == 0 {
		return nil, nil
	}
	if len(blocks) > maxRunBlocks {
		return nil, fmt.Errorf("blocks: at most %d are allowed", maxRunBlocks)
	}
	steps := 0
	result := make([]plans.RunBlock, len(blocks))
	for i, b := range blocks {
		repeats := int(b.GetRepeats())
		if repeats == 0 {
			repeats = 1
		}
		if repeats < 1 || repeats > maxRepeats {
			return nil, fmt.Errorf("blocks[%d]: repeats must be from 1 to %d", i, maxRepeats)
		}
		if len(b.GetSteps()) == 0 {
			return nil, fmt.Errorf("blocks[%d]: a block needs at least one step", i)
		}
		steps += len(b.GetSteps())
		if steps > maxRunSteps {
			return nil, fmt.Errorf("blocks: at most %d steps are allowed in all", maxRunSteps)
		}
		result[i].Repeats = repeats
		for j, st := range b.GetSteps() {
			step, err := runStepFromProto(st)
			if err != nil {
				return nil, fmt.Errorf("blocks[%d].steps[%d]: %w", i, j, err)
			}
			result[i].Steps = append(result[i].Steps, step)
		}
	}
	return result, nil
}

func runStepFromProto(st *plansv1.RunStep) (plans.RunStep, error) {
	kind, ok := runStepKinds[st.GetKind()]
	if !ok {
		return plans.RunStep{}, fmt.Errorf("kind is required: WARM_UP, RUN, RECOVERY, REST or COOL_DOWN")
	}
	step := plans.RunStep{Kind: kind, DurationSeconds: st.GetDurationSeconds(), DistanceMeters: st.GetDistanceMeters(), Notes: st.GetNotes()}
	switch {
	case step.DurationSeconds < 0 || step.DurationSeconds > maxStepSeconds:
		return step, fmt.Errorf("duration_seconds must be from 0 to %d", maxStepSeconds)
	case step.DistanceMeters < 0 || step.DistanceMeters > maxStepMeters:
		return step, fmt.Errorf("distance_meters must be from 0 to %d", maxStepMeters)
	case step.DurationSeconds > 0 && step.DistanceMeters > 0:
		return step, fmt.Errorf("set duration_seconds or distance_meters, not both")
	case len([]rune(step.Notes)) > maxRunStepNotesLength:
		return step, fmt.Errorf("notes must be at most %d characters", maxRunStepNotesLength)
	}
	switch st.WhichTarget() {
	case plansv1.RunStep_HeartRate_case:
		target, err := heartRateFromProto(st.GetHeartRate())
		if err != nil {
			return step, err
		}
		step.HeartRate = target
	case plansv1.RunStep_Pace_case:
		pace := st.GetPace()
		fast, slow := pace.GetFastSecondsPerKilometer(), pace.GetSlowSecondsPerKilometer()
		// A slowest pace of 0 is a ceiling only.
		if fast < minSecondsPerKilometer || fast > maxSecondsPerKilometer || slow > maxSecondsPerKilometer || (slow != 0 && slow < fast) {
			return step, fmt.Errorf("pace must be from %d to %d seconds per kilometer, fast_seconds_per_kilometer first; for a ceiling only, leave slow_seconds_per_kilometer unset", minSecondsPerKilometer, maxSecondsPerKilometer)
		}
		step.Pace = &plans.PaceTarget{FastSecondsPerKilometer: fast, SlowSecondsPerKilometer: slow}
	}
	return step, nil
}

// heartRateFromProto validates a heart rate target: a range in beats per
// minute, relative to a threshold, or of zones.
func heartRateFromProto(hr *plansv1.HeartRateTarget) (*plans.HeartRateTarget, error) {
	reference, ok := heartRateReferences[hr.GetReference()]
	if !ok {
		return nil, fmt.Errorf("heart_rate.reference is unknown")
	}
	low, high := hr.GetLowBpm(), hr.GetHighBpm()
	ceiling := hr.GetCeilingOnly()
	if lowZone, highZone := hr.GetLowZone(), hr.GetHighZone(); lowZone != 0 || highZone != 0 {
		if reference != plans.HeartRateBPM || low != 0 || high != 0 {
			return nil, fmt.Errorf("heart_rate is a range of zones or of beats per minute: set low_zone and high_zone, or low_bpm and high_bpm, not both")
		}
		if ceiling {
			if lowZone != 0 || highZone < 1 || highZone > plans.MaxHeartRateZone {
				return nil, fmt.Errorf("heart_rate up to the top of a zone is high_zone alone, from 1 to %d, with ceiling_only: leave low_zone unset", plans.MaxHeartRateZone)
			}
			return &plans.HeartRateTarget{HighZone: highZone, CeilingOnly: true}, nil
		}
		if lowZone < 1 || highZone > plans.MaxHeartRateZone || highZone < lowZone {
			return nil, fmt.Errorf("heart_rate zones must be from 1 to %d, low_zone first; for one zone, set both to it; for a ceiling only, set high_zone and ceiling_only", plans.MaxHeartRateZone)
		}
		return &plans.HeartRateTarget{LowZone: lowZone, HighZone: highZone}, nil
	}
	if ceiling {
		if low != 0 {
			return nil, fmt.Errorf("heart_rate with ceiling_only has no bottom: leave low_bpm unset")
		}
		// A bottom the checks below pass for any valid ceiling, so they check
		// the ceiling alone.
		low = min(high, minHeartRateBPM)
		if reference != plans.HeartRateBPM {
			low = min(high, 0)
		}
	}
	if high < low {
		return nil, fmt.Errorf("heart_rate.high_bpm must be at least low_bpm")
	}
	if reference == plans.HeartRateBPM && (low < minHeartRateBPM || high > maxHeartRateBPM) {
		return nil, fmt.Errorf("heart_rate must be from %d to %d bpm", minHeartRateBPM, maxHeartRateBPM)
	}
	if reference != plans.HeartRateBPM && (low < -maxThresholdOffsetBPM || high > maxThresholdOffsetBPM) {
		return nil, fmt.Errorf("heart_rate relative to a threshold must be within %d bpm of it", maxThresholdOffsetBPM)
	}
	if ceiling {
		return &plans.HeartRateTarget{Reference: reference, HighBPM: high, CeilingOnly: true}, nil
	}
	return &plans.HeartRateTarget{Reference: reference, LowBPM: low, HighBPM: high}, nil
}
