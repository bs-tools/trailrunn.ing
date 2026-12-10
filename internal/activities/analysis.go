package activities

import (
	"math"
	"sort"

	activitiesv1 "github.com/bs-tools/trailrunn.ing/internal/gen/activities/v1"
)

// StoppedMetersPerSecond is the speed below which the athlete is taken to
// be stopped, about 33 min/km, far slower than even steep power-hiking, so
// stops at a junction or between reps don't count as moving.
const StoppedMetersPerSecond = 0.5

// gradeHalfWindowMeters is half the distance grades are measured over when
// they weren't recorded, which smooths out the elevation's noise.
const gradeHalfWindowMeters = 50

// maxAdjustedGradePercent bounds the grades adjusted for: steeper than
// this, runners hike or scramble, and the fit below no longer holds.
const maxAdjustedGradePercent = 30

// GradeAdjustedFactor returns how much faster the flat speed that takes the
// same effort is than the speed on a grade in percent: above 1 uphill,
// below 1 on gentle descents, easiest around -9%, and back above 1 on steep
// ones, where braking costs. It's a quadratic fit to the relative effort
// Strava published in 2017 from runners' heart rates, rather than the
// metabolic cost measured on treadmills (Minetti et al., 2002), which halves
// the effort of a -15% descent: runners would see descents they ran hard
// shown as an easy jog.
func GradeAdjustedFactor(gradePercent float64) float64 {
	g := math.Max(-maxAdjustedGradePercent, math.Min(maxAdjustedGradePercent, gradePercent))
	return 1 + 0.0295*g + 0.0017*g*g
}

// streamLen returns the length the streams are indexed by: that of the
// distance stream, which every analysis needs.
func streamLen(s *activitiesv1.ActivityStreams) int {
	return len(s.GetDistanceMeters())
}

// smoothedAltitudes returns the elevation at each point averaged over the
// points within gradeHalfWindowMeters, to remove the elevation's noise, or
// nil without an elevation stream.
func smoothedAltitudes(s *activitiesv1.ActivityStreams) []float64 {
	distances, altitudes := s.GetDistanceMeters(), s.GetAltitudeMeters()
	n := len(distances)
	if len(altitudes) != n {
		return nil
	}
	out := make([]float64, n)
	low, high := 0, 0
	sum := 0.0
	for i, d := range distances {
		for high < n && distances[high] <= d+gradeHalfWindowMeters {
			sum += altitudes[high]
			high++
		}
		for low < high && distances[low] < d-gradeHalfWindowMeters {
			sum -= altitudes[low]
			low++
		}
		out[i] = sum / float64(high-low)
	}
	return out
}

// Grades returns the grade in percent at each point: the recorded grade,
// as Strava's, or else the slope of the smoothed elevation over about 100
// meters around it, as watches don't record it. It's nil without either.
func Grades(s *activitiesv1.ActivityStreams) []float64 {
	n := streamLen(s)
	if n == 0 {
		return nil
	}
	if g := s.GetGradePercent(); len(g) == n {
		return g
	}
	smoothed := smoothedAltitudes(s)
	if smoothed == nil {
		return nil
	}
	distances := s.GetDistanceMeters()
	grades := make([]float64, n)
	low, high := 0, 0
	for i, d := range distances {
		for low < i && distances[low] < d-gradeHalfWindowMeters {
			low++
		}
		for high < n-1 && distances[high] < d+gradeHalfWindowMeters {
			high++
		}
		if run := distances[high] - distances[low]; run > 0 {
			grades[i] = (smoothed[high] - smoothed[low]) / run * 100
		}
	}
	return grades
}

// Speeds returns the speed at each point in meters per second: the
// recorded speed, or else the distance over the time between the
// neighboring points. It's nil without a speed or time stream.
func Speeds(s *activitiesv1.ActivityStreams) []float64 {
	n := streamLen(s)
	if n == 0 {
		return nil
	}
	if v := s.GetVelocityMps(); len(v) == n {
		return v
	}
	times, distances := s.GetTimeSeconds(), s.GetDistanceMeters()
	if len(times) != n {
		return nil
	}
	speeds := make([]float64, n)
	for i := range n {
		before, after := max(i-1, 0), min(i+1, n-1)
		if dt := times[after] - times[before]; dt > 0 {
			speeds[i] = (distances[after] - distances[before]) / float64(dt)
		}
	}
	return speeds
}

// GradeAdjustedSpeeds returns the grade-adjusted speed at each point, see
// GradeAdjustedFactor, or nil without speeds or grades.
func GradeAdjustedSpeeds(s *activitiesv1.ActivityStreams) []float64 {
	speeds, grades := Speeds(s), Grades(s)
	if speeds == nil || grades == nil {
		return nil
	}
	out := make([]float64, len(speeds))
	for i, v := range speeds {
		out[i] = math.Round(v*GradeAdjustedFactor(grades[i])*1000) / 1000
	}
	return out
}

