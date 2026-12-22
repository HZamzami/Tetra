-- +goose Up
-- Structured data that used to be typed into notes:
--   places              Maximo locations (شاخص 17/404, دورة مياه 311016, …) — loaded from seed/places.tsv on boot
--   calls.place_*       where the incident is (picked, not typed)
--   call_station_units  which call-sign of a station was prepared / arrived (اسكان 20)
--   calls.outcome       how an incident ended; call_agencies: external agencies involved

CREATE TABLE places (
  id            INTEGER PRIMARY KEY,
  location_id   INTEGER NOT NULL REFERENCES locations (id),
  code          TEXT    NOT NULL,                        -- Maximo location id: '17/404', '311016', 'KW-E'
  kind          TEXT    NOT NULL CHECK (kind IN ('sign', 'block', 'zone', 'wc', 'facility')),
  label         TEXT    NOT NULL,                        -- 'شاخص 17/404'
  description   TEXT    NOT NULL DEFAULT '',             -- Maximo description
  zone_ar       TEXT    NOT NULL DEFAULT '',             -- 'منطقة ج'
  block_ar      TEXT    NOT NULL DEFAULT '',             -- 'مربع 80'
  is_developed  INTEGER CHECK (is_developed IN (0, 1)),  -- مخيم مطور / غير مطور; NULL = n/a
  parent_code   TEXT    NOT NULL DEFAULT '',
  latitude      REAL CHECK (latitude BETWEEN -90 AND 90),
  longitude     REAL CHECK (longitude BETWEEN -180 AND 180),
  coord_quality TEXT    NOT NULL DEFAULT 'missing' CHECK (coord_quality IN ('ok', 'suspect', 'derived', 'missing')),
  search_key    TEXT    NOT NULL DEFAULT '',             -- folded text for the picker
  is_active     INTEGER NOT NULL DEFAULT 1 CHECK (is_active IN (0, 1)),
  UNIQUE (location_id, code)
);
CREATE INDEX places_code_idx ON places (code);

ALTER TABLE calls ADD COLUMN place_id INTEGER REFERENCES places (id);
ALTER TABLE calls ADD COLUMN place_code TEXT NOT NULL DEFAULT '';   -- as picked (kept if places change)
ALTER TABLE calls ADD COLUMN outcome TEXT CHECK (outcome IN ('resolved', 'false_alarm', 'referred_external', 'duplicate', 'no_action'));
ALTER TABLE calls ADD COLUMN duplicate_of_call_id INTEGER REFERENCES calls (id);
CREATE INDEX calls_place_idx ON calls (place_id);

CREATE TABLE call_station_units (                       -- who from a responding station (اسكان 20 ← محطة إسكان)
  call_id      INTEGER NOT NULL REFERENCES calls (id) ON DELETE CASCADE,
  station_id   INTEGER NOT NULL REFERENCES stations (id),
  contact_id   INTEGER REFERENCES contacts (id),
  contact_code TEXT    NOT NULL,
  pos          INTEGER NOT NULL DEFAULT 0,
  prepared_at  TEXT,
  arrived_at   TEXT,
  PRIMARY KEY (call_id, station_id, contact_code)
);
CREATE INDEX call_station_units_contact_idx ON call_station_units (contact_code);

CREATE TABLE call_agencies (                            -- external agencies present (الدفاع المدني …)
  call_id      INTEGER NOT NULL REFERENCES calls (id) ON DELETE CASCADE,
  contact_id   INTEGER REFERENCES contacts (id),
  contact_code TEXT    NOT NULL,
  PRIMARY KEY (call_id, contact_code)
);

-- +goose Down
DROP TABLE call_agencies;
DROP TABLE call_station_units;
DROP INDEX calls_place_idx;
ALTER TABLE calls DROP COLUMN duplicate_of_call_id;
ALTER TABLE calls DROP COLUMN outcome;
ALTER TABLE calls DROP COLUMN place_code;
ALTER TABLE calls DROP COLUMN place_id;
DROP TABLE places;
