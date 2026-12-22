-- +goose NO TRANSACTION
-- +goose Up
-- Allow a fourth location: خارج الحمى (Maximo site EXTERNAL). SQLite cannot
-- alter a CHECK, so the small table is rebuilt (foreign keys off while ids are
-- copied unchanged). The reporting views reference it and are recreated in 0007.
PRAGMA foreign_keys = OFF;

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

CREATE TABLE locations_new (
  id      INTEGER PRIMARY KEY,
  code    TEXT    NOT NULL UNIQUE CHECK (code IN ('mina', 'muzdalifa', 'arafat', 'external')),
  name_ar TEXT    NOT NULL UNIQUE,
  sort    INTEGER NOT NULL DEFAULT 0
);
INSERT INTO locations_new (id, code, name_ar, sort) SELECT id, code, name_ar, sort FROM locations;
DROP TABLE locations;
ALTER TABLE locations_new RENAME TO locations;

PRAGMA foreign_keys = ON;

-- +goose Down
SELECT 1;
