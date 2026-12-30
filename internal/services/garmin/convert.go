package garmin

import (
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"math"
	"strings"
	"time"

	"github.com/bs-tools/trailrunn.ing/internal/activities"
	"github.com/bs-tools/trailrunn.ing/internal/fit"
	"github.com/bs-tools/trailrunn.ing/internal/garmin"
	"github.com/bs-tools/trailrunn.ing/internal/plans"
)

// sportTypes are the sport types activities are stored with, which are
// Strava's, by Garmin's activity types, so activities from both are told
// apart the same way, like runs and strength training. Garmin's types are
// from Appendix A of the Activity API's documentation.
var sportTypes = map[string]string{
	"RUNNING":                       "Run",
	"STREET_RUNNING":                "Run",
	"TRACK_RUNNING":                 "Run",
	"OBSTACLE_RUN":                  "Run",
	"INDOOR_RUNNING":                "VirtualRun",
	"TREADMILL_RUNNING":             "VirtualRun",
	"VIRTUAL_RUN":                   "VirtualRun",
	"TRAIL_RUNNING":                 "TrailRun",
	"ULTRA_RUN":                     "TrailRun",
	"WALKING":                       "Walk",
	"CASUAL_WALKING":                "Walk",
	"SPEED_WALKING":                 "Walk",
	"HIKING":                        "Hike",
	"RUCKING":                       "Hike",
	"MOUNTAINEERING":                "Hike",
	"CYCLING":                       "Ride",
	"ROAD_BIKING":                   "Ride",
	"TRACK_CYCLING":                 "Ride",
	"RECUMBENT_CYCLING":             "Ride",
	"CYCLOCROSS":                    "Ride",
	"MOUNTAIN_BIKING":               "MountainBikeRide",
	"DOWNHILL_BIKING":               "MountainBikeRide",
	"ENDURO_MTB":                    "MountainBikeRide",
	"E_BIKE_MOUNTAIN":               "EMountainBikeRide",
	"E_ENDURO_MTB":                  "EMountainBikeRide",
	"E_BIKE_FITNESS":                "EBikeRide",
	"GRAVEL_CYCLING":                "GravelRide",
	"INDOOR_CYCLING":                "VirtualRide",
	"VIRTUAL_RIDE":                  "VirtualRide",
	"LAP_SWIMMING":                  "Swim",
	"OPEN_WATER_SWIMMING":           "Swim",
	"STRENGTH_TRAINING":             "WeightTraining",
	"INDOOR_CARDIO":                 "Workout",
	"HIIT":                          "HighIntensityIntervalTraining",
	"YOGA":                          "Yoga",
	"PILATES":                       "Pilates",
	"BACKCOUNTRY_SKIING":            "BackcountrySki",
	"BACKCOUNTRY_SNOWBOARDING":      "BackcountrySki",
	"RESORT_SKIING":                 "AlpineSki",
	"RESORT_SKIING_SNOWBOARDING_WS": "AlpineSki",
	"SNOWBOARDING_WS":               "Snowboard",
	"CROSS_COUNTRY_SKIING_WS":       "NordicSki",
	"SKATE_SKIING_WS":               "NordicSki",
	"CROSS_COUNTRY_INDOOR_SKIING":   "NordicSki",
	"SNOW_SHOE_WS":                  "Snowshoe",
	"ROCK_CLIMBING":                 "RockClimbing",
	"INDOOR_CLIMBING":               "RockClimbing",
	"BOULDERING":                    "RockClimbing",
	"ELLIPTICAL":                    "Elliptical",
	"STAIR_CLIMBING":                "StairStepper",
	"INDOOR_ROWING":                 "Rowing",
	"ROWING":                        "Rowing",
	"ROWING_V2":                     "Rowing",
	"KAYAKING":                      "Kayaking",
	"KAYAKING_V2":                   "Kayaking",
	"STAND_UP_PADDLEBOARDING":       "StandUpPaddling",
	"STAND_UP_PADDLEBOARDING_V2":    "StandUpPaddling",
	"SURFING":                       "Surfing",
	"SURFING_V2":                    "Surfing",
}

