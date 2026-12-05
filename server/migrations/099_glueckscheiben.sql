-- ============================================================================
-- 099_glueckscheiben.sql – Glücksscheiben (siehe glueck.go, glueck_vordruck.go).
--
--   targets.glueck_no       - Nummer im Glücksscheiben-Katalog (101..109 eigene
--       Scheiben voll, 201..209 halb, 301.. Vordrucke). NULL = Ringscheibe.
--       Die Zeilen legt der Server beim Start an bzw. aktualisiert sie
--       (syncGlueckTargets) – der Katalog im Code ist die einzige Quelle für
--       Form und Werte, target_rings bleibt für Glücksscheiben leer.
--   disciplines.glueck_wertung - Wertungsmethode bei Glücksscheiben:
--       'zentrum' | 'lochrand-best' | 'lochrand-summe'; NULL = Vorschlag der
--       Scheibe. Bei Ringscheiben ohne Bedeutung.
-- ============================================================================
BEGIN;

ALTER TABLE targets
    ADD COLUMN IF NOT EXISTS glueck_no INTEGER UNIQUE;

ALTER TABLE disciplines
    ADD COLUMN IF NOT EXISTS glueck_wertung TEXT
        CHECK (glueck_wertung IN ('zentrum','lochrand-best','lochrand-summe'));

COMMIT;
