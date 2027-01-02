import { create } from "@bufbuild/protobuf";
import type { Weight } from "gen/plans/v1/equipment_pb";
import { Equipment, WeightUnit } from "gen/plans/v1/equipment_pb";
import type { Exercise } from "gen/plans/v1/exercises_pb";
import { Muscle } from "gen/plans/v1/muscles_pb";
import type {
  ExerciseGroup as PlannedGroup,
  LoggedSet,
  PlannedExercise,
  StrengthWorkout,
} from "gen/plans/v1/plans_pb";
import {
  ExerciseGroupKind,
  PlannedExerciseSchema,
  StrengthWorkoutSchema,
  ExerciseEffort,
  ExerciseVolume,
  SessionEffort,
  Stiffness,
} from "gen/plans/v1/plans_pb";

// MUSCLE_LABELS are the names of the muscles, in the order of the enum.
export const MUSCLE_LABELS: { muscle: Muscle; label: string }[] = [
  { label: "Neck", muscle: Muscle.NECK },
  { label: "Upper back", muscle: Muscle.UPPER_BACK },
  { label: "Lats", muscle: Muscle.LATS },
  { label: "Lower back", muscle: Muscle.LOWER_BACK },
  { label: "Shoulders", muscle: Muscle.SHOULDERS },
  { label: "Chest", muscle: Muscle.CHEST },
  { label: "Biceps", muscle: Muscle.BICEPS },
  { label: "Triceps", muscle: Muscle.TRICEPS },
  { label: "Forearms", muscle: Muscle.FOREARMS },
  { label: "Abs", muscle: Muscle.ABS },
  { label: "Obliques", muscle: Muscle.OBLIQUES },
  { label: "Hip flexors", muscle: Muscle.HIP_FLEXORS },
  { label: "Glutes", muscle: Muscle.GLUTES },
  { label: "Hip abductors", muscle: Muscle.HIP_ABDUCTORS },
  { label: "Adductors", muscle: Muscle.ADDUCTORS },
  { label: "Quads", muscle: Muscle.QUADS },
  { label: "Hamstrings", muscle: Muscle.HAMSTRINGS },
  { label: "Calves", muscle: Muscle.CALVES },
  { label: "Shins", muscle: Muscle.SHINS },
  { label: "Feet", muscle: Muscle.FEET },
];

export const muscleLabel = (muscle: Muscle): string =>
  MUSCLE_LABELS.find((entry) => entry.muscle === muscle)?.label ?? "Other";

// MuscleSet is the muscles a workout or exercise works.
export interface MuscleSet {
  // The muscles worked hardest.
  primary: Muscle[];
  // The muscles also worked, without the primary ones.
  secondary: Muscle[];
}

// ByMuscle orders muscles as the enum does, from head to feet.
const byMuscle = (muscles: Iterable<Muscle>): Muscle[] => {
  const result = [...muscles];
  result.sort((first, second) => first - second);
  return result;
};

/**
 * WorkoutMuscles returns the muscles the exercises work: those any of them
 * works hardest, and the others they also work.
 */
export const workoutMuscles = (exercises: Exercise[]): MuscleSet => {
  const primary = new Set<Muscle>();
  const secondary = new Set<Muscle>();
  for (const exercise of exercises) {
    for (const muscle of exercise.primaryMuscles) {
      primary.add(muscle);
    }
    for (const muscle of exercise.secondaryMuscles) {
      secondary.add(muscle);
    }
  }
  return {
    primary: byMuscle(primary),
    secondary: byMuscle(
      [...secondary].filter((muscle) => !primary.has(muscle))
    ),
  };
};

/*
 * NBSP is a space lines don't break at, which keeps numbers with their
 * units: "90 s" rather than "90" at the end of a line and "s" on the next.
 */
const NBSP = "\u00A0";

// KeepTogether keeps the words of a short phrase on one line.
const keepTogether = (text: string): string => text.replaceAll(" ", NBSP);

