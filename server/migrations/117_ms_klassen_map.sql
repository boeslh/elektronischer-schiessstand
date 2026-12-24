-- ============================================================================
-- 117_ms_klassen_map.sql – Mannschaftsklasse zur Einzelklasse je Disziplin
-- der Ausschreibung (gilt fuer alle Meisterschaften).
--
-- Die Meyton-Starterliste nennt je Schuetze nur die Einzelklasse und "Verein
-- 1"; stellt ein Verein in einer Disziplin Mannschaften verschiedener
-- Klassen (z. B. Damen und Damen III), trennt erst diese Zuordnung sie. Sie
-- haengt von der Disziplin ab (Herren V: LG -> Herren IV, LP -> Herren III).
-- Vorbelegt aus der Gaumeisterschaft 2023 (Klassennummer -> Nummer Klasse M),
-- ergaenzt um Senioren IV/w, V/w und VI (-> Senioren III) sowie LP-Auflage
-- und Mix analog; jeder CSV-Import des Planungsprogramms lernt dazu
-- (ms_import.go).
-- ============================================================================
BEGIN;
CREATE TABLE IF NOT EXISTS ms_klassen_map (
    ext_no          TEXT NOT NULL,   -- Disziplin der Ausschreibung, z. B. 1.10
    class_code      TEXT NOT NULL,   -- Einzelklasse (shooter_classes.code)
    team_class_code TEXT NOT NULL,   -- Mannschaftsklasse (shooter_classes.code)
    updated_at      TIMESTAMPTZ NOT NULL DEFAULT now(),
    PRIMARY KEY (ext_no, class_code)
);
INSERT INTO ms_klassen_map (ext_no, class_code, team_class_code) VALUES
  ('1.10', '10', '10'),
  ('1.10', '11', '11'),
  ('1.10', '12', '10'),
  ('1.10', '13', '11'),
  ('1.10', '14', '14'),
  ('1.10', '15', '15'),
  ('1.10', '16', '16'),
  ('1.10', '18', '16'),
  ('1.10', '20', '20'),
  ('1.10', '21', '20'),
  ('1.10', '30', '30'),
  ('1.10', '31', '30'),
  ('1.10', '40', '40'),
  ('1.10', '41', '41'),
  ('1.10', '42', '40'),
  ('1.10', '43', '41'),
  ('1.11', '70', '70'),
  ('1.11', '71', '70'),
  ('1.11', '72', '70'),
  ('1.11', '73', '70'),
  ('1.11', '74', '74'),
  ('1.11', '75', '74'),
  ('1.11', '76', '74'),
  ('1.11', '77', '74'),
  ('1.11', '78', '74'),
  ('1.11', '79', '74'),
  ('1.11', '80', '74'),
  ('2.10', '10', '10'),
  ('2.10', '11', '11'),
  ('2.10', '12', '10'),
  ('2.10', '13', '11'),
  ('2.10', '14', '14'),
  ('2.10', '15', '15'),
  ('2.10', '16', '14'),
  ('2.10', '17', '15'),
  ('2.10', '18', '14'),
  ('2.10', '30', '30'),
  ('2.10', '40', '40'),
  ('2.10', '42', '40'),
  ('2.11', '70', '70'),
  ('2.11', '71', '70'),
  ('2.11', '72', '70'),
  ('2.11', '73', '70'),
  ('2.11', '74', '74'),
  ('2.11', '75', '74'),
  ('2.11', '76', '74'),
  ('2.11', '77', '74'),
  ('2.11', '78', '74'),
  ('2.11', '79', '74'),
  ('2.11', '80', '74'),
  ('1.12', '10', '10'),
  ('2.12', '10', '10')
ON CONFLICT DO NOTHING;
COMMIT;
