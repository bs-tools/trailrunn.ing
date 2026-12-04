-- How many times each edge crosses a major road at grade, for routes that
-- avoid crossing them. Edges imported before this are taken to cross none
-- until their region is imported again.
alter table routing_edges add column major_road_crossings real not null default 0;

-- Whether a route's legs are routed avoiding crossing major roads at grade.
alter table routes add column avoid_major_road_crossings boolean not null default false;
