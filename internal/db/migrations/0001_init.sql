-- +goose Up
-- ════════════════════════════════════════════════════════════════════════
-- Tetra schema. Conventions (keep them consistent when extending):
--   • every table has a surrogate `id INTEGER PRIMARY KEY`; FKs are `<entity>_id`
--   • timestamps are TEXT 'YYYY-MM-DD HH:MM:SS' in Asia/Riyadh local time, set by the app
--     (ISO-8601 sorts correctly and Power BI parses it as datetime)
--   • booleans are INTEGER 0/1 named is_* ; enums are lower-case English codes with CHECKs
--   • Arabic display text lives in *_ar / name / label columns of the lookup tables
--   • codes typed by operators (call-signs, case codes) are also kept on the fact rows as
--     text so history survives directory edits and unknown/imported codes
-- ════════════════════════════════════════════════════════════════════════

-- ── Dimensions / reference data ──────────────────────────────────────────
CREATE TABLE departments (
  id   INTEGER PRIMARY KEY,
  name TEXT NOT NULL UNIQUE
);

CREATE TABLE contacts (
  id            INTEGER PRIMARY KEY,
  code          TEXT    NOT NULL UNIQUE,                 -- call-sign, e.g. 'سلامة 3'
  name          TEXT    NOT NULL DEFAULT '',
  department_id INTEGER REFERENCES departments (id),
  phone         TEXT    NOT NULL DEFAULT '',
  phone_issue   TEXT    NOT NULL DEFAULT '',             -- why the phone needs fixing ('' = ok)
  is_active     INTEGER NOT NULL DEFAULT 1 CHECK (is_active IN (0, 1)),
  sort          INTEGER NOT NULL DEFAULT 0,
  created_at    TEXT    NOT NULL,
  updated_at    TEXT    NOT NULL
);
CREATE INDEX contacts_department_idx ON contacts (department_id);

CREATE TABLE users (
  id                   INTEGER PRIMARY KEY,
  username             TEXT    NOT NULL UNIQUE COLLATE NOCASE,
  display_name         TEXT    NOT NULL,
  password_hash        TEXT    NOT NULL,
  role                 TEXT    NOT NULL DEFAULT 'operator' CHECK (role IN ('operator', 'admin')),
  contact_id           INTEGER REFERENCES contacts (id),  -- the user's own call-sign, optional
  is_active            INTEGER NOT NULL DEFAULT 1 CHECK (is_active IN (0, 1)),
  must_change_password INTEGER NOT NULL DEFAULT 0 CHECK (must_change_password IN (0, 1)),
  created_at           TEXT    NOT NULL
);

CREATE TABLE sessions (                                  -- technical (scs store); unix expiry
  token  TEXT    PRIMARY KEY,
  data   BLOB    NOT NULL,
  expiry INTEGER NOT NULL
);
CREATE INDEX sessions_expiry_idx ON sessions (expiry);

CREATE TABLE locations (                                 -- المشاعر
  id      INTEGER PRIMARY KEY,
  code    TEXT    NOT NULL UNIQUE CHECK (code IN ('mina', 'muzdalifa', 'arafat')),
  name_ar TEXT    NOT NULL UNIQUE,
  sort    INTEGER NOT NULL DEFAULT 0
);

CREATE TABLE stations (                                  -- responding parties (الجهات)
  id      INTEGER PRIMARY KEY,
  name_ar TEXT    NOT NULL UNIQUE,
  sort    INTEGER NOT NULL DEFAULT 0
);

CREATE TABLE channels (
  id        INTEGER PRIMARY KEY,
  name      TEXT    NOT NULL UNIQUE,
  is_active INTEGER NOT NULL DEFAULT 1 CHECK (is_active IN (0, 1)),
  sort      INTEGER NOT NULL DEFAULT 0
);

CREATE TABLE shifts (
  id           INTEGER PRIMARY KEY,
  name_ar      TEXT    NOT NULL UNIQUE,
  start_minute INTEGER NOT NULL UNIQUE CHECK (start_minute BETWEEN 0 AND 1439)
);

CREATE TABLE case_types (                                -- e.g. 'الحالة:9', 'تعميم', 'محضر'
  id      INTEGER PRIMARY KEY,
  name_ar TEXT    NOT NULL UNIQUE,
  sort    INTEGER NOT NULL DEFAULT 0
);

CREATE TABLE risk_levels (                               -- shared vocabulary of levels
  id       INTEGER PRIMARY KEY,
  label_ar TEXT    NOT NULL UNIQUE,                      -- '5 متوسط', 'كلي', 'جاري التقييم'
  severity INTEGER CHECK (severity BETWEEN 0 AND 10),    -- numeric for analysis; NULL = not assessed
  sort     INTEGER NOT NULL DEFAULT 0
);

CREATE TABLE case_codes (
  id           INTEGER PRIMARY KEY,
  code         TEXT    NOT NULL UNIQUE,                  -- '9.1', 'تعميم 001'
  description  TEXT    NOT NULL DEFAULT '',
  case_type_id INTEGER REFERENCES case_types (id),
  default_log  TEXT    NOT NULL DEFAULT '',
  is_active    INTEGER NOT NULL DEFAULT 1 CHECK (is_active IN (0, 1)),
  sort         INTEGER NOT NULL DEFAULT 0
);
CREATE INDEX case_codes_type_idx ON case_codes (case_type_id);

