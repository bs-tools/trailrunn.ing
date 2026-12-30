import { inputClass } from "@components/ui/styles";
import {
  ChevronDownIcon,
  ChevronUpIcon,
  XMarkIcon,
} from "@heroicons/react/24/outline";
import { WeightUnit } from "gen/plans/v1/equipment_pb";
import type { BandRow } from "helpers/bands";
import { moveRow } from "helpers/bands";
import React from "react";

interface BandEditorProps {
  // The kind of bands, e.g. "Mini bands".
  label: string;
  // The bands, from the lightest.
  rows: BandRow[];
  onChange: (rows: BandRow[]) => void;
}

const iconButton =
  "flex size-9 items-center justify-center rounded-md text-gray-600 hover:bg-gray-100 disabled:text-gray-300";

/**
 * BandEditor lists the bands of a kind from the lightest to the heaviest,
 * which is the order to progress through them in, each with a name and, if
 * the user knows it, its resistance.
 */
const BandEditor: React.FC<BandEditorProps> = ({ label, rows, onChange }) => {
  const change = (index: number, fields: Partial<BandRow>) => {
    onChange(
      rows.map((row, position) =>
        position === index ? { ...row, ...fields } : row
      )
    );
  };
  return (
    <div className="flex flex-col gap-2 pl-8">
      {rows.length > 0 && (
        <ol className="flex flex-col gap-2" aria-label={label}>
          {rows.map((row, index) => {
            const name = row.name === "" ? `band ${index + 1}` : row.name;
            return (
              <li
                key={row.key}
                className="flex flex-col gap-1.5 rounded-lg border border-gray-200 p-2"
              >
                <div className="flex items-center gap-1">
                  <input
                    className={`${inputClass} text-base`}
                    aria-label={`Name of band ${index + 1}`}
                    placeholder="Name, e.g. Red loop"
                    maxLength={40}
                    required={row.least !== "" || row.most !== ""}
                    value={row.name}
                    onChange={(event) => {
                      change(index, { name: event.target.value });
                    }}
                  />
                  <button
                    type="button"
                    className={iconButton}
                    aria-label={`Move ${name} up, as lighter`}
                    title="Lighter"
                    disabled={index === 0}
                    onClick={() => {
                      onChange(moveRow(rows, index, -1));
                    }}
                  >
                    <ChevronUpIcon className="size-4" />
                  </button>
                  <button
                    type="button"
                    className={iconButton}
                    aria-label={`Move ${name} down, as heavier`}
                    title="Heavier"
                    disabled={index === rows.length - 1}
                    onClick={() => {
                      onChange(moveRow(rows, index, 1));
                    }}
                  >
                    <ChevronDownIcon className="size-4" />
                  </button>
                  <button
                    type="button"
                    className={iconButton}
                    aria-label={`Remove ${name}`}
                    title="Remove"
                    onClick={() => {
                      onChange(rows.filter((other) => other !== row));
                    }}
                  >
                    <XMarkIcon className="size-4" />
                  </button>
                </div>
                <div className="flex items-center gap-1.5 text-sm text-gray-600">
                  {(["least", "most"] as const).map((end) => (
                    <React.Fragment key={end}>
                      {end === "most" && <span>to</span>}
                      <span className="w-20">
                        <input
                          className={`${inputClass} text-base tabular-nums`}
                          inputMode="decimal"
                          pattern="\s*[0-9]*[.,]?[0-9]*\s*"
                          title="A number"
                          aria-label={
                            end === "least"
                              ? `Strength of ${name}`
                              : `Most strength of ${name}, if it's a range`
                          }
                          placeholder={end === "least" ? "Strength" : "–"}
                          value={row[end]}
                          onChange={(event) => {
                            change(index, { [end]: event.target.value });
                          }}
                        />
                      </span>
                    </React.Fragment>
                  ))}
                  <button
                    type="button"
                    aria-label="Switch between kilograms and pounds"
                    title="kg or lb"
                    className="min-h-9 rounded-md px-2 font-medium text-gray-700 ring-1 ring-gray-300 ring-inset"
                    onClick={() => {
                      change(index, {
                        unit:
                          row.unit === WeightUnit.POUNDS
                            ? WeightUnit.KILOGRAMS
                            : WeightUnit.POUNDS,
                      });
                    }}
                  >
                    {row.unit === WeightUnit.POUNDS ? "lb" : "kg"}
                  </button>
                </div>
              </li>
            );
          })}
        </ol>
      )}
      <button
        type="button"
        className="min-h-9 self-start rounded-md px-2.5 text-sm font-medium text-brand-600 hover:bg-brand-50"
        onClick={() => {
          onChange([
            ...rows,
            {
              key: crypto.randomUUID(),
              least: "",
              most: "",
              name: "",
              // Bands of a kind are usually marked in the same unit.
              unit: rows.at(-1)?.unit ?? WeightUnit.POUNDS,
            },
          ]);
        }}
      >
        Add a band
      </button>
      <p className="text-xs text-gray-500">
        From the lightest to the heaviest: workouts progress in this order. Add
        the strength if it&apos;s marked on the band, one number or a range.
      </p>
    </div>
  );
};

export default BandEditor;
