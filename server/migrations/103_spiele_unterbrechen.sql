-- 103_spiele_unterbrechen.sql – Spiele unterbrechen und später (auch an
-- einem anderen Tag) fortsetzen: Status "unterbrochen" (alle Stände frei),
-- Ereignisse "unterbrechen"/"fortsetzen" in spiel_zuege.
ALTER TABLE spiele DROP CONSTRAINT IF EXISTS spiele_status_check;
ALTER TABLE spiele ADD CONSTRAINT spiele_status_check
    CHECK (status IN ('vorbereitet','laeuft','unterbrochen','beendet','abgebrochen'));
ALTER TABLE spiel_zuege DROP CONSTRAINT IF EXISTS spiel_zuege_art_check;
ALTER TABLE spiel_zuege ADD CONSTRAINT spiel_zuege_art_check
    CHECK (art IN ('schuss','pause','weiter','stand','freigabe','ende','unterbrechen','fortsetzen'));
