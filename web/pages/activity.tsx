import ActivityLaps from "@components/activities/activity-laps";
import type { StretchKind } from "@components/activities/activity-laps";
import ActivityPhotos, {
  ActivityPhotoMarkers,
  placePhotos,
} from "@components/activities/activity-photos";
import PendingDetails from "@components/activities/pending-details";
import ElevationProfile from "@components/charts/elevation-profile";
import Loading from "@components/loading";
import {
  FitBounds,
  HoverMarker,
  PointMarker,
  PolylineLayer,
} from "@components/map/layers";
import MapView from "@components/map/map-view";
import {
  CoverageConfirm,
  useCoverageCheck,
} from "@components/routes/coverage-warning";
import {
  SnapProgress,
  createdRouteLink,
} from "@components/routes/route-created";
import Card from "@components/ui/card";
import { Badge, Stat } from "@components/ui/misc";
import QueryError, { ErrorText } from "@components/ui/query-error";
import { primaryButton, secondaryButton } from "@components/ui/styles";
import { useMutation, useQuery } from "@connectrpc/connect-query";
import {
  ArrowPathIcon,
  ArrowTopRightOnSquareIcon,
  MapIcon,
  PencilSquareIcon,
} from "@heroicons/react/24/outline";
import { useQueryClient } from "@tanstack/react-query";
import { getActivity } from "gen/activities/v1/activities-ActivityService_connectquery";
import { createRoute } from "gen/routes/v1/routes-RouteService_connectquery";
import { RouteService, TrackConversion } from "gen/routes/v1/routes_pb";
import {
  createTripReport,
  listTripReports,
} from "gen/trips/v1/trips-TripReportService_connectquery";
import { TripReportService } from "gen/trips/v1/trips_pb";
import { stretchRanges, targetBands } from "helpers/activity-laps";
import { PACE_PLOT_RANGE, buildTrack } from "helpers/activity-track";
import {
  formatDate,
  formatHoursMinutes,
  formatKm,
  formatMeters,
  formatPace,
  formatSpeedAsPace,
  formatTimestamp,
} from "helpers/format";
import { sportLabel } from "helpers/labels";
import { invalidateServices } from "helpers/query";
import type { LatLngTuple } from "leaflet";
import React, { useMemo, useState } from "react";
import { Link, useNavigate, useParams } from "react-router";

// ProfileSeries is the series drawn over the elevation profile.
type ProfileSeries = "heartRate" | "pace" | "gradeAdjustedPace";

const SERIES: ProfileSeries[] = ["heartRate", "pace", "gradeAdjustedPace"];

const SERIES_LABELS: Record<ProfileSeries, string> = {
  gradeAdjustedPace: "Grade-adjusted pace",
  heartRate: "Heart rate",
  pace: "Pace",
};

// SERIES_BUTTONS are the toggle's shorter labels.
const SERIES_BUTTONS: Record<ProfileSeries, string> = {
  gradeAdjustedPace: "GAP",
  heartRate: "Heart rate",
  pace: "Pace",
};

// ClampPaceTarget keeps a target band within the plotted paces.
const clampPaceTarget = (secondsPerKm: number): number =>
  Math.min(
    Math.max(secondsPerKm, PACE_PLOT_RANGE.fastest),
    PACE_PLOT_RANGE.slowest
  );

// FormatPaceTick formats seconds per kilometer for the axis, e.g. 4:02.
const formatPaceTick = (secondsPerKm: number): string =>
  formatPace(secondsPerKm).replace(" /km", "");

