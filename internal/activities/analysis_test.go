package activities

import (
	"math"
	"testing"
	"time"

	"github.com/bs-tools/trailrunn.ing/internal/fit"
	activitiesv1 "github.com/bs-tools/trailrunn.ing/internal/gen/activities/v1"
)

// steadyStreams returns the streams of a run at a steady speed, recorded
// every second, climbing at a steady grade in percent, with a stop of
// stopSeconds after stopAfter seconds of running.
func steadyStreams(seconds int, speed, gradePercent float64, stopAfter, stopSeconds int) *activitiesv1.ActivityStreams {
	b := activitiesv1.ActivityStreams_builder{}
	distance := 0.0
	for i := range seconds {
		b.TimeSeconds = append(b.TimeSeconds, int32(i))
		b.DistanceMeters = append(b.DistanceMeters, distance)
		b.AltitudeMeters = append(b.AltitudeMeters, 100+distance*gradePercent/100)
		b.HeartrateBpm = append(b.HeartrateBpm, 150)
		if i < stopAfter || i >= stopAfter+stopSeconds {
			distance += speed
		}
	}
	return b.Build()
}

func near(got, want, tolerance float64) bool {
	return math.Abs(got-want) <= tolerance
}

func TestGradeAdjustedFactor(t *testing.T) {
	t.Parallel()
	if f := GradeAdjustedFactor(0); f != 1 {
		t.Errorf("flat factor %v, want 1", f)
	}
	up, gentleDown, steepDown := GradeAdjustedFactor(10), GradeAdjustedFactor(-10), GradeAdjustedFactor(-25)
	if up <= 1.3 || gentleDown >= 1 || steepDown <= 1 {
		t.Errorf("factors %v up, %v gently down, %v steeply down: want faster uphill, slower gently down, and faster steeply down", up, gentleDown, steepDown)
	}
	// Grades beyond the fitted range are taken as its ends.
	if GradeAdjustedFactor(80) != GradeAdjustedFactor(30) || GradeAdjustedFactor(-80) != GradeAdjustedFactor(-30) {
		t.Error("a grade steeper than 30% isn't clamped")
	}
}

func TestGradesFromElevation(t *testing.T) {
	t.Parallel()
	s := steadyStreams(600, 3, 8, 600, 0)
	grades := Grades(s)
	if len(grades) != 600 {
		t.Fatalf("got %d grades, want 600", len(grades))
	}
	for i, g := range grades[50:550] {
		if !near(g, 8, 0.01) {
			t.Fatalf("grade %d is %v, want 8", i+50, g)
		}
	}
	// A recorded grade is used as it is.
	b := activitiesv1.ActivityStreams_builder{DistanceMeters: []float64{0, 1}, GradePercent: []float64{3, 4}}
	if g := Grades(b.Build()); len(g) != 2 || g[1] != 4 {
		t.Errorf("got grades %v, want the recorded ones", g)
	}
}

func TestGradeAdjustedSpeeds(t *testing.T) {
	t.Parallel()
	// Without a speed stream, speeds come from distance and time.
	s := steadyStreams(600, 3, 10, 600, 0)
	speeds := GradeAdjustedSpeeds(s)
	if len(speeds) != 600 || !near(speeds[300], 3*GradeAdjustedFactor(10), 0.01) {
		t.Errorf("got grade-adjusted speed %v at the middle, want %v", speeds[300], 3*GradeAdjustedFactor(10))
	}
}

func TestStretch(t *testing.T) {
	t.Parallel()
	// 100 s at 4 m/s, stopped for 60 s, then 100 s more, on the flat.
	s := steadyStreams(261, 4, 0, 100, 60)
	a := NewAnalyzer(s)
	st := a.Stretch(0, 260)
	if !near(st.DistanceMeters, 800, 0.1) || !near(st.MovingSeconds, 200, 0.1) || st.ElapsedSeconds != 260 ||
		!near(st.AverageSpeedMPS, 4, 0.01) || !near(st.GradeAdjustedSpeedMPS, 4, 0.01) || !near(st.AverageHeartRateBPM, 150, 0.01) {
		t.Errorf("unexpected stretch %+v", st)
	}
	// Half a sample's interval counts half.
	half := a.Stretch(10.5, 20)
	if !near(half.DistanceMeters, 38, 0.01) || !near(half.StartDistanceMeters, 42, 0.01) {
		t.Errorf("got %v m from %v m, want 38 from 42", half.DistanceMeters, half.StartDistanceMeters)
	}
}