// sportType returns the sport type of a Garmin activity type, "Workout" for
// ones without a match.
func sportType(activityType string) string {
	if t, ok := sportTypes[strings.ToUpper(activityType)]; ok {
		return t
	}
	return "Workout"
}

// isStrength reports whether an activity is strength training, whose file
// has the sets.
func isStrength(sport string) bool {
	return sport == "WeightTraining"
}

// isFootSport reports whether cadence is counted in steps, which FIT files
// record as strides.
func isFootSport(sport string) bool {
	switch sport {
	case "Run", "TrailRun", "VirtualRun", "Walk", "Hike", "Snowshoe":
		return true
	default:
		return false
	}
}

// activityFromSummary converts an activity's summary from Garmin.
func activityFromSummary(s *garmin.ActivitySummary) *activities.GarminActivity {
	start := s.StartTime()
	// Shifting by the offset gives a time whose UTC fields are the local
	// ones.
	local := start.Add(time.Duration(s.StartTimeOffsetInSeconds) * time.Second)
	moving := s.MovingDurationInSeconds
	if moving == 0 {
		moving = s.DurationInSeconds
	}
	name := strings.TrimSpace(s.ActivityName)
	sport := sportType(s.ActivityType)
	if name == "" {
		name = strings.ReplaceAll(sport, "Training", " training")
	}
	return &activities.GarminActivity{
		GarminActivityID:    int64(s.ActivityID),
		Name:                name,
		SportType:           sport,
		StartTime:           start,
		StartDateLocal:      time.Date(local.Year(), local.Month(), local.Day(), 0, 0, 0, 0, time.UTC),
		DistanceMeters:      s.DistanceInMeters,
		MovingTimeSeconds:   moving,
		ElapsedTimeSeconds:  s.DurationInSeconds,
		ElevationGainMeters: s.TotalElevationGainInMeters,
		AverageSpeedMps:     s.AverageSpeedInMetersPerSecond,
		MaxSpeedMps:         s.MaxSpeedInMetersPerSecond,
		AverageHeartrateBpm: s.AverageHeartRateInBeatsPerMinute,
		MaxHeartrateBpm:     s.MaxHeartRateInBeatsPerMinute,
		AverageCadenceSpm:   s.AverageRunCadenceInStepsPerMinute,
		DeviceName:          s.DeviceName,
		RawJSON:             s.RawJSON,
	}
}

// strengthLogFromSets returns what the user did in a strength workout from
// the sets their watch recorded. A set of a workout step belongs to that
// step's exercise, when the watch followed the workout as it was sent or
// downloaded. The other sets go, in order, to the planned exercises after
// the last one matched, each exercise's run of sets to the next exercise.
// It returns nil if the watch recorded no sets.
func strengthLogFromSets(w *plans.Workout, a *fit.Activity) *plans.StrengthLog {
	steps := plans.StrengthStepExercises(w.Exercises)
	sets := make([][]plans.LoggedSet, len(w.Exercises))
	next := 0
	var lastKey [2]uint16
	lastExercise := -1
	recorded := 0
	for _, s := range a.Sets {
		if !s.Active {
			continue
		}
		exercise := -1
		if s.HasWorkoutStep && s.WorkoutStep < len(steps) {
			exercise = steps[s.WorkoutStep]
			// The second side of an exercise on each side is the same set
			// as the first. For an uneven exercise, the first side was the
			// left, and the second the right, whose amounts are the set's.
			if exercise == plans.StepSecondSide {
				if lastExercise >= 0 && w.Exercises[lastExercise].Uneven() && len(sets[lastExercise]) > 0 {
					mergeRightSide(&sets[lastExercise][len(sets[lastExercise])-1], loggedSet(w.Exercises[lastExercise], s))
				}
				continue
			}
		}
		key := [2]uint16{s.Category, s.Name}
		if exercise < 0 {
			// A new run of sets moves on to the next exercise.
			if lastExercise >= 0 && key == lastKey {
				exercise = lastExercise
			} else if next < len(w.Exercises) {
				exercise = next
			}
		}
		if exercise < 0 {
			continue
		}
		sets[exercise] = append(sets[exercise], loggedSet(w.Exercises[exercise], s))
		lastKey, lastExercise = key, exercise
		next = max(next, exercise+1)
		recorded++
	}
	if recorded == 0 {
		return nil
	}
	log := &plans.StrengthLog{Notes: "Sets recorded by the watch."}
	for i, e := range w.Exercises {
		if len(sets[i]) == 0 {
			continue
		}
		log.Exercises = append(log.Exercises, &plans.LoggedExercise{ExerciseID: e.ExerciseID, Sets: sets[i]})
	}
	return log
}