// PerSide returns " each side" for exercises done on each side.
const perSide = (eachSide: boolean): string => (eachSide ? " each side" : "");

// FormatWeight formats a weight in its unit, e.g. "10 kg" or "25 lb".
export const formatWeight = (
  weight: Pick<Weight, "value" | "unit"> | undefined
): string => {
  if (weight === undefined || weight.value === 0) {
    return "Bodyweight";
  }
  const value = Number.isInteger(weight.value)
    ? String(weight.value)
    : weight.value.toFixed(1);
  return `${value}${NBSP}${weight.unit === WeightUnit.POUNDS ? "lb" : "kg"}`;
};

// HasWeight reports whether a weight is set, rather than bodyweight.
export const hasWeight = (weight: Weight | undefined): weight is Weight =>
  weight !== undefined && weight.value > 0;

/*
 * EQUIPMENT_LABELS are the names of the kinds of equipment, in the order of
 * the enum.
 */
export const EQUIPMENT_LABELS: {
  equipment: Equipment;
  label: string;
  // Whether it comes in fixed weights.
  weighted: boolean;
}[] = [
  { equipment: Equipment.DUMBBELLS, label: "Dumbbells", weighted: true },
  { equipment: Equipment.KETTLEBELL, label: "Kettlebells", weighted: true },
  {
    equipment: Equipment.BARBELL,
    label: "Barbell",
    weighted: true,
  },
  { equipment: Equipment.SQUAT_RACK, label: "Squat rack", weighted: false },
  {
    equipment: Equipment.MEDICINE_BALL,
    label: "Medicine balls",
    weighted: true,
  },
  { equipment: Equipment.BENCH, label: "Bench", weighted: false },
  { equipment: Equipment.STEP, label: "Step or box", weighted: false },
  { equipment: Equipment.MAT, label: "Mat", weighted: false },
  {
    equipment: Equipment.RESISTANCE_BAND,
    label: "Resistance bands",
    weighted: false,
  },
  { equipment: Equipment.MINI_BAND, label: "Mini bands", weighted: false },
  { equipment: Equipment.PULL_UP_BAR, label: "Pull-up bar", weighted: false },
  {
    equipment: Equipment.SUSPENSION_TRAINER,
    label: "Suspension trainer or rings",
    weighted: false,
  },
  { equipment: Equipment.FOAM_ROLLER, label: "Foam roller", weighted: false },
  { equipment: Equipment.SLIDERS, label: "Sliders", weighted: false },
  {
    equipment: Equipment.BALANCE_BOARD,
    label: "Balance board",
    weighted: false,
  },
  { equipment: Equipment.JUMP_ROPE, label: "Jump rope", weighted: false },
  {
    equipment: Equipment.ANKLE_WEIGHTS,
    label: "Ankle weights",
    weighted: true,
  },
  { equipment: Equipment.SLANT_BOARD, label: "Slant board", weighted: false },
  { equipment: Equipment.YOGA_BLOCKS, label: "Yoga blocks", weighted: false },
  { equipment: Equipment.STRAP, label: "Stretching strap", weighted: false },
  {
    equipment: Equipment.STABILITY_BALL,
    label: "Stability ball",
    weighted: false,
  },
];

// IsWeighted reports whether equipment comes in fixed weights.
export const isWeighted = (equipment: Equipment): boolean =>
  EQUIPMENT_LABELS.find((entry) => entry.equipment === equipment)?.weighted ??
  false;

// IsBanded reports whether equipment is bands, which the user has by name.
export const isBanded = (equipment: Equipment): boolean =>
  equipment === Equipment.RESISTANCE_BAND || equipment === Equipment.MINI_BAND;

export const equipmentLabel = (equipment: Equipment): string =>
  EQUIPMENT_LABELS.find((entry) => entry.equipment === equipment)?.label ??
  "Other";

