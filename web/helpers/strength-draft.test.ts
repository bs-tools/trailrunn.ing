import assert from "node:assert/strict";
import { describe, it } from "node:test";

import { create } from "@bufbuild/protobuf";
import type { MessageInitShape } from "@bufbuild/protobuf";
import { Equipment, WeightUnit } from "gen/plans/v1/equipment_pb";
import {
  ExerciseEffort,
  PlannedExerciseSchema,
  StrengthWorkoutSchema,
} from "gen/plans/v1/plans_pb";
import type { PlannedExercise, StrengthWorkout } from "gen/plans/v1/plans_pb";

import { initialDraft, loggedSetOf, mergeDraft } from "./strength-draft";
import type { Draft, DraftSet } from "./strength-draft";

const pounds = (value: number) => ({ unit: WeightUnit.POUNDS, value });

const exercise = (
  fields: MessageInitShape<typeof PlannedExerciseSchema>
): PlannedExercise => create(PlannedExerciseSchema, fields);

const workout = (...exercises: PlannedExercise[]): StrengthWorkout =>
  create(StrengthWorkoutSchema, { exercises });

// The workout as first planned: hip abductions, then side planks.
const abduction = exercise({ exerciseId: "abduction", reps: 18, sets: 2 });
const plank = exercise({ exerciseId: "plank", holdSeconds: 40, sets: 2 });
const before = workout(abduction, plank);

// The workout after it changed over MCP: fewer reps and weights.
const after = workout(
  exercise({
    exerciseId: "abduction",
    leftReps: 12,
    reps: 10,
    sets: 2,
    weight: pounds(2),
  }),
  exercise({
    exerciseId: "plank",
    holdSeconds: 30,
    sets: 3,
    weight: pounds(1),
  })
);

// Opened returns the draft of a session opened before the change.
const opened = (): Draft => initialDraft(null, before).draft;

// At returns the item at an index of a list, which the test expects there.
const at = <Item>(list: Item[], index: number): Item => {
  const item = list[index];
  if (item === undefined) {
    throw new Error(`no item at ${index}`);
  }
  return item;
};

const doneSet = (set: DraftSet | undefined): DraftSet => {
  if (set === undefined) {
    throw new Error("no set");
  }
  return { ...set, done: true, effort: ExerciseEffort.JUST_RIGHT };
};

// Banded is a workout of band walks with a band.
const banded = (band: string) =>
  workout(exercise({ band, exerciseId: "walk", reps: 12, sets: 3 }));

// Ankles are ankle weights on both legs.
const ankles = (value: number) => ({
  count: 2,
  equipment: Equipment.ANKLE_WEIGHTS,
  weight: pounds(value),
});

describe("loggedSetOf", () => {
  it("logs the planned weights, without those set to 0", () => {
    const { draft } = initialDraft(
      null,
      workout(
        exercise({
          addedWeights: [ankles(2)],
          exerciseId: "calf",
          sets: 1,
          weight: pounds(15),
          weightCount: 1,
          weightEquipment: Equipment.DUMBBELLS,
        })
      )
    );
    const set = at(at(draft.exercises, 0).sets, 0);
    const logged = loggedSetOf(set);
    assert.deepEqual(logged.addedWeights, [ankles(2)]);
    assert.deepEqual(logged.weight, pounds(15));
    assert.equal(logged.weightCount, 1);
    assert.equal(logged.weightEquipment, Equipment.DUMBBELLS);
    const none = { ...at(set.addedWeights ?? [], 0), value: 0 };
    const without = loggedSetOf({ ...set, addedWeights: [none] });
    assert.deepEqual(without.addedWeights, []);
  });

  it("logs sets kept from before", () => {
    const logged = loggedSetOf({
      done: true,
      holdSeconds: 0,
      reps: 8,
      weight: pounds(10),
    });
    assert.deepEqual(logged.weight, pounds(10));
    assert.deepEqual(logged.addedWeights, []);
    assert.equal(logged.weightEquipment, Equipment.UNSPECIFIED);
  });
});

