-- ============================================================================
-- 115_discipline_parts.sql – Disziplinen aus mehreren Teilen (z. B. 2.17
-- LP-Mehrkampf: Praezision auf der LP-Scheibe, Schnellfeuer auf Scheibe 8).
--
-- disciplines.parts: NULL = einteilige Disziplin, sonst JSON-Liste der Teile
--   [{name, target_id, trial_shots, scoring_shots, shots_per_series,
--     series_mode ('' | 'praezision' | 'schnellfeuer'), series_time_s,
--     sf_pause_s, sf_window_s}]
--   match_shot_count = Summe der Wertungsschuesse, target_id = Scheibe des
--   ersten Teils (discipline_parts.go normalizeParts).
-- shots.part_no: Teil des Schusses (1, 2 ...; NULL = einteilig) - danach
--   richten sich Scheibe und Darstellung.
-- sessions.series_start_at / series_seq: "Serie starten" aus der
--   Standsteuerung (Serienzeit bzw. Schnellfeuer-Takt am Stand-PC).
-- sessions.match_part: Wertungsfreigabe der Standsteuerung gilt fuer diesen
--   Teil (zentrales Umschalten bei mehrteiligen Disziplinen).
-- ============================================================================
BEGIN;
ALTER TABLE disciplines ADD COLUMN IF NOT EXISTS parts JSONB;
ALTER TABLE shots ADD COLUMN IF NOT EXISTS part_no SMALLINT;
ALTER TABLE sessions
    ADD COLUMN IF NOT EXISTS series_start_at TIMESTAMPTZ,
    ADD COLUMN IF NOT EXISTS series_seq INT NOT NULL DEFAULT 0,
    ADD COLUMN IF NOT EXISTS match_part SMALLINT;
COMMIT;
