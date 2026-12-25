import type { ProfileRange } from "@components/charts/elevation-profile";
import type { ActivityLap } from "gen/activities/v1/activities_pb";

// Stretch is a lap or a split along the profile, in meters.
export interface Stretch {
  startDistanceMeters: number;
  distanceMeters: number;
}

/**
 * StretchRanges returns laps or splits as ranges of the profile, with the
 * one at the active index highlighted. Each ends where the next starts, so
 * the watch's distances, which differ slightly from the streams', leave no
 * gaps.
 */
export const stretchRanges = (
  stretches: Stretch[],
  activeIndex: number | null
): ProfileRange[] =>
  stretches.map((stretch, index) => {
    const next = stretches[index + 1];
    return {
      active: index === activeIndex,
      endMeters:
        next === undefined
          ? stretch.startDistanceMeters + stretch.distanceMeters
          : next.startDistanceMeters,
      startMeters: stretch.startDistanceMeters,
    };
  });

// TargetBand is a planned target over a stretch of the profile.
export interface TargetBand {
  startMeters: number;
  endMeters: number;
  /**
   * The range, in the series' units: bpm, or seconds per kilometer.
   * Undefined for an open side: a heart rate ceiling has no low, and a pace
   * ceiling no slowest pace.
   */
  low: number | undefined;
  high: number | undefined;
}

/**
 * TargetBands returns the planned targets of the laps in a series: heart
 * rate ranges in bpm, or pace ranges in seconds per kilometer.
 */
export const targetBands = (
  laps: ActivityLap[],
  series: "heartRate" | "pace"
): TargetBand[] => {
  const ranges = stretchRanges(laps, null);
  const bands: TargetBand[] = [];
  for (const [index, lap] of laps.entries()) {
    const range = ranges[index];
    const target = lap.plannedStep?.target;
    if (range === undefined) {
      continue;
    }
    if (series === "heartRate" && lap.targetHighHeartRateBpm > 0) {
      bands.push({
        endMeters: range.endMeters,
        high: lap.targetHighHeartRateBpm,
        low:
          lap.targetLowHeartRateBpm > 0 ? lap.targetLowHeartRateBpm : undefined,
        startMeters: range.startMeters,
      });
    }
    if (series === "pace" && target?.case === "pace") {
      bands.push({
        endMeters: range.endMeters,
        high:
          target.value.slowSecondsPerKilometer > 0
            ? target.value.slowSecondsPerKilometer
            : undefined,
        low: target.value.fastSecondsPerKilometer,
        startMeters: range.startMeters,
      });
    }
  }
  return bands;
};

// TargetResult is how a lap went against its planned target.
export type TargetResult = "on" | "over" | "under";

/**
 * LapTargetResult returns how a lap's average went against its planned
 * step's target: "over" is too fast or too high a heart rate, "under" too
 * slow or too low. It's undefined without a target, or an average to judge.
 */
export const lapTargetResult = (lap: ActivityLap): TargetResult | undefined => {
  const target = lap.plannedStep?.target;
  if (target?.case === "pace") {
    if (lap.averageSpeedMps <= 0) {
      return undefined;
    }
    const pace = 1000 / lap.averageSpeedMps;
    if (pace < target.value.fastSecondsPerKilometer) {
      return "over";
    }
    // A pace ceiling has no slowest pace to be under.
    const slowest = target.value.slowSecondsPerKilometer;
    return slowest > 0 && pace > slowest ? "under" : "on";
  }
  if (lap.targetHighHeartRateBpm > 0 && lap.averageHeartrateBpm > 0) {
    if (lap.averageHeartrateBpm > lap.targetHighHeartRateBpm) {
      return "over";
    }
    return lap.averageHeartrateBpm < lap.targetLowHeartRateBpm ? "under" : "on";
  }
  return undefined;
};