func TestStretchClimb(t *testing.T) {
	t.Parallel()
	s := steadyStreams(1000, 2, 10, 1000, 0)
	st := NewAnalyzer(s).Stretch(0, 999)
	// The smoothing evens out the ends, so most of the 200 m climb counts.
	if !near(st.ElevationGainMeters, 199.8, 15) || st.ElevationLossMeters != 0 {
		t.Errorf("got %v m up and %v m down, want about 200 up", st.ElevationGainMeters, st.ElevationLossMeters)
	}
	if st.GradeAdjustedSpeedMPS <= st.AverageSpeedMPS*1.3 {
		t.Errorf("grade-adjusted speed %v isn't much faster than %v on a 10%% climb", st.GradeAdjustedSpeedMPS, st.AverageSpeedMPS)
	}
}

func TestSplits(t *testing.T) {
	t.Parallel()
	// 2.5 km at 4 m/s.
	s := steadyStreams(626, 4, 0, 626, 0)
	splits := NewAnalyzer(s).Splits(1000)
	if len(splits) != 3 {
		t.Fatalf("got %d splits, want 3", len(splits))
	}
	for i, want := range []float64{1000, 1000, 500} {
		if !near(splits[i].DistanceMeters, want, 0.1) || !near(splits[i].ElapsedSeconds, want/4, 0.1) || !near(splits[i].StartDistanceMeters, float64(i)*1000, 0.1) {
			t.Errorf("split %d is %+v, want %v m in %v s", i, splits[i], want, want/4)
		}
	}
}

func TestNewAnalyzerNeedsTimeAndDistance(t *testing.T) {
	t.Parallel()
	b := activitiesv1.ActivityStreams_builder{DistanceMeters: []float64{0, 1, 2}}
	if NewAnalyzer(b.Build()) != nil {
		t.Error("analyzed streams without times")
	}
}

func TestLapsFromStrava(t *testing.T) {
	t.Parallel()
	start := time.Date(2026, 12, 9, 17, 0, 0, 0, time.UTC)
	detail := []byte(`{"id": 1, "laps": [
		{"start_date": "2026-12-09T17:00:00Z", "elapsed_time": 600, "moving_time": 590, "distance": 2000.5,
		 "average_speed": 3.39, "max_speed": 4.1, "average_heartrate": 135.2, "max_heartrate": 142, "total_elevation_gain": 12},
		{"start_date": "2026-12-09T17:10:00Z", "elapsed_time": 95, "moving_time": 95, "distance": 400}
	]}`)
	laps, err := LapsFromStrava(detail, start)
	if err != nil {
		t.Fatal(err)
	}
	if len(laps) != 2 {
		t.Fatalf("got %d laps, want 2", len(laps))
	}
	if l := laps[0]; l.StartOffset != 0 || l.ElapsedTime != 10*time.Minute || l.MovingTime != 590*time.Second ||
		l.DistanceMeters != 2000.5 || l.AverageSpeedMPS != 3.39 || l.AverageHeartRateBPM != 135.2 || l.ElevationGainMeters != 12 {
		t.Errorf("unexpected first lap %+v", l)
	}
	if laps[1].StartOffset != 10*time.Minute {
		t.Errorf("second lap starts at %v, want 10m", laps[1].StartOffset)
	}
	// Activities without laps have none.
	if laps, err := LapsFromStrava([]byte(`{"id": 1}`), start); err != nil || len(laps) != 0 {
		t.Errorf("got %v, %v, want no laps", laps, err)
	}
}

func TestLapsFromFIT(t *testing.T) {
	t.Parallel()
	start := time.Date(2026, 12, 9, 17, 0, 0, 0, time.UTC)
	a := &fit.Activity{
		StartTime: start,
		// The first record is a few seconds after the session's start.
		Records: []fit.Record{{Time: start.Add(3 * time.Second)}},
		Laps: []fit.Lap{
			{StartTime: start, ElapsedTime: time.Minute, TimerTime: time.Minute, DistanceMeters: 200, Intensity: fit.IntensityWarmUp, HasIntensity: true},
			{StartTime: start.Add(time.Minute), ElapsedTime: time.Minute, DistanceMeters: 300},
		},
	}
	laps := LapsFromFIT(a)
	if len(laps) != 2 || laps[0].StartOffset != 0 || laps[0].Intensity != LapIntensityWarmUp ||
		laps[1].StartOffset != 57*time.Second || laps[1].Intensity != LapIntensityUnknown {
		t.Errorf("unexpected laps %+v", laps)
	}
}
