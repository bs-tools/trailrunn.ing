import assert from "node:assert/strict";
import { describe, it } from "node:test";

import { create } from "@bufbuild/protobuf";
import type { MessageInitShape } from "@bufbuild/protobuf";
import {
  ActivitySchema,
  ActivityStreamsSchema,
} from "gen/activities/v1/activities_pb";
import type {
  ActivityStreams,
  ActivityStreamsSchema as StreamsSchema,
} from "gen/activities/v1/activities_pb";

import { buildTrack, PACE_PLOT_RANGE } from "./activity-track";

const activity = create(ActivitySchema, {});

/**
 * Streams returns the streams of a run along a line, with a point every
 * second, at the given speeds in meters per second. The distance stream
 * follows the speeds, so the pace can be derived from it too.
 */
const streams = (
  speeds: number[],
  fields: MessageInitShape<typeof StreamsSchema> = {}
): ActivityStreams => {
  const distances: number[] = [];
  let distance = 0;
  for (const speed of speeds) {
    distances.push(distance);
    distance += speed;
  }
  return create(ActivityStreamsSchema, {
    altitudeMeters: speeds.map(() => 100),
    distanceMeters: distances,
    lat: speeds.map((_speed, index) => 49.7 + index * 1e-5),
    lng: speeds.map(() => -123.15),
    timeSeconds: speeds.map((_speed, index) => index),
    velocityMps: speeds,
    ...fields,
  });
};

// Rounded rounds the pace to whole seconds per kilometer, keeping NaN.
const rounded = (paces: number[]): number[] =>
  paces.map((pace) => (Number.isNaN(pace) ? NaN : Math.round(pace)));

describe("buildTrack", () => {
  it("takes the pace from the speed stream", () => {
    const track = buildTrack(activity, streams([4, 4, 4, 4, 4]));
    assert.deepEqual(rounded(track.pace), [250, 250, 250, 250, 250]);
    assert.equal(track.pace.length, track.profile.length);
  });

  it("derives the pace from distance and time without a speed stream", () => {
    const track = buildTrack(
      activity,
      streams([5, 5, 5, 5, 5], { velocityMps: [] })
    );
    assert.deepEqual(rounded(track.pace), [200, 200, 200, 200, 200]);
  });

  it("smooths noisy speeds", () => {
    const speeds = Array.from({ length: 60 }, (_value, index) =>
      index % 2 === 0 ? 3 : 5
    );
    const track = buildTrack(activity, streams(speeds));
    // In the middle, the window holds about as many of each speed.
    for (const pace of track.pace.slice(15, 45)) {
      assert.ok(Math.abs(pace - 250) < 15, `pace ${pace} isn't about 250`);
    }
  });

  it("leaves gaps at stops, without slowing down the points around them", () => {
    const track = buildTrack(activity, streams([4, 4, 0, 0.2, 4, 4]));
    assert.deepEqual(rounded(track.pace), [250, 250, NaN, NaN, 250, 250]);
    assert.deepEqual(rounded(track.plottedPace), [
      250,
      250,
      NaN,
      NaN,
      250,
      250,
    ]);
  });

  it("clamps the plotted pace but not the real one", () => {
    /*
     * A slow power-hike, then a fast downhill, a minute apart so that they
     * aren't smoothed together.
     */
    const track = buildTrack(
      activity,
      streams([0.8, 0.8, 0.8, 8, 8, 8], {
        timeSeconds: [0, 60, 120, 180, 240, 300],
      })
    );
    assert.equal(Math.round(track.pace[0] ?? 0), 1250);
    assert.equal(track.plottedPace[0], PACE_PLOT_RANGE.slowest);
    assert.equal(Math.round(track.pace.at(-1) ?? 0), 125);
    assert.equal(track.plottedPace.at(-1), PACE_PLOT_RANGE.fastest);
  });

  it("derives the pace when the speed stream doesn't match the track", () => {
    const track = buildTrack(
      activity,
      streams([5, 5, 5, 5], { velocityMps: [5, 5] })
    );
    assert.deepEqual(rounded(track.pace), [200, 200, 200, 200]);
  });

  it("has no pace without a speed stream or distance and time streams", () => {
    const track = buildTrack(
      activity,
      streams([5, 5, 5, 5], { timeSeconds: [0, 1], velocityMps: [] })
    );
    assert.deepEqual(track.pace, []);
    assert.deepEqual(track.plottedPace, []);
    assert.equal(track.profile.length, 4);
  });

  it("plots the grade-adjusted pace, with gaps where stopped", () => {
    const track = buildTrack(
      activity,
      streams([4, 4, 0, 4], { gradeAdjustedVelocityMps: [5, 5, 3, 5] })
    );
    assert.deepEqual(rounded(track.gradeAdjustedPace), [200, 200, NaN, 200]);
    assert.deepEqual(rounded(track.plottedGradeAdjustedPace), [
      200,
      200,
      NaN,
      200,
    ]);
  });

  it("has no grade-adjusted pace without its stream", () => {
    const track = buildTrack(activity, streams([4, 4, 4, 4]));
    assert.deepEqual(track.gradeAdjustedPace, []);
    assert.deepEqual(track.plottedGradeAdjustedPace, []);
  });

  it("has no pace without streams", () => {
    const track = buildTrack(activity, undefined);
    assert.deepEqual(track.pace, []);
    assert.deepEqual(track.profile, []);
  });
});
