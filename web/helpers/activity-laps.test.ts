import assert from "node:assert/strict";
import { describe, it } from "node:test";

import { create } from "@bufbuild/protobuf";
import type { MessageInitShape } from "@bufbuild/protobuf";
import { ActivityLapSchema } from "gen/activities/v1/activities_pb";
import type { ActivityLap } from "gen/activities/v1/activities_pb";

import { lapTargetResult, stretchRanges, targetBands } from "./activity-laps";

const lap = (fields: MessageInitShape<typeof ActivityLapSchema>): ActivityLap =>
  create(ActivityLapSchema, fields);

// PaceLap is a lap run at a pace, planned between 4:00 and 4:30 a kilometer.
const paceLap = (secondsPerKm: number): ActivityLap =>
  lap({
    averageSpeedMps: 1000 / secondsPerKm,
    distanceMeters: 1000,
    plannedStep: {
      target: {
        case: "pace",
        value: { fastSecondsPerKilometer: 240, slowSecondsPerKilometer: 270 },
      },
    },
  });

// HeartRateLap is a lap at a heart rate, planned between 140 and 150 bpm.
const heartRateLap = (bpm: number): ActivityLap =>
  lap({
    averageHeartrateBpm: bpm,
    targetHighHeartRateBpm: 150,
    targetLowHeartRateBpm: 140,
  });

// PaceCeilingLap is a lap at a pace, planned no faster than 5:00/km.
const paceCeilingLap = (secondsPerKm: number): ActivityLap =>
  lap({
    averageSpeedMps: 1000 / secondsPerKm,
    plannedStep: {
      target: { case: "pace", value: { fastSecondsPerKilometer: 300 } },
    },
  });

// HeartRateCeilingLap is a lap at a heart rate, planned up to 145 bpm.
const heartRateCeilingLap = (bpm: number): ActivityLap =>
  lap({ averageHeartrateBpm: bpm, targetHighHeartRateBpm: 145 });

describe("stretchRanges", () => {
  it("ends each stretch where the next starts", () => {
    const ranges = stretchRanges(
      [
        { distanceMeters: 990, startDistanceMeters: 0 },
        { distanceMeters: 500, startDistanceMeters: 1000 },
      ],
      1
    );
    assert.deepEqual(ranges, [
      { active: false, endMeters: 1000, startMeters: 0 },
      { active: true, endMeters: 1500, startMeters: 1000 },
    ]);
  });
});

describe("targetBands", () => {
  const laps = [
    lap({ distanceMeters: 1000, startDistanceMeters: 0 }),
    lap({
      distanceMeters: 1000,
      plannedStep: {
        target: {
          case: "pace",
          value: { fastSecondsPerKilometer: 240, slowSecondsPerKilometer: 270 },
        },
      },
      startDistanceMeters: 1000,
      targetHighHeartRateBpm: 150,
      targetLowHeartRateBpm: 140,
    }),
  ];

  it("returns the pace targets of laps that have one", () => {
    assert.deepEqual(targetBands(laps, "pace"), [
      { endMeters: 2000, high: 270, low: 240, startMeters: 1000 },
    ]);
  });

  it("returns the heart rate targets in bpm", () => {
    assert.deepEqual(targetBands(laps, "heartRate"), [
      { endMeters: 2000, high: 150, low: 140, startMeters: 1000 },
    ]);
  });

  it("leaves the open side of a ceiling undefined", () => {
    const ceiling = lap({
      distanceMeters: 1000,
      plannedStep: {
        target: { case: "pace", value: { fastSecondsPerKilometer: 300 } },
      },
      targetHighHeartRateBpm: 145,
    });
    assert.deepEqual(targetBands([ceiling], "pace"), [
      { endMeters: 1000, high: undefined, low: 300, startMeters: 0 },
    ]);
    assert.deepEqual(targetBands([ceiling], "heartRate"), [
      { endMeters: 1000, high: 145, low: undefined, startMeters: 0 },
    ]);
  });
});

describe("lapTargetResult", () => {
  it("judges the pace against the target", () => {
    assert.equal(lapTargetResult(paceLap(230)), "over");
    assert.equal(lapTargetResult(paceLap(255)), "on");
    assert.equal(lapTargetResult(paceLap(280)), "under");
  });

  it("judges the heart rate against the target", () => {
    assert.equal(lapTargetResult(heartRateLap(155)), "over");
    assert.equal(lapTargetResult(heartRateLap(145)), "on");
    assert.equal(lapTargetResult(heartRateLap(135)), "under");
  });

  it("judges a ceiling only above it", () => {
    assert.equal(lapTargetResult(paceCeilingLap(290)), "over");
    assert.equal(lapTargetResult(paceCeilingLap(900)), "on");
    assert.equal(lapTargetResult(heartRateCeilingLap(150)), "over");
    assert.equal(lapTargetResult(heartRateCeilingLap(100)), "on");
  });

  it("doesn't judge without a target or an average", () => {
    assert.equal(lapTargetResult(lap({ averageSpeedMps: 4 })), undefined);
    assert.equal(lapTargetResult(heartRateLap(0)), undefined);
    assert.equal(lapTargetResult(paceLap(Infinity)), undefined);
  });
});
