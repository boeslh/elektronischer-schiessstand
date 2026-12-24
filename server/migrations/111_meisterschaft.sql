-- ============================================================================
-- 111_meisterschaft.sql – Meisterschaften (Verein, Gau, Bezirk, Land, Bund).
--
-- Eine Meisterschaft ist ein Wettkampf (events.type = 'meister'). Die
-- vorhandene Starter-Tabelle traegt je Start Schuetze, Disziplin, Klasse,
-- Mannschaft und Startnummer; ergaenzt werden Durchgang, Stand,
-- Mannschaftsklasse, Verein des Starts und die Disziplin der Ausschreibung
-- (ms_disziplinen, Nummer/Name aus dem Planungsprogramm, Zuordnung zur
-- eigenen Disziplin und Angaben fuer den XML-Export).
--
-- Urkunden-Vorlagen und Schriften gelten fuer alle Meisterschaften.
-- ============================================================================
BEGIN;

ALTER TABLE events DROP CONSTRAINT IF EXISTS events_type_check;
ALTER TABLE events ADD CONSTRAINT events_type_check
    CHECK (type::text = ANY (ARRAY['einzel','runde','gruppe','meister']));

-- Schriften fuer Urkunden (TrueType, hochgeladen)
CREATE TABLE ms_fonts (
    id         UUID PRIMARY KEY DEFAULT gen_random_uuid(),
    name       TEXT NOT NULL UNIQUE,
    data       BYTEA NOT NULL,
    created_at TIMESTAMPTZ NOT NULL DEFAULT now()
);

-- Urkunden-Vorlagen: Hintergrund (JPEG/PNG) und Textzeilen (layout, JSON)
CREATE TABLE ms_vorlagen (
    id         UUID PRIMARY KEY DEFAULT gen_random_uuid(),
    name       TEXT NOT NULL,
    art        TEXT NOT NULL CHECK (art IN ('einzel','mannschaft')),
    bg_data    BYTEA,
    bg_mime    TEXT,
    font       TEXT NOT NULL DEFAULT 'Times',   -- eingebaute Schrift oder ms_fonts.name
    layout     JSONB NOT NULL DEFAULT '[]',
    created_at TIMESTAMPTZ NOT NULL DEFAULT now(),
    updated_at TIMESTAMPTZ NOT NULL DEFAULT now()
);

-- Angaben je Meisterschaft
CREATE TABLE ms_settings (
    event_id          UUID PRIMARY KEY REFERENCES events(id) ON DELETE CASCADE,
    ebene             TEXT NOT NULL DEFAULT 'gau'
                      CHECK (ebene IN ('verein','gau','bezirk','land','bund')),
    sportjahr         TEXT NOT NULL DEFAULT '',
    veranstalter      TEXT NOT NULL DEFAULT '',
    team_size         SMALLINT NOT NULL DEFAULT 3 CHECK (team_size BETWEEN 1 AND 10),
    urkunde_ort       TEXT NOT NULL DEFAULT '',
    urkunde_datum     DATE,
    urkunde_name      TEXT NOT NULL DEFAULT '',   -- Unterzeichner
    urkunde_plaetze   SMALLINT NOT NULL DEFAULT 3,
    vorlage_einzel    UUID REFERENCES ms_vorlagen(id) ON DELETE SET NULL,
    vorlage_mannschaft UUID REFERENCES ms_vorlagen(id) ON DELETE SET NULL
);

-- Disziplinen der Ausschreibung (z. B. 1.10 Luftgewehr)
CREATE TABLE ms_disziplinen (
    id            UUID PRIMARY KEY DEFAULT gen_random_uuid(),
    event_id      UUID NOT NULL REFERENCES events(id) ON DELETE CASCADE,
    ext_no        TEXT NOT NULL,
    name          TEXT NOT NULL,
    discipline_id UUID NOT NULL REFERENCES disciplines(id),
    export_name   TEXT NOT NULL DEFAULT '',
    export_id     TEXT NOT NULL DEFAULT '',
    UNIQUE (event_id, ext_no)
);

-- Durchgaenge (parallele Durchgaenge zur selben Zeit sind erlaubt)
CREATE TABLE ms_durchgaenge (
    id        UUID PRIMARY KEY DEFAULT gen_random_uuid(),
    event_id  UUID NOT NULL REFERENCES events(id) ON DELETE CASCADE,
    nr        INT NOT NULL DEFAULT 1,
    starts_at TIMESTAMPTZ,
    ort       TEXT NOT NULL DEFAULT '',
    lokal     BOOLEAN NOT NULL DEFAULT TRUE,   -- an dieser Anlage (sonst Ergebnisse nachtragen)
    notes     TEXT NOT NULL DEFAULT ''
);
CREATE INDEX idx_ms_durchgaenge_event ON ms_durchgaenge (event_id, starts_at, nr);

ALTER TABLE starters
    ADD COLUMN IF NOT EXISTS durchgang_id    UUID REFERENCES ms_durchgaenge(id) ON DELETE SET NULL,
    ADD COLUMN IF NOT EXISTS lane_no         SMALLINT,
    ADD COLUMN IF NOT EXISTS team_class_id   UUID REFERENCES shooter_classes(id),
    ADD COLUMN IF NOT EXISTS club_id         UUID REFERENCES clubs(id),
    ADD COLUMN IF NOT EXISTS ms_disziplin_id UUID REFERENCES ms_disziplinen(id) ON DELETE CASCADE;
CREATE INDEX IF NOT EXISTS idx_starters_durchgang ON starters (durchgang_id);

ALTER TABLE teams
    ADD COLUMN IF NOT EXISTS team_no         SMALLINT,
    ADD COLUMN IF NOT EXISTS class_id        UUID REFERENCES shooter_classes(id),
    ADD COLUMN IF NOT EXISTS ms_disziplin_id UUID REFERENCES ms_disziplinen(id) ON DELETE CASCADE;

-- Kachel fuer alle Rollen mit der Wettkampf-Kachel
INSERT INTO ui_role_tiles (role_key, tile_key)
SELECT DISTINCT role_key, 'meisterschaft' FROM ui_role_tiles WHERE tile_key = 'wettkampf'
ON CONFLICT DO NOTHING;
INSERT INTO ui_role_tiles (role_key, tile_key) VALUES ('admin', 'meisterschaft')
ON CONFLICT DO NOTHING;

COMMIT;
