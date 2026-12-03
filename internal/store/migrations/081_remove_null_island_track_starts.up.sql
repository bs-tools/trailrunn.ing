-- Watches record before the GPS has a fix, and those records' positions were
-- kept at latitude and longitude 0: Strava keeps them in its streams, and
-- StreamsFromFIT gave them zeros. Tracks then began with a line across the
-- world from the Gulf of Guinea, on maps and heatmaps, and the activities'
-- bounds reached there, so they were listed for areas they weren't near.
-- The syncs now leave them out, so remove them from stored tracks too.
--
-- A polyline encodes each point as its difference from the previous one,
-- starting from 0, and "??" encodes (0, 0). So the leading (0, 0) points are
-- leading "??" pairs, and the polyline without them encodes the rest of the
-- track exactly, without decoding it. Nobody records an activity at exactly
-- (0, 0).
update strava_activities
set summary_polyline = regexp_replace(summary_polyline, '^(\?\?)+', '')
where summary_polyline like '??%';

update strava_activity_streams
set track_polyline = regexp_replace(track_polyline, '^(\?\?)+', '')
where track_polyline like '??%';

-- Bounds that reach (0, 0) from more than a degree away are recomputed from
-- the track, the detailed one if there is one, without any (0, 0) points
-- left in it. Only activities with this problem have such bounds, and
-- their tracks have many points.
with tracks as (
  select a.id, coalesce(nullif(s.track_polyline, ''), a.summary_polyline) as polyline
  from strava_activities a
  left join strava_activity_streams s on s.activity_id = a.id
  where a.min_lat <= 0 and a.max_lat >= 0 and a.min_lng <= 0 and a.max_lng >= 0
    and (a.max_lat - a.min_lat > 1 or a.max_lng - a.min_lng > 1)
),
bounds as (
  select t.id,
    min(st_y(p.geom)) as min_lat, max(st_y(p.geom)) as max_lat,
    min(st_x(p.geom)) as min_lng, max(st_x(p.geom)) as max_lng
  from tracks t, st_dumppoints(st_linefromencodedpolyline(t.polyline)) p
  where t.polyline <> '' and (st_x(p.geom) <> 0 or st_y(p.geom) <> 0)
  group by t.id
)
update strava_activities a
set min_lat = b.min_lat, max_lat = b.max_lat, min_lng = b.min_lng, max_lng = b.max_lng
from bounds b
where a.id = b.id;
