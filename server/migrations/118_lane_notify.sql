-- ============================================================================
-- 118_lane_notify.sql – Weckruf an die Stand-PCs (Push statt nur Abfrage)
--
-- Aendert sich etwas, das ein Stand-PC beim Abfragen holt (Sitzung, Zeit,
-- Serienstart, Stechen, Bediensperre, Preisschiessen-Zuweisung,
-- Selbstbedienung, Einstellungen), meldet ein Trigger per
--   pg_notify('lane_changed', '<Standnummer>')   ('0' = alle Staende).
-- Der Server (lane_push.go) gibt das ueber die stehende Verbindung
-- GET /api/lanes/{n}/events an den Stand-PC weiter, der sofort abfragt.
-- Die regelmaessige Abfrage bleibt als Rueckfallebene.
--
-- Sessions: nur die fuer den Stand-PC relevanten Spalten - NICHT started_at,
-- match_started_at, rings, ... (die aendern sich mit jedem Schuss).
-- Gleiche Meldungen innerhalb einer Transaktion fasst PostgreSQL zusammen.
-- ============================================================================
BEGIN;

CREATE OR REPLACE FUNCTION notify_lane_id(lid uuid) RETURNS void AS $$
DECLARE
    n int;
BEGIN
    IF lid IS NULL THEN
        RETURN;
    END IF;
    SELECT lane_no INTO n FROM lanes WHERE id = lid;
    IF n IS NOT NULL THEN
        PERFORM pg_notify('lane_changed', n::text);
    END IF;
END;
$$ LANGUAGE plpgsql;

-- Zeilen mit lane_id (sessions, ps_lane_pending, ps_lane_selfservice)
CREATE OR REPLACE FUNCTION lane_notify_row() RETURNS trigger AS $$
BEGIN
    IF TG_OP IN ('UPDATE', 'DELETE') THEN
        PERFORM notify_lane_id(OLD.lane_id);
    END IF;
    IF TG_OP = 'INSERT' OR (TG_OP = 'UPDATE' AND NEW.lane_id IS DISTINCT FROM OLD.lane_id) THEN
        PERFORM notify_lane_id(NEW.lane_id);
    END IF;
    RETURN NULL;
END;
$$ LANGUAGE plpgsql;

DROP TRIGGER IF EXISTS trg_sessions_lane_notify_id ON sessions;
CREATE TRIGGER trg_sessions_lane_notify_id
    AFTER INSERT OR DELETE ON sessions
    FOR EACH ROW EXECUTE FUNCTION lane_notify_row();

DROP TRIGGER IF EXISTS trg_sessions_lane_notify_upd ON sessions;
CREATE TRIGGER trg_sessions_lane_notify_upd
    AFTER UPDATE OF status, lane_id, discipline_id, shooter_id, starter_id, event_id, match_part,
                    series_start_at, series_seq, time_started_at, time_bonus_s, stechen_no, stechen_of,
                    maintenance, finished_at ON sessions
    FOR EACH ROW EXECUTE FUNCTION lane_notify_row();

DROP TRIGGER IF EXISTS trg_ps_lane_pending_notify ON ps_lane_pending;
CREATE TRIGGER trg_ps_lane_pending_notify
    AFTER INSERT OR UPDATE OR DELETE ON ps_lane_pending
    FOR EACH ROW EXECUTE FUNCTION lane_notify_row();

DROP TRIGGER IF EXISTS trg_ps_lane_selfservice_notify ON ps_lane_selfservice;
CREATE TRIGGER trg_ps_lane_selfservice_notify
    AFTER INSERT OR UPDATE OR DELETE ON ps_lane_selfservice
    FOR EACH ROW EXECUTE FUNCTION lane_notify_row();

-- Bediensperre / Stand aktiv
CREATE OR REPLACE FUNCTION lane_notify_lanes() RETURNS trigger AS $$
BEGIN
    PERFORM pg_notify('lane_changed', NEW.lane_no::text);
    RETURN NULL;
END;
$$ LANGUAGE plpgsql;

DROP TRIGGER IF EXISTS trg_lanes_notify ON lanes;
CREATE TRIGGER trg_lanes_notify
    AFTER UPDATE OF ui_locked, active ON lanes
    FOR EACH ROW EXECUTE FUNCTION lane_notify_lanes();

-- Wettkampf geaendert (Zeitmodus, Umschaltung, ...): Staende seiner
-- laufenden Sitzungen
CREATE OR REPLACE FUNCTION lane_notify_event() RETURNS trigger AS $$
DECLARE
    lid uuid;
BEGIN
    FOR lid IN SELECT DISTINCT lane_id FROM sessions
               WHERE event_id = NEW.id AND status IN ('assigned', 'sighting', 'match', 'paused') LOOP
        PERFORM notify_lane_id(lid);
    END LOOP;
    RETURN NULL;
END;
$$ LANGUAGE plpgsql;

DROP TRIGGER IF EXISTS trg_events_lane_notify ON events;
CREATE TRIGGER trg_events_lane_notify
    AFTER UPDATE OF time_mode, switch_mode, discipline_id, status, active ON events
    FOR EACH ROW EXECUTE FUNCTION lane_notify_event();

-- Einstellungen (z. B. Entwicklermodus) und Disziplinen (Zeiten): alle Staende
CREATE OR REPLACE FUNCTION lane_notify_all() RETURNS trigger AS $$
BEGIN
    PERFORM pg_notify('lane_changed', '0');
    RETURN NULL;
END;
$$ LANGUAGE plpgsql;

DROP TRIGGER IF EXISTS trg_app_settings_lane_notify ON app_settings;
CREATE TRIGGER trg_app_settings_lane_notify
    AFTER UPDATE ON app_settings
    FOR EACH STATEMENT EXECUTE FUNCTION lane_notify_all();

DROP TRIGGER IF EXISTS trg_disciplines_lane_notify ON disciplines;
CREATE TRIGGER trg_disciplines_lane_notify
    AFTER UPDATE ON disciplines
    FOR EACH STATEMENT EXECUTE FUNCTION lane_notify_all();

COMMIT;
