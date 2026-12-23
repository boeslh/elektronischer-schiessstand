-- ============================================================================
-- 110_wk_selfservice.sql – Selbstbedienung auch fuer Wettkaempfe.
--
-- Die Selbstbedienungs-Reservierung eines Stands (ps_lane_selfservice, siehe
-- 047) gilt jetzt entweder fuer ein Preisschiessen (preisschiessen_id) ODER
-- fuer einen Wettkampf (event_id). Bei einem Wettkampf waehlt sich der
-- Starter am Stand-PC selbst aus der Starterliste aus (server/
-- wk_selfservice.go). Eine gemeinsame Tabelle, damit alle bestehenden
-- "Stand ist reserviert"-Pruefungen (Zuweisung, Stand-Leisten, Spiele)
-- unveraendert auch fuer Wettkaempfe greifen; ein Stand gehoert weiterhin
-- hoechstens zu einer Reservierung (lane_id ist Primaerschluessel).
-- ============================================================================
BEGIN;

ALTER TABLE ps_lane_selfservice ALTER COLUMN preisschiessen_id DROP NOT NULL;
ALTER TABLE ps_lane_selfservice
    ADD COLUMN IF NOT EXISTS event_id UUID REFERENCES events(id) ON DELETE CASCADE;
ALTER TABLE ps_lane_selfservice DROP CONSTRAINT IF EXISTS ps_lane_selfservice_genau_eins;
ALTER TABLE ps_lane_selfservice ADD CONSTRAINT ps_lane_selfservice_genau_eins
    CHECK ((preisschiessen_id IS NULL) <> (event_id IS NULL));

COMMIT;
