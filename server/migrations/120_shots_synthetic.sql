-- Testschuesse markieren: TESTSHOOT der Firmware (shot-Telegramm mit
-- "synthetic":1) und Klick-Schuesse im Entwicklermodus (POST /dev/shot).
-- Sie zaehlen nur bei aktivem Entwicklermodus, sonst status 'rejected'.
ALTER TABLE shots ADD COLUMN IF NOT EXISTS synthetic boolean NOT NULL DEFAULT false;