// Stretch is what was done in part of an activity, from its streams.
type Stretch struct {
	// The time from the activity's start to the stretch's, and its length.
	StartSeconds, ElapsedSeconds float64
	// The time moving, at least StoppedMetersPerSecond.
	MovingSeconds float64
	// The distance along the activity where the stretch starts, and its
	// length.
	StartDistanceMeters, DistanceMeters float64
	// The moving distance over the moving time, and the same with each
	// part's distance adjusted for its grade. 0 if it never moved.
	AverageSpeedMPS, GradeAdjustedSpeedMPS float64
	// The average heart rate over the time it was recorded, 0 if never.
	AverageHeartRateBPM float64
	// The climbing and descending of the smoothed elevation, 0 without
	// elevation.
	ElevationGainMeters, ElevationLossMeters float64
}

// Analyzer computes stretches of an activity from its streams.
type Analyzer struct {
	times, distances, heartRates, smoothed, grades []float64
}

// NewAnalyzer returns an analyzer of the streams, or nil if they lack the
// time or distance streams every stretch needs.
func NewAnalyzer(s *activitiesv1.ActivityStreams) *Analyzer {
	n := streamLen(s)
	if n < 2 || len(s.GetTimeSeconds()) != n {
		return nil
	}
	a := &Analyzer{
		times:     make([]float64, n),
		distances: s.GetDistanceMeters(),
		smoothed:  smoothedAltitudes(s),
		grades:    Grades(s),
	}
	for i, t := range s.GetTimeSeconds() {
		a.times[i] = float64(t)
	}
	if hr := s.GetHeartrateBpm(); len(hr) == n {
		a.heartRates = hr
	}
	return a
}

// interpolate returns the value of ys where xs, which rise, reach x.
func interpolate(xs, ys []float64, x float64) float64 {
	i := sort.SearchFloat64s(xs, x)
	switch {
	case i <= 0:
		return ys[0]
	case i >= len(xs):
		return ys[len(ys)-1]
	}
	span := xs[i] - xs[i-1]
	if span <= 0 {
		return ys[i]
	}
	return ys[i-1] + (x-xs[i-1])/span*(ys[i]-ys[i-1])
}

// TimeAt returns the seconds from the start when the activity reached a
// distance, the first time if it stood still there.
func (a *Analyzer) TimeAt(distanceMeters float64) float64 {
	return interpolate(a.distances, a.times, distanceMeters)
}

// DistanceAt returns the distance along the activity at a time.
func (a *Analyzer) DistanceAt(seconds float64) float64 {
	return interpolate(a.times, a.distances, seconds)
}

// Stretch returns what was done between two times from the start. Each
// sample's interval counts in proportion to its overlap with the stretch.
func (a *Analyzer) Stretch(startSeconds, endSeconds float64) Stretch {
	st := Stretch{
		StartSeconds:        startSeconds,
		ElapsedSeconds:      endSeconds - startSeconds,
		StartDistanceMeters: a.DistanceAt(startSeconds),
	}
	var movingDistance, adjustedDistance, heartRateSum, heartRateSeconds float64
	first := max(sort.SearchFloat64s(a.times, startSeconds)-1, 0)
	for i := first; i+1 < len(a.times); i++ {
		t0, t1 := a.times[i], a.times[i+1]
		if t0 >= endSeconds {
			break
		}
		dt := t1 - t0
		overlap := math.Min(t1, endSeconds) - math.Max(t0, startSeconds)
		if dt <= 0 || overlap <= 0 {
			continue
		}
		f := overlap / dt
		dd := a.distances[i+1] - a.distances[i]
		st.DistanceMeters += f * dd
		if dd/dt >= StoppedMetersPerSecond {
			st.MovingSeconds += f * dt
			movingDistance += f * dd
			grade := 0.0
			if a.grades != nil {
				grade = (a.grades[i] + a.grades[i+1]) / 2
			}
			adjustedDistance += f * dd * GradeAdjustedFactor(grade)
		}
		if a.heartRates != nil && a.heartRates[i+1] > 0 && dt <= maxSampleGapSeconds {
			heartRateSum += f * dt * a.heartRates[i+1]
			heartRateSeconds += f * dt
		}
		if a.smoothed != nil {
			if climb := f * (a.smoothed[i+1] - a.smoothed[i]); climb > 0 {
				st.ElevationGainMeters += climb
			} else {
				st.ElevationLossMeters -= climb
			}
		}
	}
	if st.MovingSeconds > 0 {
		st.AverageSpeedMPS = movingDistance / st.MovingSeconds
		st.GradeAdjustedSpeedMPS = adjustedDistance / st.MovingSeconds
	}
	if heartRateSeconds > 0 {
		st.AverageHeartRateBPM = heartRateSum / heartRateSeconds
	}
	return st
}

// maxSampleGapSeconds is the longest gap between samples whose heart rate
// counts: longer gaps are pauses, when the watch wasn't recording.
const maxSampleGapSeconds = 60

// Splits returns the activity's stretches of each length in meters, like
// each kilometer, and the rest at the end, if it's a meter or more.
func (a *Analyzer) Splits(lengthMeters float64) []Stretch {
	total := a.distances[len(a.distances)-1]
	var splits []Stretch
	for start := a.distances[0]; start < total; start += lengthMeters {
		end := math.Min(start+lengthMeters, total)
		if end-start < 1 {
			break
		}
		splits = append(splits, a.Stretch(a.TimeAt(start), a.TimeAt(end)))
	}
	return splits
}
