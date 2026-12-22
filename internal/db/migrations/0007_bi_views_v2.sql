-- +goose Up
-- Recreates the reporting views dropped by 0005, extended (see below).
-- ════════════════════════════════════════════════════════════════════════
-- Reporting views (Power BI / Excel). Read-only, Arabic labels resolved,
-- soft-deleted calls excluded, KPIs precomputed in minutes.
-- Star: v_calls (fact) ← v_call_parties / v_call_stations / v_call_events
-- (bridge facts on call_id) + dimension tables via *_id keys + v_dates.
-- (Not parsed by sqlc — app queries never depend on these.)
--
-- v2 (0007): places (Maximo شاخص / دورة / مبنى with منطقة / مربع), outcome,
-- agencies and per-unit responders. Times backfilled from old logs that did
-- not say when (stored as the call time) are reported as unknown (NULL), and
-- so are negative durations (old rows were sometimes logged after the fact).
-- ════════════════════════════════════════════════════════════════════════

CREATE VIEW v_calls AS
SELECT
  c.id                                                        AS call_id,
  c.called_at,
  substr(c.called_at, 1, 10)                                  AS call_date,
  substr(c.called_at, 12, 8)                                  AS call_time,
  CAST(substr(c.called_at, 12, 2) AS INTEGER)                 AS call_hour,
  t.code                                                      AS call_type_code,
  t.name_ar                                                   AS call_type,
  c.status,
  CASE c.status WHEN 'open' THEN 'مفتوح' WHEN 'in_progress' THEN 'قيد المعالجة' ELSE 'مغلق' END AS status_ar,
  l.code                                                      AS location_code,
  l.name_ar                                                   AS location,
  c.place_code,
  pl.kind                                                     AS place_kind,
  CASE pl.kind WHEN 'sign' THEN 'شاخص' WHEN 'wc' THEN 'دورة مياه' WHEN 'block' THEN 'مربع'
               WHEN 'zone' THEN 'منطقة' WHEN 'facility' THEN 'منشأة' END AS place_kind_ar,
  pl.label                                                    AS place,
  pl.zone_ar                                                  AS zone,
  pl.block_ar                                                 AS block,
  pl.is_developed,
  CASE pl.is_developed WHEN 1 THEN 'مطور' WHEN 0 THEN 'غير مطور' END AS developed_ar,
  pl.coord_quality,
  c.site,
  c.latitude,
  c.longitude,
  sh.name_ar                                                  AS shift,
  ch.name                                                     AS channel,
  ou.display_name                                             AS officer,
  wu.display_name                                             AS writer,
  CASE WHEN c.officer_user_id <> c.writer_user_id THEN 1 ELSE 0 END AS is_logged_for_other,
  c.caller_code,
  cc.name                                                     AS caller_name,
  cd.name                                                     AS caller_department,
  cc.org_type                                                 AS caller_org_type,
  (SELECT p.contact_code FROM call_parties p WHERE p.call_id = c.id AND p.pos = 0) AS main_party_code,
  (SELECT count(*) FROM call_parties p WHERE p.call_id = c.id)                          AS parties_count,
  (SELECT count(*) FROM call_parties p WHERE p.call_id = c.id AND p.response = 'no_response') AS no_response_count,
  c.code,
  k.key                                                       AS code_key,
  k.description                                               AS code_description,
  kc.name_ar                                                  AS category,
  ik.code                                                     AS initial_code,
  CASE WHEN c.initial_code_id IS NOT NULL AND c.initial_code_id <> c.code_id THEN 1 ELSE 0 END AS was_escalated,
  r.label_ar                                                  AS risk_level,
  r.severity                                                  AS risk_severity,
  (SELECT count(*) FROM call_stations s WHERE s.call_id = c.id)                              AS stations_count,
  (SELECT count(*) FROM call_stations s WHERE s.call_id = c.id AND s.prepared_at IS NOT NULL) AS stations_prepared,
  (SELECT count(*) FROM call_stations s WHERE s.call_id = c.id AND s.arrived_at IS NOT NULL)  AS stations_arrived,
  (SELECT count(*) FROM call_station_units u WHERE u.call_id = c.id)                          AS units_count,
  (SELECT round((julianday(min(s.arrived_at)) - julianday(c.called_at)) * 1440, 1)
     FROM call_stations s WHERE s.call_id = c.id AND s.arrived_at > c.called_at)            AS minutes_to_first_arrival,
  c.outcome,
  CASE c.outcome WHEN 'resolved' THEN 'تمت المعالجة' WHEN 'false_alarm' THEN 'بلاغ غير صحيح'
                 WHEN 'referred_external' THEN 'أحيل لجهة خارجية' WHEN 'duplicate' THEN 'بلاغ مكرر'
                 WHEN 'no_action' THEN 'لا يتطلب إجراء' END AS outcome_ar,
  c.duplicate_of_call_id                                      AS duplicate_of,
  (SELECT count(*) FROM call_agencies a WHERE a.call_id = c.id)                               AS agencies_count,
  (SELECT group_concat(a.contact_code, '، ') FROM call_agencies a WHERE a.call_id = c.id)    AS agencies,
  c.duration_sec,
  c.acknowledged_at,
  c.in_progress_at,
  c.closed_at,
  CASE WHEN c.acknowledged_at IS NOT NULL THEN round((julianday(c.acknowledged_at) - julianday(c.called_at)) * 1440, 1) END AS minutes_to_acknowledge,
  CASE WHEN c.in_progress_at  IS NOT NULL THEN round((julianday(c.in_progress_at)  - julianday(c.called_at)) * 1440, 1) END AS minutes_to_in_progress,
  CASE WHEN c.closed_at       IS NOT NULL THEN round((julianday(c.closed_at)       - julianday(c.called_at)) * 1440, 1) END AS minutes_to_close,
  c.malik_ref,
  CASE WHEN c.malik_ref <> '' THEN 1 ELSE 0 END               AS has_malik_ref,
  c.source,
  c.legacy_id,
  c.created_at,
  c.updated_at,
  c.call_type_id, c.officer_user_id, c.writer_user_id, c.channel_id, c.caller_contact_id,
  c.code_id, k.category_id, c.initial_code_id, c.risk_level_id, c.location_id, c.shift_id, c.place_id,
  cc.department_id AS caller_department_id
