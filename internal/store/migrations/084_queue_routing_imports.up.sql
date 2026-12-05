-- Imports wait in a queue, so several can be started, like importing every
-- region again, while still running one at a time, as an import can use a
-- lot of memory. An import is dispatched when it's handed to the server's
-- background runner or the import job, and a dispatched import that doesn't
-- start running is taken to have never started.
alter table routing_imports add column dispatch_time timestamptz;

-- Imports queued before were handed to their runner when queued.
update routing_imports set dispatch_time = create_time where state in ('queued', 'running');

-- At most one import is dispatched or running at a time.
drop index routing_imports_active;
create unique index routing_imports_active on routing_imports ((true))
where state = 'running' or (state = 'queued' and dispatch_time is not null);

-- A region is queued at most once, as importing it twice in a row reads the
-- same data.
create unique index routing_imports_queued_region on routing_imports (region)
where state = 'queued';

-- The queue is taken in order.
create index routing_imports_queue on routing_imports (create_time)
where state = 'queued';
