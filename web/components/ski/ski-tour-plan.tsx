import ElevationProfile from "@components/charts/elevation-profile";
import AvalancheForecastView from "@components/forecast/avalanche-forecast";
import TouringVerdictView from "@components/forecast/touring-verdict";
import GearAdviceCard from "@components/gear/gear-advice";
import Loading from "@components/loading";
import {
  OverlayVisibility,
  PointMarker,
  PolylineLayer,
  DirectionArrows,
  FitBounds,
} from "@components/map/layers";
import MapView from "@components/map/map-view";
import { SLOPE_OVERLAY_ID } from "@components/map/tile-layers";
import {
  DayDetails,
  HourlyForecast,
  WeatherWarnings,
  formatClock,
} from "@components/plans/workout-weather";
import Card from "@components/ui/card";
import { linkClass } from "@components/ui/styles";
import { useQuery } from "@connectrpc/connect-query";
import { skipToken } from "@tanstack/react-query";
import {
  listMountainReports,
  listWeatherStations,
} from "gen/geo/v1/geo-GeoService_connectquery";
import type {
  HourWeather,
  Workout,
  WorkoutWeather,
} from "gen/plans/v1/plans_pb";
import type { Route } from "gen/routes/v1/routes_pb";
import { formatKm } from "helpers/format";
import type { LatLngTuple } from "leaflet";
import React, { useMemo, useState } from "react";
import { Link } from "react-router";

import {
  ASPECTS,
  ASPECT_COLORS,
  formatAge,
  maxFreezingLevel,
  minFreezingLevel,
  tourHours,
  windLoading,
} from "./ski-conditions";
import type { LinkMarker } from "./ski-map-layers";
import { LinkMarkers, TerrainOverlay, WindArrow } from "./ski-map-layers";
import { GearPhases, ReportsList, StationsList } from "./ski-tour-bits";

// Which aspects the aspect overlay shades.
type AspectMode = "none" | "all" | "wind" | "problems";

// Conditions change slowly, so they're kept for a while.
const CONDITIONS_STALE_MS = 10 * 60 * 1000;

interface LegendSwatch {
  color: string;
  label: string;
}

const EXPOSURE_LEGEND: LegendSwatch[] = [
  { color: "#2563eb", label: "Challenging" },
  { color: "#111827", label: "Complex" },
];

// Legend shows the colors of an overlay.
const Legend: React.FC<{ swatches: LegendSwatch[] }> = ({ swatches }) => (
  <span className="flex flex-wrap gap-x-2 gap-y-0.5 text-[11px] text-gray-600">
    {swatches.map((swatch) => (
      <span key={swatch.label} className="inline-flex items-center gap-1">
        <span
          className="inline-block size-2.5 rounded-sm opacity-80"
          style={{ backgroundColor: swatch.color }}
        />
        {swatch.label}
      </span>
    ))}
  </span>
);

interface ToggleProps {
  label: string;
  checked: boolean;
  onChange: (checked: boolean) => void;
  children?: React.ReactNode;
}

// Toggle is a checkbox for an overlay, with its legend and notes below.
const Toggle: React.FC<ToggleProps> = ({
  label,
  checked,
  onChange,
  children,
}) => (
  <div className="flex flex-col gap-1">
    <label className="flex items-center gap-2 text-sm font-medium text-gray-900">
      <input
        type="checkbox"
        className="size-4 rounded border-gray-300 text-brand-600"
        checked={checked}
        onChange={(event) => {
          onChange(event.target.checked);
        }}
      />
      {label}
    </label>
    {checked && children !== undefined && (
      <div className="flex flex-col gap-1 pl-6 text-xs text-gray-600">
        {children}
      </div>
    )}
  </div>
);

interface SkiTourPlanProps {
  workout: Workout;
  route: Route | undefined;
  weather: WorkoutWeather | undefined;
  // Whether the forecast is loading, and whether it failed.
  weatherPending: boolean;
  weatherError: boolean;
}