// mergeRightSide merges the right side of an uneven exercise's set into the
// set its left side recorded, leaving the left side's amounts only where
// they differ.
func mergeRightSide(set *plans.LoggedSet, right plans.LoggedSet) {
	set.LeftReps, set.LeftHoldSeconds = set.Reps, set.HoldSeconds
	set.Reps, set.HoldSeconds = right.Reps, right.HoldSeconds
	if set.LeftReps == set.Reps {
		set.LeftReps = 0
	}
	if set.LeftHoldSeconds == set.HoldSeconds {
		set.LeftHoldSeconds = 0
	}
}

// loggedSet converts a set from a watch, in the unit of the planned weight,
// or as the watch showed it.
func loggedSet(planned *plans.PlannedExercise, s fit.Set) plans.LoggedSet {
	// Watches don't record bands, so it's taken to be the planned one.
	set := plans.LoggedSet{Reps: int32(s.Reps), Band: planned.Band}
	if planned.HoldSeconds > 0 || s.Reps == 0 {
		set.Reps = 0
		set.HoldSeconds = int32(math.Round(s.Duration.Seconds()))
	}
	if s.WeightKilograms > 0 {
		setWeights(&set, planned, s)
	}
	return set
}

// setWeights sets the weights of a set to what they were from the total the
// watch recorded.
func setWeights(set *plans.LoggedSet, planned *plans.PlannedExercise, s fit.Set) {
	if planned.Weight.Value == 0 {
		unit := plans.Kilograms
		if s.Pounds {
			unit = plans.Pounds
		}
		set.Weight = weightIn(s.WeightKilograms, unit)
		return
	}
	set.Weight, set.WeightEquipment, set.WeightCount = planned.Weight, planned.WeightEquipment, planned.WeightCount
	set.AddedWeights = planned.AddedWeights
	// Watches store weights in sixteenths of a kilogram, so a planned weight
	// that's that close is the one used. The weight of one is taken to be as
	// planned too, as some enter it rather than the total.
	near := func(w plans.Weight) bool { return math.Abs(w.Kilograms()-s.WeightKilograms) < 0.07 }
	total := planned.TotalWeight()
	if near(total) || near(planned.Weight) {
		return
	}
	// Otherwise the main weight is what changed, as the one progressed, unless
	// the total is too light to have the others too.
	count := math.Round((total.Kilograms() - addedKilograms(planned)) / planned.Weight.Kilograms())
	if each := (s.WeightKilograms - addedKilograms(planned)) / count; each > 0 {
		set.Weight = weightIn(each, planned.Weight.Unit)
		return
	}
	set.AddedWeights = nil
	set.Weight = weightIn(s.WeightKilograms/count, planned.Weight.Unit)
}

// addedKilograms returns the total of the weights on top of an exercise's
// main one.
func addedKilograms(e *plans.PlannedExercise) float64 {
	var total float64
	for _, added := range e.AddedWeights {
		total += added.Weight.Kilograms() * float64(added.Count)
	}
	return total
}

