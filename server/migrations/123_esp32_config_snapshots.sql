-- Manuelle Sicherungen der kompletten Messrahmen-Konfiguration
-- (Einstellungen → Schießstände → "Konfig sichern"). Ergänzt den
-- automatischen Änderungsverlauf esp32_config_history.
CREATE TABLE IF NOT EXISTS esp32_config_snapshots (
    id         BIGSERIAL PRIMARY KEY,
    lane_no    INT NOT NULL,
    mac        TEXT NOT NULL DEFAULT '',
    firmware   TEXT NOT NULL DEFAULT '',
    board      TEXT NOT NULL DEFAULT '',
    note       TEXT NOT NULL DEFAULT '',
    settings   JSONB NOT NULL,          -- SET-Schlüssel -> Wert
    raw        JSONB NOT NULL,          -- komplettes config-Telegramm (+ zones, confignet ohne Passwort)
    created_at TIMESTAMPTZ NOT NULL DEFAULT now()
);
CREATE INDEX IF NOT EXISTS esp32_config_snapshots_lane ON esp32_config_snapshots (lane_no, id DESC);
