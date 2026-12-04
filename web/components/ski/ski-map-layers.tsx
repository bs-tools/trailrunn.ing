import { useMap } from "@components/map/map-view";
import { MAX_ZOOM } from "@components/map/tile-layers";
import * as leaflet from "leaflet";
import type { LatLngTuple } from "leaflet";
import React, { useEffect } from "react";

/**
 * TERRAIN_MIN_ZOOM and TERRAIN_MAX_ZOOM are the zooms the server renders
 * terrain tiles at, as for slope angles: maps enlarge the highest zoom's
 * tiles beyond it, and show nothing when zoomed out further.
 */
const TERRAIN_MIN_ZOOM = 12;
const TERRAIN_MAX_ZOOM = 15;

interface TerrainOverlayProps {
  // The tile URL template, like "/tiles/exposure/{z}/{x}/{y}.png".
  url: string;
  opacity?: number;
  // The layer's stacking order among the overlays: higher draws on top.
  zIndex?: number;
}

/**
 * TerrainOverlay shows one of the server's terrain tile layers, rendered
 * from the elevation model, like the estimated avalanche exposure.
 */
export const TerrainOverlay: React.FC<TerrainOverlayProps> = ({
  url,
  opacity = 0.75,
  zIndex = 1,
}) => {
  const map = useMap();
  useEffect(() => {
    const layer = leaflet.tileLayer(url, {
      maxNativeZoom: TERRAIN_MAX_ZOOM,
      maxZoom: MAX_ZOOM,
      minZoom: TERRAIN_MIN_ZOOM,
      opacity,
      zIndex: 10 + zIndex,
    });
    layer.addTo(map);
    return () => {
      layer.remove();
    };
  }, [map, url, opacity, zIndex]);
  return null;
};

export interface LinkMarker {
  // A stable key.
  id: string;
  position: LatLngTuple;
  // A short symbol drawn in the marker, like "📷".
  symbol: string;
  // The marker's background color.
  color: string;
  title: string;
  // Lines of detail under the title, like readings.
  details: string[];
  // Where the title links to, empty for no link.
  url: string;
}

/**
 * PopupContent builds a marker's popup from text, never HTML, as titles
 * and details come from other people's reports.
 */
const popupContent = (marker: LinkMarker): HTMLElement => {
  const container = document.createElement("div");
  container.className = "flex max-w-60 flex-col gap-0.5 text-xs";
  const title =
    marker.url === ""
      ? document.createElement("span")
      : document.createElement("a");
  if (title instanceof HTMLAnchorElement) {
    title.href = marker.url;
    title.target = "_blank";
    title.rel = "noreferrer";
  }
  title.className = "text-sm font-semibold text-brand-700";
  title.textContent = marker.title;
  container.append(title);
  for (const detail of marker.details) {
    const line = document.createElement("span");
    line.className = "text-gray-700";
    line.textContent = detail;
    container.append(line);
  }
  return container;
};

/**
 * LinkMarkers draws markers that open a popup with a title, linking to the
 * source, and some details: weather stations, webcams and trip reports.
 */
export const LinkMarkers: React.FC<{ markers: LinkMarker[] }> = ({
  markers,
}) => {
  const map = useMap();
  useEffect(() => {
    const layers = markers.map((marker) => {
      const icon = leaflet.divIcon({
        className: "",
        html: `<span style="background:${marker.color}" class="flex size-6 items-center justify-center rounded-full border-2 border-white text-xs shadow">${marker.symbol}</span>`,
        iconAnchor: [12, 12],
        iconSize: [24, 24],
      });
      return leaflet
        .marker(marker.position, { icon, title: marker.title })
        .bindPopup(() => popupContent(marker))
        .addTo(map);
    });
    return () => {
      for (const layer of layers) {
        layer.remove();
      }
    };
  }, [map, markers]);
  return null;
};

interface WindArrowProps {
  position: LatLngTuple;
  // Where the wind comes from, in degrees clockwise from north.
  fromDegrees: number;
  speedKmh: number;
}

/**
 * WindArrow draws the wind at a point as an arrow blowing the way the wind
 * blows, with its speed, so the slopes it loads are downwind of it.
 */
export const WindArrow: React.FC<WindArrowProps> = ({
  position,
  fromDegrees,
  speedKmh,
}) => {
  const map = useMap();
  const [lat, lng] = position;
  useEffect(() => {
    /**
     * The arrow glyph points up, north; the wind blows away from where
     * it comes from.
     */
    const toDegrees = (fromDegrees + 180) % 360;
    const icon = leaflet.divIcon({
      className: "",
      html: `<div class="flex flex-col items-center"><span style="transform:rotate(${toDegrees}deg)" class="block text-2xl leading-none text-sky-800 drop-shadow">⬆</span><span class="rounded bg-white/90 px-1 text-[10px] font-semibold whitespace-nowrap text-sky-900 shadow">${Math.round(speedKmh)} km/h</span></div>`,
      iconAnchor: [24, 20],
      iconSize: [48, 40],
    });
    const marker = leaflet
      .marker([lat, lng], {
        icon,
        interactive: false,
        zIndexOffset: 500,
      })
      .addTo(map);
    return () => {
      marker.remove();
    };
  }, [map, lat, lng, fromDegrees, speedKmh]);
  return null;
};
