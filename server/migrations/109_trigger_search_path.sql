-- 109: Trigger-Funktionen unabhängig vom search_path der aufrufenden
-- Verbindung. pg_restore (selektiver Import, staged-transfer.go) arbeitet mit
-- leerem search_path - die Trigger auf shots fanden "sessions" dann nicht und
-- der Import brach ab. Bisher wurde dafür ein Trigger in der Live-DB kurz
-- abgeschaltet (wirkte auch auf gleichzeitig geschossene Schüsse).
ALTER FUNCTION set_session_started_at() SET search_path = public;
ALTER FUNCTION set_session_match_started_at() SET search_path = public;
ALTER FUNCTION prevent_shot_delete() SET search_path = public;
ALTER FUNCTION audit_log_protect() SET search_path = public;

-- Importierte Schüsse sind keine live geschossenen: keine Meldung an
-- Anzeigen/Spiele. Der Import setzt dafür in SEINER Verbindung
-- schiessstand.import = 1 (PGOPTIONS), alle anderen Verbindungen sind
-- nicht betroffen.
CREATE OR REPLACE FUNCTION notify_shot() RETURNS trigger
LANGUAGE plpgsql
SET search_path = public
AS $$
BEGIN
    IF current_setting('schiessstand.import', true) = '1' THEN
        RETURN NEW;
    END IF;
    PERFORM pg_notify('shot_fired', json_build_object(
        'shot_id',    NEW.id,
        'session_id', NEW.session_id,
        'shot_no',    NEW.shot_no,
        'x_mm',       NEW.x_mm,
        'y_mm',       NEW.y_mm,
        'ring',       NEW.ring,
        'decimal',    NEW.decimal_value,
        'inner_ten',  NEW.is_inner_ten
    )::text);
    RETURN NEW;
END;
$$;