FROM calls c
JOIN      call_types      t  ON t.id  = c.call_type_id
JOIN      users           ou ON ou.id = c.officer_user_id
JOIN      users           wu ON wu.id = c.writer_user_id
LEFT JOIN locations       l  ON l.id  = c.location_id
LEFT JOIN places          pl ON pl.id = c.place_id
LEFT JOIN shifts          sh ON sh.id = c.shift_id
LEFT JOIN channels        ch ON ch.id = c.channel_id
LEFT JOIN contacts        cc ON cc.id = c.caller_contact_id
LEFT JOIN departments     cd ON cd.id = cc.department_id
LEFT JOIN codes           k  ON k.id  = c.code_id
LEFT JOIN code_categories kc ON kc.id = k.category_id
LEFT JOIN codes           ik ON ik.id = c.initial_code_id
LEFT JOIN risk_levels     r  ON r.id  = c.risk_level_id
WHERE c.deleted_at IS NULL;

CREATE VIEW v_call_parties AS
SELECT
  p.call_id, p.pos,
  CASE WHEN p.pos = 0 THEN 1 ELSE 0 END AS is_main,
  p.contact_code, ct.name AS contact_name, d.name AS department, ct.org_type,
  p.response,
  CASE p.response WHEN 'responded' THEN 'استجاب' WHEN 'no_response' THEN 'لم يستجب' ELSE 'بانتظار الرد' END AS response_ar,
  p.responded_at,
  CASE WHEN p.responded_at IS NOT NULL THEN round((julianday(p.responded_at) - julianday(c.called_at)) * 1440, 1) END AS minutes_to_respond,
  p.contact_id, ct.department_id
FROM call_parties p
JOIN      calls       c  ON c.id = p.call_id AND c.deleted_at IS NULL
LEFT JOIN contacts    ct ON ct.id = p.contact_id
LEFT JOIN departments d  ON d.id = ct.department_id;

