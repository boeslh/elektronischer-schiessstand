-- ============================================================================
-- 126_training.sql – Trainingswettkampf mit virtuellen Gegnern (training.go).
--
-- events.training: Trainingswettkampf (Einzel oder Runde) - nicht in
--   Online-Anzeige, Meisterschaften oder übergreifenden Auswertungen.
-- events.training_zeit_s: Wertungszeit für die virtuellen Gegner, wenn die
--   Disziplin keine Zeit hat (NULL = 75 s je Schuss).
-- shooters.virtual / teams.virtual: virtuelle Gegner bzw. virtuelle
--   Mannschaft - in Stammdaten, Suche und Standbelegung ausgeblendet.
-- shots.entry_source 'virtuell': vom Server erzeugte Schüsse der Gegner.
-- training_gegner: Einstellung je Gegner (Stufe + Tempo oder vorhandenes
--   Ergebnis); plan = erzeugte Schüsse mit Zeitpunkt (ms ab Wertungsbeginn),
--   entsteht beim Start des Gegners.
-- ============================================================================
BEGIN;

ALTER TABLE events ADD COLUMN IF NOT EXISTS training BOOLEAN NOT NULL DEFAULT FALSE;
ALTER TABLE events ADD COLUMN IF NOT EXISTS training_zeit_s INTEGER
    CHECK (training_zeit_s IS NULL OR training_zeit_s BETWEEN 10 AND 36000);

ALTER TABLE shooters ADD COLUMN IF NOT EXISTS virtual BOOLEAN NOT NULL DEFAULT FALSE;
ALTER TABLE teams    ADD COLUMN IF NOT EXISTS virtual BOOLEAN NOT NULL DEFAULT FALSE;

ALTER TABLE shots DROP CONSTRAINT IF EXISTS shots_entry_source_check;
ALTER TABLE shots ADD CONSTRAINT shots_entry_source_check
    CHECK (entry_source IN ('sensor', 'manual', 'wertmaschine', 'meyton', 'virtuell'));

CREATE TABLE IF NOT EXISTS training_gegner (
    id                UUID PRIMARY KEY DEFAULT gen_random_uuid(),
    event_id          UUID NOT NULL REFERENCES events(id) ON DELETE CASCADE,
    shooter_id        UUID NOT NULL REFERENCES shooters(id),
    starter_id        UUID REFERENCES starters(id) ON DELETE SET NULL,
    name              TEXT NOT NULL,
    art               TEXT NOT NULL DEFAULT 'stufe' CHECK (art IN ('stufe', 'ergebnis')),
    stufe             TEXT NOT NULL DEFAULT 'erfahren',
    tempo             TEXT NOT NULL DEFAULT 'mittel',
    quelle_session_id UUID REFERENCES sessions(id) ON DELETE SET NULL,
    plan              JSONB,
    session_id        UUID REFERENCES sessions(id) ON DELETE SET NULL,
    sort_order        INTEGER NOT NULL DEFAULT 0,
    created_at        TIMESTAMPTZ NOT NULL DEFAULT now()
);
CREATE INDEX IF NOT EXISTS idx_training_gegner_event ON training_gegner (event_id);

COMMIT;
