import assert from "node:assert/strict";
import { describe, it } from "node:test";

import { create } from "@bufbuild/protobuf";
import { Equipment, WeightUnit } from "gen/plans/v1/equipment_pb";
import { PlannedExerciseSchema } from "gen/plans/v1/plans_pb";

import {
  exerciseEquipment,
  formatDose,
  weightEquipment,
  weightNote,
} from "./strength";

const weight = { unit: WeightUnit.POUNDS, value: 10 };
const lunge = { eachSide: true, equipment: [] };
const goblet = {
  eachSide: false,
  equipment: [Equipment.KETTLEBELL, Equipment.MAT],
};
const unsaid = create(PlannedExerciseSchema, { reps: 10, sets: 3, weight });
const dumbbells = create(PlannedExerciseSchema, {
  reps: 10,
  sets: 3,
  weight,
  weightEquipment: Equipment.DUMBBELLS,
});
const bodyweight = create(PlannedExerciseSchema, { reps: 10, sets: 3 });

describe("weightEquipment", () => {
  it("takes what the plan says over the exercise", () => {
    assert.equal(weightEquipment(dumbbells, lunge), Equipment.DUMBBELLS);
    assert.equal(weightEquipment(dumbbells, goblet), Equipment.DUMBBELLS);
  });

  it("falls back to the exercise's only weights", () => {
    assert.equal(weightEquipment(unsaid, goblet), Equipment.KETTLEBELL);
    assert.equal(weightEquipment(unsaid, lunge), undefined);
    assert.equal(weightEquipment(unsaid, undefined), undefined);
    const either = { equipment: [Equipment.KETTLEBELL, Equipment.BARBELL] };
    assert.equal(weightEquipment(unsaid, either), undefined);
  });

  it("has none for bodyweight", () => {
    assert.equal(weightEquipment(bodyweight, goblet), undefined);
  });
});

describe("weightNote", () => {
  it("says what the weight is of", () => {
    assert.equal(weightNote(Equipment.DUMBBELLS), "per dumbbell");
    assert.equal(weightNote(Equipment.KETTLEBELL), "kettlebell");
    assert.equal(weightNote(Equipment.BARBELL), "barbell, bar included");
    assert.equal(weightNote(undefined), "");
  });
});

describe("exerciseEquipment", () => {
  it("puts the plan's weights in place of the exercise's", () => {
    assert.deepEqual(exerciseEquipment(dumbbells, goblet), [
      Equipment.DUMBBELLS,
      Equipment.MAT,
    ]);
    assert.deepEqual(exerciseEquipment(unsaid, goblet), goblet.equipment);
  });
});

describe("formatDose", () => {
  it("names the weight", () => {
    const dose = formatDose(dumbbells, lunge).replaceAll("\u00A0", " ");
    assert.equal(dose, "3 × 10 each side · 10 lb dumbbell");
  });
});
