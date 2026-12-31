# Ende-zu-Ende-Test 31.12.2026 – Negativtests

Zugang: http direkt. Einzellauf t_negativ.py (Stände 16–19), nach Einbau der Kachel-Rechte in der API, 4xx statt 500, „ein Schütze nur auf einem Stand“ und „Starter nur einmal je Disziplin im Wettkampf“.

## Negativtests (N1–N5)

48/48 Prüfungen bestanden, Dauer 16 s

| Prüfung | Ergebnis | Detail |
|---|---|---|
| N1 zweiter Schütze auf belegtem Stand abgelehnt | ✔ | 409 {"error":"Stand ist bereits belegt"} |
| N1 gleichzeitige Zuweisung: genau eine gewinnt | ✔ | Antworten [200, 409], aktive Sessions 1 |
| N1 derselbe Schütze gleichzeitig auf zweitem Stand abgelehnt | ✔ | 409 {"error":"Test E2E-Paul ist bereits auf Stand 17 eingeteilt – dort zuerst freige |
| N1 Übertragung auf belegten Stand abgelehnt | ✔ | 400 {"error":"Stand 18 ist belegt – bitte zuerst freigeben"} |
| N1 Übertragung auf nicht vorhandenen Stand abgelehnt | ✔ | 400 {"error":"Stand 99 gibt es nicht"} |
| N1 Übertragung auf denselben Stand abgelehnt | ✔ | 400 {"error":"Session läuft bereits auf Stand 17"} |
| N1 Starter doppelt im Wettkampf abgelehnt (oder ignoriert) | ✔ | 409, 1 Einträge |
| N1 Wettkampf mit Startern löschen: verständliche Antwort statt Serverfehler | ✔ | 409 {"error":"Kann nicht gelöscht werden: wird noch von Starter verwendet – diese zuerst entfe |
| N1 Schüsse nach dem Freigeben landen nicht in der alten Session | ✔ | vorher 2, nachher 2 |
| N2 Testrolle ohne Kacheln angemeldet | ✔ | e2e_ohne_rechte, Kacheln [] |
| N2 Rolle ohne Kacheln: Admin gesperrt | ✔ | 403 |
| N2 Rolle ohne Kacheln: Anzeigen gesperrt | ✔ | 403 |
| N2 Rolle ohne Kacheln: Archiv gesperrt | ✔ | 403 |
| N2 Rolle ohne Kacheln: Disziplinen gesperrt | ✔ | 403 |
| N2 Rolle ohne Kacheln: Einstellungen gesperrt | ✔ | 403 |
| N2 Rolle ohne Kacheln: Preisschießen gesperrt | ✔ | 403 |
| N2 Rolle ohne Kacheln: Preisschießen anlegen gesperrt | ✔ | 403 |
| N2 Rolle ohne Kacheln: Simulator gesperrt | ✔ | 403 |
| N2 Rolle ohne Kacheln: Spiele gesperrt | ✔ | 403 |
| N2 Rolle ohne Kacheln: Stammdaten gesperrt | ✔ | 403 |
| N2 Rolle ohne Kacheln: Stammdaten (lesen) gesperrt | ✔ | 403 |
| N2 Rolle ohne Kacheln: Standaktion gesperrt | ✔ | 403 |
| N2 Rolle ohne Kacheln: Standsteuerung gesperrt | ✔ | 403 |
| N2 Rolle ohne Kacheln: Wettkampf gesperrt | ✔ | 403 |
| N2 Rolle ohne Kacheln kann echten Wettkampf nicht löschen | ✔ | 403, Wettkampf noch da |
| N2 Anwender: Admin, Einstellungen, Disziplinen, Anzeigen, Simulator gesperrt | ✔ | alle 403 |
| N2 Anwender: Admin-Seiten zeigen nur Hinweis | ✔ | /zertifikate 403, /settings 403 |
| N2 Gegenkontrolle: Anwender darf Stände lesen | ✔ | 200 |
| N3 Admin mit falschem Passwort abgelehnt | ✔ | 401 |
| N3 Admin ohne Passwort abgelehnt | ✔ | 401 |
| N3 unbekannte Rolle abgelehnt | ✔ | 400 |
| N3 gefälschtes Rollen-Cookie gibt keine Admin-Rechte | ✔ | Rolle anwender, Backups 403 |
| N3 20 falsche Passwörter: alle abgelehnt | ✔ | 1.2 s, 0× gebremst (429) |
| N4 Stand-PC-Admin ohne Anmeldung gesperrt | ✔ | 401 |
| N4 Stand-PC-Admin mit falschem Passwort abgelehnt | ✔ | 401 |
| N4 gefälschtes Admin-Cookie abgelehnt | ✔ | 401 |
| N4 Befehl an die Messplatine ohne Anmeldung abgelehnt | ✔ | 401 |
| N4 Stand-PC PUT /api/admin-password-hash ohne Server-Signatur abgelehnt | ✔ | 401 nicht autorisiert: Signatur fehlt |
| N4 Stand-PC PUT /api/font-sizes ohne Server-Signatur abgelehnt | ✔ | 401 nicht autorisiert: Signatur fehlt |
| N4 Stand-PC GET /api/local-sessions ohne Server-Signatur abgelehnt | ✔ | 401 nicht autorisiert: Signatur fehlt |
| N4 Stand-PC PUT /api/disciplines/config ohne Server-Signatur abgelehnt | ✔ | 401 nicht autorisiert: Signatur fehlt |
| N4 Server PUT /api/lanes/17/livestate ohne Stand-PC-Signatur abgelehnt | ✔ | 401 {"error":"Stand-PC: Signatur fehlt"} |
| N4 Server GET /api/lanes/17/ota-job ohne Stand-PC-Signatur abgelehnt | ✔ | 401 {"error":"Stand-PC: Signatur fehlt"} |
| N4 Bedienung am Stand bei Sperre abgelehnt (Modus, Freigeben) | ✔ | Modus 423, Freigeben 423 |
| N5 kaputtes JSON → 4xx (kein Serverfehler) | ✔ | 12 Aufrufe 4xx |
| N5 falsche IDs / unbekannte Stände → 4xx (kein Serverfehler) | ✔ | 12 Aufrufe 4xx |
| N5 nach ungültigen Zuweisungen ist Stand 17 weiterhin frei | ✔ | 0 aktive Sessions |
| N5 Stand-PC: kaputte Eingaben → 4xx | ✔ | /dev/shot 400, /discipline 404 |