/**
 * WeightEquipment returns what the weight of a planned exercise is, e.g.
 * dumbbells: what the plan says, or the only weights the exercise lists.
 * Undefined for bodyweight, or if neither says.
 */
export const weightEquipment = (
  planned: Pick<PlannedExercise, "weight" | "weightEquipment">,
  exercise: Pick<Exercise, "equipment"> | undefined
): Equipment | undefined => {
  if (!hasWeight(planned.weight)) {
    return undefined;
  }
  if (planned.weightEquipment !== Equipment.UNSPECIFIED) {
    return planned.weightEquipment;
  }
  const weighted = (exercise?.equipment ?? []).filter(isWeighted);
  return weighted.length === 1 ? weighted[0] : undefined;
};

/**
 * WEIGHT_NAMES name one of each kind of weight, as in "10 lb dumbbell".
 * Dumbbells and ankle weights are weighed each, whether one or two are used.
 */
const WEIGHT_NAMES = new Map<Equipment, { each: boolean; name: string }>([
  [Equipment.DUMBBELLS, { each: true, name: "dumbbell" }],
  [Equipment.KETTLEBELL, { each: false, name: "kettlebell" }],
  [Equipment.BARBELL, { each: false, name: "barbell" }],
  [Equipment.MEDICINE_BALL, { each: false, name: "medicine ball" }],
  [Equipment.ANKLE_WEIGHTS, { each: true, name: "ankle weight" }],
]);

/**
 * Load is a weight used in a set: what it is, UNSPECIFIED if that isn't
 * known, and how many are used at once, 0 if that isn't.
 */
export interface Load {
  equipment: Equipment;
  value: number;
  unit: WeightUnit;
  count: number;
}

/*
 * CountOf returns how many of a weight are used: as said, or one of those
 * that are used alone.
 */
const countOf = (equipment: Equipment, count: number): number =>
  count === 0 &&
  (equipment === Equipment.BARBELL ||
    equipment === Equipment.KETTLEBELL ||
    equipment === Equipment.MEDICINE_BALL)
    ? 1
    : count;

// LoadsOf returns the weights of a planned exercise or a logged set.
const loadsOf = (
  weighted: Pick<PlannedExercise | LoggedSet, "weight" | "addedWeights">,
  equipment: Equipment,
  count: number
): Load[] => [
  ...(hasWeight(weighted.weight)
    ? [
        {
          count: countOf(equipment, count),
          equipment,
          unit: weighted.weight.unit,
          value: weighted.weight.value,
        },
      ]
    : []),
  ...weighted.addedWeights.map((added) => ({
    count: added.count,
    equipment: added.equipment,
    unit: added.weight?.unit ?? WeightUnit.KILOGRAMS,
    value: added.weight?.value ?? 0,
  })),
];

/**
 * PlannedLoads returns the weights of a planned exercise, the main one
 * first. None for bodyweight.
 */
export const plannedLoads = (
  planned: PlannedExercise,
  exercise: Pick<Exercise, "equipment"> | undefined
): Load[] =>
  loadsOf(
    planned,
    weightEquipment(planned, exercise) ?? Equipment.UNSPECIFIED,
    planned.weightCount
  );

// KILOGRAMS_PER_POUND converts pounds to kilograms.
const KILOGRAMS_PER_POUND = 0.45359237;

/**
 * FormatTotal formats the total of weights in the unit of the first, e.g.
 * "19 lb" for a 15 lb dumbbell and two 2 lb ankle weights. Empty if it's
 * the weight of one, or it isn't known how many are used.
 */
export const formatTotal = (loads: Load[]): string => {
  const [first] = loads;
  if (
    first === undefined ||
    loads.some((load) => load.count === 0) ||
    (loads.length === 1 && first.count === 1)
  ) {
    return "";
  }
  const { unit } = first;
  let total = 0;
  for (const load of loads) {
    let { value } = load;
    if (load.unit !== unit) {
      value *=
        unit === WeightUnit.POUNDS
          ? 1 / KILOGRAMS_PER_POUND
          : KILOGRAMS_PER_POUND;
    }
    total += value * load.count;
  }
  return formatWeight({ unit, value: Math.round(total * 10) / 10 });
};

