-- 106_audit_protokoll.sql: Protokoll (audit_log) revisionssicher machen.
--
--  * Neue Aktionen: Kassenbuchungen und Loeschaktionen.
--  * Spalte ip: IP-Adresse des Geraets, von dem die Aktion kam.
--  * Fremdschluessel auf sessions/shots/lanes entfallen: Protokolleintraege
--    muessen das Loeschen von Ergebnissen ueberdauern (vorher mussten sie
--    beim Loeschen mit entfernt werden). Bezug bleibt als ID + Klartext in
--    details erhalten.
--  * Trigger: Eintraege lassen sich nie aendern und erst loeschen, wenn sie
--    aelter als 365 Tage sind (Bereinigung im Protokoll, nur Admin).
--    TRUNCATE ist gesperrt.
--  * Kachel "protokoll" (Startseite), standardmaessig nur fuer Admin.

ALTER TYPE action_type ADD VALUE IF NOT EXISTS 'kasse_aufladung';
ALTER TYPE action_type ADD VALUE IF NOT EXISTS 'kasse_auszahlung';
ALTER TYPE action_type ADD VALUE IF NOT EXISTS 'kasse_kauf';
ALTER TYPE action_type ADD VALUE IF NOT EXISTS 'kasse_rueckgabe';
ALTER TYPE action_type ADD VALUE IF NOT EXISTS 'competition_deleted';
ALTER TYPE action_type ADD VALUE IF NOT EXISTS 'starter_removed';
ALTER TYPE action_type ADD VALUE IF NOT EXISTS 'shooter_deleted';
ALTER TYPE action_type ADD VALUE IF NOT EXISTS 'preisschiessen_deleted';
ALTER TYPE action_type ADD VALUE IF NOT EXISTS 'archive_deleted';
ALTER TYPE action_type ADD VALUE IF NOT EXISTS 'selection_deleted';
ALTER TYPE action_type ADD VALUE IF NOT EXISTS 'factory_reset';
ALTER TYPE action_type ADD VALUE IF NOT EXISTS 'backup_restored';
ALTER TYPE action_type ADD VALUE IF NOT EXISTS 'audit_purged';

ALTER TABLE audit_log ADD COLUMN IF NOT EXISTS ip TEXT;

ALTER TABLE audit_log DROP CONSTRAINT IF EXISTS audit_log_session_id_fkey;
ALTER TABLE audit_log DROP CONSTRAINT IF EXISTS audit_log_shot_id_fkey;
ALTER TABLE audit_log DROP CONSTRAINT IF EXISTS audit_log_lane_id_fkey;

CREATE INDEX IF NOT EXISTS idx_audit_occurred ON audit_log (occurred_at);

CREATE OR REPLACE FUNCTION audit_log_protect() RETURNS trigger AS $$
BEGIN
    IF TG_OP = 'UPDATE' THEN
        RAISE EXCEPTION 'Protokolleintraege duerfen nicht geaendert werden (id=%)', OLD.id;
    ELSIF TG_OP = 'DELETE' THEN
        IF OLD.occurred_at > now() - interval '365 days' THEN
            RAISE EXCEPTION 'Protokolleintraege juenger als 365 Tage duerfen nicht geloescht werden (id=%, %)',
                OLD.id, OLD.occurred_at;
        END IF;
        RETURN OLD;
    ELSE -- TRUNCATE
        RAISE EXCEPTION 'Das Protokoll darf nicht geleert werden';
    END IF;
END;
$$ LANGUAGE plpgsql;

DROP TRIGGER IF EXISTS trg_audit_log_protect ON audit_log;
CREATE TRIGGER trg_audit_log_protect
    BEFORE UPDATE OR DELETE ON audit_log
    FOR EACH ROW EXECUTE FUNCTION audit_log_protect();

DROP TRIGGER IF EXISTS trg_audit_log_no_truncate ON audit_log;
CREATE TRIGGER trg_audit_log_no_truncate
    BEFORE TRUNCATE ON audit_log
    FOR EACH STATEMENT EXECUTE FUNCTION audit_log_protect();

INSERT INTO ui_role_tiles (role_key, tile_key)
SELECT 'admin', 'protokoll'
WHERE EXISTS (SELECT 1 FROM ui_roles WHERE role_key = 'admin')
ON CONFLICT DO NOTHING;
