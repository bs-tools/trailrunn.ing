-- OpenStreetMap tags that say how a way may be used and how easy it is to
-- follow, for routing and for describing trails. Edges imported before this
-- have none until their region is imported again.
--
-- The direction the way may be run in: 1 only from source to target, -1
-- only from target to source, 0 either way. Downhill-only mountain bike
-- trails are tagged one way.
alter table routing_edges add column oneway smallint not null default 0;
-- The foot tag, e.g. designated, permissive or discouraged.
alter table routing_edges add column foot text not null default '';
-- The bicycle tag, designated for mountain bike trails.
alter table routing_edges add column bicycle text not null default '';
-- The mountain bike difficulty, mtb:scale.
alter table routing_edges add column mtb_scale text not null default '';
-- How well the trail can be seen on the ground, trail_visibility.
alter table routing_edges add column trail_visibility text not null default '';
-- Whether the trail is informal, a social trail no one maintains.
alter table routing_edges add column informal boolean not null default false;
