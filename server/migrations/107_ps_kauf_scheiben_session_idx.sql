-- 107: Index fuer die Zuordnung Session -> Preisschiessen (Protokoll-Seite,
-- siehe protokoll.go queryProtokoll).
CREATE INDEX IF NOT EXISTS idx_ps_kauf_scheiben_session ON ps_kauf_scheiben (session_id);