// weightIn returns a weight in kilograms in a unit, rounded to a tenth.
func weightIn(kilograms float64, unit plans.WeightUnit) plans.Weight {
	value := kilograms
	if unit == plans.Pounds {
		value = kilograms / 0.45359237
	}
	return plans.Weight{Value: math.Round(value*10) / 10, Unit: unit}
}

// workoutProvider is the app's name on Garmin Connect's workouts, which
// Garmin also takes as the source ID.
const workoutProvider = "trailrunn.ing"

// thresholds are the heart rates of the user's aerobic and anaerobic
// thresholds, 0 if unknown, and of the first stage of their last lactate
// test, which the next one starts at, 0 if they have none. The aerobic
// threshold is the one their lactate profile estimates, which their latest
// test sets and they can correct, or else their latest test's.
type thresholds struct {
	aerobic, anaerobic int32
	lactateStart       int32
	// Where the next lactate test expects the aerobic threshold, 0 if
	// nowhere.
	lactateThreshold int32
	// The maximum heart rate, which zone 4 goes up to, 0 if unknown.
	max int32
}

// trainingWorkout returns a workout as a Training API workout, if it's a
// kind Garmin takes: a run, or a strength workout with exercises, of at most
// garmin.MaxWorkoutSteps steps. Heart rate targets relative to a threshold
// are converted with t, and a base run without structure is in the zones
// below the aerobic threshold. course is the name of the course of the
// workout's route on Garmin, empty if it has none there: Garmin's workouts
// can't include a course, so the description names it first, for the user
// to load it on the watch with the workout.
func trainingWorkout(w *plans.Workout, t thresholds, course string) (*garmin.Workout, bool) {
	var lines []string
	if course != "" {
		lines = append(lines, "Course on your watch: "+course)
	}
	for _, line := range []string{fuelingLine(w), strings.TrimSpace(w.Description)} {
		if line != "" {
			lines = append(lines, line)
		}
	}
	gw := &garmin.Workout{
		WorkoutName:     w.Title,
		Description:     truncate(strings.Join(lines, "\n\n"), 1024),
		WorkoutProvider: workoutProvider,
		WorkoutSourceID: workoutProvider,
	}
	var steps []garmin.WorkoutStep
	switch w.Type {
	case plans.WorkoutTypeBase, plans.WorkoutTypeIntensity:
		gw.Sport = garmin.SportRunning
		if gw.WorkoutName == "" {
			gw.WorkoutName = "Run"
		}
		if len(w.RunBlocks) > 0 {
			steps = runSteps(w.RunBlocks, t)
			break
		}
		// A lactate test is run in its stages, closer together around the
		// aerobic threshold the user's profile expects.
		if w.LactateTest {
			steps = runSteps(plans.LactateTestStagesFrom(t.lactateStart, t.lactateThreshold).Blocks(), t)
			break
		}
		step := garmin.WorkoutStep{Type: "WorkoutStep", StepOrder: 1, Intensity: "ACTIVE", DurationType: "OPEN", TargetType: "OPEN"}
		switch {
		case w.TargetDistanceMeters > 0:
			step.DurationType, step.DurationValue = "DISTANCE", w.TargetDistanceMeters
		case w.TargetDurationSeconds > 0:
			step.DurationType, step.DurationValue = "TIME", float64(w.TargetDurationSeconds)
		}
		// The run's own heart rate range, or else the default: a base run
		// is aerobic base training, in zones 1 and 2 of Uphill Athlete's
		// system, from 80% of the aerobic threshold's heart rate up to it.
		// An intensity run without structure has no one zone.
		target := w.RunHeartRate
		if target == nil && w.Type == plans.WorkoutTypeBase && t.aerobic > 0 {
			target = &plans.HeartRateTarget{LowZone: 1, HighZone: 2}
		}
		if target != nil {
			setHeartRate(&step, target, t)
		}
		steps = []garmin.WorkoutStep{step}
	case plans.WorkoutTypeStrength:
		if len(w.Exercises) == 0 {
			return nil, false
		}
		gw.Sport = garmin.SportStrengthTraining
		if gw.WorkoutName == "" {
			gw.WorkoutName = "Strength"
		}
		order := 0
		nextOrder := func() int {
			order++
			return order
		}
		for _, block := range plans.StrengthBlocks(w.Exercises) {
			var blockSteps []garmin.WorkoutStep
			var repeat *garmin.WorkoutStep
			if block.Rounds > 1 {
				repeat = &garmin.WorkoutStep{Type: "WorkoutRepeatStep", StepOrder: nextOrder(), RepeatType: "REPEAT_UNTIL_STEPS_CMPLT", RepeatValue: block.Rounds}
			}
			for _, i := range block.Exercises {
				blockSteps = append(blockSteps, exerciseSteps(w.Exercises[i], nextOrder)...)
			}
			if repeat != nil {
				repeat.Steps = blockSteps
				steps = append(steps, *repeat)
			} else {
				steps = append(steps, blockSteps...)
			}
		}
	default:
		return nil, false
	}
	gw.Segments = []garmin.WorkoutSegment{{SegmentOrder: 1, Sport: gw.Sport, Steps: steps}}
	if gw.CountSteps() > garmin.MaxWorkoutSteps {
		return nil, false
	}
	return gw, true
}