CREATE VIEW v_call_stations AS
SELECT
  s.call_id, st.name_ar AS station, s.source,
  s.prepared_at, s.arrived_at,
  CASE WHEN s.prepared_at IS NOT NULL THEN 1 ELSE 0 END AS is_prepared,
  CASE WHEN s.arrived_at  IS NOT NULL THEN 1 ELSE 0 END AS is_arrived,
  CASE WHEN s.prepared_at > c.called_at OR (s.prepared_at = c.called_at AND c.source <> 'import')
       THEN round((julianday(s.prepared_at) - julianday(c.called_at)) * 1440, 1) END AS minutes_to_prepare,
  CASE WHEN s.arrived_at  > c.called_at OR (s.arrived_at  = c.called_at AND c.source <> 'import')
       THEN round((julianday(s.arrived_at)  - julianday(c.called_at)) * 1440, 1) END AS minutes_to_arrive,
  (SELECT count(*) FROM call_station_units u WHERE u.call_id = s.call_id AND u.station_id = s.station_id) AS units_count,
  l.name_ar AS location, s.station_id, c.location_id
FROM call_stations s
JOIN      calls     c  ON c.id = s.call_id AND c.deleted_at IS NULL
JOIN      stations  st ON st.id = s.station_id
LEFT JOIN locations l  ON l.id = c.location_id;

-- One row per responding call-sign (who of the station went: اسكان 20).
CREATE VIEW v_call_responders AS
SELECT
  u.call_id, st.name_ar AS station, u.contact_code AS unit, ct.name AS unit_name, d.name AS department,
  u.prepared_at, u.arrived_at,
  CASE WHEN u.prepared_at IS NOT NULL THEN 1 ELSE 0 END AS is_prepared,
  CASE WHEN u.arrived_at  IS NOT NULL THEN 1 ELSE 0 END AS is_arrived,
  CASE WHEN u.prepared_at > c.called_at OR (u.prepared_at = c.called_at AND c.source <> 'import')
       THEN round((julianday(u.prepared_at) - julianday(c.called_at)) * 1440, 1) END AS minutes_to_prepare,
  CASE WHEN u.arrived_at  > c.called_at OR (u.arrived_at  = c.called_at AND c.source <> 'import')
       THEN round((julianday(u.arrived_at)  - julianday(c.called_at)) * 1440, 1) END AS minutes_to_arrive,
  l.name_ar AS location, u.station_id, u.contact_id, ct.department_id, c.location_id, c.place_id
FROM call_station_units u
JOIN      calls       c  ON c.id = u.call_id AND c.deleted_at IS NULL
JOIN      stations    st ON st.id = u.station_id
LEFT JOIN contacts    ct ON ct.id = u.contact_id
LEFT JOIN departments d  ON d.id = ct.department_id
LEFT JOIN locations   l  ON l.id = c.location_id;

-- External agencies present on a call (الدفاع المدني، الهلال الأحمر …).
CREATE VIEW v_call_agencies AS
SELECT a.call_id, a.contact_code AS agency, a.contact_id
FROM call_agencies a
JOIN calls c ON c.id = a.call_id AND c.deleted_at IS NULL;

-- Place dimension (Maximo locations): join v_calls.place_id = v_places.place_id.
CREATE VIEW v_places AS
SELECT p.id AS place_id, l.code AS location_code, l.name_ar AS location, p.code, p.kind,
  CASE p.kind WHEN 'sign' THEN 'شاخص' WHEN 'wc' THEN 'دورة مياه' WHEN 'block' THEN 'مربع'
              WHEN 'zone' THEN 'منطقة' WHEN 'facility' THEN 'منشأة' END AS kind_ar,
  p.label, p.description, p.zone_ar AS zone, p.block_ar AS block, p.is_developed,
  CASE p.is_developed WHEN 1 THEN 'مطور' WHEN 0 THEN 'غير مطور' END AS developed_ar,
  p.parent_code, p.latitude, p.longitude, p.coord_quality, p.is_active, p.location_id
FROM places p
JOIN locations l ON l.id = p.location_id;

CREATE VIEW v_call_events AS
SELECT e.id AS event_id, e.call_id, e.at, substr(e.at, 1, 10) AS event_date, e.kind,
       u.display_name AS user_name, e.contact_code, st.name_ar AS station, e.detail,
       round((julianday(e.at) - julianday(c.called_at)) * 1440, 1) AS minutes_since_call,
       e.user_id, e.station_id
FROM call_events e
JOIN      calls    c  ON c.id = e.call_id AND c.deleted_at IS NULL
JOIN      users    u  ON u.id = e.user_id
LEFT JOIN stations st ON st.id = e.station_id;