/**
 * SkiTourPlan lays out a ski tour for planning on a large screen: the
 * route on a map with the terrain, snow and wind overlaid, the go or no-go
 * beside it, then the forecast for the skiing apart from the way in and
 * out, the avalanche forecast, recent trip reports, the stations and
 * webcams near the tour, and what to have on in each phase of the day.
 */
const SkiTourPlan: React.FC<SkiTourPlanProps> = ({
  workout,
  route,
  weather,
  weatherPending,
  weatherError,
}) => {
  const points = useMemo(() => route?.points ?? [], [route]);
  const tuples = useMemo(
    (): LatLngTuple[] => points.map((point) => [point.lat, point.lng]),
    [points]
  );
  const [start] = tuples;
  const highPoint = weather?.highPoint;
  // Where to look for stations and reports: up high, where the skiing is.
  const center =
    highPoint?.location ??
    (points[0] === undefined
      ? workout.location
      : { lat: points[0].lat, lng: points[0].lng });
  const near =
    center === undefined
      ? skipToken
      : { location: { lat: center.lat, lng: center.lng } };
  const stations = useQuery(listWeatherStations, near, {
    retry: false,
    staleTime: CONDITIONS_STALE_MS,
  });
  const reports = useQuery(listMountainReports, near, {
    retry: false,
    staleTime: CONDITIONS_STALE_MS,
  });
  const [now] = useState(() => new Date());

  const hours = weather === undefined ? undefined : tourHours(weather);
  const skiing = hours?.skiing ?? [];
  const wind = windLoading(skiing);
  const freezingHigh = maxFreezingLevel(skiing);
  const freezingLow = minFreezingLevel(skiing);
  const estimatedSnowLine = highPoint?.snowLineMeters;
  const [snowLineInput, setSnowLineInput] = useState<number | undefined>();
  const snowLine = Math.round(
    snowLineInput ?? estimatedSnowLine ?? highPoint?.elevationMeters ?? 1000
  );
  const problemAspects = useMemo(
    () =>
      ASPECTS.filter((aspect) =>
        (weather?.avalancheForecast?.problems ?? []).some((problem) =>
          problem.aspects.includes(aspect)
        )
      ),
    [weather]
  );

  const [exposure, setExposure] = useState(true);
  const [showSnowLine, setShowSnowLine] = useState(true);
  const [freezing, setFreezing] = useState(false);
  const [slope, setSlope] = useState(false);
  // Until chosen, the wind-loaded slopes, if the wind loads any.
  const [chosenAspectMode, setAspectMode] = useState<AspectMode | undefined>();
  const aspectMode: AspectMode =
    chosenAspectMode ??
    (wind !== undefined && wind.aspects.length > 0 ? "wind" : "none");
  const [showConditions, setShowConditions] = useState(true);
  const [hoverIndex, setHoverIndex] = useState<number | null>(null);
  const hover = hoverIndex === null ? undefined : points.at(hoverIndex);

  let aspectSet: readonly string[] = [];
  switch (aspectMode) {
    case "all": {
      aspectSet = ASPECTS;
      break;
    }
    case "wind": {
      aspectSet = wind?.aspects ?? [];
      break;
    }
    case "problems": {
      aspectSet = problemAspects;
      break;
    }
    case "none": {
      break;
    }
  }

  const markers = useMemo((): LinkMarker[] => {
    if (!showConditions) {
      return [];
    }
    const result: LinkMarker[] = [];
    for (const station of stations.data?.stations ?? []) {
      if (station.location === undefined) {
        continue;
      }
      const details = [`${Math.round(station.elevationMeters)} m`];
      if (station.snowDepthCm !== undefined) {
        details.push(`Snow ${Math.round(station.snowDepthCm)} cm`);
      }
      if (station.observeTime !== undefined) {
        details.push(
          `${station.source}, ${formatAge(new Date(Number(station.observeTime.seconds) * 1000), now)}`
        );
      }
      result.push({
        color: "#0369a1",
        details,
        id: `station-${station.name}`,
        position: [station.location.lat, station.location.lng],
        symbol: "❄",
        title: station.name,
        url: station.url,
      });
    }
    for (const webcam of stations.data?.webcams ?? []) {
      if (webcam.location === undefined) {
        continue;
      }
      result.push({
        color: webcam.station ? "#0369a1" : "#374151",
        details: [webcam.description, webcam.source],
        id: `webcam-${webcam.url}`,
        position: [webcam.location.lat, webcam.location.lng],
        symbol: webcam.station ? "📈" : "📷",
        title: webcam.name,
        url: webcam.url,
      });
    }
    for (const report of reports.data?.reports ?? []) {
      if (report.location === undefined) {
        continue;
      }
      result.push({
        color: "#b91c1c",
        details: [
          report.observeTime === undefined
            ? ""
            : formatAge(
                new Date(Number(report.observeTime.seconds) * 1000),
                now
              ),
          report.snowConditions.join(", "),
        ].filter((line) => line !== ""),
        id: `report-${report.id}`,
        position: [report.location.lat, report.location.lng],
        symbol: "✎",
        title: report.title === "" ? "Trip report" : report.title,
        url: report.url,
      });
    }
    return result;
  }, [showConditions, stations.data, reports.data, now]);

  const skiingLabel =
    hours?.skiingStart === undefined || hours.skiingEnd === undefined
      ? "During the day"
      : `${hours.skiingStart.toLocaleTimeString(undefined, { hour: "2-digit", minute: "2-digit" })} to ${hours.skiingEnd.toLocaleTimeString(undefined, { hour: "2-digit", minute: "2-digit" })}`;
  const skiingDay =
    highPoint?.workout ?? highPoint?.day ?? weather?.workout ?? weather?.day;
  const gear = weather?.gear;
  let forecastMessage: string | undefined;
  if (weather === undefined) {
    forecastMessage = weatherError
      ? "The forecast is unavailable right now."
      : "No forecast for this day yet.";
  }

  return (
    <div className="flex flex-col gap-4">
      <div className="grid grid-cols-1 gap-4 lg:grid-cols-[minmax(0,1fr)_22rem]">
        <Card
          title="Plan the route"
          actions={
            route === undefined ? (
              <Link
                to={`/routes/new?workout=${workout.id}`}
                className={`${linkClass} text-sm`}
              >
                Design a route
              </Link>
            ) : (
              <Link
                to={`/routes/${route.id}`}
                className={`${linkClass} text-sm`}
              >
                Edit {route.name}
              </Link>
            )
          }
        >
          <div className="grid grid-cols-1 gap-4 xl:grid-cols-[minmax(0,1fr)_15rem]">
            <div className="self-start overflow-hidden rounded-lg border border-gray-200">
              <MapView className="h-[28rem] lg:h-[40rem]">
                <OverlayVisibility
                  id={SLOPE_OVERLAY_ID}
                  visible={slope}
                  onChange={setSlope}
                />
                {exposure && (
                  <TerrainOverlay
                    url="/tiles/exposure/{z}/{x}/{y}.png"
                    opacity={0.45}
                    zIndex={1}
                  />
                )}
                {showSnowLine && (
                  <TerrainOverlay
                    url={`/tiles/below/${snowLine}/{z}/{x}/{y}.png`}
                    opacity={0.5}
                    zIndex={2}
                  />
                )}
                {freezing && freezingHigh > 0 && (
                  <TerrainOverlay
                    url={`/tiles/below/${Math.round(freezingHigh)}/{z}/{x}/{y}.png`}
                    opacity={0.5}
                    zIndex={3}
                  />
                )}
                {aspectSet.length > 0 && (
                  <TerrainOverlay
                    url={`/tiles/aspect/${aspectSet.join("-")}/{z}/{x}/{y}.png`}
                    opacity={0.6}
                    zIndex={4}
                  />
                )}
                {tuples.length > 1 && (
                  <PolylineLayer
                    positions={tuples}
                    color="#d2601a"
                    weight={4}
                  />
                )}
                <DirectionArrows positions={tuples} />
                {start !== undefined && (
                  <PointMarker
                    position={start}
                    color="#111111"
                    tooltip="Start"
                  />
                )}
                {highPoint?.location !== undefined && (
                  <PointMarker
                    position={[highPoint.location.lat, highPoint.location.lng]}
                    color="#0ea5e9"
                    tooltip={`High point, ${Math.round(highPoint.elevationMeters)} m`}
                  />
                )}
                {wind !== undefined && highPoint?.location !== undefined && (
                  <WindArrow
                    position={[highPoint.location.lat, highPoint.location.lng]}
                    fromDegrees={wind.fromDegrees}
                    speedKmh={wind.speedKmh}
                  />
                )}
                {hover !== undefined && (
                  <PointMarker
                    position={[hover.lat, hover.lng]}
                    color="#d2601a"
                    radius={6}
                  />
                )}
                <LinkMarkers markers={markers} />
                <FitBounds positions={tuples} fitKey={route?.id ?? ""} />
              </MapView>
            </div>
            <div className="flex flex-col gap-3">
              <p className="text-xs text-gray-500">
                Terrain overlays show from zoom 12, from 30 m elevation data.
              </p>
              <Toggle
                label="Avalanche terrain (estimated)"
                checked={exposure}
                onChange={setExposure}
              >
                <Legend swatches={EXPOSURE_LEGEND} />
                <span>
                  From slope angles and where avalanches from steep slopes above
                  could run, like ATES. It can't see forest, which makes much
                  terrain below treeline simpler, or small terrain traps.
                </span>
              </Toggle>
              <Toggle
                label="Below the snow line"
                checked={showSnowLine}
                onChange={setShowSnowLine}
              >
                <label className="flex items-center gap-1">
                  Snow line
                  <input
                    type="number"
                    step={50}
                    min={0}
                    max={5000}
                    value={snowLine}
                    onChange={(event) => {
                      const value = Number.parseInt(event.target.value, 10);
                      setSnowLineInput(Number.isNaN(value) ? undefined : value);
                    }}
                    className="w-20 rounded border border-gray-300 px-1 py-0.5 text-xs tabular-nums"
                  />
                  m
                </label>
                <span>
                  {estimatedSnowLine === undefined
                    ? "The forecast's model has under 30 cm even at the high point."
                    : `Estimated ${Math.round(estimatedSnowLine)} m, where the model reaches 30 cm.`}{" "}
                  Brown terrain is below it. Check it against the stations and
                  reports.
                </span>
              </Toggle>
              <Toggle
                label="Above freezing"
                checked={freezing}
                onChange={setFreezing}
              >
                <span>
                  {freezingHigh > 0
                    ? `Freezing level ${Math.round(freezingLow)}–${Math.round(freezingHigh)} m while skiing: shaded terrain gets above 0 °C, where snow goes wet and rain can fall.`
                    : "No freezing level in the forecast."}
                </span>
              </Toggle>
              <Toggle label="Slope angle" checked={slope} onChange={setSlope}>
                <span>Its legend is on the map.</span>
              </Toggle>
              <fieldset className="flex flex-col gap-1">
                <legend className="text-sm font-medium text-gray-900">
                  Aspects
                </legend>
                {(
                  [
                    ["none", "None"],
                    [
                      "wind",
                      wind === undefined || wind.aspects.length === 0
                        ? "Wind-loaded (too little wind)"
                        : `Wind-loaded: ${wind.aspects.join(", ")}`,
                    ],
                    [
                      "problems",
                      problemAspects.length === 0
                        ? "Avalanche problems (none)"
                        : `Avalanche problems: ${problemAspects.join(", ")}`,
                    ],
                    ["all", "All aspects"],
                  ] as const
                ).map(([mode, label]) => (
                  <label
                    key={mode}
                    className="flex items-center gap-2 text-sm text-gray-800"
                  >
                    <input
                      type="radio"
                      name="aspects"
                      className="size-4 border-gray-300 text-brand-600"
                      checked={aspectMode === mode}
                      onChange={() => {
                        setAspectMode(mode);
                      }}
                    />
                    {label}
                  </label>
                ))}
                {aspectMode !== "none" && (
                  <div className="flex flex-col gap-1 pl-6 text-xs text-gray-600">
                    <Legend
                      swatches={ASPECTS.map((aspect, index) => ({
                        color: ASPECT_COLORS[index] ?? "#000",
                        label: aspect,
                      })).filter((swatch) => aspectSet.includes(swatch.label))}
                    />
                    <span>
                      {aspectMode === "wind" &&
                        "Slopes of 20° and steeper facing away from today's wind at the high point, where it drifts snow into slabs. Earlier winds may have loaded others: read the forecast's problems. "}
                      {aspectMode === "problems" &&
                        "Slopes of 20° and steeper on the aspects of the forecast's problems, at any elevation: check the elevations each is at. "}
                    </span>
                  </div>
                )}
              </fieldset>
              <Toggle
                label="Stations, webcams and reports"
                checked={showConditions}
                onChange={setShowConditions}
              >
                <span>
                  ❄ stations, 📷 webcams, ✎ trip reports. Click for details.
                </span>
              </Toggle>
            </div>
          </div>
          {points.length > 1 && (
            <div className="mt-3 flex flex-col gap-1">
              <p className="text-sm text-gray-600 tabular-nums">
                {formatKm(
                  route?.stats?.distanceMeters ??
                    points.at(-1)?.distanceMeters ??
                    0
                )}
                {route?.stats !== undefined &&
                  ` · ${Math.round(route.stats.elevationGainMeters).toLocaleString()} m up`}
                {highPoint !== undefined &&
                  ` · high point ${Math.round(highPoint.elevationMeters)} m`}
                {estimatedSnowLine !== undefined &&
                  ` · snow line about ${Math.round(estimatedSnowLine)} m`}
              </p>
              <ElevationProfile
                points={points}
                onHover={setHoverIndex}
                snow
                {...(freezingHigh > 0
                  ? {
                      levelLabel: `Freezing level ${Math.round(freezingHigh)} m`,
                      levelLine: [
                        { distanceMeters: 0, elevationMeters: freezingHigh },
                        {
                          distanceMeters: points.at(-1)?.distanceMeters ?? 0,
                          elevationMeters: freezingHigh,
                        },
                      ],
                    }
                  : {})}
              />
            </div>
          )}
        </Card>
        <div className="flex flex-col gap-4">
          <Card title="Go or no-go">
            <QueryState pending={weatherPending} message={forecastMessage}>
              {() =>
                weather !== undefined && (
                  <div className="flex flex-col gap-3">
                    <TouringVerdictView verdict={weather.touringVerdict} />
                    {weather.warnings.length > 0 && (
                      <WeatherWarnings warnings={weather.warnings} />
                    )}
                  </div>
                )
              }
            </QueryState>
          </Card>
          <Card title="Stations and webcams">
            <QueryState
              pending={stations.isPending && center !== undefined}
              message={
                stations.isError
                  ? "Stations are unavailable right now."
                  : undefined
              }
            >
              {() => (
                <StationsList
                  stations={stations.data?.stations ?? []}
                  webcams={stations.data?.webcams ?? []}
                  now={now}
                />
              )}
            </QueryState>
          </Card>
        </div>
      </div>

      <div className="grid grid-cols-1 gap-4 lg:grid-cols-3">
        <Card
          title="Skiing"
          className="lg:col-span-2"
          actions={
            <span className="text-sm text-gray-600 tabular-nums">
              {skiingLabel}
              {highPoint !== undefined &&
                `, at ${Math.round(highPoint.elevationMeters)} m`}
            </span>
          }
        >
          {weather === undefined || skiingDay === undefined ? (
            <p className="text-sm text-gray-500">
              {weatherPending ? "Loading the forecast…" : "No forecast yet."}
            </p>
          ) : (
            <div className="flex flex-col gap-3">
              <DayDetails
                day={skiingDay}
                {...(highPoint === undefined
                  ? {}
                  : { elevationMeters: highPoint.elevationMeters })}
              />
              <HourlyForecast
                hours={skiing}
                weather={weather}
                label="Hourly forecast while skiing"
              />
              {wind !== undefined && (
                <p className="text-sm text-gray-700">
                  Wind from the {compassName(wind.fromDegrees)} at{" "}
                  {Math.round(wind.speedKmh)} km/h, gusts{" "}
                  {Math.round(wind.gustsKmh)}
                  {wind.aspects.length > 0
                    ? `: loading ${wind.aspects.join(", ")} slopes. Look for shelter, and skiing, on the others.`
                    : ": too light to move much snow."}
                </p>
              )}
              {highPoint === undefined && (
                <p className="text-xs text-gray-500">
                  At the start: add a route that climbs for the forecast up
                  high.
                </p>
              )}
            </div>
          )}
        </Card>
        <Card title="Way in and out">
          {weather === undefined ||
          hours === undefined ||
          (hours.in.length === 0 && hours.out.length === 0) ? (
            <p className="text-sm text-gray-500">
              {weather === undefined
                ? "No forecast yet."
                : "Set a start time, of a tour of four hours or more, to split the way in and out from the skiing."}
            </p>
          ) : (
            <div className="flex flex-col gap-3">
              <AccessHours
                label={`In from ${formatClock(weather.workoutStartTime)}`}
                hours={hours.in}
                weather={weather}
              />
              <AccessHours
                label={`Out by ${formatClock(weather.workoutEndTime)}`}
                hours={hours.out}
                weather={weather}
              />
              <p className="text-xs text-gray-500">
                At the trailhead
                {points[0] === undefined
                  ? ""
                  : `, ${Math.round(points[0].elevationMeters)} m`}
                : the first and last hour.
              </p>
            </div>
          )}
        </Card>
      </div>

      <div className="grid grid-cols-1 gap-4 lg:grid-cols-3">
        {gear !== undefined && gear.phases.length > 0 && (
          <Card title="Layers by phase" className="lg:col-span-2">
            <GearPhases phases={gear.phases} />
          </Card>
        )}
        {gear !== undefined && (
          <GearAdviceCard advice={gear} fueling={weather?.fueling} />
        )}
      </div>

      <div className="grid grid-cols-1 gap-4 lg:grid-cols-2">
        <Card title="Avalanche forecast">
          {weather?.avalancheForecast === undefined ? (
            <p className="text-sm text-gray-500">
              {weatherPending
                ? "Loading…"
                : "No avalanche forecast for this area and day."}
            </p>
          ) : (
            <AvalancheForecastView
              forecast={weather.avalancheForecast}
              date={workout.date}
            />
          )}
        </Card>
        <Card
          title="Recent trip reports"
          actions={
            <span className="text-xs text-gray-500">
              Mountain Information Network
            </span>
          }
        >
          <QueryState
            pending={reports.isPending && center !== undefined}
            message={
              reports.isError
                ? "Trip reports are unavailable right now."
                : undefined
            }
          >
            {() => (
              <ReportsList reports={reports.data?.reports ?? []} now={now} />
            )}
          </QueryState>
        </Card>
      </div>
    </div>
  );
};