/**
 * FormatLoads formats weights with what they are, e.g. "15 lb dumbbell + 2
 * × 2 lb ankle weights (19 lb)", with the total of different ones.
 */
export const formatLoads = (loads: Load[]): string => {
  const parts = loads.map((load) => {
    const name = WEIGHT_NAMES.get(load.equipment)?.name;
    const several = load.count > 1;
    const weight = `${several ? `${load.count} × ` : ""}${formatWeight(load)}`;
    return keepTogether(
      name === undefined ? weight : `${weight} ${name}${several ? "s" : ""}`
    );
  });
  const total = loads.length > 1 ? formatTotal(loads) : "";
  return `${parts.join(" + ")}${total === "" ? "" : ` (${total})`}`;
};

// WeightName names a kind of weight, e.g. "ankle weight".
export const weightName = (equipment: Equipment): string =>
  WEIGHT_NAMES.get(equipment)?.name ?? "weight";

/**
 * WeightNote says what a weight is of, below it, e.g. "one dumbbell", "each
 * of 2 ankle weights", or "per dumbbell" if it isn't known how many are
 * used. Empty if it isn't known what it is.
 */
export const weightNote = (
  equipment: Equipment | undefined,
  count = 0
): string => {
  const kind =
    equipment === undefined ? undefined : WEIGHT_NAMES.get(equipment);
  if (kind === undefined) {
    return "";
  }
  if (equipment === Equipment.BARBELL) {
    return "barbell, bar included";
  }
  if (count > 1) {
    return `each of ${count} ${kind.name}s`;
  }
  if (count === 1 && kind.each) {
    return `one ${kind.name}`;
  }
  return kind.each ? `per ${kind.name}` : kind.name;
};

/**
 * ExerciseEquipment returns the equipment a planned exercise is done with:
 * the exercise's own, with what the plan's weights are in place of the weights
 * it lists, if the plan says, and the planned band's kind, if known, in place
 * of the bands it lists.
 */
export const exerciseEquipment = (
  planned: Pick<PlannedExercise, "weightEquipment" | "addedWeights" | "band">,
  exercise: Pick<Exercise, "equipment"> | undefined,
  bandKind?: Equipment
): Equipment[] => {
  let own = exercise?.equipment ?? [];
  if (planned.band !== "") {
    const kind = bandKind ?? own.find(isBanded) ?? Equipment.RESISTANCE_BAND;
    own = [...own.filter((equipment) => !isBanded(equipment)), kind];
  }
  return planned.weightEquipment === Equipment.UNSPECIFIED
    ? own
    : [
        planned.weightEquipment,
        ...planned.addedWeights.map((added) => added.equipment),
        ...own.filter((equipment) => !isWeighted(equipment)),
      ];
};

// FormatSeconds formats a short duration, like rest, as seconds or minutes.
export const formatSeconds = (seconds: number): string => {
  if (seconds < 120 || seconds % 60 !== 0) {
    return `${seconds}${NBSP}s`;
  }
  return `${seconds / 60}${NBSP}min`;
};

/**
 * FormatReps formats what a set is: its reps or how long it's held, with
 * the left side's first when it differs from the right side's, e.g. "10
 * left / 8 right".
 */
export const formatReps = (
  reps: number,
  holdSeconds: number,
  eachSide: boolean,
  leftReps = 0,
  leftHoldSeconds = 0
): string => {
  if (holdSeconds > 0) {
    return leftHoldSeconds > 0
      ? `${formatSeconds(leftHoldSeconds)} left / ${formatSeconds(holdSeconds)} right`
      : `${formatSeconds(holdSeconds)}${perSide(eachSide)}`;
  }
  if (reps > 0) {
    return leftReps > 0
      ? `${leftReps} left / ${reps} right`
      : `${reps}${perSide(eachSide)}`;
  }
  return `until done${perSide(eachSide)}`;
};