// runIntensities are the Garmin intensities of run steps.
var runIntensities = map[plans.RunStepKind]string{
	plans.RunStepWarmUp:   "WARMUP",
	plans.RunStepRun:      "ACTIVE",
	plans.RunStepRecovery: "RECOVERY",
	plans.RunStepRest:     "REST",
	plans.RunStepCoolDown: "COOLDOWN",
}

// runSteps returns a structured run's blocks as workout steps, each
// repeated block a repeat step.
func runSteps(blocks []plans.RunBlock, t thresholds) []garmin.WorkoutStep {
	order := 0
	nextOrder := func() int {
		order++
		return order
	}
	var steps []garmin.WorkoutStep
	for _, b := range blocks {
		var repeat *garmin.WorkoutStep
		if b.Repeats > 1 {
			repeat = &garmin.WorkoutStep{Type: "WorkoutRepeatStep", StepOrder: nextOrder(), RepeatType: "REPEAT_UNTIL_STEPS_CMPLT", RepeatValue: b.Repeats}
		}
		var blockSteps []garmin.WorkoutStep
		for _, st := range b.Steps {
			blockSteps = append(blockSteps, runStep(st, nextOrder(), t))
		}
		if repeat != nil {
			repeat.Steps = blockSteps
			steps = append(steps, *repeat)
		} else {
			steps = append(steps, blockSteps...)
		}
	}
	return steps
}

// runStep returns a step of a structured run as a workout step. A target
// relative to an unknown threshold is left open, and described instead.
func runStep(st plans.RunStep, order int, t thresholds) garmin.WorkoutStep {
	step := garmin.WorkoutStep{
		Type:         "WorkoutStep",
		StepOrder:    order,
		Intensity:    runIntensities[st.Kind],
		DurationType: "OPEN",
		TargetType:   "OPEN",
		Description:  truncate(strings.TrimSpace(st.Notes), 512),
	}
	switch {
	case st.DurationSeconds > 0:
		step.DurationType, step.DurationValue = "TIME", float64(st.DurationSeconds)
	case st.DistanceMeters > 0:
		step.DurationType, step.DurationValue = "DISTANCE", st.DistanceMeters
	}
	switch {
	case st.HeartRate != nil:
		setHeartRate(&step, st.HeartRate, t)
	case st.Pace != nil:
		// Garmin takes paces as speeds in meters per second; the slow pace is
		// the low speed. A ceiling only has no low speed, which leaves the
		// watch an upper alert alone.
		step.TargetType = "PACE"
		if st.Pace.SlowSecondsPerKilometer > 0 {
			step.TargetValueLow = math.Round(1000/float64(st.Pace.SlowSecondsPerKilometer)*1000) / 1000
		}
		step.TargetValueHigh = math.Round(1000/float64(st.Pace.FastSecondsPerKilometer)*1000) / 1000
	}
	return step
}

