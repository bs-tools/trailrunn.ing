import assert from "node:assert/strict";
import { describe, it } from "node:test";

import { create } from "@bufbuild/protobuf";
import {
  Equipment,
  OwnedEquipmentSchema,
  WeightUnit,
} from "gen/plans/v1/equipment_pb";
import { LoggedSetSchema, PlannedExerciseSchema } from "gen/plans/v1/plans_pb";

import {
  bandsFromRows,
  findBand,
  formatResistance,
  moveRow,
  ownedBands,
} from "./bands";
import {
  exerciseEquipment,
  formatDose,
  formatSet,
  formatTotal,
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

const pounds = (value: number) => ({ unit: WeightUnit.POUNDS, value });
const home = [
  create(OwnedEquipmentSchema, {
    bands: [
      { name: "Yellow mini" },
      { maxResistance: pounds(35), name: "Red loop", resistance: pounds(15) },
    ],
    equipment: Equipment.MINI_BAND,
  }),
];

describe("bands", () => {
  it("finds a band by name, ignoring case", () => {
    const bands = ownedBands(home);
    assert.equal(findBand(bands, "red LOOP")?.band.name, "Red loop");
    assert.equal(findBand(bands, "Blue"), undefined);
  });

  it("formats a resistance, range or neither", () => {
    const [yellow, red] = ownedBands(home).map(({ band }) =>
      formatResistance(band).replaceAll("\u00A0", " ")
    );
    assert.equal(yellow, "");
    assert.equal(red, "15–35 lb");
  });

  it("saves the rows something was typed in", () => {
    const empty = { key: "a", least: "", most: "", name: " " };
    const unit = WeightUnit.POUNDS;
    assert.deepEqual(
      bandsFromRows([
        { ...empty, unit },
        { key: "b", least: "2,5", most: "", name: "Red ", unit },
      ]),
      [{ maxResistance: undefined, name: "Red", resistance: pounds(2.5) }]
    );
  });

  it("moves a row, but not past the ends", () => {
    assert.deepEqual(moveRow([1, 2, 3], 0, 1), [2, 1, 3]);
    assert.deepEqual(moveRow([1, 2, 3], 2, -1), [1, 3, 2]);
    assert.deepEqual(moveRow([1, 2, 3], 2, 1), [1, 2, 3]);
  });

  it("names the band of a plan and a set", () => {
    const planned = create(PlannedExerciseSchema, {
      band: "Red loop",
      reps: 12,
      sets: 3,
    });
    const text = formatDose(planned, lunge).replaceAll("\u00A0", " ");
    assert.equal(text, "3 × 12 each side · Red loop");
    const set = create(LoggedSetSchema, {
      band: "Red loop",
      reps: 8,
      weight: pounds(60),
    });
    assert.equal(
      formatSet(set).replaceAll("\u00A0", " "),
      "8 × 60 lb + Red loop"
    );
    assert.deepEqual(
      exerciseEquipment(
        planned,
        { equipment: [Equipment.RESISTANCE_BAND] },
        Equipment.MINI_BAND
      ),
      [Equipment.MINI_BAND]
    );
  });
});

// Text puts plain spaces in place of those lines don't break at.
const text = (value: string) => value.replaceAll("\u00A0", " ");

describe("added weights", () => {
  const cuffs = {
    count: 2,
    equipment: Equipment.ANKLE_WEIGHTS,
    weight: pounds(2),
  };
  const planned = create(PlannedExerciseSchema, {
    addedWeights: [cuffs],
    reps: 12,
    sets: 3,
    weight: pounds(15),
    weightCount: 1,
    weightEquipment: Equipment.DUMBBELLS,
  });

  it("names each weight and their total", () => {
    assert.equal(
      text(formatDose(planned, { eachSide: false, equipment: [] })),
      "3 × 12 · 15 lb dumbbell + 2 × 2 lb ankle weights (19 lb)"
    );
    assert.deepEqual(exerciseEquipment(planned, undefined), [
      Equipment.DUMBBELLS,
      Equipment.ANKLE_WEIGHTS,
    ]);
    const set = create(LoggedSetSchema, {
      addedWeights: [cuffs],
      reps: 10,
      weight: pounds(20),
      weightCount: 1,
      weightEquipment: Equipment.DUMBBELLS,
    });
    assert.equal(
      text(formatSet(set)),
      "10 × 20 lb dumbbell + 2 × 2 lb ankle weights (24 lb)"
    );
  });

  it("totals only counts that are known, in the first unit", () => {
    const load = { equipment: Equipment.DUMBBELLS, ...pounds(20) };
    assert.equal(formatTotal([{ ...load, count: 0 }]), "");
    assert.equal(formatTotal([{ ...load, count: 1 }]), "");
    assert.equal(text(formatTotal([{ ...load, count: 2 }])), "40 lb");
    const kettlebell = {
      count: 1,
      equipment: Equipment.KETTLEBELL,
      unit: WeightUnit.KILOGRAMS,
      value: 16,
    };
    assert.equal(
      text(formatTotal([kettlebell, { ...load, count: 1 }])),
      "25.1 kg"
    );
  });

  it("reads a set with a single weight as before", () => {
    const set = create(LoggedSetSchema, { reps: 8, weight: pounds(25) });
    assert.equal(text(formatSet(set)), "8 × 25 lb");
  });
});
