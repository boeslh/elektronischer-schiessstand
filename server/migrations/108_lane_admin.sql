-- 108: Stände hinzufügen/löschen (Einstellungen, lanes_admin.go) im Protokoll.
-- Gelöschte Stände bleiben als lanes.active = false erhalten (Ergebnisse
-- verweisen weiter auf sie).
ALTER TYPE action_type ADD VALUE IF NOT EXISTS 'lane_added';
ALTER TYPE action_type ADD VALUE IF NOT EXISTS 'lane_removed';
