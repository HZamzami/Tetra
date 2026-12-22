-- +goose Up
-- Calls are mostly written up after they end, so "it happened" and "when it
-- happened" are separate facts. A time the operator did not give is unknown
-- (NULL), never the time of saving:
--   call_stations / call_station_units  is_prepared, is_arrived say it happened;
--                                       prepared_at, arrived_at say when, if known
--   call_events.is_time_known           0 = `at` only places the line in the log
-- calls.closed_at, calls.acknowledged_at and call_parties.responded_at may be
-- NULL on a closed / answered call for the same reason.
ALTER TABLE call_stations      ADD COLUMN is_prepared INTEGER NOT NULL DEFAULT 0 CHECK (is_prepared IN (0, 1));
ALTER TABLE call_stations      ADD COLUMN is_arrived  INTEGER NOT NULL DEFAULT 0 CHECK (is_arrived IN (0, 1));
ALTER TABLE call_station_units ADD COLUMN is_prepared INTEGER NOT NULL DEFAULT 0 CHECK (is_prepared IN (0, 1));
ALTER TABLE call_station_units ADD COLUMN is_arrived  INTEGER NOT NULL DEFAULT 0 CHECK (is_arrived IN (0, 1));
ALTER TABLE call_events        ADD COLUMN is_time_known INTEGER NOT NULL DEFAULT 1 CHECK (is_time_known IN (0, 1));

UPDATE call_stations      SET is_prepared = prepared_at IS NOT NULL, is_arrived = arrived_at IS NOT NULL;
UPDATE call_station_units SET is_prepared = prepared_at IS NOT NULL, is_arrived = arrived_at IS NOT NULL;

-- Imported logs that did not say when had the call time as a placeholder.
UPDATE call_stations SET prepared_at = NULL
WHERE prepared_at = (SELECT called_at FROM calls c WHERE c.id = call_id AND c.source = 'import');
UPDATE call_stations SET arrived_at = NULL
WHERE arrived_at = (SELECT called_at FROM calls c WHERE c.id = call_id AND c.source = 'import');
UPDATE call_station_units SET prepared_at = NULL
WHERE prepared_at = (SELECT called_at FROM calls c WHERE c.id = call_id AND c.source = 'import');
UPDATE call_station_units SET arrived_at = NULL
WHERE arrived_at = (SELECT called_at FROM calls c WHERE c.id = call_id AND c.source = 'import');
UPDATE call_events SET is_time_known = 0
WHERE kind = 'note' AND at = (SELECT called_at FROM calls c WHERE c.id = call_id AND c.source = 'import');

-- +goose Down
ALTER TABLE call_events        DROP COLUMN is_time_known;
ALTER TABLE call_station_units DROP COLUMN is_arrived;
ALTER TABLE call_station_units DROP COLUMN is_prepared;
ALTER TABLE call_stations      DROP COLUMN is_arrived;
ALTER TABLE call_stations      DROP COLUMN is_prepared;
