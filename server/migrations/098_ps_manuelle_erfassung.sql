-- ============================================================================
-- 098_ps_manuelle_erfassung.sql – manuelle Ergebniserfassung im Preisschießen.
--
-- Je Preisschießen (Verwaltung -> Grunddaten) einstellbar:
--   manual_papier / manual_elektronik  - fuer welche Scheiben (Disziplin-
--       scoring_mode 'papier' bzw. 'elektronisch') Ergebnisse von Hand
--       erfasst werden duerfen (beide aus = keine manuelle Erfassung)
--   manual_granularity  - vorgeschlagene Erfassungsart: Schüsse / Serien /
--       Gesamtergebnis ('shot' | 'series' | 'total')
--   manual_neue_scheibe - true: bei der Erfassung darf auch eine neue Scheibe
--       angelegt (zum normalen Preis gekauft) werden; false: nur bereits
--       gekaufte, noch nicht beschossene Scheiben
-- ============================================================================
BEGIN;

ALTER TABLE preisschiessen
    ADD COLUMN IF NOT EXISTS manual_papier       BOOLEAN NOT NULL DEFAULT false,
    ADD COLUMN IF NOT EXISTS manual_elektronik   BOOLEAN NOT NULL DEFAULT false,
    ADD COLUMN IF NOT EXISTS manual_granularity  TEXT    NOT NULL DEFAULT 'total'
        CHECK (manual_granularity IN ('shot','series','total')),
    ADD COLUMN IF NOT EXISTS manual_neue_scheibe BOOLEAN NOT NULL DEFAULT false;

COMMIT;
