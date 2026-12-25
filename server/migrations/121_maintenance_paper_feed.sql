-- Wartungsbelegung: Papiervorschub am Messrahmen abschalten (Fotokalibrierung).
-- Der Stand-PC setzt dafuer SET PAPERAUTO=0 und schaltet den Vorschub nach
-- der Wartung wieder ein (standpc/maintenance_paper.go). Nur bei
-- maintenance=true wirksam.
ALTER TYPE action_type ADD VALUE IF NOT EXISTS 'maintenance_paper_feed';
ALTER TABLE sessions ADD COLUMN IF NOT EXISTS paper_feed_off boolean NOT NULL DEFAULT false;

-- Umschalten waehrend der Wartung soll den Stand-PC sofort wecken (118)
DROP TRIGGER IF EXISTS trg_sessions_lane_notify_upd ON sessions;
CREATE TRIGGER trg_sessions_lane_notify_upd
    AFTER UPDATE OF status, lane_id, discipline_id, shooter_id, starter_id, event_id, match_part,
                    series_start_at, series_seq, time_started_at, time_bonus_s, stechen_no, stechen_of,
                    maintenance, paper_feed_off, finished_at ON sessions
    FOR EACH ROW EXECUTE FUNCTION lane_notify_row();
