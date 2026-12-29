-- 124_grunddaten_sportklassen_disziplinen.sql – Grunddaten einer neuen
-- Anlage: die Sportklassen und die Disziplinen nach DSB 1.10/1.11/2.10/2.11
-- (Stand der Vereinsanlage vom 29.12.2026), jeweils mit FESTER ID.
--
-- Feste IDs: Starts, Mannschaften, Preisschiessen-Teilnehmer und Scheiben
-- verweisen per ID auf Sportklassen bzw. Disziplinen. Haben alle Anlagen
-- dieselben IDs, lassen sich Ergebnisse, Wettkaempfe und Preisschiessen per
-- Import/Export zwischen ihnen uebertragen, ohne dass Verweise ins Leere
-- gehen oder doppelte Eintraege entstehen.
--
-- Nur auf einer neuen Datenbank (noch kein Durchgang): bestehende Anlagen
-- bleiben unveraendert. Eingefuegt wird nur, was fehlt (gleiche ID, bei
-- Sportklassen gleiche Nummer+Schiessart, bei Disziplinen gleicher Name).
-- Die beiden Vorgabe-Disziplinen aus 001_schema.sql ("Luftgewehr/Luftpistole
-- 40 Schuss", zufaellige IDs) werden dabei entfernt, solange nichts auf sie
-- verweist - sie wuerden 1.10/2.10 doppeln.
--
-- Dieselbe Datei fuehrt das Zuruecksetzen auf den Werkszustand aus
-- (factory-reset.go): fehlende Sportklassen/Disziplinen kommen dort wieder
-- dazu. Deshalb EIN Statement ohne BEGIN/COMMIT.
DO $$
BEGIN
  IF EXISTS (SELECT 1 FROM sessions) THEN
    RETURN;
  END IF;

  INSERT INTO shooter_classes (id, code, name, min_age, max_age, valid_from, valid_to, short_name, type, sex)
  SELECT v.* FROM (VALUES
      ('022520fe-4540-4857-a5fa-4cf87173e21b'::uuid, '10'::text, 'Herren I'::text, '21'::int2, '40'::int2, NULL::date, NULL::date, 'Herren I'::text, '0'::int2, '1'::int2),
      ('aff98d38-8ec9-4daf-a767-7fb405e18f19'::uuid, '11'::text, 'Damen I'::text, '21'::int2, '40'::int2, NULL::date, NULL::date, 'Damen I'::text, '0'::int2, '0'::int2),
      ('8656da0a-cf55-4c29-b157-b54209305b85'::uuid, '12'::text, 'Herren II'::text, '41'::int2, '50'::int2, NULL::date, NULL::date, 'Herren II'::text, '0'::int2, '1'::int2),
      ('6a8f46df-1c00-40a8-a369-cea9b5e49aab'::uuid, '13'::text, 'Damen II'::text, '41'::int2, '50'::int2, NULL::date, NULL::date, 'Damen II'::text, '0'::int2, '0'::int2),
      ('0b31057c-3c7c-4cac-a5ff-cf242856d649'::uuid, '14'::text, 'Herren III'::text, '51'::int2, '60'::int2, NULL::date, NULL::date, 'Herren III'::text, '0'::int2, '1'::int2),
      ('f9791e1a-0a34-4768-9983-05ee3645f839'::uuid, '15'::text, 'Damen III'::text, '51'::int2, '60'::int2, NULL::date, NULL::date, 'Damen III'::text, '0'::int2, '0'::int2),
      ('7adda1d4-96ad-4d91-9188-1e7e19a10b11'::uuid, '16'::text, 'Herren IV'::text, '61'::int2, '70'::int2, NULL::date, NULL::date, 'Herren IV'::text, '0'::int2, '1'::int2),
      ('759bf4bd-ab1b-43f2-8bd2-0568837abb47'::uuid, '17'::text, 'Damen IV'::text, '61'::int2, '70'::int2, NULL::date, NULL::date, 'Damen IV'::text, '0'::int2, '0'::int2),
      ('6e2379e9-5f0a-49e5-87b0-509859187bf7'::uuid, '18'::text, 'Herren V'::text, '71'::int2, '99'::int2, NULL::date, NULL::date, 'Herren V'::text, '0'::int2, '1'::int2),
      ('f95729f4-10ff-4fd1-a6a7-605ba24224d8'::uuid, '19'::text, 'Damen V'::text, '71'::int2, '99'::int2, NULL::date, NULL::date, 'Damen V'::text, '0'::int2, '0'::int2),
      ('ac133938-eddb-4710-bc2a-a203785f38cd'::uuid, '20'::text, 'Schüler männlich'::text, '12'::int2, '14'::int2, NULL::date, NULL::date, 'Schüler M'::text, '0'::int2, '1'::int2),
      ('7e92bf8a-cb0a-435f-a2ff-1e7232f173f9'::uuid, '21'::text, 'Schüler weiblich'::text, '12'::int2, '14'::int2, NULL::date, NULL::date, 'Schüler W'::text, '0'::int2, '0'::int2),
      ('7e549fe2-757f-4766-bec4-afaf733f63da'::uuid, '22'::text, 'Schüler II männlich'::text, '0'::int2, '11'::int2, NULL::date, NULL::date, 'Schüler II M'::text, '0'::int2, '1'::int2),
      ('31863dd3-853d-475c-bdd4-8e36d7d02358'::uuid, '23'::text, 'Schüler II weiblich'::text, '0'::int2, '11'::int2, NULL::date, NULL::date, 'Schüler II W'::text, '0'::int2, '0'::int2),
      ('9a4a826d-4e92-430f-9673-f5e5142a6764'::uuid, '30'::text, 'Jugend männlich'::text, '15'::int2, '16'::int2, NULL::date, NULL::date, 'Jugend M'::text, '0'::int2, '1'::int2),
      ('276edcea-a80f-4dc3-8e12-25b901303d4f'::uuid, '31'::text, 'Jugend weiblich'::text, '15'::int2, '16'::int2, NULL::date, NULL::date, 'Jugend W'::text, '0'::int2, '0'::int2),
      ('83444fb3-cf77-4f82-8bb4-51fd21d780c2'::uuid, '40'::text, 'Junioren I'::text, '19'::int2, '20'::int2, NULL::date, NULL::date, 'Junioren I'::text, '0'::int2, '1'::int2),
      ('1fb35c39-e759-46c3-bf2f-c92ac6c80078'::uuid, '41'::text, 'Juniorinnen I'::text, '19'::int2, '20'::int2, NULL::date, NULL::date, 'Juniorinnen I'::text, '0'::int2, '0'::int2),
      ('2ce66bd0-888d-42e6-90ae-89ad7c07cefa'::uuid, '42'::text, 'Junioren II'::text, '17'::int2, '18'::int2, NULL::date, NULL::date, 'Junioren II'::text, '0'::int2, '1'::int2),
      ('582a93e2-20c3-4fcd-84c3-af79963e2124'::uuid, '43'::text, 'Juniorinnen II'::text, '17'::int2, '18'::int2, NULL::date, NULL::date, 'Juniorinnen II'::text, '0'::int2, '0'::int2),
      ('1e5a8847-8d6b-41d6-87b2-70ba608893e9'::uuid, '70'::text, 'Senioren I männlich'::text, '51'::int2, '60'::int2, NULL::date, NULL::date, 'Senioren I M'::text, '2'::int2, '1'::int2),
      ('4347be34-9bff-401e-a7ae-1d77306e4e18'::uuid, '71'::text, 'Senioren I weiblich'::text, '51'::int2, '60'::int2, NULL::date, NULL::date, 'Senioren I W'::text, '2'::int2, '0'::int2),
      ('9780083e-b710-4d46-b252-33b8751365bc'::uuid, '72'::text, 'Senioren II männlich'::text, '61'::int2, '65'::int2, NULL::date, NULL::date, 'Senioren II M'::text, '2'::int2, '1'::int2),
      ('4cf1c477-6081-4f87-996a-d247504b71e5'::uuid, '73'::text, 'Senioren II weiblich'::text, '61'::int2, '65'::int2, NULL::date, NULL::date, 'Senioren II W'::text, '2'::int2, '0'::int2),
      ('a79dfa21-6cd1-4859-a20c-bcb0f2ba2840'::uuid, '74'::text, 'Senioren III männlich'::text, '66'::int2, '70'::int2, NULL::date, NULL::date, 'Senioren III M'::text, '2'::int2, '1'::int2),
      ('3447705d-8966-4cf1-b20b-fced36715d38'::uuid, '75'::text, 'Senioren III weiblich'::text, '66'::int2, '70'::int2, NULL::date, NULL::date, 'Senioren III W'::text, '2'::int2, '0'::int2),
      ('44a8996f-5017-4dae-9d12-ccfbeea4305c'::uuid, '76'::text, 'Senioren IV männlich'::text, '71'::int2, '75'::int2, NULL::date, NULL::date, 'Senioren IV M'::text, '2'::int2, '1'::int2),
      ('e696f11f-e352-44b7-9273-dd78e6eac8dc'::uuid, '77'::text, 'Senioren IV weiblich'::text, '71'::int2, '75'::int2, NULL::date, NULL::date, 'Senioren IV W'::text, '2'::int2, '0'::int2),
      ('275bbba9-83d1-4505-89d2-e4bee4415d6e'::uuid, '78'::text, 'Senioren V männlich'::text, '76'::int2, '80'::int2, NULL::date, NULL::date, 'Senioren V M'::text, '2'::int2, '1'::int2),
      ('178d8272-700d-48c3-a285-5308cbe470db'::uuid, '79'::text, 'Senioren V weiblich'::text, '76'::int2, '80'::int2, NULL::date, NULL::date, 'Senioren V W'::text, '2'::int2, '0'::int2),
      ('7aa42d8f-1b9e-4b65-a1d6-9345d2e3b9f1'::uuid, '80'::text, 'Senioren VI männlich'::text, '81'::int2, '99'::int2, NULL::date, NULL::date, 'Senioren VI M'::text, '2'::int2, '1'::int2),
      ('b83fc6d7-17fa-4e9f-a37e-27ee63479261'::uuid, '81'::text, 'Senioren VI weiblich'::text, '81'::int2, '99'::int2, NULL::date, NULL::date, 'Senioren VI W'::text, '2'::int2, '0'::int2)
  ) AS v(id, code, name, min_age, max_age, valid_from, valid_to, short_name, type, sex)
  WHERE NOT EXISTS (SELECT 1 FROM shooter_classes c
                    WHERE c.id = v.id OR (c.code = v.code AND c.type IS NOT DISTINCT FROM v.type));

  INSERT INTO disciplines (id, name, rule_no, distance_m, target_id, sighting_target_id, match_shot_count, max_sighting_shots, shots_per_series, decimal_scoring, sighting_time_s, match_time_s, combined_time, active, notes, standpc_target_no, anzeige, scoring_mode, wertmaschine_caliber_mm, rmiii_config_override, rmiv_config_override, glueck_wertung, parts)
  SELECT v.* FROM (VALUES
      ('42b01770-9ad2-4485-98ef-95ea6b7719d6'::uuid, 'LG-20'::text, '1.10'::text, '10.0'::numeric, '00000000-0000-0000-0000-00000000a010'::uuid, NULL::uuid, '20'::int2, NULL::int2, '10'::int2, 'false'::bool, NULL::int4, NULL::int4, 'true'::bool, 'true'::bool, NULL::text, '0'::int2, 'voll'::text, 'elektronisch'::text, NULL::numeric, NULL::text, NULL::text, NULL::text, NULL::jsonb),
      ('1971853f-61d5-4b15-b40e-530915efe348'::uuid, 'LG-40'::text, '1.10'::text, '10.0'::numeric, '00000000-0000-0000-0000-00000000a010'::uuid, NULL::uuid, '40'::int2, '99'::int2, '10'::int2, 'false'::bool, '900'::int4, '3000'::int4, 'false'::bool, 'true'::bool, NULL::text, '0'::int2, 'voll'::text, 'elektronisch'::text, NULL::numeric, NULL::text, NULL::text, NULL::text, NULL::jsonb),
      ('30fd5686-0454-4bed-92e1-2cf128a6fb2f'::uuid, 'LGA-30'::text, '1.11'::text, '10.0'::numeric, '00000000-0000-0000-0000-00000000a010'::uuid, NULL::uuid, '30'::int2, NULL::int2, '10'::int2, 'true'::bool, NULL::int4, NULL::int4, 'true'::bool, 'true'::bool, NULL::text, '0'::int2, 'voll'::text, 'elektronisch'::text, NULL::numeric, NULL::text, NULL::text, NULL::text, NULL::jsonb),
      ('77cbd67a-84a6-4c46-b695-696cb8f395f7'::uuid, 'LP-20'::text, '2.10'::text, '10.0'::numeric, '00000000-0000-0000-0000-00000000b010'::uuid, NULL::uuid, '20'::int2, NULL::int2, '10'::int2, 'false'::bool, NULL::int4, NULL::int4, 'true'::bool, 'true'::bool, NULL::text, '0'::int2, 'voll'::text, 'elektronisch'::text, NULL::numeric, NULL::text, NULL::text, NULL::text, NULL::jsonb),
      ('c52fd5f3-c9e0-4729-b815-d5dc288a9564'::uuid, 'LP-40'::text, '2.10'::text, '10.0'::numeric, '00000000-0000-0000-0000-00000000b010'::uuid, NULL::uuid, '40'::int2, '99'::int2, '10'::int2, 'false'::bool, NULL::int4, NULL::int4, 'true'::bool, 'true'::bool, NULL::text, '0'::int2, 'voll'::text, 'elektronisch'::text, NULL::numeric, NULL::text, NULL::text, NULL::text, NULL::jsonb),
      ('6f261304-63c8-48c8-8330-a61815225dfe'::uuid, 'LPA-30'::text, '2.11'::text, '10.0'::numeric, '00000000-0000-0000-0000-00000000b010'::uuid, NULL::uuid, '30'::int2, NULL::int2, '10'::int2, 'true'::bool, NULL::int4, NULL::int4, 'true'::bool, 'true'::bool, NULL::text, '0'::int2, 'voll'::text, 'elektronisch'::text, NULL::numeric, NULL::text, NULL::text, NULL::text, NULL::jsonb)
  ) AS v(id, name, rule_no, distance_m, target_id, sighting_target_id, match_shot_count, max_sighting_shots, shots_per_series, decimal_scoring, sighting_time_s, match_time_s, combined_time, active, notes, standpc_target_no, anzeige, scoring_mode, wertmaschine_caliber_mm, rmiii_config_override, rmiv_config_override, glueck_wertung, parts)
  WHERE NOT EXISTS (SELECT 1 FROM disciplines d WHERE d.id = v.id OR d.name = v.name);

  DELETE FROM disciplines d
  WHERE d.name IN ('Luftgewehr 40 Schuss', 'Luftpistole 40 Schuss')
    AND d.rule_no IN ('1.10', '2.10')
    AND NOT EXISTS (SELECT 1 FROM events e WHERE e.discipline_id = d.id)
    AND NOT EXISTS (SELECT 1 FROM starters s WHERE s.discipline_id = d.id)
    AND NOT EXISTS (SELECT 1 FROM ps_scheiben p WHERE p.discipline_id = d.id)
    AND NOT EXISTS (SELECT 1 FROM ms_disziplinen m WHERE m.discipline_id = d.id)
    AND NOT EXISTS (SELECT 1 FROM discipline_positions x WHERE x.discipline_id = d.id);
END
$$;
