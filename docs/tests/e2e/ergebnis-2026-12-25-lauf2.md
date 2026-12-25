# Ende-zu-Ende-Test 25.12.2026 09:28

> Zweiter Lauf nach den Erweiterungen (Stände 8–19, t_parallel/t_robust/t_kombi, Archiv auf DB-Kopie).
> Dabei behobene Fehler: Stand-PC ohne Server beim Start (Durchgang fortsetzen), Serienstart/-zähler nach
> Stand-PC-Neustart, Wettkampf-Status beim Anlegen + offene Stechen bei geplanten Wettkämpfen, Stand anlegen bei
> beschäftigtem Hilfsdienst, stabile Reihenfolge namensgleicher Meisterschafts-Starts. Der Fehlschlag „m2 (Ablauf)“
> lag am Testskript (wiederverwendete Meisterschaft ohne freie 2.17-Starts); M2 wurde danach mit eigener
> Meisterschaft wiederholt und ist unten angehängt (10/10).

## Wettkämpfe (W1–W4)

25/25 Prüfungen bestanden, Dauer 193 s

| Prüfung | Ergebnis | Detail |
|---|---|---|
| W1 Einzelwettkampf angelegt | ✔ | 62d08d32-0e65-4a19-a9dc-5980b751636d |
| W1 4 Starter | ✔ | 4 |
| W1 Stand 4: 40 Wertungsschüsse am Stand-PC | ✔ | 40 |
| W1 Stand 5: 40 Wertungsschüsse am Stand-PC | ✔ | 40 |
| W1 Stand 6: 40 Wertungsschüsse am Stand-PC | ✔ | 40 |
| W1 Stand 7: 40 Wertungsschüsse am Stand-PC | ✔ | 40 |
| W1 Überzahl-Schuss zählt nicht ins Ergebnis | ✔ | gezählt 40, Wertungszeilen 40 |
| W1 Ergebnisliste: 4 Ergebnisse mit 40 Schuss | ✔ | [('E2E-Dieter, Test', 40, 337), ('E2E-Bernd, Test', 40, 345), ('E2E-Anna, Test', 40, 350), ('E2E-Clara, Test', 40, 344)] |
| W1 Sessions sind den Startern zugeordnet | ✔ | 4 |
| W1 Einzelergebnis-PDF | ✔ | 23391 Bytes |
| W1 Stände freigegeben | ✔ |  |
| W2 RWK Mannschaft angelegt (2×2 Starter) | ✔ |  |
| W2 Auswertung Rundenwettkampf | ✔ | 4 Einträge |
| W2 RWK-PDF | ✔ | 2281 Bytes |
| W3 Paarungsauswertung | ✔ | {'modus': 'paarung', 'is_decimal': False, 'heim_name': 'E2E Paar-Heim 2026-12-25', 'gast_name': 'E2E Paar-Gast 2026-12-2 |
| W3 Stechen gestartet | ✔ | {'ok': True, 'stechen_no': 1} |
| W3 Stechschuss: Vorbereitung 120 s / 50 s je Schuss | ✔ | {'mode': 'soft', 'switch': 'individuell', 'separate': False, 'started': True, 'prep_deadline_ms': 1798187455893, 'deadline_ms': 1798187505893, 'total_s': 50} |
| W3 Schuss in der Vorbereitung wird nicht gewertet | ✔ |  |
| W3 Vorbereitungsschuss verworfen | ✔ | 1 |
| W3 Stechen entschieden (Paarung 2, per Stechschuss) | ✔ | {'no': 2, 'heim_val': 380, 'gast_val': 380, 'winner': 0, 'stechen': False, 'by_stechen': True, 'stechen_done': 1} |
| W3 RWK-Paarung-PDF | ✔ | 3217 Bytes |
| W4 Gruppenauswertung | ✔ | {'participants': [], 'starters': [{'starter_id': '69d5d4ab-cc46-4377-a8d3-87ec34064877', 'shooter_id': 'd1100f50-5270-41a1-bbb3-c38171609cb3', 'last_n |
| W5 Stand 7 bietet 3 Starter an | ✔ | ['E2E-Anna, Test', 'E2E-Bernd, Test', 'E2E-Clara, Test'] |
| W5 danach nur noch 2 Starter ohne Ergebnis | ✔ | ['E2E-Bernd, Test', 'E2E-Clara, Test'] |
| W5 Ergebnis in der Liste | ✔ | [('E2E-Anna, Test', 20)] |

## Schießzeit und Umschalten (Z1–Z4)

8/8 Prüfungen bestanden, Dauer 70 s

| Prüfung | Ergebnis | Detail |
|---|---|---|
| Z1 Timer hard, Gesamtzeit 30 s | ✔ | {'mode': 'hard', 'switch': 'individuell', 'separate': False, 'started': False, 'total_s': 30} |
| Z2 Timer zentral, getrennte Zeiten | ✔ | {'mode': 'hard', 'switch': 'zentral', 'separate': True, 'started': False, 'probe_s': 30, 'total_s': 30} |
| Z4 soft: auch nach Ablauf gewertet | ✔ | {'match:valid': 4} |
| Z1 in der Zeit gültig, danach verworfen | ✔ | {'sighting:valid': 2, 'match:valid': 3, 'match:rejected': 2} |
| Z3 nach Probezeit automatisch Wertung | ✔ | {'mode': 'hard', 'switch': 'automatisch', 'separate': True, 'started': True, 'probe_deadline_ms': 1798187521435, 'deadline_ms': 1798187551435, 'probe_s': 30, 'total_s': 30} |
| Z3 Probe 2 + Wertung 2 gültig | ✔ | {'sighting:valid': 2, 'match:valid': 2} |
| Z2 vor Start + nach Probezeit verworfen, Probe 2 gültig | ✔ | {'sighting:valid': 2, 'sighting:rejected': 2, 'match:valid': 3, 'match:rejected': 1} |
| Z2 Wertung nach Freigabe gültig, nach Wertungszeit verworfen | ✔ | {'sighting:valid': 2, 'sighting:rejected': 2, 'match:valid': 3, 'match:rejected': 1} |

## Preis- und Vereinsschießen (P1–P2)

29/29 Prüfungen bestanden, Dauer 71 s

| Prüfung | Ergebnis | Detail |
|---|---|---|
| P1 Preisschießen angelegt | ✔ | 5f262803-c845-4e46-84cf-913002d72287 |
| P1 3 Scheiben | ✔ |  |
| P1 Wertungen angelegt | ✔ | {'id': 'cb0025be-3f33-4116-86dc-cf34b9d5a688'} {'id': 'e213ab1c-308c-4e0c-a2cd-9173ab0ed09c'} |
| P1 Teilnehmer, Guthaben 20 €, 7 € gekauft | ✔ | [{'id': 'a39034fc-d061-4c00-99d0-302d7862f5f7', 'teilnehmer_id': '5023dfd2-982c-42fa-b817-6874c13b9947', 'typ': 'scheibe', 'scheibe_id': 'b7989246-0715-4a42-bb6 |
| P1 Stand 4: nach 20 Schuss wieder Auswahl (Scheibe fertig) | ✔ | {'pending': True, 'current_shot_count': None, 'current_required_shots': None} |
| P1 Stand 5: nach 20 Schuss wieder Auswahl (Scheibe fertig) | ✔ | {'pending': True, 'current_shot_count': None, 'current_required_shots': None} |
| P1 Stand 6: nach 20 Schuss wieder Auswahl (Scheibe fertig) | ✔ | {'pending': True, 'current_shot_count': None, 'current_required_shots': None} |
| P1 9 Scheiben beschossen (3 Teilnehmer × 3) | ✔ | 9 |
| P1 Wertungsergebnis cb0025be: 3 Teilnehmer | ✔ | [{'teilnehmer_id': 'abb995fb-23fe-4f81-a538-c676e5c5b568', 'start_nr': 3, 'nachname': 'E2E-Clara', 'vorname': 'Test', 'verein': 'E2E Testverein', 'klasse': 'Juniorinnen II', 'werte': [89, 87, 0, 0, 0, |
| P1 Wertungsergebnis e213ab1c: 3 Teilnehmer | ✔ | [{'teilnehmer_id': 'abb995fb-23fe-4f81-a538-c676e5c5b568', 'start_nr': 3, 'nachname': 'E2E-Clara', 'vorname': 'Test', 'verein': 'E2E Testverein', 'klasse': 'Juniorinnen II', 'werte': [579.7, 99999, 99 |
| P1 Listen-PDF mit den 3 Teilnehmern | ✔ | 1688 Bytes |
| P1 Kiosk-Anzeige liefert Seite | ✔ | Anzeige 18, 1764 Zeichen |
| P2 Saison geklont | ✔ | 2fcb1b4b-4d79-456e-908f-5fb2167aa0cd |
| P2 elektronische Wertungs-Scheibe vorhanden | ✔ | ['Anwesenheit', 'Josseffi', 'LGA Jahreswertung', 'LGA Training', 'LG Jahreswertung', 'LG Training', 'LPA Jahreswertung', 'LPA Training', 'LP Jahreswertung', 'LP Training', 'Zimmerstutzen-P'] |
| P2 E2E-Dieter, Test: LGA Einlage gekauft (LGA Jahreswertung, 30 Schuss) | ✔ |  |
| P2 E2E-Eva, Test: LGA Einlage gekauft (LGA Jahreswertung, 30 Schuss) | ✔ |  |
| P2 E2E-Franz, Test: LGA Einlage gekauft (LGA Jahreswertung, 30 Schuss) | ✔ |  |
| P2 Tagesergebnisse | ✔ | {'datum': '2026-12-25', 'ergebnisse': [{'kauf_scheibe_id': '11b1105b-0efc-4ded-aaf8-25d835bce7f5', 'teilnehmer_id': '815bbe68-1acb-413f-b2ca-e4c9759f75d3', 'teilnehmer_nr': 1, 'nachname': 'E2E-Dieter' |
| P2 Tageswertung | ✔ | {'datum': '2026-12-25', 'wertungen': [{'wertung_id': 'b7cc7f82-f006-45ba-b138-887d215d8145', 'short_desc': 'Punkte1', 'long_desc': '', 'wertungsfeld': 'ring', 'eintraege': [{'platz': 1, 'teilnehmer_id |
| P2 Saisonwertung | ✔ | {'bis': '2027-08-30', 'von': '2026-09-01', 'wertungen': [{'wertung_id': 'b7cc7f82-f006-45ba-b138-887d215d8145', 'short_desc': 'Punkte1', 'long_desc': '', 'wertungsfeld': 'ring', 'eintraege': [{'platz' |
| P2 Anwesenheit abrufbar | ✔ | {'datum': '2026-12-25', 'heute': '2026-12-25', 'teilnahme_scheiben': [{'id': 'adb74539-4bab-41ce-9793-71c61094e879', 'name': 'Anwesenheit', 'price': 1}], 'teiln |
| P2 Vereinsabend-PDF mit den Teilnehmern | ✔ | 1631 Bytes, ['E2E-Dieter', 'E2E-Eva', 'E2E-Franz'] |
| P3 Stand 6 in Selbstbedienung (Teilnehmer-Auswahl) | ✔ | {'needs_teilnehmer': True, 'pending': False} |
| P3 Suche am Stand findet E2E-Bernd | ✔ | [{'teilnehmer_id': '816463a6-55a9-4c58-b303-f5380231ef32', 'teilnehmer_nr': 2, 'shooter_name': 'E2E-Bernd, Test'}] |
| P3 Angebot am Stand | ✔ | ['E2E Meister LG-20', 'E2E Teiler LG', 'E2E Gestirn'] |
| P3 am Stand gekauft, Guthaben belastet | ✔ | 13 -> 9 |
| P3 Scheibe fertig, wieder Auswahl | ✔ | {'pending': True, 'teilnehmer_nr': 2} |
| P3 nach Freigeben wieder Teilnehmer-Auswahl | ✔ | {'needs_teilnehmer': True, 'teilnehmer_nr': 0} |
| P3 Selbstbedienung beendet | ✔ |  |

## Meisterschaften (M1–M2)

13/14 Prüfungen bestanden, Dauer 22 s

| Prüfung | Ergebnis | Detail |
|---|---|---|
| M1 Import: 204 Starts, 25 Durchgänge, 20 Mannschaften | ✔ | {'starter': 204, 'neue_schuetzen': 0, 'durchgaenge': 25, 'mannschaften': 20} |
| M1 Durchgang belegt: 4 Stände, Rest „kein Stand“ | ✔ | [('Bösl, Hubert', 5, ''), ('Büchl, Wolfgang', 4, ''), ('Schmid, Roland', 6, ''), ('Deischl, Reimund', 0, 'kein Stand geplant'), ('Kittler, Waldemar', 0, 'kein Stand geplant'), ('Reiss, Peter', 7, '')] |
| M1 Anzeige: halbe Ergebnisse mit Hochrechnung | ✔ | [('Schmid, Roland', 134.2, 268.4, 1), ('Büchl, Wolfgang', 133, 266, 2), ('Bösl, Hubert', 130.4, 260.8, 3), ('Reiss, Peter', 138.2, 276.4, 1)] |
| M1 4 vollständige Ergebnisse in den Listen mit Platz | ✔ | [('Bösl', 267.3, 1), ('Büchl', 267.1, 2), ('Schmid', 264.3, 3), ('Reiss', 273.4, 1)] |
| M1 AK steht am Ende ohne Platz | ✔ | [('Büchl', 2, ''), ('Schmid', 3, ''), ('E2E-Gast', 0, 'ak')] |
| M1 ergebnisse.pdf?art=einzel | ✔ | 37317 Bytes |
| M1 ergebnisse.pdf?art=mannschaft | ✔ | 10733 Bytes |
| M1 ergebnisse.xml | ✔ | 103636 Bytes |
| M1 Urkunden-PDF mit Hintergrund | ✔ | 3051932 Bytes |
| M1 Urkunden-PDF ohne Hintergrund | ✔ | 2689 Bytes |
| M1 Anzeige-Seite | ✔ | Anzeige 19 |
| M2 Meyton-Import, 2.17 → Mehrkampf-Disziplin | ✔ | {'starter': 250, '2.17': '1e155ad8-f83c-4ba6-83e6-9582e81c0cfb', 'mannschaften': 0} |
| M2 Mannschaftsgröße Mehrkampf = 2 | ✔ | 2 |
| m2 (Ablauf) | ✘ | StopIteration:  |

## Anzeigen und Oberflächen (A1–A2)

26/26 Prüfungen bestanden, Dauer 93 s

| Prüfung | Ergebnis | Detail |
|---|---|---|
| A1 Anzeige 8 (stand: E2E Stände 4–7) | ✔ | 27 Zeichen Text |
| A1 Anzeige 9 (runde: E2E RWK Liste) | ✔ | 164 Zeichen Text |
| A1 Anzeige 10 (runde: E2E RWK Scheiben) | ✔ | 653 Zeichen Text |
| A1 Anzeige 11 (rwk_dynamisch: E2E RWK-Dynamisch) | ✔ | 320 Zeichen Text |
| A1 Anzeige 12 (preisschiessen: E2E Kiosk 2) | ✔ | 41 Zeichen Text |
| A1 Anzeige 13 (meisterschaft: E2E Meisterschaft alle) | ✔ | 1049 Zeichen Text |
| A2 Seite / | ✔ |  |
| A2 Seite /lanes | ✔ |  |
| A2 Seite /auswertung | ✔ |  |
| A2 Seite /ergebnisse | ✔ |  |
| A2 Seite /ergebnis-ansicht | ✔ |  |
| A2 Seite /preisschiessen | ✔ |  |
| A2 Seite /disciplines | ✔ |  |
| A2 Seite /anzeigen | ✔ |  |
| A2 Seite /archiv | ✔ |  |
| A2 Seite /import-export | ✔ |  |
| A2 Seite /protokoll | ✔ |  |
| A2 Seite /meisterschaften | ✔ |  |
| A2 Seite /meisterschaften allgemein | ✔ |  |
| A2 Seite /meisterschaften import | ✔ |  |
| A2 Seite /meisterschaften disziplinen | ✔ |  |
| A2 Seite /meisterschaften planung | ✔ |  |
| A2 Seite /meisterschaften mannschaften | ✔ |  |
| A2 Seite /meisterschaften ergebnisse | ✔ |  |
| A2 Seite /meisterschaften urkunden | ✔ |  |
| A2 Seite /meisterschaften | ✔ |  |

## Parallelbetrieb (K1–K4)

61/61 Prüfungen bestanden, Dauer 121 s

| Prüfung | Ergebnis | Detail |
|---|---|---|
| K1 drei Veranstaltungen angelegt | ✔ |  |
| K1 parallel durchgelaufen | ✔ | 17 s |
| K1-A Stand 8: E2E-Anna – 40 Wertungsschüsse, keine Doppel | ✔ | 40 Schuss, 0 doppelt, Sessions ['E2E-Anna'] |
| K1-A Stand 9: E2E-Bernd – 40 Wertungsschüsse, keine Doppel | ✔ | 40 Schuss, 0 doppelt, Sessions ['E2E-Bernd'] |
| K1-A Stand 10: E2E-Clara – 40 Wertungsschüsse, keine Doppel | ✔ | 40 Schuss, 0 doppelt, Sessions ['E2E-Clara'] |
| K1-A Stand 11: E2E-Dieter – 40 Wertungsschüsse, keine Doppel | ✔ | 40 Schuss, 0 doppelt, Sessions ['E2E-Dieter'] |
| K1-A keine Sessions auf fremden Ständen | ✔ | [] |
| K1-B Stand 12: E2E-Eva – 40 Wertungsschüsse, keine Doppel | ✔ | 40 Schuss, 0 doppelt, Sessions ['E2E-Eva'] |
| K1-B Stand 13: E2E-Franz – 40 Wertungsschüsse, keine Doppel | ✔ | 40 Schuss, 0 doppelt, Sessions ['E2E-Franz'] |
| K1-B Stand 14: E2E-Greta – 40 Wertungsschüsse, keine Doppel | ✔ | 40 Schuss, 0 doppelt, Sessions ['E2E-Greta'] |
| K1-B Stand 15: E2E-Hans – 40 Wertungsschüsse, keine Doppel | ✔ | 40 Schuss, 0 doppelt, Sessions ['E2E-Hans'] |
| K1-B keine Sessions auf fremden Ständen | ✔ | [] |
| K1-A Ergebnisliste: genau die 4 eigenen Starter | ✔ | ['E2E-Clara, Test', 'E2E-Bernd, Test', 'E2E-Dieter, Test', 'E2E-Anna, Test'] |
| K1-B RWK-Auswertung: 4 Einträge | ✔ | 4 |
| K1-C 6 Scheiben beschossen | ✔ | 6 |
| K1-C jede Scheibe vom eigenen Teilnehmer beschossen | ✔ | 0 |
| K1-C Wertung Meister: 3 Teilnehmer | ✔ | [('E2E-Jonas', 87), ('E2E-Ida', 85), ('E2E-Karin', 84)] |
| K2 parallel durchgelaufen | ✔ | 38 s |
| K2-A Meisterschafts-Durchgang belegt | ✔ | [(4, 'Langenegger, Tobias'), (5, 'Burian, Julian'), (6, 'Naujock, Ralph'), (7, 'Tanzer, Bernd')] |
| K2-A Stand 4: Langenegger, Tobias 40 Schuss | ✔ | 40/40, doppelt 0 |
| K2-A Stand 5: Burian, Julian 40 Schuss | ✔ | 40/40, doppelt 0 |
| K2-A Stand 6: Naujock, Ralph 40 Schuss | ✔ | 40/40, doppelt 0 |
| K2-A Stand 7: Tanzer, Bernd 40 Schuss | ✔ | 40/40, doppelt 0 |
| K2-B Vereinsabend: Tagesergebnisse der 3 Teilnehmer | ✔ | {"datum": "2026-12-25", "ergebnisse": [{"kauf_scheibe_id": "b33f6fd9-ab3e-4c2f-8c07-c59e013c171b", "teilnehmer_id": "4e746eb2-43a7-4714-85f3-204d82209b2f", "teilnehmer_nr": 1, "nachname": "E2E-Lukas", |
| K2-C Selbstbedienung: 4 Starter mit 20 Schuss | ✔ | [('E2E-Quirin, Test', 20), ('E2E-Paul, Test', 20), ('E2E-Rosa, Test', 20), ('E2E-Olga, Test', 20)] |
| K2-C jede Session mit Starter verknüpft | ✔ |  |
| K3-B Suche am Stand findet nur Teilnehmer von PS-B | ✔ | {'eigen': 1, 'fremd': 0} |
| K3-B Angebot am Stand nur aus PS-B | ✔ | ['E2E B-Meister LG-20'] |
| K3 parallel durchgelaufen | ✔ | 21 s |
| K3-A 4 Scheiben beschossen | ✔ | 4 |
| K3-A jede Scheibe vom eigenen Teilnehmer beschossen | ✔ | 0 |
| K3-A Wertung Meister: 2 Teilnehmer | ✔ | [('E2E-Bernd', 86), ('E2E-Anna', 85)] |
| K3-B 1 Scheiben beschossen | ✔ | 1 |
| K3-B jede Scheibe vom eigenen Teilnehmer beschossen | ✔ | 0 |
| K3-B Wertung Meister: 1 Teilnehmer | ✔ | [('E2E-Clara', 86)] |
| K3-C Stand 11: E2E-Eva – 20 Wertungsschüsse, keine Doppel | ✔ | 20 Schuss, 0 doppelt, Sessions ['E2E-Eva'] |
| K3-C Stand 12: E2E-Franz – 20 Wertungsschüsse, keine Doppel | ✔ | 20 Schuss, 0 doppelt, Sessions ['E2E-Franz'] |
| K3-C Stand 13: E2E-Greta – 20 Wertungsschüsse, keine Doppel | ✔ | 20 Schuss, 0 doppelt, Sessions ['E2E-Greta'] |
| K3-C Stand 14: E2E-Hans – 20 Wertungsschüsse, keine Doppel | ✔ | 20 Schuss, 0 doppelt, Sessions ['E2E-Hans'] |
| K3-C keine Sessions auf fremden Ständen | ✔ | [] |
| K3-C Gruppenauswertung | ✔ | {'participants': [], 'starters': [{'starter_id': '0b18e9bf-2531-4d7d-9b2a-2ba4adcbdf02', 'shooter_id': 'd1100f50-5270-41 |
| K4 16 Stände × 45 Schuss abgegeben | ✔ | 5 s |
| K4 Stand 4: E2E-Anna – 40 Wertungsschüsse, keine Doppel | ✔ | 40 Schuss, 0 doppelt, Sessions ['E2E-Anna'] |
| K4 Stand 5: E2E-Bernd – 40 Wertungsschüsse, keine Doppel | ✔ | 40 Schuss, 0 doppelt, Sessions ['E2E-Bernd'] |
| K4 Stand 6: E2E-Clara – 40 Wertungsschüsse, keine Doppel | ✔ | 40 Schuss, 0 doppelt, Sessions ['E2E-Clara'] |
| K4 Stand 7: E2E-Dieter – 40 Wertungsschüsse, keine Doppel | ✔ | 40 Schuss, 0 doppelt, Sessions ['E2E-Dieter'] |
| K4 Stand 8: E2E-Eva – 40 Wertungsschüsse, keine Doppel | ✔ | 40 Schuss, 0 doppelt, Sessions ['E2E-Eva'] |
| K4 Stand 9: E2E-Franz – 40 Wertungsschüsse, keine Doppel | ✔ | 40 Schuss, 0 doppelt, Sessions ['E2E-Franz'] |
| K4 Stand 10: E2E-Greta – 40 Wertungsschüsse, keine Doppel | ✔ | 40 Schuss, 0 doppelt, Sessions ['E2E-Greta'] |
| K4 Stand 11: E2E-Hans – 40 Wertungsschüsse, keine Doppel | ✔ | 40 Schuss, 0 doppelt, Sessions ['E2E-Hans'] |
| K4 Stand 12: E2E-Ida – 40 Wertungsschüsse, keine Doppel | ✔ | 40 Schuss, 0 doppelt, Sessions ['E2E-Ida'] |
| K4 Stand 13: E2E-Jonas – 40 Wertungsschüsse, keine Doppel | ✔ | 40 Schuss, 0 doppelt, Sessions ['E2E-Jonas'] |
| K4 Stand 14: E2E-Karin – 40 Wertungsschüsse, keine Doppel | ✔ | 40 Schuss, 0 doppelt, Sessions ['E2E-Karin'] |
| K4 Stand 15: E2E-Lukas – 40 Wertungsschüsse, keine Doppel | ✔ | 40 Schuss, 0 doppelt, Sessions ['E2E-Lukas'] |
| K4 Stand 16: E2E-Maria – 40 Wertungsschüsse, keine Doppel | ✔ | 40 Schuss, 0 doppelt, Sessions ['E2E-Maria'] |
| K4 Stand 17: E2E-Niklas – 40 Wertungsschüsse, keine Doppel | ✔ | 40 Schuss, 0 doppelt, Sessions ['E2E-Niklas'] |
| K4 Stand 18: E2E-Olga – 40 Wertungsschüsse, keine Doppel | ✔ | 40 Schuss, 0 doppelt, Sessions ['E2E-Olga'] |
| K4 Stand 19: E2E-Paul – 40 Wertungsschüsse, keine Doppel | ✔ | 40 Schuss, 0 doppelt, Sessions ['E2E-Paul'] |
| K4 keine Sessions auf fremden Ständen | ✔ | [] |
| K4 Ergebnisliste: 16 × 40 | ✔ | 16 |
| K4 Standanzeige 16 Stände liefert Seite | ✔ | Anzeige 20 |

## Robustheit (R1–R8)

26/26 Prüfungen bestanden, Dauer 321 s

| Prüfung | Ergebnis | Detail |
|---|---|---|
| R1 nach Neustart: Schütze, Wertung, 15 Schuss am Stand-PC | ✔ | {'shooter': 'E2E-Anna, Test', 'mode': 'wertung', 'wertung_count': 15} |
| R1 40 Wertungsschüsse in der DB, keine Doppel | ✔ | 40, doppelt 0 |
| R2 nach SIGKILL: alle 10 Schüsse gespeichert | ✔ | DB 10, Stand-PC 10, doppelt 0 |
| R2 danach weitergeschossen: 40, keine Doppel | ✔ | 40, doppelt 0 |
| R3 Server nach Neustart erreichbar | ✔ |  |
| R3 Stand 10: 40 Schuss trotz Server-Neustart | ✔ | 40, doppelt 0 |
| R3 Stand 11: 40 Schuss trotz Server-Neustart | ✔ | 40, doppelt 0 |
| R3 Stand 12: 40 Schuss trotz Server-Neustart | ✔ | 40, doppelt 0 |
| R4 Stand-PCs zählen während des DB-Ausfalls weiter (20) | ✔ | {13: 20, 14: 20, 15: 20} |
| R4 Stand 13: alle 40 Schuss nach DB-Ausfall nachgeschrieben | ✔ | 40, doppelt 0, 0 s |
| R4 Stand 14: alle 40 Schuss nach DB-Ausfall nachgeschrieben | ✔ | 40, doppelt 0, 0 s |
| R4 Stand 15: alle 40 Schuss nach DB-Ausfall nachgeschrieben | ✔ | 40, doppelt 0, 0 s |
| R4 Server nach DB-Ausfall wieder bedienbar | ✔ |  |
| R4 Preisanzeige nach DB-Ausfall wieder da | ✔ |  |
| R5 nach Neustart: PS-Scheibe läuft weiter (10 Wertungsschüsse) | ✔ | {'mode': 'wertung', 'wertung_count': 10, 'discipline_name': 'LG-20'} |
| R5 Scheibe nach 20 Schuss fertig, wieder Auswahl | ✔ | {'pending': True, 'current_shot_count': None} |
| R5 Scheibe hat 20 Schuss | ✔ | 20 |
| R6 nach Neustart: Präzisionsserie läuft weiter (Serie 1, 3 von 5) | ✔ | {'vorher': {'no': 1, 'start_ms': 1798187977283, 'shots': 3, 'len': 5, 'done': False}, 'nachher': {'no': 1, 'start_ms': 1798187977283, 'shots': 3, 'len': 5, 'done': False}, 'wertung': 3} |
| R6 nach Neustart zwischen den Teilen: Teil 2 Schnellfeuer, Scheibe 8 | ✔ | {'name': 'E2E LP-Mehrkampf', 'target_no': 8, 'trial_shots': 5, 'scoring_shots': 20, 'shots_per_series': 5, 'decimal_scoring': False, 'anzeige': 'voll', 'parts': [{'name': 'Präzision', 'target_no': 7, 'target_name': 'LP 10m ISSF', 'trial_shots': 5, 'scoring_shots': 20, 'shots_per_series': 5, 'series_mode': 'praezision', 'series_time_s': 150}, {'name': 'Schnellfeuer', 'target_no': 8, 'target_name': 'SF 10m Pistole Schnellfeuer', 'trial_shots': 5, 'scoring_shots': 20, 'shots_per_series': 5, 'series_mode': 'schnellfeuer', 'sf_pause_s': 7, 'sf_window_s': 3}], 'part_no': 2, 'part_count': 2, 'part_name': 'Schnellfeuer', 'series_mode': 'schnellfeuer'} |
| R6 Schnellfeuer-Serie nach Neustart: 5 gültige Treffer | ✔ | 5 |
| R6 Teil 1: 20 Wertungsschüsse trotz zweier Neustarts | ✔ | 20 |
| R7 nach Neustart: Stechen und Vorbereitungszeit erhalten | ✔ | vorher 1798188157046, nachher 1798188157047 |
| R7 Stechen nach Neustart entschieden | ✔ | {'no': 1, 'heim_val': 380, 'gast_val': 380, 'winner': 0, 'stechen': False, 'by_stechen': True, 'stechen_done': 1} |
| R8 Stand-PC startet ohne Server mit der laufenden Sitzung | ✔ | {'shooter': 'E2E-Lukas, Test', 'mode': 'wertung', 'wertung_count': 10} |
| R8 nach Server-Rückkehr: gleiche Sitzung, 20 Schuss | ✔ | {'shooter': 'E2E-Lukas, Test', 'wertung_count': 20} |
| R8 40 Schuss nach Server-Rückkehr, keine Doppel | ✔ | 40, doppelt 0 |

## Kombinationen (C1–C6)

37/37 Prüfungen bestanden, Dauer 576 s

| Prüfung | Ergebnis | Detail |
|---|---|---|
| C2 Einzel: letzte Serie, vorletzte Serie, Zehner entscheiden; AK-Mitarbeiter normal, AK am Ende | ✔ | [('G', 1, 381, 21), ('D', 2, 380, 20), ('E', 3, 380, 36), ('F', 4, 380, 24), ('A', 5, 380, 20), ('C', 6, 380, 20), ('B', 7, 380, 20), ('H', 0, 390, 30)] |
| C2 Mannschaften ringgleich 1140: Y vor X über die letzte Serie | ✔ | [('E2E C2 Y', 1, 1140, [285, 284, 286, 285]), ('E2E C2 X', 2, 1140, [286, 286, 287, 281])] |
| C2 AK-Start kann nicht in eine Mannschaft | ✔ | None |
| C2 ergebnisse.pdf?art=einzel | ✔ | 2476 Bytes |
| C2 ergebnisse.pdf?art=mannschaft | ✔ | 2340 Bytes |
| C2 ergebnisse.xml | ✔ | 167494 Bytes |
| C3 Standsteuerung meldet 2 offene Stechen | ✔ | [(2, 1), (1, 1)] |
| C3 Stechen 1: Paarung 2 entschieden (Heim) | ✔ | {'no': 2, 'heim_val': 384, 'gast_val': 384, 'winner': 0, 'stechen': False, 'by_stechen': True, 'stechen_done': 1} |
| C3 Stechen 1: Paarung 1 erneut gleich | ✔ | {'no': 1, 'heim_val': 384, 'gast_val': 384, 'winner': -1, 'stechen': True, 'by_stechen': False, 'stechen_done': 1} |
| C3 Stechen 2: Paarung 1 entschieden (Gast) | ✔ | {'no': 1, 'heim_val': 384, 'gast_val': 384, 'winner': 1, 'stechen': False, 'by_stechen': True, 'stechen_done': 2} |
| C3 PDF mit Abschnitt Stechen | ✔ | 3468 Bytes |
| C4 6 Schützen mit 30 Schuss in Zehntel | ✔ | [('E2E-Niklas', 275.2), ('E2E-Lukas', 267.8), ('E2E-Maria', 264), ('E2E-Karin', 271.7), ('E2E-Ida', 265.1), ('E2E-Jonas', 265)] |
| C4 E2E-Niklas: Zehntelsumme stimmt mit den Schüssen | ✔ | 275.2 / 275.2 |
| C4 E2E-Lukas: Zehntelsumme stimmt mit den Schüssen | ✔ | 267.8 / 267.8 |
| C4 RWK-PDF in Zehntel (Dezimalwerte) | ✔ | 2386 Bytes |
| C5 alle 40 Glücksscheiben mit 5 gewerteten Schuss | ✔ | [] |
| C5 Glückswerte berechnet (nicht alle 0) | ✔ | {'E2E Glück: Christbaum (voll)': '5', 'E2E Glück: Sonne, Mond und Sterne (voll)': '10', 'E2E Glück: Ostereier (voll)': '8', 'E2E Glück: Luftballons (voll)': '5', 'E2E Glück: Schachbrett 7×7 (voll)': '5', 'E2E Glück: Schachbrett 8×8 (voll)': '8', 'E2E Glück: Schachbrett 9×9 (voll)': '23', 'E2E Glück: Schachbrett 10×10 (voll)': '16'} |
| C5 Kauf ohne Guthaben: abgelehnt oder als offener Betrag gebucht | ✔ | Antwort None / Konto None |
| C6 Durchgang 1: belegt | ✔ | [(4, 'Heller, Maxi'), (5, 'Junge, Andreas'), (6, 'Forster, Walter'), (7, 'Schüthe, Patrick')] |
| C6 DG 1 Stand 4: Heller, Maxi 40 Schuss | ✔ | 40/40 |
| C6 DG 1 Stand 5: Junge, Andreas 40 Schuss | ✔ | 40/40 |
| C6 DG 1 Stand 6: Forster, Walter 40 Schuss | ✔ | 40/40 |
| C6 DG 1 Stand 7: Schüthe, Patrick 40 Schuss | ✔ | 40/40 |
| C6 Durchgang 2: belegt | ✔ | [(4, 'Forstner, Heike'), (5, 'Kassner, Angela'), (6, 'Warfolomjeew, Gabriele'), (7, 'Schechinger, Anna')] |
| C6 Umplanen eines laufenden Starts lässt den Stand weiterlaufen | ✔ | Antwort {'id': '1d351482-18ab-4cba-8198-de15ddf949a1'}, Stand 4: Forstner, Heike |
| C6 DG 2 Stand 4: Forstner, Heike 40 Schuss | ✔ | 40/40 |
| C6 DG 2 Stand 5: Kassner, Angela 40 Schuss | ✔ | 40/40 |
| C6 DG 2 Stand 6: Warfolomjeew, Gabriele 40 Schuss | ✔ | 40/40 |
| C6 DG 2 Stand 7: Schechinger, Anna 40 Schuss | ✔ | 40/40 |
| C6 Ergebnislisten enthalten alle geschossenen Starts | ✔ | 17 |
| C1 Teil 1 auf allen 4 Ständen fertig (zentral gestartet) | ✔ |  |
| C1 Stand 4: je Teil 20 Wertungstreffer, nichts verworfen/verpasst | ✔ | 1:20 2:20, verworfen 0, verpasst 0 |
| C1 Stand 5: je Teil 20 Wertungstreffer, nichts verworfen/verpasst | ✔ | 1:20 2:20, verworfen 0, verpasst 0 |
| C1 Stand 6: je Teil 20 Wertungstreffer, nichts verworfen/verpasst | ✔ | 1:20 2:20, verworfen 0, verpasst 0 |
| C1 Stand 7: je Teil 20 Wertungstreffer, nichts verworfen/verpasst | ✔ | 1:20 2:20, verworfen 0, verpasst 0 |
| C1 RWK-Auswertung: 4 Schützen mit 40 Schuss | ✔ | [('E2E-Olga', 40, 371), ('E2E-Paul', 40, 369), ('E2E-Niklas', 40, 376), ('E2E-Maria', 40, 367)] |
| C1 RWK-PDF | ✔ | 2292 Bytes |

## Archiv und Import/Export auf DB-Kopie (X1–X3)

19/19 Prüfungen bestanden, Dauer 55 s

| Prüfung | Ergebnis | Detail |
|---|---|---|
| Testserver auf Kopie | ✔ | http://127.0.0.1:8099, DB e2earchiv |
| X1 E2E-Veranstaltungen gefunden | ✔ | 71 |
| X1 Archivdatei erzeugt | ✔ | 31494 KB, Version 1 |
| X1 nach Export+Löschen: E2E-Veranstaltungen weg | ✔ | 0 |
| X1 alle anderen Schüsse unverändert | ✔ | 40760/331734 / 40760/331734 |
| X1 Archiv importiert | ✔ | {'events': 71, 'teams': 96, 'starters': 1076, 'competition_participants': 42, 'sessions': 300, 'shots': 8883, 'saved_auswertungen': 0, 'shooters': 0, 'clubs': 0, 'ms_disziplinen': 22, 'ms_durchgaenge' |
| X1 Fingerabdruck je Veranstaltung identisch | ✔ | {'nur vorher': [], 'nur nachher': []} |
| X1 globale Zählung identisch | ✔ | 74/2229/49643/417677/1093/142/3527/35/58/22/9479 / 74/2229/49643/417677/1093/142/3527/35/58/22/9479 |
| X1 Auswertungen/Ergebnislisten identisch | ✔ | [] |
| X1 erneuter Import verdoppelt nichts | ✔ | {'events': 0, 'teams': 0, 'starters': 0, 'competition_participants': 0, 'sessions': 0, 'shots': 0, 'saved_auswertungen': |
| X2 Export aller Kategorien | ✔ | export_stammdaten-disziplinen-wettkaempfe-ergebnisse-konfigurationen_20261225_095308.dump, {'shooters': 3527, 'clubs': 35, 'teams': 142, 'disciplines': 58, 'events': 74, 'sessions': 2229, 'shots': 49643, 'lanes': 20} |
| X2 Wettkämpfe/Ergebnisse/Meisterschaften gelöscht | ✔ | 0/0; {'summary': {'events': 74, 'sessions': 2293, 'shots': 49643, 'spiele': 8, 'ps_scheiben_zurueckgesetzt': 1837}} |
| X2 aus Export wieder eingespielt | ✔ | {'summary': {'shooters': 389, 'teams': 142, 'events': 74, 'sessions': 2229, 'shots': 49643, 'vorhanden_uebersprungen': 509}} |
| X2 Fingerabdruck aller Veranstaltungen identisch | ✔ | {'nur vorher': [], 'nur nachher': []} |
| X2 globale Zählung identisch | ✔ | 74/2229/49643/417677/1093/142/3527/35/58/22/9479 / 74/2229/49643/417677/1093/142/3527/35/58/22/9479 |
| X2 bekannte Einschränkung: PS-Scheiben-Verknüpfung/Spiele nicht übertragen | ✔ | verknüpfte PS-Scheiben/Spiele vorher 1837/8, nachher 0/0 |
| X3 nur Ergebnisse gelöscht: Veranstaltungen bleiben | ✔ | 74 |
| X3 Sessions der Meisterschaften bleiben (eigene Kategorie) | ✔ | 67 -> 67 |
| X3 Ergebnisse wiederhergestellt, globale Zählung identisch | ✔ | 74/2229/49643/417677/1093/142/3527/35/58/22/9479 / 74/2229/49643/417677/1093/142/3527/35/58/22/9479 |

## Meisterschaften (M1–M2)

10/10 Prüfungen bestanden, Dauer 270 s

| Prüfung | Ergebnis | Detail |
|---|---|---|
| M2 Meyton-Import, 2.17 → Mehrkampf-Disziplin | ✔ | {'starter': 250, '2.17': '1e155ad8-f83c-4ba6-83e6-9582e81c0cfb', 'mannschaften': 32} |
| M2 Mannschaftsgröße Mehrkampf = 2 | ✔ | 2 |
| M2 Mehrkampf-Start auf Stand 4 belegt | ✔ | [('Hueber, Stefan', 4, None)] |
| M2 Stand-PC: Teil 1/2 Präzision, Serien-Takt hard | ✔ | {'mode': 'praezision', 'no': 1, 'probe': True, 'len': 5, 'shots': 0, 'time_s': 150, 'done': False, 'can_start': True, 'enforced': True, 'part_label': 'Präzision'} |
| M2 Schuss ohne gestartete Serie verworfen (hard) | ✔ | 1 |
| M2 nach 20 Wertungsschüssen Teil 2 Schnellfeuer (Scheibe 8) | ✔ | {'name': 'E2E LP-Mehrkampf', 'target_no': 8, 'trial_shots': 5, 'scoring_shots': 20, 'shots_per_series': 5, 'decimal_scoring': False, 'anzeige': 'voll', 'parts': [{'name': 'Präzision', 'target_no': 7, 'target_name': 'LP 10m ISSF', 'trial_shots': 5, 'scoring_shots': 20, 'shots_per_series': 5, 'series_mode': 'praezision', 'series_time_s': 150}, {'name': 'Schnellfeuer', 'target_no': 8, 'target_name': 'SF 10m Pistole Schnellfeuer', 'trial_shots': 5, 'scoring_shots': 20, 'shots_per_series': 5, 'series_mode': 'schnellfeuer', 'sf_pause_s': 7, 'sf_window_s': 3}], 'part_no': 2, 'part_count': 2, 'part_name': 'Schnellfeuer', 'series_mode': 'schnellfeuer'} |
| M2 verpasste Schnellfeuer-Fenster = 3 Fehlschüsse 0 | ✔ | 3 |
| M2 Teile am Schuss, Wertungsserien 1–8 | ✔ | 1:sighting:5 1:match:20 2:sighting:5 2:match:20 / Serien 1-8 |
| M2 Ergebnisliste: 40 Schuss, 8 Serien, Platz | ✔ | ('Hueber', 373, [43, 43, 45, 42, 50, 50, 50, 50]) |
| M2 Einzelergebnis-PDF (Scheibe je Teil) | ✔ | 29532 Bytes |

