-- +goose Up
-- How well the log itself is kept: was the call written as it happened, and
-- was it still open when its shift ended. Unknown stays NULL, as in 0009.
CREATE VIEW v_call_measures AS
SELECT
  x.call_id,
  x.shift_ended_at,
  CASE WHEN x.closed_at IS NOT NULL THEN CASE WHEN x.closed_at > x.shift_ended_at THEN 1 ELSE 0 END
       WHEN x.status <> 'closed' AND datetime('now', '+3 hours') >= x.shift_ended_at THEN 1 END AS was_open_at_shift_end,
  CASE WHEN x.closed_at >= x.called_at
       THEN CASE WHEN julianday(x.closed_at) - julianday(x.called_at) <= 1 THEN 1 ELSE 0 END
       WHEN x.status <> 'closed' AND julianday('now', '+3 hours') - julianday(x.called_at) > 1 THEN 0 END AS was_closed_within_day,
  -- imported rows were created by the import, not by the operator
  CASE WHEN x.source = 'app' AND x.created_at >= x.called_at
       THEN round((julianday(x.created_at) - julianday(x.called_at)) * 1440, 1) END AS minutes_to_entry
FROM (
  SELECT c.id AS call_id, c.called_at, c.closed_at, c.created_at, c.status, c.source,
    datetime(substr(c.called_at, 1, 10), '+' || coalesce(
      (SELECT min(s.start_minute) FROM shifts s
        WHERE s.start_minute > CAST(substr(c.called_at, 12, 2) AS INTEGER) * 60 + CAST(substr(c.called_at, 15, 2) AS INTEGER)),
      (SELECT min(s.start_minute) + 1440 FROM shifts s)) || ' minutes') AS shift_ended_at
  FROM calls c
  WHERE c.deleted_at IS NULL
) x;

-- +goose Down
DROP VIEW v_call_measures;