// setHeartRate sets a step's target to a heart rate range, which the watch
// alerts outside of, and names a range of zones in the step's description.
// A range that needs a threshold the user doesn't have is left open, and
// described instead.
func setHeartRate(step *garmin.WorkoutStep, target *plans.HeartRateTarget, t thresholds) {
	describe := func(note string) {
		step.Description = truncate(strings.TrimPrefix(step.Description+". "+note, ". "), 512)
	}
	zones := ""
	if target.LowZone > 0 {
		zones = fmt.Sprintf("Zone %d", target.LowZone)
		if target.HighZone > target.LowZone {
			zones = fmt.Sprintf("Zones %d to %d", target.LowZone, target.HighZone)
		}
	}
	low, high, ok := target.Resolve(t.aerobic, t.anaerobic, t.max)
	switch {
	case ok:
		step.TargetType, step.TargetValueLow, step.TargetValueHigh = "HEART_RATE", float64(low), float64(high)
		if zones != "" {
			describe(fmt.Sprintf("%s: %d to %d bpm", zones, low, high))
		}
	case zones != "":
		missing := "aerobic"
		if t.aerobic > 0 {
			missing = "anaerobic"
		}
		describe(fmt.Sprintf("%s; do a lactate test that finds your %s threshold to set the heart rates", zones, missing))
	default:
		missing := "aerobic"
		if target.Reference == plans.HeartRateAnaerobicThreshold {
			missing = "anaerobic"
		}
		describe(fmt.Sprintf("Heart rate %+d to %+d bpm from your %s threshold; do a lactate test to set it", target.LowBPM, target.HighBPM, missing))
	}
}

// garminExercise returns the exercise of Garmin's catalog a planned
// exercise is: the one set on the exercise, or else the one named like it,
// if any.
func garminExercise(e *plans.PlannedExercise) (garmin.Exercise, bool) {
	if e.ExerciseGarmin != "" {
		return garmin.LookupExercise(e.ExerciseGarmin)
	}
	return garmin.MatchExercise(e.ExerciseName)
}

// exerciseSteps returns the steps of an exercise, as plans.ExerciseSteps
// lays them out. An exercise outside Garmin's catalog is a step without an
// exercise, described by its name, as Garmin only takes exercises of its
// catalog.
func exerciseSteps(e *plans.PlannedExercise, nextOrder func() int) []garmin.WorkoutStep {
	// Warm-ups and cool-downs show as such on the watch.
	intensity := "ACTIVE"
	switch e.GroupKind {
	case plans.GroupWarmUp:
		intensity = "WARMUP"
	case plans.GroupCoolDown:
		intensity = "COOLDOWN"
	}
	catalog, inCatalog := garminExercise(e)
	var steps []garmin.WorkoutStep
	for _, s := range plans.ExerciseSteps(e) {
		switch s.Kind {
		case plans.StepGetReady:
			description := "Get into position, then press lap to start the timer"
			if s.Side > 0 {
				description = e.SideName(s.Side) + ": get into position, then press lap to start the timer"
			}
			steps = append(steps, garmin.WorkoutStep{
				Type:         "WorkoutStep",
				StepOrder:    nextOrder(),
				Intensity:    "REST",
				Description:  description,
				DurationType: "OPEN",
				TargetType:   "OPEN",
			})
		case plans.StepRest:
			steps = append(steps, garmin.WorkoutStep{
				Type:          "WorkoutStep",
				StepOrder:     nextOrder(),
				Intensity:     "REST",
				DurationType:  "TIME",
				DurationValue: float64(e.RestSeconds),
				TargetType:    "OPEN",
			})
		default:
			step := garmin.WorkoutStep{
				Type:        "WorkoutStep",
				StepOrder:   nextOrder(),
				Intensity:   intensity,
				TargetType:  "OPEN",
				Description: stepDescription(e, !inCatalog, s.Side),
			}
			if inCatalog {
				step.ExerciseCategory, step.ExerciseName = catalog.Category, catalog.Name
			}
			reps, holdSeconds := e.SideAmounts(s.Side)
			switch {
			case reps > 0:
				step.DurationType, step.DurationValue = "REPS", float64(reps)
			case holdSeconds > 0:
				step.DurationType, step.DurationValue = "TIME", float64(holdSeconds)
			default:
				step.DurationType = "OPEN"
			}
			if e.Weight.Value > 0 {
				step.WeightValue = math.Round(e.TotalWeight().Kilograms()*100) / 100
				step.WeightDisplayUnit = "KILOGRAM"
				if e.Weight.Unit == plans.Pounds {
					step.WeightDisplayUnit = "POUND"
				}
			}
			steps = append(steps, step)
		}
	}
	return steps
}

