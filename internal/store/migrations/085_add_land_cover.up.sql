-- What covers the ground of each region, forest, a recent clear cut or open
-- ground, classified on import from ESA WorldCover, Global Forest Change
-- and BC's cut blocks, see internal/landcover. Each tile is 1000 by 1000
-- pixels of 1/12000 degree, one cover class a byte, zlib compressed: a few
-- tens of kB each, as cover comes in large patches. Routes are classified
-- from the tiles without reading the sources.
create table land_cover_tiles (
  region_id smallint not null references routing_regions (id) on delete cascade,
  -- Tiles east from 180 degrees west and south from 90 degrees north.
  x integer not null,
  y integer not null,
  data bytea not null,
  primary key (region_id, x, y)
);

-- Tiles are looked up by where they are, from any region covering it.
create index land_cover_tiles_xy on land_cover_tiles (x, y);

-- The cover of each edge, from samples along it, for routing that prefers
-- forest and for finding trails in the woods. The fractions are of the
-- edge's length; cover is the most common class, '' if unknown, like on
-- edges of regions imported before cover was.
alter table routing_edges
  add column cover text not null default '',
  add column forest_fraction real not null default 0,
  add column clearcut_fraction real not null default 0,
  add column open_fraction real not null default 0;

-- Whether a route's routed legs prefer forest, like
-- avoid_major_road_crossings. Each leg stores whether it was routed so.
alter table routes add column prefer_forest boolean not null default false;
