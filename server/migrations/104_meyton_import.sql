-- ============================================================================
-- 104_meyton_import.sql – Import von Meyton-Ergebnissen (SSMDB2) in eine
-- Vereinsabend-Saison (server/meyton_import.go, web/vereinsabende.html).
--
--   ps_scheiben.meyton_muster      - Meyton-Scheibenname(n) dieser Scheibe als
--       regulaerer Ausdruck (z.B. "LG40 Jahreswertung" oder "LG40.*|LG 40");
--       Gross-/Kleinschreibung egal, muss den ganzen Namen treffen. Leer =
--       keine Zuordnung. Ergibt zugleich den Standardfilter des Imports.
--   preisschiessen.meyton_starterliste - vorgeschlagene Starterliste im
--       Import-Dialog (leer = alle)
--   ps_kauf_scheiben.meyton_scheiben_id - Herkunft (Scheiben.ScheibenID);
--       verhindert doppelten Import derselben Meyton-Scheibe
--   app_settings.meyton_*          - Zugang zur SSMDB2 (MariaDB/MySQL)
--   shots.entry_source 'meyton'    - Schuss aus dem Meyton-Import
-- ============================================================================
BEGIN;

ALTER TABLE ps_scheiben
    ADD COLUMN IF NOT EXISTS meyton_muster TEXT NOT NULL DEFAULT '';

ALTER TABLE preisschiessen
    ADD COLUMN IF NOT EXISTS meyton_starterliste TEXT NOT NULL DEFAULT '';

ALTER TABLE ps_kauf_scheiben
    ADD COLUMN IF NOT EXISTS meyton_scheiben_id BIGINT;

CREATE UNIQUE INDEX IF NOT EXISTS idx_ps_kauf_scheiben_meyton
    ON ps_kauf_scheiben (preisschiessen_id, meyton_scheiben_id)
    WHERE meyton_scheiben_id IS NOT NULL;

ALTER TABLE app_settings
    ADD COLUMN IF NOT EXISTS meyton_host     TEXT NOT NULL DEFAULT '',
    ADD COLUMN IF NOT EXISTS meyton_port     INTEGER NOT NULL DEFAULT 3306,
    ADD COLUMN IF NOT EXISTS meyton_user     TEXT NOT NULL DEFAULT '',
    ADD COLUMN IF NOT EXISTS meyton_password TEXT NOT NULL DEFAULT '',
    ADD COLUMN IF NOT EXISTS meyton_db       TEXT NOT NULL DEFAULT 'SSMDB2';

ALTER TABLE shots DROP CONSTRAINT IF EXISTS shots_entry_source_check;
ALTER TABLE shots ADD CONSTRAINT shots_entry_source_check
    CHECK (entry_source IN ('sensor', 'manual', 'wertmaschine', 'meyton'));

COMMIT;
