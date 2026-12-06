-- ============================================================================
-- 100_spiele.sql – Kachel "Spiele": Mehrspieler-Spiele, bei denen der Schuss
-- den Würfel ersetzt (siehe spiele.go, spiel_*.go).
--
--   spiele          ein Spiel (Typ z.B. 'schlammrennen', Optionen, Spielbrett,
--                   aktueller Zustand, belegte Anzeige)
--   spiel_spieler   bis zu 8 Schützen in Zugreihenfolge, je Stand + Scheibe
--   spiel_staende   je benutztem Stand die Session, über die geschossen wird
--                   (mehrere Spieler können sich einen Stand teilen)
--   spiel_zuege     jeder Schuss eines Spielstands, auch die nicht gewerteten
--                   (falscher Stand) - Grundlage für Zustand und Wiedergabe
--
-- Zustand und Zug-Ergebnisse berechnet nur der Server; Anzeigen (auch die
-- preisanzeige) lesen sie nur.
-- ============================================================================
BEGIN;

CREATE TABLE IF NOT EXISTS spiele (
    id          UUID PRIMARY KEY DEFAULT gen_random_uuid(),
    typ         TEXT NOT NULL,
    name        TEXT NOT NULL,
    optionen    JSONB NOT NULL DEFAULT '{}',
    brett       JSONB NOT NULL DEFAULT '{}',
    zustand     JSONB NOT NULL DEFAULT '{}',
    status      TEXT NOT NULL DEFAULT 'vorbereitet'
                CHECK (status IN ('vorbereitet','laeuft','beendet','abgebrochen')),
    anzeige_id  SMALLINT,
    created_at  TIMESTAMPTZ NOT NULL DEFAULT now(),
    started_at  TIMESTAMPTZ,
    finished_at TIMESTAMPTZ
);

CREATE TABLE IF NOT EXISTS spiel_spieler (
    spiel_id    UUID NOT NULL REFERENCES spiele(id) ON DELETE CASCADE,
    nr          SMALLINT NOT NULL,
    shooter_id  UUID NOT NULL REFERENCES shooters(id),
    lane_no     INTEGER NOT NULL,
    scheibe     TEXT NOT NULL CHECK (scheibe IN ('LG','LP')),
    farbe       TEXT NOT NULL,
    PRIMARY KEY (spiel_id, nr)
);

CREATE TABLE IF NOT EXISTS spiel_staende (
    spiel_id    UUID NOT NULL REFERENCES spiele(id) ON DELETE CASCADE,
    lane_no     INTEGER NOT NULL,
    session_id  UUID NOT NULL REFERENCES sessions(id),
    PRIMARY KEY (spiel_id, lane_no)
);
CREATE INDEX IF NOT EXISTS idx_spiel_staende_session ON spiel_staende (session_id);

CREATE TABLE IF NOT EXISTS spiel_zuege (
    spiel_id        UUID NOT NULL REFERENCES spiele(id) ON DELETE CASCADE,
    seq             INTEGER NOT NULL,
    spieler_nr      SMALLINT,            -- NULL = nicht gewerteter Schuss
    lane_no         INTEGER NOT NULL,
    shot_id         UUID REFERENCES shots(id),
    ring            SMALLINT,
    decimal_value   NUMERIC(4,1),
    wert            SMALLINT NOT NULL DEFAULT 0,
    gewertet        BOOLEAN NOT NULL DEFAULT TRUE,
    zurueckgenommen BOOLEAN NOT NULL DEFAULT FALSE,
    ergebnis        JSONB NOT NULL DEFAULT '{}',
    ts              TIMESTAMPTZ NOT NULL DEFAULT now(),
    PRIMARY KEY (spiel_id, seq),
    UNIQUE (spiel_id, shot_id)
);

-- Kachel für alle Rollen, die auch die Standsteuerung sehen
INSERT INTO ui_role_tiles (role_key, tile_key)
SELECT DISTINCT role_key, 'spiele' FROM ui_role_tiles WHERE tile_key = 'lanes'
ON CONFLICT DO NOTHING;
INSERT INTO ui_role_tiles (role_key, tile_key) VALUES ('admin', 'spiele')
ON CONFLICT DO NOTHING;

COMMIT;
