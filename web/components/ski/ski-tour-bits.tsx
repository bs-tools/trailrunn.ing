import { timestampDate } from "@bufbuild/protobuf/wkt";
import { gearLabel } from "@components/gear/gear-labels";
import { linkClass } from "@components/ui/styles";
import {
  ArrowTopRightOnSquareIcon,
  ExclamationTriangleIcon,
} from "@heroicons/react/24/outline";
import type { MountainReport, WeatherStation, Webcam } from "gen/geo/v1/geo_pb";
import type { GearPhase } from "gen/plans/v1/gear_pb";
import { compassDirection } from "helpers/weather";
import React from "react";

import { formatAge, formatDistance } from "./ski-conditions";

// ExternalLink links to another site in a new tab.
const ExternalLink: React.FC<{ href: string; children: React.ReactNode }> = ({
  href,
  children,
}) => (
  <a
    href={href}
    target="_blank"
    rel="noreferrer"
    className={`${linkClass} inline-flex items-center gap-0.5`}
  >
    {children}
    <ArrowTopRightOnSquareIcon className="size-3 shrink-0" aria-hidden="true" />
  </a>
);

// Signed formats a change with its sign, e.g. "+12 cm".
const signed = (value: number, unit: string): string => {
  const rounded = Math.round(value);
  let sign = "";
  if (rounded > 0) {
    sign = "+";
  } else if (rounded < 0) {
    sign = "−";
  }
  return `${sign}${Math.abs(rounded)} ${unit}`;
};

// Reading is one of a station's readings, with its label.
const Reading: React.FC<{ label: string; children: React.ReactNode }> = ({
  label,
  children,
}) => (
  <div>
    <dt className="text-xs text-gray-500">{label}</dt>
    <dd className="font-medium text-gray-900">{children}</dd>
  </div>
);

interface StationsListProps {
  stations: WeatherStation[];
  webcams: Webcam[];
  now: Date;
}

/**
 * StationsList shows the latest readings of the weather stations near a
 * tour, and links to the webcams and station pages, to check the snow and
 * wind the forecast's model can only guess at.
 */
export const StationsList: React.FC<StationsListProps> = ({
  stations,
  webcams,
  now,
}) => (
  <div className="flex flex-col gap-4 text-sm">
    {stations.length === 0 && (
      <p className="text-gray-500">
        No stations with snow readings within 30 km.
      </p>
    )}
    {stations.map((station) => (
      <section key={station.name} className="flex flex-col gap-2">
        <div className="flex flex-wrap items-baseline justify-between gap-x-2">
          <h3 className="font-semibold text-gray-900">
            <ExternalLink href={station.url}>{station.name}</ExternalLink>
          </h3>
          <span className="text-xs text-gray-500 tabular-nums">
            {Math.round(station.elevationMeters)} m ·{" "}
            {formatDistance(station.distanceMeters)} away
          </span>
        </div>
        <dl className="grid grid-cols-3 gap-x-3 gap-y-1 tabular-nums">
          {station.snowDepthCm !== undefined && (
            <Reading label="Snow">{Math.round(station.snowDepthCm)} cm</Reading>
          )}
          {station.snowChange24HoursCm !== undefined && (
            <Reading label="24 h">
              {signed(station.snowChange24HoursCm, "cm")}
            </Reading>
          )}
          {station.snowChange7DaysCm !== undefined && (
            <Reading label="7 days">
              {signed(station.snowChange7DaysCm, "cm")}
            </Reading>
          )}
          {station.airTemperatureCelsius !== undefined && (
            <Reading label="Air">
              {Math.round(station.airTemperatureCelsius)} °C
            </Reading>
          )}
          {station.surfaceTemperatureCelsius !== undefined && (
            <Reading label="Snow surface">
              {Math.round(station.surfaceTemperatureCelsius)} °C
            </Reading>
          )}
          {station.windSpeedKmh !== undefined && (
            <Reading label="Wind">
              {Math.round(station.windSpeedKmh)} km/h
              {station.windDirectionDegrees !== undefined &&
                ` ${compassDirection(station.windDirectionDegrees)}`}
            </Reading>
          )}
        </dl>
        <p className="text-xs text-gray-500">
          {station.source}
          {station.observeTime !== undefined &&
            `, ${formatAge(timestampDate(station.observeTime), now)}`}
          . A sensor's latest reading: a jump of tens of centimeters can be
          noise, so check the trend on the station's page.
        </p>
      </section>
    ))}
    {webcams.length > 0 && (
      <section className="flex flex-col gap-1 border-t border-gray-100 pt-3">
        <h3 className="text-xs font-medium tracking-wide text-gray-500 uppercase">
          Webcams and station pages
        </h3>
        <ul className="flex flex-col gap-2">
          {webcams.map((webcam) => (
            <li key={webcam.url}>
              <ExternalLink href={webcam.url}>
                {webcam.station ? "📈" : "📷"} {webcam.name}
              </ExternalLink>
              <p className="text-xs text-gray-600">
                {webcam.description}. {webcam.source},{" "}
                {formatDistance(webcam.distanceMeters)} away.
              </p>
            </li>
          ))}
        </ul>
      </section>
    )}
  </div>
);