/**
 * FormatDose formats what to do of a planned exercise, e.g. "3 × 8 each
 * side · 10 kg dumbbell · rest 90 s". In a superset or circuit, inRounds leaves out
 * the sets, which are the group's rounds.
 */
export const formatDose = (
  planned: PlannedExercise,
  exercise: Pick<Exercise, "eachSide" | "equipment"> | undefined,
  inRounds = false
): string => {
  const eachSide = exercise?.eachSide ?? false;
  const reps = formatReps(
    planned.reps,
    planned.holdSeconds,
    eachSide,
    planned.leftReps,
    planned.leftHoldSeconds
  );
  const once = inRounds || (planned.sets === 1 && isOpen(planned));
  // Without "N ×" before them, reps need their unit.
  let alone = capitalize(reps);
  if (planned.reps > 0 && planned.holdSeconds === 0) {
    alone =
      planned.leftReps > 0
        ? `${planned.leftReps} reps left / ${planned.reps} right`
        : `${planned.reps} reps${perSide(eachSide)}`;
  }
  // Lines only break between the parts.
  const parts = [keepTogether(once ? alone : `${planned.sets} × ${reps}`)];
  const loads = plannedLoads(planned, exercise);
  if (loads.length > 0) {
    parts.push(formatLoads(loads));
  }
  if (planned.band !== "") {
    parts.push(planned.band);
  }
  if (planned.tempo !== "") {
    parts.push(planned.tempo);
  }
  if (planned.restSeconds > 0) {
    parts.push(keepTogether(`rest ${formatSeconds(planned.restSeconds)}`));
  }
  return parts.join(" · ");
};

/**
 * IsOpen reports whether an exercise is done until the user is done, with
 * neither reps nor a time.
 */
export const isOpen = (planned: PlannedExercise): boolean =>
  planned.reps === 0 && planned.holdSeconds === 0;

// Capitalize capitalizes the first letter of a text.
const capitalize = (text: string): string =>
  text.charAt(0).toUpperCase() + text.slice(1);

/**
 * FormatSet formats a logged set, e.g. "8 × 10 kg" of each weight, "12 × Red loop", "20 s",
 * "10 L / 8 R" or "Done".
 */
export const formatSet = (set: LoggedSet): string => {
  let reps = `${set.reps}`;
  if (set.holdSeconds > 0) {
    reps =
      set.leftHoldSeconds > 0
        ? `${formatSeconds(set.leftHoldSeconds)} L / ${formatSeconds(set.holdSeconds)} R`
        : formatSeconds(set.holdSeconds);
  } else if (set.reps === 0) {
    reps = "Done";
  } else if (set.leftReps > 0) {
    reps = `${set.leftReps} L / ${set.reps} R`;
  }
  const loads = loadsOf(set, set.weightEquipment, set.weightCount);
  let weight = "";
  if (loads.length > 1 || set.addedWeights.length > 0) {
    weight = formatLoads(loads);
  } else if (hasWeight(set.weight)) {
    weight = formatWeight(set.weight);
  }
  const load = [weight, set.band].filter((part) => part !== "").join(" + ");
  return load === ""
    ? keepTogether(reps)
    : `${keepTogether(`${reps} ×`)}${NBSP}${load}`;
};

// FeedbackStyle is how a rating is shown.
export interface FeedbackStyle {
  label: string;
  // Tailwind classes for a badge.
  badgeClass: string;
}

const EASIER = "bg-sky-50 text-sky-800 ring-sky-200";
const RIGHT = "bg-emerald-50 text-emerald-800 ring-emerald-200";
const HARDER = "bg-brand-50 text-brand-800 ring-brand-200";

