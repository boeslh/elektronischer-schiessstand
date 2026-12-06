-- ============================================================================
-- 101_spiele_pause.sql – Kachel "Spiele": Spieler pausieren/fortsetzen,
-- Stand freigeben und Spieler auf einen anderen Stand legen.
--
--   spiel_zuege.art   'schuss' (wie bisher) oder ein Ereignis der Spielleitung:
--                     'pause' | 'weiter' | 'stand' (Standwechsel) |
--                     'freigabe' (Stand eines pausierten Spielers frei) |
--                     'ende' (Spiel vorzeitig gewertet beendet)
--                     Pausen und Ende fließen ins Nachspielen des Zustands ein.
--   spiel_staende     ein Stand kann im Lauf des Spiels mehrere Sessions haben
--                     (freigegeben und wieder belegt) -> Schlüssel je Session
-- ============================================================================
BEGIN;

ALTER TABLE spiel_zuege ADD COLUMN IF NOT EXISTS art TEXT NOT NULL DEFAULT 'schuss'
    CHECK (art IN ('schuss','pause','weiter','stand','freigabe','ende'));

ALTER TABLE spiel_staende DROP CONSTRAINT IF EXISTS spiel_staende_pkey;
ALTER TABLE spiel_staende ADD PRIMARY KEY (spiel_id, session_id);
CREATE INDEX IF NOT EXISTS idx_spiel_staende_lane ON spiel_staende (spiel_id, lane_no);

COMMIT;