// stepDescription describes an exercise's step: its name, if withName, the
// side of a hold on each side (0 for none), and its tempo, target effort
// and notes, which Garmin's steps have no fields for, so the watch shows
// them with the step.
func stepDescription(e *plans.PlannedExercise, withName bool, side int) string {
	var parts []string
	add := func(part string) {
		if part = strings.TrimSuffix(strings.TrimSpace(part), "."); part != "" {
			parts = append(parts, part)
		}
	}
	if withName {
		add(e.ExerciseName)
	}
	switch {
	case side > 0:
		add(e.SideName(side))
	case e.ExerciseEachSide && e.Reps > 0:
		add("Each side")
	}
	// A step has a single weight, which is the total.
	add(e.WeightsNote())
	if e.Band != "" {
		add("Band: " + e.Band)
	}
	if e.Tempo != "" {
		add("Tempo: " + e.Tempo)
	}
	if e.TargetEffort > 0 {
		add(fmt.Sprintf("Effort %d/10", e.TargetEffort))
	}
	add(e.Notes)
	return truncate(strings.Join(parts, ". "), 512)
}

// contentHash returns a hash of a workout as sent and its date, to send it
// again only when either changes.
func contentHash(w *garmin.Workout, date time.Time) string {
	data, _ := json.Marshal(struct {
		Workout *garmin.Workout
		Date    string
	}{w, date.Format(time.DateOnly)})
	sum := sha256.Sum256(data)
	return hex.EncodeToString(sum[:])
}

func truncate(s string, n int) string {
	r := []rune(s)
	if len(r) <= n {
		return s
	}
	return string(r[:n])
}

// fuelingLine describes what to eat and drink during a run, empty if it has
// no fueling plan or its time can't be estimated. Garmin's calendar has no
// forecast, so the amounts are for mild temperatures.
func fuelingLine(w *plans.Workout) string {
	if w.RunFueling == nil {
		return ""
	}
	a, ok := w.FuelAmounts(nil)
	if !ok {
		return ""
	}
	var parts []string
	if a.CarbsGrams > 0 {
		parts = append(parts, fmt.Sprintf("%.0f g carbs", a.CarbsGrams))
	}
	if a.FluidML > 0 {
		parts = append(parts, fmt.Sprintf("%.0f ml fluid", a.FluidML))
	}
	if a.SodiumMG > 0 {
		parts = append(parts, fmt.Sprintf("%.0f mg sodium", a.SodiumMG))
	}
	line := "Fuel: " + strings.Join(parts, ", ")
	if w.RunFueling.Notes != "" {
		line += ". " + w.RunFueling.Notes
	}
	return line
}