export const EXERCISE_EFFORTS: {
  effort: ExerciseEffort;
  style: FeedbackStyle;
}[] = [
  {
    effort: ExerciseEffort.TOO_EASY,
    style: { badgeClass: EASIER, label: "Too easy" },
  },
  {
    effort: ExerciseEffort.JUST_RIGHT,
    style: { badgeClass: RIGHT, label: "Just right" },
  },
  {
    effort: ExerciseEffort.TOO_HARD,
    style: { badgeClass: HARDER, label: "Too hard" },
  },
];

export const EXERCISE_VOLUMES: {
  volume: ExerciseVolume;
  style: FeedbackStyle;
}[] = [
  {
    style: { badgeClass: EASIER, label: "Too few reps" },
    volume: ExerciseVolume.TOO_FEW,
  },
  {
    style: { badgeClass: RIGHT, label: "Reps about right" },
    volume: ExerciseVolume.ABOUT_RIGHT,
  },
  {
    style: { badgeClass: HARDER, label: "Too many reps" },
    volume: ExerciseVolume.TOO_MANY,
  },
];

const STIFF = "bg-amber-50 text-amber-800 ring-amber-200";
const SORE = "bg-red-50 text-red-800 ring-red-200";

// STIFFNESSES are how stiff a warm-up or cool-down exercise felt.
export const STIFFNESSES: {
  stiffness: Stiffness;
  style: FeedbackStyle;
}[] = [
  {
    stiffness: Stiffness.LOOSE,
    style: { badgeClass: RIGHT, label: "Loose" },
  },
  {
    stiffness: Stiffness.A_BIT_STIFF,
    style: { badgeClass: EASIER, label: "A bit stiff" },
  },
  {
    stiffness: Stiffness.STIFF,
    style: { badgeClass: STIFF, label: "Stiff" },
  },
  {
    stiffness: Stiffness.SORE,
    style: { badgeClass: SORE, label: "Sore" },
  },
];

export const SESSION_EFFORTS: { effort: SessionEffort; label: string }[] = [
  { effort: SessionEffort.VERY_EASY, label: "Very easy" },
  { effort: SessionEffort.EASY, label: "Easy" },
  { effort: SessionEffort.ABOUT_RIGHT, label: "About right" },
  { effort: SessionEffort.HARD, label: "Hard" },
  { effort: SessionEffort.VERY_HARD, label: "Very hard" },
];

export const sessionEffortLabel = (effort: SessionEffort): string =>
  SESSION_EFFORTS.find((entry) => entry.effort === effort)?.label ?? "";

// FeedbackStyles returns how the ratings of a logged exercise are shown.
export const feedbackStyles = (
  effort: ExerciseEffort,
  volume: ExerciseVolume,
  stiffness: Stiffness = Stiffness.UNSPECIFIED
): FeedbackStyle[] => {
  const styles: FeedbackStyle[] = [];
  const stiffnessStyle = STIFFNESSES.find(
    (entry) => entry.stiffness === stiffness
  );
  if (stiffnessStyle !== undefined) {
    styles.push(stiffnessStyle.style);
  }
  const effortStyle = EXERCISE_EFFORTS.find((entry) => entry.effort === effort);
  if (effortStyle !== undefined) {
    styles.push(effortStyle.style);
  }
  const volumeStyle = EXERCISE_VOLUMES.find((entry) => entry.volume === volume);
  if (volumeStyle !== undefined) {
    styles.push(volumeStyle.style);
  }
  return styles;
};

/**
 * SetFeedbackStyles returns how the ratings of each set of an exercise are
 * shown, e.g. "Set 1: Too easy". A single rated set isn't numbered.
 */
