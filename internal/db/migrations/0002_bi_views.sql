-- +goose Up
-- ════════════════════════════════════════════════════════════════════════
-- Reporting views (Power BI / Excel). Read-only, one row per business entity,
-- Arabic labels resolved, soft-deleted calls excluded, durations precomputed.
-- Model in Power BI as a star: v_calls (fact) ← v_call_parties / v_call_stations
-- (bridge facts on call_id) and dimension tables via the *_id keys + v_dates.
-- (Not parsed by sqlc — app queries never depend on these.)
-- ════════════════════════════════════════════════════════════════════════

CREATE VIEW v_calls AS
SELECT
  c.id                                                        AS call_id,
  c.called_at,
  substr(c.called_at, 1, 10)                                  AS call_date,
  substr(c.called_at, 12, 8)                                  AS call_time,
  CAST(substr(c.called_at, 12, 2) AS INTEGER)                 AS call_hour,
  c.status,
  CASE c.status WHEN 'open' THEN 'مفتوح' ELSE 'مغلق' END       AS status_ar,
  l.code                                                      AS location_code,
  l.name_ar                                                   AS location,
  sh.name_ar                                                  AS shift,
  ch.name                                                     AS channel,
  ou.display_name                                             AS officer,
  wu.display_name                                             AS writer,
  CASE WHEN c.officer_user_id <> c.writer_user_id THEN 1 ELSE 0 END AS is_logged_for_other,
  c.caller_code,
  cc.name                                                     AS caller_name,
  cd.name                                                     AS caller_department,
  (SELECT p.contact_code FROM call_parties p WHERE p.call_id = c.id AND p.pos = 0) AS main_requested_code,
  (SELECT count(*) FROM call_parties p WHERE p.call_id = c.id) AS parties_count,
  c.case_code,
  k.description                                               AS case_description,
  kt.name_ar                                                  AS case_type,
  r.label_ar                                                  AS risk_level,
  r.severity                                                  AS risk_severity,
  (SELECT count(*) FROM call_stations s WHERE s.call_id = c.id)                              AS stations_count,
  (SELECT count(*) FROM call_stations s WHERE s.call_id = c.id AND s.prepared_at IS NOT NULL) AS stations_prepared,
  (SELECT count(*) FROM call_stations s WHERE s.call_id = c.id AND s.arrived_at IS NOT NULL)  AS stations_arrived,
  c.duration_sec,
  c.closed_at,
  CASE WHEN c.closed_at IS NOT NULL
       THEN round((julianday(c.closed_at) - julianday(c.called_at)) * 1440, 1) END AS minutes_to_close,
  c.malik_ref,
  CASE WHEN c.malik_ref <> '' THEN 1 ELSE 0 END               AS has_malik_ref,
  c.source,
  c.legacy_id,
  c.created_at,
  c.updated_at,
  -- keys for relationships
  c.officer_user_id, c.writer_user_id, c.channel_id, c.caller_contact_id,
  c.case_code_id, k.case_type_id, c.risk_level_id, c.location_id, c.shift_id, cc.department_id AS caller_department_id
FROM calls c
JOIN      locations   l  ON l.id  = c.location_id
JOIN      users       ou ON ou.id = c.officer_user_id
JOIN      users       wu ON wu.id = c.writer_user_id
LEFT JOIN shifts      sh ON sh.id = c.shift_id
LEFT JOIN channels    ch ON ch.id = c.channel_id
LEFT JOIN contacts    cc ON cc.id = c.caller_contact_id
LEFT JOIN departments cd ON cd.id = cc.department_id
LEFT JOIN case_codes  k  ON k.id  = c.case_code_id
LEFT JOIN case_types  kt ON kt.id = k.case_type_id
LEFT JOIN risk_levels r  ON r.id  = c.risk_level_id
WHERE c.deleted_at IS NULL;

CREATE VIEW v_call_parties AS
SELECT
  p.call_id,
  p.pos,
  CASE WHEN p.pos = 0 THEN 1 ELSE 0 END AS is_main,
  p.contact_code,
  ct.name                               AS contact_name,
  d.name                                AS department,
  p.contact_id,
  ct.department_id
FROM call_parties p
JOIN      calls       c  ON c.id = p.call_id AND c.deleted_at IS NULL
LEFT JOIN contacts    ct ON ct.id = p.contact_id
LEFT JOIN departments d  ON d.id = ct.department_id;

CREATE VIEW v_call_stations AS
SELECT
  s.call_id,
  st.name_ar                                                         AS station,
  s.source,
  s.prepared_at,
  s.arrived_at,
  CASE WHEN s.prepared_at IS NOT NULL THEN 1 ELSE 0 END              AS is_prepared,
  CASE WHEN s.arrived_at  IS NOT NULL THEN 1 ELSE 0 END              AS is_arrived,
  CASE WHEN s.prepared_at IS NOT NULL
       THEN round((julianday(s.prepared_at) - julianday(c.called_at)) * 1440, 1) END AS minutes_to_prepare,
  CASE WHEN s.arrived_at IS NOT NULL
       THEN round((julianday(s.arrived_at) - julianday(c.called_at)) * 1440, 1) END  AS minutes_to_arrive,
  l.name_ar                                                          AS location,
  s.station_id,
  c.location_id
FROM call_stations s
JOIN calls     c  ON c.id = s.call_id AND c.deleted_at IS NULL
JOIN stations  st ON st.id = s.station_id
JOIN locations l  ON l.id = c.location_id;

CREATE VIEW v_audit AS
SELECT a.id, a.at, substr(a.at, 1, 10) AS at_date, a.action, u.display_name AS user_name, a.user_id, a.call_id, a.detail
FROM audit_log a
JOIN users u ON u.id = a.user_id;

CREATE VIEW v_contacts AS
SELECT ct.id AS contact_id, ct.code, ct.name, d.name AS department, ct.department_id, ct.phone, ct.phone_issue, ct.is_active
FROM contacts ct
LEFT JOIN departments d ON d.id = ct.department_id;

-- A continuous calendar covering every call date (Power BI date table).
CREATE VIEW v_dates AS
WITH RECURSIVE d(day) AS (
  SELECT date(coalesce((SELECT min(substr(called_at, 1, 10)) FROM calls), date('now')))
  UNION ALL
  SELECT date(day, '+1 day') FROM d
  WHERE day < date(coalesce((SELECT max(substr(called_at, 1, 10)) FROM calls), date('now')))
)
SELECT
  day                                    AS date,
  CAST(strftime('%Y', day) AS INTEGER)   AS year,
  CAST(strftime('%m', day) AS INTEGER)   AS month,
  CAST(strftime('%d', day) AS INTEGER)   AS day_of_month,
  CAST(strftime('%w', day) AS INTEGER)   AS weekday,      -- 0 = Sunday
  CASE CAST(strftime('%w', day) AS INTEGER)
    WHEN 0 THEN 'الأحد' WHEN 1 THEN 'الاثنين' WHEN 2 THEN 'الثلاثاء' WHEN 3 THEN 'الأربعاء'
    WHEN 4 THEN 'الخميس' WHEN 5 THEN 'الجمعة' ELSE 'السبت' END AS weekday_ar
FROM d;

-- +goose Down
DROP VIEW v_dates;
DROP VIEW v_contacts;
DROP VIEW v_audit;
DROP VIEW v_call_stations;
DROP VIEW v_call_parties;
DROP VIEW v_calls;
