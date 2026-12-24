-- ============================================================================
-- 113_ms_ak.sql – Meisterschaft: Starts ausser Konkurrenz (AK).
--
-- starters.ak: NULL = normale Wertung, 'ak' = ausser Konkurrenz (am Ende der
-- Ergebnisliste, ohne Platz, nicht in Mannschaften), 'mitarbeiter' = AK eines
-- Mitarbeiters der Meisterschaft (wird normal mit Platz gewertet).
-- ============================================================================
BEGIN;
ALTER TABLE starters ADD COLUMN IF NOT EXISTS ak TEXT
    CHECK (ak IN ('ak', 'mitarbeiter'));
COMMIT;
