-- name: CreateRoute :one
insert into routes (
  user_id,
  name,
  description,
  profile,
  avoid_major_road_crossings,
  source,
  waypoints,
  legs,
  stats,
  prefer_forest
) values (
  $1, $2, $3, $4, $5, $6, $7, $8, $9, $10
)
returning *;

-- name: GetRoute :one
select * from routes
where id = $1 and user_id = $2;

-- name: ListRoutes :many
select id, user_id, name, description, profile, avoid_major_road_crossings, prefer_forest, source, waypoints, stats, create_time, update_time
from routes
where user_id = $1
order by update_time desc;

-- name: UpdateRoute :one
update routes set
  name = $3,
  description = $4,
  profile = $5,
  avoid_major_road_crossings = $6,
  waypoints = $7,
  legs = $8,
  stats = $9,
  prefer_forest = $10,
  update_time = now()
where id = $1 and user_id = $2
returning *;

-- name: DeleteRoute :execrows
delete from routes
where id = $1 and user_id = $2;

-- name: ListRoutesAfter :many
select * from routes
where id > $1
order by id
limit $2;

-- name: UpdateRouteStats :execrows
update routes set stats = $2
where id = $1;