CREATE TABLE case_code_risk_levels (                     -- which levels a code offers
  case_code_id  INTEGER NOT NULL REFERENCES case_codes (id) ON DELETE CASCADE,
  risk_level_id INTEGER NOT NULL REFERENCES risk_levels (id),
  sort          INTEGER NOT NULL DEFAULT 0,
  PRIMARY KEY (case_code_id, risk_level_id)
);

CREATE TABLE case_code_stations (                        -- who responds, per مشعر
  case_code_id INTEGER NOT NULL REFERENCES case_codes (id) ON DELETE CASCADE,
  location_id  INTEGER NOT NULL REFERENCES locations (id),
  station_id   INTEGER NOT NULL REFERENCES stations (id),
  sort         INTEGER NOT NULL DEFAULT 0,
  PRIMARY KEY (case_code_id, location_id, station_id)
);

-- ── Facts ────────────────────────────────────────────────────────────────
CREATE TABLE calls (
  id                INTEGER PRIMARY KEY,
  called_at         TEXT    NOT NULL,                    -- when the call happened (operator-editable)
  officer_user_id   INTEGER NOT NULL REFERENCES users (id),   -- ضابط المحطة
  writer_user_id    INTEGER NOT NULL REFERENCES users (id),   -- الكاتب (signed-in user)
  channel_id        INTEGER REFERENCES channels (id),
  caller_contact_id INTEGER REFERENCES contacts (id),         -- NULL when not in the directory
  caller_code       TEXT    NOT NULL DEFAULT '',              -- call-sign as entered
  case_code_id      INTEGER REFERENCES case_codes (id),       -- NULL only for imported unknown codes
  case_code         TEXT    NOT NULL DEFAULT '',              -- code as entered
  risk_level_id     INTEGER REFERENCES risk_levels (id),
  location_id       INTEGER NOT NULL REFERENCES locations (id),
  shift_id          INTEGER REFERENCES shifts (id),
  status            TEXT    NOT NULL DEFAULT 'open' CHECK (status IN ('open', 'closed')),
  malik_ref         TEXT    NOT NULL DEFAULT '',
  call_log          TEXT    NOT NULL DEFAULT '',
  notes             TEXT    NOT NULL DEFAULT '',
  started_at        TEXT,                                -- form opened (call-taking start)
  closed_at         TEXT,
  duration_sec      INTEGER CHECK (duration_sec >= 0),   -- started_at → first save
  source            TEXT    NOT NULL DEFAULT 'app' CHECK (source IN ('app', 'import')),
  legacy_id         TEXT    NOT NULL DEFAULT '',         -- ID from the old Excel/Power Automate sheet
  created_at        TEXT    NOT NULL,
  updated_at        TEXT    NOT NULL,
  deleted_at        TEXT
);
CREATE INDEX calls_called_at_idx ON calls (called_at);
CREATE INDEX calls_status_idx    ON calls (status, deleted_at, called_at);
CREATE INDEX calls_case_idx      ON calls (case_code_id);
CREATE INDEX calls_caller_idx    ON calls (caller_contact_id);
CREATE INDEX calls_officer_idx   ON calls (officer_user_id);
CREATE INDEX calls_location_idx  ON calls (location_id);

CREATE TABLE call_parties (                              -- requested parties (المطلوب), one row each
  call_id      INTEGER NOT NULL REFERENCES calls (id) ON DELETE CASCADE,
  pos          INTEGER NOT NULL,                         -- 0 = main requested party
  contact_id   INTEGER REFERENCES contacts (id),
  contact_code TEXT    NOT NULL,
  PRIMARY KEY (call_id, pos)
);
CREATE INDEX call_parties_contact_idx ON call_parties (contact_id);

CREATE TABLE call_stations (                             -- responding stations and their progress
  call_id     INTEGER NOT NULL REFERENCES calls (id) ON DELETE CASCADE,
  station_id  INTEGER NOT NULL REFERENCES stations (id),
  pos         INTEGER NOT NULL DEFAULT 0,
  source      TEXT    NOT NULL DEFAULT 'main' CHECK (source IN ('main', 'peek')),  -- peek = added from another code
  prepared_at TEXT,                                      -- تم التحضير
  arrived_at  TEXT,                                      -- تم الوصول
  PRIMARY KEY (call_id, station_id)
);
CREATE INDEX call_stations_station_idx ON call_stations (station_id);

CREATE TABLE audit_log (
  id      INTEGER PRIMARY KEY,
  at      TEXT    NOT NULL,
  user_id INTEGER NOT NULL REFERENCES users (id),
  call_id INTEGER REFERENCES calls (id),
  action  TEXT    NOT NULL CHECK (action IN ('create', 'update', 'close', 'reopen', 'delete', 'import')),
  detail  TEXT    NOT NULL DEFAULT ''
);
CREATE INDEX audit_call_idx ON audit_log (call_id);
CREATE INDEX audit_at_idx   ON audit_log (at);

-- +goose Down
DROP TABLE audit_log;
DROP TABLE call_stations;
DROP TABLE call_parties;
DROP TABLE calls;
DROP TABLE case_code_stations;
DROP TABLE case_code_risk_levels;
DROP TABLE case_codes;
DROP TABLE risk_levels;
DROP TABLE case_types;
DROP TABLE shifts;
DROP TABLE channels;
DROP TABLE stations;
DROP TABLE locations;
DROP TABLE sessions;
DROP TABLE users;
DROP TABLE contacts;
DROP TABLE departments;
