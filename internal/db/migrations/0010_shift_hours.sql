-- +goose Up
-- The station's real shifts, as in the old workbook: صباحية 10-18, مسائية 18-02,
-- ليلية 02-10. Only replaces the untouched first-run defaults (أ 06, ب 14, ج 22);
-- shifts edited in admin are left alone. Saved calls move to the right shift.
UPDATE calls SET shift_id = (
  SELECT id FROM shifts WHERE name_ar = CASE
    WHEN substr(calls.called_at, 12, 5) >= '10:00' AND substr(calls.called_at, 12, 5) < '18:00' THEN 'أ'
    WHEN substr(calls.called_at, 12, 5) >= '18:00' OR  substr(calls.called_at, 12, 5) < '02:00' THEN 'ب'
    ELSE 'ج' END)
WHERE shift_id IS NOT NULL
  AND (SELECT count(*) FROM shifts) = 3
  AND (SELECT count(*) FROM shifts WHERE (name_ar, start_minute) IN (VALUES ('أ', 360), ('ب', 840), ('ج', 1320))) = 3;

UPDATE shifts SET
  start_minute = CASE name_ar WHEN 'أ' THEN 600 WHEN 'ب' THEN 1080 ELSE 120 END,
  name_ar      = CASE name_ar WHEN 'أ' THEN 'صباحية' WHEN 'ب' THEN 'مسائية' ELSE 'ليلية' END
WHERE (SELECT count(*) FROM shifts) = 3
  AND (SELECT count(*) FROM shifts WHERE (name_ar, start_minute) IN (VALUES ('أ', 360), ('ب', 840), ('ج', 1320))) = 3;

-- +goose Down
SELECT 1;
