-- 102_spiele_rueckwaerts.sql – Spiele: Rückwärtszug aus demselben Schuss
-- (Option "rueck"); die Zugweite zurück wird je Zug gespeichert.
ALTER TABLE spiel_zuege ADD COLUMN IF NOT EXISTS wert_rueck SMALLINT NOT NULL DEFAULT 0;
