-- ============================================================================
-- 125_clubs_search_priority.sql – Suchpriorität für Vereine
-- Mitgliedersuchen (Preisschießen-Anmeldung, Spiele, Standsteuerung) können
-- auf Mitglieder priorisierter Vereine eingeschränkt werden.
-- ============================================================================
BEGIN;

ALTER TABLE clubs ADD COLUMN IF NOT EXISTS search_priority BOOLEAN NOT NULL DEFAULT false;

COMMIT;