interface ReportsListProps {
  reports: MountainReport[];
  now: Date;
}

/**
 * ReportsList shows recent trip reports near a tour, from the Mountain
 * Information Network: what people found, how long ago, with links.
 */
export const ReportsList: React.FC<ReportsListProps> = ({ reports, now }) => {
  if (reports.length === 0) {
    return (
      <p className="text-sm text-gray-500">
        No trip reports within 30 km in the last two weeks. There are few early
        in the season: look further on{" "}
        <ExternalLink href="https://avalanche.ca/map">
          Avalanche Canada's map
        </ExternalLink>
        , and share yours after the tour.
      </p>
    );
  }
  return (
    <ul className="flex flex-col divide-y divide-gray-100 text-sm">
      {reports.map((report) => (
        <li key={report.id} className="flex gap-3 py-2 first:pt-0 last:pb-0">
          {report.photoUrl !== "" && (
            <img
              src={report.photoUrl}
              alt=""
              loading="lazy"
              className="size-16 shrink-0 rounded-md object-cover"
            />
          )}
          <div className="flex min-w-0 flex-col gap-1">
            <ExternalLink href={report.url}>
              {report.title === "" ? "Untitled report" : report.title}
            </ExternalLink>
            <p className="text-xs text-gray-500 tabular-nums">
              {report.observeTime !== undefined &&
                formatAge(timestampDate(report.observeTime), now)}{" "}
              · {formatDistance(report.distanceMeters)} away · {report.author}
              {report.observationKinds.some((kind) => kind === "avalanche") && (
                <span className="font-medium text-red-700">
                  {" "}
                  · avalanches seen
                </span>
              )}
              {report.observationKinds.some((kind) => kind === "incident") && (
                <span className="font-medium text-red-700"> · incident</span>
              )}
            </p>
            {report.snowConditions.length > 0 && (
              <p className="flex flex-wrap gap-1">
                {report.snowConditions.map((condition) => (
                  <span
                    key={condition}
                    className="rounded-full bg-sky-50 px-2 py-0.5 text-xs text-sky-800"
                  >
                    {condition}
                  </span>
                ))}
              </p>
            )}
            {report.comment !== "" && (
              <p className="line-clamp-4 whitespace-pre-line text-gray-700">
                {report.comment}
              </p>
            )}
          </div>
        </li>
      ))}
    </ul>
  );
};

/**
 * GearPhases shows what to have on in each phase of a ski tour: the
 * ascent, the transitions on top and the descents and laps.
 */
export const GearPhases: React.FC<{ phases: GearPhase[] }> = ({ phases }) => (
  <div className="grid grid-cols-1 gap-4 sm:grid-cols-3 lg:grid-cols-1 xl:grid-cols-3">
    {phases.map((phase) => (
      <section key={phase.name} className="flex flex-col gap-1">
        <h3 className="text-sm font-semibold text-gray-900">{phase.name}</h3>
        <p className="text-xs text-gray-600">{phase.conditions}.</p>
        <ul className="mt-1 flex flex-col gap-1">
          {phase.layers.map((item) => (
            <li key={item.gear} className="text-sm">
              <span className="flex items-center gap-1 font-medium text-gray-900">
                {gearLabel(item.gear)}
                {item.missing && (
                  <ExclamationTriangleIcon
                    className="size-3.5 text-amber-600"
                    aria-label="Not in your gear"
                  />
                )}
              </span>
              <span className="block text-xs text-gray-500">{item.reason}</span>
            </li>
          ))}
        </ul>
      </section>
    ))}
  </div>
);