export const setFeedbackStyles = (
  sets: { effort?: ExerciseEffort; stiffness?: Stiffness }[]
): FeedbackStyle[] =>
  sets.flatMap((set, index) =>
    feedbackStyles(
      set.effort ?? ExerciseEffort.UNSPECIFIED,
      ExerciseVolume.UNSPECIFIED,
      set.stiffness ?? Stiffness.UNSPECIFIED
    ).map((style) => ({
      badgeClass: style.badgeClass,
      label:
        sets.length === 1 ? style.label : `Set ${index + 1}: ${style.label}`,
    }))
  );

/**
 * LoggedFeedbackStyles returns how a logged exercise's ratings are shown:
 * each set's, then the exercise's.
 */
export const loggedFeedbackStyles = (logged: {
  effort: ExerciseEffort;
  volume: ExerciseVolume;
  stiffness: Stiffness;
  sets: { effort?: ExerciseEffort; stiffness?: Stiffness }[];
}): FeedbackStyle[] => [
  ...setFeedbackStyles(logged.sets),
  ...feedbackStyles(logged.effort, logged.volume, logged.stiffness),
];

// ExerciseGroup is consecutive exercises of a workout in the same group.
export interface ExerciseGroup<Item> {
  // Empty if the exercises have no group.
  name: string;
  items: { item: Item; index: number }[];
}

// GroupExercises groups consecutive exercises with the same group name.
export const groupExercises = <Item extends { group: string }>(
  exercises: Item[]
): ExerciseGroup<Item>[] => {
  const groups: ExerciseGroup<Item>[] = [];
  for (const [index, item] of exercises.entries()) {
    const last = groups.at(-1);
    if (last?.name === item.group) {
      last.items.push({ index, item });
    } else {
      groups.push({ items: [{ index, item }], name: item.group });
    }
  }
  return groups;
};

/**
 * RoundGroup returns the superset or circuit a group of a strength workout
 * is, or undefined for straight sets.
 */
export const roundGroup = (
  groups: PlannedGroup[],
  name: string
): PlannedGroup | undefined =>
  groups.find(
    (group) =>
      group.name === name &&
      (group.kind === ExerciseGroupKind.SUPERSET ||
        group.kind === ExerciseGroupKind.CIRCUIT)
  );

/**
 * FormatRounds formats how a superset or circuit is done, e.g. "Circuit ·
 * 2 rounds" and "Rest 45 s between rounds".
 */
export const formatRounds = (
  group: PlannedGroup
): { rounds: string; rest: string } => {
  const kind =
    group.kind === ExerciseGroupKind.CIRCUIT ? "Circuit" : "Superset";
  const count = group.rounds ?? 1;
  const restSeconds = group.restSeconds ?? 0;
  const rounds = `${kind} · ${count} ${count === 1 ? "round" : "rounds"}`;
  let rest = "No rest between rounds";
  if (count === 1) {
    rest = restSeconds > 0 ? `Rest ${formatSeconds(restSeconds)} after` : "";
  } else if (restSeconds > 0) {
    rest = `Rest ${formatSeconds(restSeconds)} between rounds`;
  }
  return { rest, rounds };
};

/**
 * WithRoundSets returns a strength workout with the exercises of its
 * supersets and circuits given their group's rounds as their sets, as
 * they're done that many times, for following the workout set by set.
 */
export const withRoundSets = (strength: StrengthWorkout): StrengthWorkout =>
  create(StrengthWorkoutSchema, {
    ...strength,
    exercises: strength.exercises.map((planned) => {
      const group = roundGroup(strength.groups, planned.group);
      return group === undefined
        ? planned
        : create(PlannedExerciseSchema, {
            ...planned,
            sets: group.rounds ?? 1,
          });
    }),
  });

/**
 * IsEasyGroup reports whether a group of a strength workout is a warm-up or
 * cool-down, rated by stiffness rather than effort.
 */
export const isEasyGroup = (groups: PlannedGroup[], name: string): boolean =>
  groups.some(
    (group) =>
      group.name === name &&
      (group.kind === ExerciseGroupKind.WARM_UP ||
        group.kind === ExerciseGroupKind.COOL_DOWN)
  );
