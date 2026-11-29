-- Whether a lactate test is done, so it can't be continued from its pages.
-- The guided test sets it when the user finishes, and tests entered whole
-- are created done.
alter table lactate_tests add column finished boolean not null default false;

-- Earlier tests were done once they went past the anaerobic threshold, or
-- haven't changed for a while.
update lactate_tests set finished = true
where update_time < now() - interval '12 hours'
  or 4 <= any(stage_lactates_mmol_per_liter);
