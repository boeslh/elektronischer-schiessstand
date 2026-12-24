-- ============================================================================
-- 116_ms_team_size.sql – Mannschaftsgroesse je Disziplin der Ausschreibung
-- (z. B. Mix und LP-Mehrkampf: 2 Schuetzen). NULL = Groesse der
-- Meisterschaft (ms_settings.team_size).
-- ============================================================================
BEGIN;
ALTER TABLE ms_disziplinen ADD COLUMN IF NOT EXISTS team_size SMALLINT
    CHECK (team_size BETWEEN 1 AND 10);
-- vorhandene Mix-Disziplinen und mehrteilige (Mehrkampf): 2
UPDATE ms_disziplinen md SET team_size = 2
FROM disciplines d
WHERE d.id = md.discipline_id AND md.team_size IS NULL
  AND (md.name ILIKE '%mix%' OR d.name ILIKE '%mix%' OR d.parts IS NOT NULL);
COMMIT;
