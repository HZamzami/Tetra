-- +goose Up
-- Reporting views v3: times the operator did not know stay unknown (0008).
-- A minutes_* column is NULL when either end of the interval is unknown, or
-- when the recorded time is before the call. Everything else is as in 0007.
DROP VIEW v_call_events;
DROP VIEW v_call_responders;
DROP VIEW v_call_stations;
DROP VIEW v_call_parties;
DROP VIEW v_calls;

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
  (SELECT count(*) FROM call_stations s WHERE s.call_id = c.id AND s.is_prepared = 1)         AS stations_prepared,
  (SELECT count(*) FROM call_stations s WHERE s.call_id = c.id AND s.is_arrived = 1)          AS stations_arrived,
  (SELECT count(*) FROM call_station_units u WHERE u.call_id = c.id)                          AS units_count,
  (SELECT round((julianday(min(s.arrived_at)) - julianday(c.called_at)) * 1440, 1)
     FROM call_stations s WHERE s.call_id = c.id AND s.arrived_at >= c.called_at)           AS minutes_to_first_arrival,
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
  CASE WHEN c.acknowledged_at >= c.called_at THEN round((julianday(c.acknowledged_at) - julianday(c.called_at)) * 1440, 1) END AS minutes_to_acknowledge,
  CASE WHEN c.in_progress_at >= c.called_at THEN round((julianday(c.in_progress_at)  - julianday(c.called_at)) * 1440, 1) END AS minutes_to_in_progress,
  CASE WHEN c.closed_at >= c.called_at THEN round((julianday(c.closed_at)       - julianday(c.called_at)) * 1440, 1) END AS minutes_to_close,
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
  CASE WHEN p.responded_at >= c.called_at THEN round((julianday(p.responded_at) - julianday(c.called_at)) * 1440, 1) END AS minutes_to_respond,
  p.contact_id, ct.department_id
FROM call_parties p
JOIN      calls       c  ON c.id = p.call_id AND c.deleted_at IS NULL
LEFT JOIN contacts    ct ON ct.id = p.contact_id
LEFT JOIN departments d  ON d.id = ct.department_id;

CREATE VIEW v_call_stations AS
SELECT
  s.call_id, st.name_ar AS station, s.source,
  s.prepared_at, s.arrived_at,
  s.is_prepared,
  s.is_arrived,
  CASE WHEN s.prepared_at >= c.called_at
       THEN round((julianday(s.prepared_at) - julianday(c.called_at)) * 1440, 1) END AS minutes_to_prepare,
  CASE WHEN s.arrived_at  >= c.called_at
       THEN round((julianday(s.arrived_at)  - julianday(c.called_at)) * 1440, 1) END AS minutes_to_arrive,
  (SELECT count(*) FROM call_station_units u WHERE u.call_id = s.call_id AND u.station_id = s.station_id) AS units_count,
  l.name_ar AS location, s.station_id, c.location_id
FROM call_stations s
JOIN      calls     c  ON c.id = s.call_id AND c.deleted_at IS NULL
JOIN      stations  st ON st.id = s.station_id
LEFT JOIN locations l  ON l.id = c.location_id;

CREATE VIEW v_call_responders AS
SELECT
  u.call_id, st.name_ar AS station, u.contact_code AS unit, ct.name AS unit_name, d.name AS department,
  u.prepared_at, u.arrived_at,
  u.is_prepared,
  u.is_arrived,
  CASE WHEN u.prepared_at >= c.called_at
       THEN round((julianday(u.prepared_at) - julianday(c.called_at)) * 1440, 1) END AS minutes_to_prepare,
  CASE WHEN u.arrived_at  >= c.called_at
       THEN round((julianday(u.arrived_at)  - julianday(c.called_at)) * 1440, 1) END AS minutes_to_arrive,
  l.name_ar AS location, u.station_id, u.contact_id, ct.department_id, c.location_id, c.place_id
FROM call_station_units u
JOIN      calls       c  ON c.id = u.call_id AND c.deleted_at IS NULL
JOIN      stations    st ON st.id = u.station_id
LEFT JOIN contacts    ct ON ct.id = u.contact_id
LEFT JOIN departments d  ON d.id = ct.department_id
LEFT JOIN locations   l  ON l.id = c.location_id;

CREATE VIEW v_call_events AS
SELECT e.id AS event_id, e.call_id,
       CASE WHEN e.is_time_known = 1 THEN e.at END AS at,
       CASE WHEN e.is_time_known = 1 THEN substr(e.at, 1, 10) END AS event_date, e.kind,
       u.display_name AS user_name, e.contact_code, st.name_ar AS station, e.detail,
       CASE WHEN e.is_time_known = 1 AND e.at >= c.called_at
            THEN round((julianday(e.at) - julianday(c.called_at)) * 1440, 1) END AS minutes_since_call,
       e.is_time_known,
       e.user_id, e.station_id
FROM call_events e
JOIN      calls    c  ON c.id = e.call_id AND c.deleted_at IS NULL
JOIN      users    u  ON u.id = e.user_id
LEFT JOIN stations st ON st.id = e.station_id;

-- +goose Down
SELECT 1;
