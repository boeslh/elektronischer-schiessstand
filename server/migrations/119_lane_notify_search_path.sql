-- ============================================================================
-- 119_lane_notify_search_path.sql – Weckruf-Trigger (118) mit festem
-- search_path: pg_restore (Import/Export-Kachel) arbeitet mit leerem
-- search_path, dann fanden lane_notify_row() & Co. notify_lane_id() bzw.
-- lanes/sessions nicht und der Import brach ab.
-- ============================================================================
BEGIN;
ALTER FUNCTION notify_lane_id(uuid) SET search_path = public, pg_catalog;
ALTER FUNCTION lane_notify_row() SET search_path = public, pg_catalog;
ALTER FUNCTION lane_notify_lanes() SET search_path = public, pg_catalog;
ALTER FUNCTION lane_notify_event() SET search_path = public, pg_catalog;
ALTER FUNCTION lane_notify_all() SET search_path = public, pg_catalog;
COMMIT;
