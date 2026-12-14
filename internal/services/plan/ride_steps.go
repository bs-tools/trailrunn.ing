package plan

import (
	"fmt"

	plansv1 "github.com/bs-tools/trailrunn.ing/internal/gen/plans/v1"
	"github.com/bs-tools/trailrunn.ing/internal/plans"
)

const (
	// minRideStepSeconds is the shortest step of a ride: trainer apps take
	// a few seconds to change the resistance.
	minRideStepSeconds = 10
	// The powers, in percent of FTP, and cadences a step may have.
	minPowerPercentFTP, maxPowerPercentFTP = 20, 200
	minCadenceRPM, maxCadenceRPM           = 40, 140
)

var rideStepKinds = map[plansv1.RideStepKind]plans.RideStepKind{
	plansv1.RideStepKind_RIDE_STEP_KIND_WARM_UP:   plans.RideStepWarmUp,
	plansv1.RideStepKind_RIDE_STEP_KIND_RIDE:      plans.RideStepRide,
	plansv1.RideStepKind_RIDE_STEP_KIND_RECOVERY:  plans.RideStepRecovery,
	plansv1.RideStepKind_RIDE_STEP_KIND_COOL_DOWN: plans.RideStepCoolDown,
}

// rideBlocksFromProto validates an indoor ride's blocks, bound like a
// run's.
func rideBlocksFromProto(blocks []*plansv1.RideBlock) ([]plans.RideBlock, error) {
	if len(blocks) == 0 {
		return nil, nil
	}
	if len(blocks) > maxRunBlocks {
		return nil, fmt.Errorf("blocks: at most %d are allowed", maxRunBlocks)
	}
	steps := 0
	result := make([]plans.RideBlock, len(blocks))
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
			step, err := rideStepFromProto(st)
			if err != nil {
				return nil, fmt.Errorf("blocks[%d].steps[%d]: %w", i, j, err)
			}
			result[i].Steps = append(result[i].Steps, step)
		}
	}
	return result, nil
}

func rideStepFromProto(st *plansv1.RideStep) (plans.RideStep, error) {
	kind, ok := rideStepKinds[st.GetKind()]
	if !ok {
		return plans.RideStep{}, fmt.Errorf("kind is required: WARM_UP, RIDE, RECOVERY or COOL_DOWN")
	}
	step := plans.RideStep{
		Kind:               kind,
		DurationSeconds:    st.GetDurationSeconds(),
		PowerPercentFTP:    st.GetPowerPercentFtp(),
		EndPowerPercentFTP: st.GetEndPowerPercentFtp(),
		CadenceRPM:         st.GetCadenceRpm(),
		Notes:              st.GetNotes(),
	}
	validPower := func(p float64) bool { return p >= minPowerPercentFTP && p <= maxPowerPercentFTP }
	switch {
	case step.DurationSeconds < minRideStepSeconds || step.DurationSeconds > maxStepSeconds:
		return step, fmt.Errorf("duration_seconds must be from %d to %d: trainer apps need a duration", minRideStepSeconds, maxStepSeconds)
	case !validPower(step.PowerPercentFTP):
		return step, fmt.Errorf("power_percent_ftp must be from %d to %d, e.g. 65 for an easy zone 2 effort", minPowerPercentFTP, maxPowerPercentFTP)
	case step.EndPowerPercentFTP != 0 && !validPower(step.EndPowerPercentFTP):
		return step, fmt.Errorf("end_power_percent_ftp must be from %d to %d for a ramp, or 0 for a steady step", minPowerPercentFTP, maxPowerPercentFTP)
	case step.CadenceRPM != 0 && (step.CadenceRPM < minCadenceRPM || step.CadenceRPM > maxCadenceRPM):
		return step, fmt.Errorf("cadence_rpm must be from %d to %d, or 0 for any", minCadenceRPM, maxCadenceRPM)
	case len([]rune(step.Notes)) > maxRunStepNotesLength:
		return step, fmt.Errorf("notes must be at most %d characters", maxRunStepNotesLength)
	}
	if step.EndPowerPercentFTP == step.PowerPercentFTP {
		step.EndPowerPercentFTP = 0
	}
	return step, nil
}

func rideBlocksToProto(blocks []plans.RideBlock) []*plansv1.RideBlock {
	result := make([]*plansv1.RideBlock, len(blocks))
	for i, b := range blocks {
		steps := make([]*plansv1.RideStep, len(b.Steps))
		for j, st := range b.Steps {
			steps[j] = plansv1.RideStep_builder{
				Kind:               rideStepKindToProto(st.Kind),
				DurationSeconds:    st.DurationSeconds,
				PowerPercentFtp:    st.PowerPercentFTP,
				EndPowerPercentFtp: st.EndPowerPercentFTP,
				CadenceRpm:         st.CadenceRPM,
				Notes:              st.Notes,
			}.Build()
		}
		result[i] = plansv1.RideBlock_builder{Repeats: int32(b.Repeats), Steps: steps}.Build()
	}
	return result
}

func rideStepKindToProto(kind plans.RideStepKind) plansv1.RideStepKind {
	for k, v := range rideStepKinds {
		if v == kind {
			return k
		}
	}
	return plansv1.RideStepKind_RIDE_STEP_KIND_UNSPECIFIED
}
