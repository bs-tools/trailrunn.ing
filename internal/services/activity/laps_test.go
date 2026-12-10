package activity

import (
	"testing"

	"github.com/bs-tools/trailrunn.ing/internal/plans"
)

func TestMatchSteps(t *testing.T) {
	t.Parallel()
	warmUp := plans.RunStep{Kind: plans.RunStepWarmUp}
	hard := plans.RunStep{Kind: plans.RunStepRun, DurationSeconds: 180}
	easy := plans.RunStep{Kind: plans.RunStepRecovery, DurationSeconds: 120}
	steps := RunSteps([]plans.RunBlock{
		{Repeats: 1, Steps: []plans.RunStep{warmUp}},
		{Repeats: 3, Steps: []plans.RunStep{hard, easy}},
		// Blocks stored without repeats are done once.
		{Steps: []plans.RunStep{{Kind: plans.RunStepCoolDown}}},
	})
	if len(steps) != 8 || steps[1] != hard || steps[6] != easy || steps[7].Kind != plans.RunStepCoolDown {
		t.Fatalf("unexpected steps %+v", steps)
	}
	for laps, want := range map[int]bool{8: true, 9: true, 7: false, 10: false, 0: false} {
		if got := MatchSteps(laps, steps) != nil; got != want {
			t.Errorf("%d laps of 8 steps: matched %t, want %t", laps, got, want)
		}
	}
	if MatchSteps(1, nil) != nil {
		t.Error("matched a lap to a run without steps")
	}
}