describe("mergeDraft", () => {
  it("takes a new band for sets not done, keeping done and edited ones", () => {
    const { draft } = initialDraft(null, banded("Green"));
    const walk = at(draft.exercises, 0);
    walk.sets = [
      doneSet(walk.sets[0]),
      { ...at(walk.sets, 1), band: "Blue" },
      at(walk.sets, 2),
    ];
    const merged = mergeDraft(draft, banded("Red"));
    assert.deepEqual(merged.changed, [0]);
    assert.deepEqual(
      merged.draft.exercises[0]?.sets.map((set) => set.band),
      ["Green", "Blue", "Red"]
    );
  });

  it("takes the new plan for sets not done", () => {
    const { changed, draft } = mergeDraft(opened(), after);
    assert.deepEqual(changed, [0, 1]);
    const [first, second] = draft.exercises;
    assert.equal(first?.sets.length, 2);
    assert.equal(first?.sets[0]?.reps, 10);
    assert.equal(first?.sets[0]?.leftReps, 12);
    assert.deepEqual(first?.sets[0]?.weight, pounds(2));
    // An added set is appended.
    assert.equal(second?.sets.length, 3);
    assert.equal(second?.sets[2]?.holdSeconds, 30);
    assert.deepEqual(second?.sets[2]?.weight, pounds(1));
  });

  it("keeps the values done sets were done with", () => {
    const draft = opened();
    const abductions = at(draft.exercises, 0);
    abductions.sets[0] = doneSet(abductions.sets[0]);
    const [merged] = mergeDraft(draft, after).draft.exercises;
    assert.equal(merged?.sets[0]?.done, true);
    assert.equal(merged?.sets[0]?.reps, 18);
    assert.deepEqual(merged?.sets[0]?.weight.value, 0);
    assert.equal(merged?.sets[0]?.effort, ExerciseEffort.JUST_RIGHT);
    assert.equal(merged?.sets[1]?.reps, 10);
  });

  it("keeps values the user edited", () => {
    const draft = opened();
    const planks = at(draft.exercises, 1);
    planks.sets[1] = { ...at(planks.sets, 1), holdSeconds: 45 };
    const [, merged] = mergeDraft(draft, after).draft.exercises;
    assert.equal(merged?.sets[0]?.holdSeconds, 30);
    assert.equal(merged?.sets[1]?.holdSeconds, 45);
    assert.equal(merged?.sets[2]?.holdSeconds, 30);
  });

  it("drops removed sets unless they're done", () => {
    const draft = opened();
    const planks = at(draft.exercises, 1);
    planks.sets[1] = doneSet(planks.sets[1]);
    const fewer = workout(
      abduction,
      exercise({ exerciseId: "plank", holdSeconds: 40, sets: 1 })
    );
    assert.equal(mergeDraft(draft, fewer).draft.exercises[1]?.sets.length, 2);
    planks.sets[1] = { ...at(planks.sets, 1), done: false };
    assert.equal(mergeDraft(draft, fewer).draft.exercises[1]?.sets.length, 1);
  });

  it("keeps ratings and notes", () => {
    const draft = opened();
    draft.notes = "Felt good";
    const abductions = at(draft.exercises, 0);
    abductions.notes = "Left side weaker";
    const merged = mergeDraft(draft, after).draft;
    assert.equal(merged.notes, "Felt good");
    assert.equal(merged.exercises[0]?.notes, "Left side weaker");
  });

  it("changes nothing when the plan hasn't changed", () => {
    const draft = opened();
    const { changed, draft: merged } = mergeDraft(draft, before);
    assert.deepEqual(changed, []);
    assert.deepEqual(merged, draft);
  });

  it("keeps done sets when exercises are reordered, added or removed", () => {
    const draft = opened();
    const abductions = at(draft.exercises, 0);
    abductions.sets[0] = doneSet(abductions.sets[0]);
    const clamshell = exercise({ exerciseId: "clamshell", reps: 10, sets: 2 });
    // Reordered, with a new exercise first.
    const reordered = mergeDraft(
      draft,
      workout(clamshell, plank, abduction)
    ).draft;
    assert.equal(reordered.exercises[0]?.exerciseId, "clamshell");
    assert.equal(reordered.exercises[2]?.sets[0]?.done, true);
    // Removed: the started exercise is kept to be logged.
    const removed = mergeDraft(draft, workout(plank)).draft;
    assert.equal(removed.exercises.length, 1);
    assert.equal(removed.unplanned?.[0]?.exerciseId, "abduction");
    assert.equal(removed.unplanned?.[0]?.sets[0]?.done, true);
    // An exercise not started is dropped.
    assert.equal(removed.unplanned?.length, 1);
    // And back in the plan, it's matched again.
    const back = mergeDraft(removed, before).draft;
    assert.equal(back.unplanned, undefined);
    assert.equal(back.exercises[0]?.sets[0]?.done, true);
  });

  it("matches the nth time an exercise is planned to its nth draft", () => {
    const twice = workout(abduction, abduction);
    const { draft } = initialDraft(null, twice);
    const second = at(draft.exercises, 1);
    second.sets[0] = doneSet(second.sets[0]);
    const merged = mergeDraft(draft, twice).draft;
    assert.equal(merged.exercises[0]?.sets[0]?.done, false);
    assert.equal(merged.exercises[1]?.sets[0]?.done, true);
  });
});

describe("initialDraft", () => {
  it("merges a draft kept from before plans were kept", () => {
    // Kept drafts from before have no plan, and no left side or ratings.
    const stored = JSON.stringify({
      effort: 0,
      exercises: [
        {
          effort: 0,
          exerciseId: "abduction",
          notes: "",
          sets: [
            { done: true, holdSeconds: 0, reps: 18, weight: pounds(0) },
            { done: false, holdSeconds: 0, reps: 18, weight: pounds(0) },
          ],
          stiffness: 0,
          volume: 0,
        },
        {
          effort: 0,
          exerciseId: "plank",
          notes: "",
          sets: [
            { done: false, holdSeconds: 40, reps: 0, weight: pounds(0) },
            { done: false, holdSeconds: 40, reps: 0, weight: pounds(0) },
          ],
          stiffness: 0,
          volume: 0,
        },
      ],
      notes: "",
    });
    const { changed, draft } = initialDraft(stored, after);
    assert.deepEqual(changed, [0, 1]);
    const [first, second] = draft.exercises;
    assert.equal(first?.sets[0]?.reps, 18);
    assert.equal(first?.sets[0]?.done, true);
    assert.equal(first?.sets[1]?.reps, 10);
    assert.deepEqual(first?.sets[1]?.weight, pounds(2));
    assert.equal(second?.sets.length, 3);
    assert.equal(second?.sets[0]?.holdSeconds, 30);
    // The merged draft keeps the plan, for the next merge.
    assert.equal(second?.planned?.holdSeconds, 30);
  });

  it("starts from the plan without a kept draft", () => {
    const { changed, draft } = initialDraft("", after);
    assert.deepEqual(changed, []);
    assert.equal(draft.exercises[1]?.sets.length, 3);
  });

  it("ignores a kept draft that doesn't parse", () => {
    const { draft } = initialDraft("{", after);
    assert.equal(draft.exercises.length, 2);
  });
});
