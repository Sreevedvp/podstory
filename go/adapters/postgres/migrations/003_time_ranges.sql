ALTER TABLE grants
    ADD COLUMN starts_at  timestamptz NOT NULL DEFAULT now(),
    -- Minutes after midnight in time_zone. All three are set, or none.
    ADD COLUMN daily_from integer,
    ADD COLUMN daily_to   integer,
    ADD COLUMN time_zone  text,
    ADD CONSTRAINT daily_hours CHECK (
        num_nulls(daily_from, daily_to, time_zone) = 3
        OR num_nulls(daily_from, daily_to, time_zone) = 0 AND daily_from >= 0 AND daily_from < daily_to AND daily_to <= 1440
    );

UPDATE grants SET starts_at = created_at;