const ActivityPage: React.FC = () => {
  const { id = "" } = useParams();
  const queryClient = useQueryClient();
  const navigate = useNavigate();
  const [hoverIndex, setHoverIndex] = useState<number | null>(null);
  const { isPending, isError, data, error, refetch } = useQuery(getActivity, {
    id,
    includeLaps: true,
    includeStreams: true,
    maxStreamPoints: 2000,
  });
  const trackCoverageCheck = useCoverageCheck();
  const makeRoute = useMutation(createRoute, {
    onSuccess: async (response) => {
      await invalidateServices(queryClient, [RouteService]);
      if (response.route !== undefined) {
        void navigate(...createdRouteLink(response.route.id, response.warning));
      }
    },
  });
  const tripReports = useQuery(listTripReports, { activityId: id });
  const writeReport = useMutation(createTripReport, {
    onSuccess: async (response) => {
      await invalidateServices(queryClient, [TripReportService]);
      if (response.report !== undefined) {
        void navigate(`/trip-reports/${response.report.id}`);
      }
    },
  });
  const [existingReport] = tripReports.data?.reports ?? [];
  const track = useMemo(
    () =>
      data?.activity === undefined
        ? undefined
        : buildTrack(data.activity, data.streams),
    [data]
  );
  const photos = useMemo(
    () => placePhotos(data?.photos ?? [], data?.activity, data?.streams),
    [data]
  );
  // The series picked over the elevation profile, or the default.
  const [pickedSeries, setPickedSeries] = useState<ProfileSeries | null>(null);
  // The table of laps or splits, and the row hovered to show on the chart.
  const [stretchKind, setStretchKind] = useState<StretchKind>("laps");
  const [hoveredStretch, setHoveredStretch] = useState<number | null>(null);
  // The index of the photo shown in the lightbox.
  const [openPhoto, setOpenPhoto] = useState<number | null>(null);

  if (isPending) {
    return <Loading />;
  }
  if (isError) {
    return (
      <QueryError
        error={error}
        onRetry={() => {
          void refetch();
        }}
      />
    );
  }
  const { activity } = data;
  if (activity === undefined || track === undefined) {
    return <p>Activity not found.</p>;
  }
  // Heart rate is the default where there is one, as it was recorded.
  const availableSeries = SERIES.filter((option) => {
    switch (option) {
      case "heartRate": {
        return track.heartRate.some((bpm) => bpm > 0);
      }
      case "pace": {
        return track.pace.some((pace) => !Number.isNaN(pace));
      }
      default: {
        return track.gradeAdjustedPace.some((pace) => !Number.isNaN(pace));
      }
    }
  });
  const series =
    pickedSeries !== null && availableSeries.includes(pickedSeries)
      ? pickedSeries
      : availableSeries[0];
  const { laps, splits } = data;
  const stretches = laps.length > 1 && stretchKind === "laps" ? laps : splits;
  // Only the hovered row is shaded: kilometers striped all along are noise.
  const stretchRangesShown = stretchRanges(stretches, hoveredStretch).filter(
    (range) => range.active === true
  );
  // Planned targets shade the chart where the laps followed a workout.
  const bands =
    series === "heartRate"
      ? targetBands(laps, "heartRate")
      : targetBands(laps, "pace").map((band) => ({
          endMeters: band.endMeters,
          high:
            band.high === undefined ? undefined : clampPaceTarget(band.high),
          low: band.low === undefined ? undefined : clampPaceTarget(band.low),
          startMeters: band.startMeters,
        }));
  const [start] = track.positions;
  const finish = track.positions.at(-1);
  let hoverPosition: LatLngTuple | null = null;
  if (hoverIndex !== null) {
    hoverPosition = track.positions.at(hoverIndex) ?? null;
  }

  return (
    <div className="flex flex-col gap-4">
      <div className="flex flex-wrap items-start justify-between gap-3">
        <div>
          <Link
            to="/activities"
            className="text-sm text-gray-500 hover:underline"
          >
            Activities
          </Link>
          <h1 className="text-2xl font-bold text-gray-900">{activity.name}</h1>
          <p className="flex flex-wrap items-center gap-2 text-sm text-gray-600">
            {formatDate(activity.startDateLocal)}
            <span className="text-gray-400">
              {formatTimestamp(activity.startTime)}
            </span>
            <Badge>{sportLabel(activity.sportType)}</Badge>
          </p>
        </div>
        <div className="flex flex-wrap gap-2">
          {existingReport === undefined ? (
            <button
              type="button"
              className={secondaryButton}
              disabled={writeReport.isPending || tripReports.isPending}
              onClick={() => {
                writeReport.mutate({ activityId: activity.id });
              }}
            >
              {writeReport.isPending ? (
                <ArrowPathIcon className="size-4 animate-spin" />
              ) : (
                <PencilSquareIcon className="size-4" />
              )}
              {writeReport.isPending && activity.photoCount > 0
                ? "Adding photos from Strava…"
                : "Write trip report"}
            </button>
          ) : (
            <Link
              to={`/trip-reports/${existingReport.id}`}
              className={secondaryButton}
            >
              <PencilSquareIcon className="size-4" />
              Edit trip report
            </Link>
          )}
          {activity.stravaId !== "" && (
            <a
              href={activity.stravaUrl}
              target="_blank"
              rel="noreferrer"
              className={secondaryButton}
            >
              <ArrowTopRightOnSquareIcon className="size-4" />
              View on Strava
            </a>
          )}
          {activity.garminUrl !== "" && (
            <a
              href={activity.garminUrl}
              target="_blank"
              rel="noreferrer"
              className={secondaryButton}
            >
              <ArrowTopRightOnSquareIcon className="size-4" />
              View on Garmin
            </a>
          )}
          {track.positions.length > 1 && (
            <button
              type="button"
              className={primaryButton}
              disabled={makeRoute.isPending || trackCoverageCheck.isPending}
              onClick={() => {
                const source = {
                  case: "activityId",
                  value: activity.id,
                } as const;
                trackCoverageCheck.checkAndSnap(source, () => {
                  makeRoute.mutate({
                    conversion: TrackConversion.SNAP,
                    name: activity.name,
                    source,
                  });
                });
              }}
            >
              {makeRoute.isPending ? (
                <ArrowPathIcon className="size-4 animate-spin" />
              ) : (
                <MapIcon className="size-4" />
              )}
              {makeRoute.isPending
                ? "Creating route…"
                : "Create route from this activity"}
            </button>
          )}
        </div>
      </div>
      <SnapProgress pending={makeRoute.isPending} />
      {track.positions.length > 1 && (
        <CoverageConfirm check={trackCoverageCheck} />
      )}
      <ErrorText error={makeRoute.error ?? writeReport.error} />
      <div className="grid grid-cols-1 gap-4 lg:grid-cols-[minmax(0,1fr)_320px]">
        <div className="flex min-w-0 flex-col gap-4">
          {track.positions.length > 1 ? (
            <div className="overflow-hidden rounded-lg border border-gray-200">
              <MapView className="h-[50vh] min-h-72">
                <PolylineLayer
                  positions={track.positions}
                  color="#ea580c"
                  weight={4}
                />
                {start !== undefined && (
                  <PointMarker
                    position={start}
                    color="#16a34a"
                    tooltip="Start"
                  />
                )}
                {finish !== undefined && (
                  <PointMarker
                    position={finish}
                    color="#dc2626"
                    tooltip="Finish"
                  />
                )}
                <HoverMarker position={hoverPosition} />
                <ActivityPhotoMarkers
                  photos={photos}
                  openIndex={openPhoto}
                  onOpen={setOpenPhoto}
                />
                <FitBounds positions={track.positions} fitKey={activity.id} />
              </MapView>
            </div>
          ) : (
            <p className="rounded-md bg-white p-4 text-sm text-gray-500 ring-1 ring-gray-200">
              This activity has no GPS track.
            </p>
          )}
          {track.profile.length > 1 && (
            <Card
              /*
               * The title stays the same whatever the series, so that the
               * toggle doesn't wrap onto its own line for some series and
               * jump around on narrow screens.
               */
              title="Elevation"
              actions={
                availableSeries.length > 1 && (
                  <div
                    className="inline-flex overflow-hidden rounded-md ring-1 ring-gray-300"
                    role="radiogroup"
                    aria-label="Series over the elevation"
                  >
                    {availableSeries.map((option) => (
                      <button
                        key={option}
                        type="button"
                        role="radio"
                        aria-checked={series === option}
                        title={SERIES_LABELS[option]}
                        className={`px-2 py-1 text-xs font-medium ${series === option ? "bg-ink text-white" : "bg-white text-gray-700 hover:bg-gray-50"}`}
                        onClick={() => {
                          setPickedSeries(option);
                        }}
                      >
                        {SERIES_BUTTONS[option]}
                      </button>
                    ))}
                  </div>
                )
              }
            >
              {series === "pace" || series === "gradeAdjustedPace" ? (
                <ElevationProfile
                  points={track.profile}
                  secondary={
                    series === "pace"
                      ? track.plottedPace
                      : track.plottedGradeAdjustedPace
                  }
                  secondaryLabel={series === "pace" ? "Pace" : "GAP"}
                  secondaryInverted
                  formatSecondary={formatPaceTick}
                  secondaryReadout={(index) => {
                    const paces =
                      series === "pace" ? track.pace : track.gradeAdjustedPace;
                    const text = formatPace(paces[index] ?? NaN);
                    return series === "pace" ? text : `${text} GAP`;
                  }}
                  secondaryBands={bands}
                  ranges={stretchRangesShown}
                  onHover={setHoverIndex}
                />
              ) : (
                <ElevationProfile
                  points={track.profile}
                  secondary={series === "heartRate" ? track.heartRate : []}
                  secondaryLabel="bpm"
                  secondaryBands={bands}
                  ranges={stretchRangesShown}
                  onHover={setHoverIndex}
                />
              )}
            </Card>
          )}
          <ActivityLaps
            laps={laps}
            splits={splits}
            kind={stretchKind}
            onKindChange={(kind) => {
              setStretchKind(kind);
              setHoveredStretch(null);
            }}
            onHover={setHoveredStretch}
            activeIndex={hoveredStretch}
          />
          {!activity.hasStreams && <PendingDetails activityId={activity.id} />}
          {photos.length > 0 && (
            <ActivityPhotos
              photos={photos}
              openIndex={openPhoto}
              onOpen={setOpenPhoto}
            />
          )}
        </div>
        <Card title="Stats">
          <div className="grid grid-cols-2 gap-3">
            <Stat label="Distance" value={formatKm(activity.distanceMeters)} />
            <Stat
              label="Elevation gain"
              value={formatMeters(activity.elevationGainMeters)}
            />
            <Stat
              label="Moving time"
              value={formatHoursMinutes(activity.movingTimeSeconds)}
            />
            <Stat
              label="Elapsed time"
              value={formatHoursMinutes(activity.elapsedTimeSeconds)}
            />
            <Stat
              label="Average pace"
              value={formatSpeedAsPace(activity.averageSpeedMps)}
            />
            {activity.averageHeartrateBpm > 0 && (
              <Stat
                label="Heart rate"
                value={`${Math.round(activity.averageHeartrateBpm)} bpm`}
                sub={`max ${Math.round(activity.maxHeartrateBpm)} bpm`}
              />
            )}
            {activity.averageCadenceSpm > 0 && (
              <Stat
                label="Cadence"
                value={`${Math.round(activity.averageCadenceSpm)} spm`}
              />
            )}
            {activity.relativeEffort > 0 && (
              <Stat label="Relative effort" value={activity.relativeEffort} />
            )}
          </div>
          {activity.deviceName !== "" && (
            <p className="mt-3 text-xs text-gray-500">
              Recorded with {activity.deviceName}
            </p>
          )}
          {activity.description !== "" && (
            <p className="mt-3 text-sm whitespace-pre-line text-gray-700">
              {activity.description}
            </p>
          )}
        </Card>
      </div>
    </div>
  );
};

export default ActivityPage;
