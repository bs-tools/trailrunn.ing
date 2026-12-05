import { Stat } from "@components/ui/misc";
import { Cover } from "gen/geo/v1/geo_pb";
import type {
  CoverDistance,
  CoverSection,
  RouteStats,
  TerrainShare,
} from "gen/routes/v1/routes_pb";
import { formatKm, formatMeters, formatPercent } from "helpers/format";
import { TERRAIN_STYLES, coverStyle, terrainStyle } from "helpers/labels";
import React from "react";

interface TerrainBarProps {
  terrain: TerrainShare[];
  showLegend?: boolean;
  className?: string;
}

// TerrainBar shows the terrain breakdown as a stacked horizontal bar.
export const TerrainBar: React.FC<TerrainBarProps> = ({
  terrain,
  showLegend = true,
  className = "h-3",
}) => {
  const shares = terrain.filter((share) => share.fraction > 0);
  if (shares.length === 0) {
    return showLegend ? (
      <p className="text-xs text-gray-500">No terrain data</p>
    ) : null;
  }
  return (
    <div className="flex flex-col gap-1.5">
      <div className={`flex w-full overflow-hidden rounded-full ${className}`}>
        {shares.map((share) => {
          const style = terrainStyle(share.terrain);
          return (
            <div
              key={share.terrain}
              title={`${style.label}: ${formatPercent(share.fraction)}`}
              style={{
                backgroundColor: style.color,
                width: `${share.fraction * 100}%`,
              }}
            />
          );
        })}
      </div>
      {showLegend && (
        <div className="flex flex-wrap gap-x-3 gap-y-1 text-xs text-gray-600">
          {shares.map((share) => {
            const style = terrainStyle(share.terrain);
            return (
              <span
                key={share.terrain}
                className="inline-flex items-center gap-1"
              >
                <span
                  className="inline-block size-2.5 rounded-sm"
                  style={{ backgroundColor: style.color }}
                />
                {style.label} {formatPercent(share.fraction)}
                <span className="text-gray-400">
                  ({formatKm(share.distanceMeters)})
                </span>
              </span>
            );
          })}
        </div>
      )}
    </div>
  );
};

/**
 * TerrainLegend names the colors of terrain bars shown without their own
 * legend, like those of a list of routes.
 */
export const TerrainLegend: React.FC = () => (
  <div className="flex flex-wrap items-center gap-x-3 gap-y-1 text-xs text-gray-600">
    <span className="font-medium">Terrain:</span>
    {TERRAIN_STYLES.map((style) => (
      <span key={style.label} className="inline-flex items-center gap-1">
        <span
          className="inline-block size-2.5 rounded-sm"
          style={{ backgroundColor: style.color }}
        />
        {style.label}
      </span>
    ))}
  </div>
);

interface CoverBarProps {
  cover: CoverDistance[];
}

// CoverBar shows the land cover along a route as a stacked horizontal bar.
export const CoverBar: React.FC<CoverBarProps> = ({ cover }) => {
  const shares = cover.filter((share) => share.fraction > 0);
  return (
    <div className="flex flex-col gap-1.5">
      <div className="flex h-3 w-full overflow-hidden rounded-full">
        {shares.map((share) => {
          const style = coverStyle(share.cover);
          return (
            <div
              key={share.cover}
              title={`${style.label}: ${formatPercent(share.fraction)}`}
              style={{
                backgroundColor: style.color,
                width: `${share.fraction * 100}%`,
              }}
            />
          );
        })}
      </div>
      <div className="flex flex-wrap gap-x-3 gap-y-1 text-xs text-gray-600">
        {shares.map((share) => {
          const style = coverStyle(share.cover);
          return (
            <span key={share.cover} className="inline-flex items-center gap-1">
              <span
                className="inline-block size-2.5 rounded-sm"
                style={{ backgroundColor: style.color }}
              />
              {style.label} {formatPercent(share.fraction)}
              <span className="text-gray-400">
                ({formatKm(share.distanceMeters)})
              </span>
            </span>
          );
        })}
      </div>
    </div>
  );
};

interface ClearcutListProps {
  sections: CoverSection[];
}

/**
 * ClearcutList lists where a route crosses recent clear cuts, which runners
 * mind most: hot, exposed and often slashed or rerouted.
 */
const ClearcutList: React.FC<ClearcutListProps> = ({ sections }) => {
  const cuts = sections.filter((section) => section.cover === Cover.CLEARCUT);
  if (cuts.length === 0) {
    return null;
  }
  return (
    <ul className="flex flex-col gap-0.5 text-xs text-gray-600">
      {cuts.map((cut) => (
        <li key={cut.startDistanceMeters}>
          Clear cut{cut.cutYear > 0 ? ` (${String(cut.cutYear)})` : ""} at{" "}
          {formatKm(cut.startDistanceMeters)}–{formatKm(cut.endDistanceMeters)}
        </li>
      ))}
    </ul>
  );
};

// COVER_ATTRIBUTION credits the land cover data, as its licenses require.
const COVER_ATTRIBUTION = (
  <p className="text-[11px] text-gray-400">
    Land cover:{" "}
    <a
      className="underline"
      href="https://esa-worldcover.org"
      target="_blank"
      rel="noreferrer"
    >
      ESA WorldCover 2021
    </a>
    ,{" "}
    <a
      className="underline"
      href="https://glad.earthengine.app/view/global-forest-change"
      target="_blank"
      rel="noreferrer"
    >
      Hansen/UMD/Google/USGS/NASA
    </a>
    ,{" "}
    <a
      className="underline"
      href="https://catalogue.data.gov.bc.ca/dataset/harvested-areas-of-bc-consolidated-cutblocks-"
      target="_blank"
      rel="noreferrer"
    >
      DataBC
    </a>{" "}
    (OGL-BC), and OpenStreetMap.
  </p>
);

interface RouteStatsPanelProps {
  stats: RouteStats | undefined;
  // The route's land cover sections, to list its clear cuts.
  coverSections?: CoverSection[] | undefined;
}

// RouteStatsPanel shows a route's distance, elevation, terrain and cover.
export const RouteStatsPanel: React.FC<RouteStatsPanelProps> = ({
  stats,
  coverSections,
}) => {
  if (stats === undefined) {
    return <p className="text-sm text-gray-500">No statistics yet.</p>;
  }
  return (
    <div className="flex flex-col gap-4">
      <div className="grid grid-cols-2 gap-3">
        <Stat label="Distance" value={formatKm(stats.distanceMeters)} />
        <Stat
          label="Elevation gain"
          value={formatMeters(stats.elevationGainMeters)}
        />
        <Stat
          label="Elevation loss"
          value={formatMeters(stats.elevationLossMeters)}
        />
        {stats.repeatedDistanceMeters !== undefined && (
          <Stat
            label="Repeated"
            value={formatKm(stats.repeatedDistanceMeters)}
            sub={
              stats.distanceMeters > 0
                ? `${formatPercent(stats.repeatedDistanceMeters / stats.distanceMeters)} retraces the route`
                : undefined
            }
          />
        )}
      </div>
      <div className="flex flex-col gap-1">
        <span className="text-xs font-medium tracking-wide text-gray-500 uppercase">
          Terrain
        </span>
        <TerrainBar terrain={stats.terrain} />
      </div>
      {stats.cover.length > 0 && (
        <div className="flex flex-col gap-1">
          <span className="text-xs font-medium tracking-wide text-gray-500 uppercase">
            Cover
          </span>
          <CoverBar cover={stats.cover} />
          <ClearcutList sections={coverSections ?? []} />
          {COVER_ATTRIBUTION}
        </div>
      )}
    </div>
  );
};