-- Latest announced status per call-sign (the unit board).
CREATE VIEW v_unit_status AS
SELECT x.caller_code AS code, ct.name, d.name AS department, x.status_key, x.status, x.since, x.call_id
FROM (
  SELECT c.caller_code, k.key AS status_key, k.description AS status, c.called_at AS since, c.id AS call_id,
         row_number() OVER (PARTITION BY c.caller_code ORDER BY c.called_at DESC, c.id DESC) AS rn
  FROM calls c
  JOIN codes k ON k.id = c.code_id
  JOIN call_types t ON t.id = c.call_type_id AND t.code = 'unit_status'
  WHERE c.deleted_at IS NULL AND c.caller_code <> '' AND k.key <> 'report_ok'
) x
LEFT JOIN contacts ct ON ct.code = x.caller_code
LEFT JOIN departments d ON d.id = ct.department_id
WHERE x.rn = 1;

CREATE VIEW v_radio_checks AS SELECT * FROM v_calls WHERE call_type_code = 'radio_check';
CREATE VIEW v_violations   AS SELECT * FROM v_calls WHERE call_type_code = 'violation';
CREATE VIEW v_broadcasts   AS SELECT * FROM v_calls WHERE call_type_code = 'broadcast';

CREATE VIEW v_audit AS
SELECT a.id, a.at, substr(a.at, 1, 10) AS at_date, a.action, u.display_name AS user_name, a.user_id, a.call_id, a.detail
FROM audit_log a JOIN users u ON u.id = a.user_id;

CREATE VIEW v_contacts AS
SELECT ct.id AS contact_id, ct.code, ct.name, d.name AS department, ct.org_type, ct.organization,
       st.name_ar AS home_station, ct.phone, ct.phone_issue, ct.is_active, ct.department_id, ct.station_id
FROM contacts ct
LEFT JOIN departments d ON d.id = ct.department_id
LEFT JOIN stations st ON st.id = ct.station_id;

CREATE VIEW v_codes AS
SELECT k.id AS code_id, k.code, k.key, k.description, t.code AS call_type_code, t.name_ar AS call_type,
       kc.name_ar AS category, k.is_active
FROM codes k
JOIN call_types t ON t.id = k.call_type_id
LEFT JOIN code_categories kc ON kc.id = k.category_id;

CREATE VIEW v_dates AS
WITH RECURSIVE d(day) AS (
  SELECT date(coalesce((SELECT min(substr(called_at, 1, 10)) FROM calls), date('now')))
  UNION ALL
  SELECT date(day, '+1 day') FROM d
  WHERE day < date(coalesce((SELECT max(substr(called_at, 1, 10)) FROM calls), date('now')))
)
SELECT day AS date,
  CAST(strftime('%Y', day) AS INTEGER) AS year,
  CAST(strftime('%m', day) AS INTEGER) AS month,
  CAST(strftime('%d', day) AS INTEGER) AS day_of_month,
  CAST(strftime('%w', day) AS INTEGER) AS weekday,
  CASE CAST(strftime('%w', day) AS INTEGER)
    WHEN 0 THEN 'الأحد' WHEN 1 THEN 'الاثنين' WHEN 2 THEN 'الثلاثاء' WHEN 3 THEN 'الأربعاء'
    WHEN 4 THEN 'الخميس' WHEN 5 THEN 'الجمعة' ELSE 'السبت' END AS weekday_ar
FROM d;

-- +goose Down
DROP VIEW IF EXISTS v_places;
DROP VIEW IF EXISTS v_call_agencies;
DROP VIEW IF EXISTS v_call_responders;
DROP VIEW IF EXISTS v_dates;
DROP VIEW IF EXISTS v_codes;
DROP VIEW IF EXISTS v_contacts;
DROP VIEW IF EXISTS v_audit;
DROP VIEW IF EXISTS v_broadcasts;
DROP VIEW IF EXISTS v_violations;
DROP VIEW IF EXISTS v_radio_checks;
DROP VIEW IF EXISTS v_unit_status;
DROP VIEW IF EXISTS v_call_events;
DROP VIEW IF EXISTS v_call_stations;
DROP VIEW IF EXISTS v_call_parties;
DROP VIEW IF EXISTS v_calls;
