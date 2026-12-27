-- Punkte-Saison: hoechstens X Ergebnisse (Abende) je Teilnehmer werten, die
-- uebrigen sind Streichergebnisse (NULL = alle). Ersetzt fachlich
-- preisschiessen.beste_x_abende (bleibt als Rueckfall, wenn hier NULL).
ALTER TABLE ps_wertungen ADD COLUMN IF NOT EXISTS max_ergebnisse SMALLINT
    CHECK (max_ergebnisse IS NULL OR max_ergebnisse >= 1);