// CompassName names the direction of a bearing, e.g. "south west".
const compassName = (degrees: number): string => {
  const names = [
    "north",
    "north east",
    "east",
    "south east",
    "south",
    "south west",
    "west",
    "north west",
  ];
  return names[Math.round(degrees / 45) % 8] ?? "north";
};

interface QueryStateProps {
  pending: boolean;
  // What to say instead of the content, like an error, if anything.
  message: string | undefined;
  // Renders the content, once it's loaded.
  children: () => React.ReactNode;
}

// QueryState shows a query's content once loaded, or why there's none.
const QueryState: React.FC<QueryStateProps> = ({
  pending,
  message,
  children,
}) => {
  if (pending) {
    return <Loading />;
  }
  if (message !== undefined) {
    return <p className="text-sm text-gray-500">{message}</p>;
  }
  return children();
};

interface AccessHoursProps {
  label: string;
  hours: HourWeather[];
  weather: WorkoutWeather;
}

// AccessHours shows the trailhead's weather on the way in or out.
const AccessHours: React.FC<AccessHoursProps> = ({ label, hours, weather }) => (
  <section className="flex flex-col gap-1">
    <h3 className="text-sm font-medium text-gray-700 tabular-nums">{label}</h3>
    <HourlyForecast hours={hours} weather={weather} label={label} />
  </section>
);

export default SkiTourPlan;
