import type {
  Band,
  Equipment,
  OwnedEquipment,
} from "gen/plans/v1/equipment_pb";
import { WeightUnit } from "gen/plans/v1/equipment_pb";

import { formatWeight, hasWeight } from "./strength";

// OwnedBand is a band the user has, with its kind.
export interface OwnedBand {
  band: Band;
  equipment: Equipment;
}

// OwnedBands lists the user's bands, from the lightest of each kind.
export const ownedBands = (home: OwnedEquipment[]): OwnedBand[] =>
  home.flatMap(({ bands, equipment }) =>
    bands.map((band) => ({ band, equipment }))
  );

// FindBand finds a band by its name, ignoring case like the server.
export const findBand = (
  bands: OwnedBand[],
  name: string
): OwnedBand | undefined =>
  bands.find(({ band }) => band.name.toLowerCase() === name.toLowerCase());

/**
 * FormatResistance formats how hard a band pulls, e.g. "15–35 lb" or
 * "10 lb". Empty if it isn't known.
 */
export const formatResistance = (
  band: Pick<Band, "resistance" | "maxResistance">
): string => {
  if (!hasWeight(band.resistance)) {
    return "";
  }
  const most = band.maxResistance;
  if (!hasWeight(most)) {
    return formatWeight(band.resistance);
  }
  return most.unit === band.resistance.unit
    ? `${band.resistance.value}–${formatWeight(most)}`
    : `${formatWeight(band.resistance)} – ${formatWeight(most)}`;
};

/**
 * BandRow is a band as edited: its resistance as typed, which can be empty
 * or not a number yet.
 */
export interface BandRow {
  // Tells rows apart while their names change.
  key: string;
  name: string;
  least: string;
  most: string;
  unit: WeightUnit;
}

// BandRowOf returns a band to edit.
export const bandRowOf = (band: Band): BandRow => ({
  key: band.name,
  least: hasWeight(band.resistance) ? `${band.resistance.value}` : "",
  most: hasWeight(band.maxResistance) ? `${band.maxResistance.value}` : "",
  name: band.name,
  unit: band.resistance?.unit ?? WeightUnit.POUNDS,
});

// ParseWeight reads a typed weight, undefined if it's empty.
const parseWeight = (
  text: string,
  unit: WeightUnit
): { unit: WeightUnit; value: number } | undefined => {
  const value = Number(text.trim().replace(",", "."));
  return Number.isFinite(value) && value > 0 ? { unit, value } : undefined;
};

/**
 * BandsFromRows returns the bands to save, leaving out rows nothing was
 * typed in.
 */
export const bandsFromRows = (
  rows: BandRow[]
): {
  name: string;
  resistance: ReturnType<typeof parseWeight>;
  maxResistance: ReturnType<typeof parseWeight>;
}[] =>
  rows
    .filter((row) => `${row.name}${row.least}${row.most}`.trim() !== "")
    .map((row) => ({
      maxResistance: parseWeight(row.most, row.unit),
      name: row.name.trim(),
      resistance: parseWeight(row.least, row.unit),
    }));

// MoveRow moves a row up (-1) or down (1), or returns the rows as they are.
export const moveRow = <Row>(
  rows: Row[],
  index: number,
  offset: -1 | 1
): Row[] => {
  const row = rows[index];
  const target = index + offset;
  if (row === undefined || target < 0 || target >= rows.length) {
    return rows;
  }
  const rest = rows.filter((other) => other !== row);
  return [...rest.slice(0, target), row, ...rest.slice(target)];
};
