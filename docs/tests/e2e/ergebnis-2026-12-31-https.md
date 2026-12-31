# Ende-zu-Ende-Test 31.12.2026 08:28 – https-Zugang

Teillauf: t_https (immer über nginx) und t_ui mit E2E_ZUGANG=https. Übrige Szenarien nicht gelaufen: Stände 2–4 durch ein laufendes Spiel belegt.

## https-Zugang (H1–H7) – über https/nginx

31/31 Prüfungen bestanden, Dauer 125 s

| Prüfung | Ergebnis | Detail |
|---|---|---|
| H1 alle Pfade über https (CA geprüft) | ✔ | 9 Pfade 200 |
| H1 dieselben Pfade über http (Port 80) | ✔ | alle 200 |
| H1 ohne Anlagen-CA abgelehnt | ✔ | URLError |
| H1 Zertifikat gilt für Name, localhost, alle IPv4 | ✔ | MyShooter1, localhost, 127.0.0.1, 192.168.2.125, 192.168.9.2 |
| H1 Zertifikat von der CA signiert, > 60 Tage gültig | ✔ | /tmp/claude-1000/s/924619856271/scratchpad/e2e/e2e-server.pem: OK / notAfter=Apr  3 22:49:11 2029 GMT |
| H1 Umleitungen /standN, /standNN, /preisanzeige | ✔ | 301 wie erwartet |
| H1 Download /ca.crt | ✔ | 200 application/x-x509-ca-cert |
| H1 nur 80/443 – alte https-Ports zu | ✔ | 10001 ff., 8443, 8444 geschlossen |
| H2 Zuweisung über https sichtbar am Stand (über /stand18/) | ✔ | https://127.0.0.1/stand18 |
| H2 Testschüsse über nginx: 10 Wertungsschüsse in der DB | ✔ | 10 Schuss, 0 doppelt |
| H2 Stand-PC-Status über nginx | ✔ | wertung_count=10 mode=wertung |
| H3 Schuss kommt sofort im Ereignisstrom (SSE) an | ✔ | 0.01 s |
| H3 Keepalive-Ping über nginx | ✔ | nach 15.0 s |
| H4 Anzeige über /stand18/ live, Schüsse erscheinen | ✔ | 0 → 13 Schüsse |
| H4 alle Anfragen bleiben unter /stand18/ | ✔ | keine Anfrage außerhalb |
| H4 Admin-Anmeldung gilt nur für den eigenen Stand | ✔ | Stand 18: 200, Stand 19: 401, Cookie [('standpc_admin_session', '/stand18/admin')] |
| H4 Abmelden über nginx | ✔ | danach 401 |
| H4 nach Neustart des Stand-PC wieder live (über nginx) | ✔ | ● live |
| H4 keine JavaScript-/HTTP-Fehler | ✔ | keine |
| H5 Preisanzeige: Links mit Präfix /preisanzeige/ | ✔ | 46 Links, z. B. ['/preisanzeige/ps/ecb6b441-0348-42ed-bfe8-0f2febeda109/'] |
| H5 Unterseiten und Zurück-Link bleiben unter /preisanzeige/ | ✔ | /preisanzeige/ps/c363d464-db26-4277-b762-3c5d0c842d0a/liste/wertung:31d38cda-658d-4c08-acda-0114c0f7aa30 → /preisanzeige/ |
| H5 E2E-Anzeigen über /preisanzeige/anzeige/… ohne Fehler | ✔ | 18 Anzeigen |
| H5 gefälschter X-Forwarded-Prefix von außen ignoriert | ✔ | von 192.168.9.2 |
| H6 Admin-Anmeldung über https, Protokoll mit Geräte-Adresse | ✔ | Protokoll-IP 192.168.9.2 (erwartet 192.168.9.2) |
| H6 gefälschter X-Real-IP von außen ignoriert | ✔ | Protokoll-IP 192.168.9.2 |
| H6 Zertifikatsverwaltung: Status über https | ✔ | CA noch 3649 Tage, Hilfsdienst True |
| H6 keine Ablaufwarnung (CA > 365 Tage) | ✔ | {"aktiv": true, "ca_bis": "27.12.2036", "ca_tage": 3649, "warnen": false} |
| H6 Server-Seiten über https ohne Fehler | ✔ | 9 Seiten |
| H6 Kachel Zertifikatsverwaltung zeigt CA und Server-Zertifikat | ✔ | 1559 Zeichen |
| H7 Wertmaschine-Status über /wertmaschine/ | ✔ | 200 ['mode', 'connected', 'status_msg', 'shots'] |
| H7 Wertmaschinen-Seite über nginx ohne Fehler | ✔ | keine |

## Anzeigen und Oberflächen (A1–A2) – über https/nginx

26/26 Prüfungen bestanden, Dauer 92 s

| Prüfung | Ergebnis | Detail |
|---|---|---|
| A1 Anzeige 8 (stand: E2E Stände 4–7) | ✔ | 93 Zeichen Text |
| A1 Anzeige 9 (runde: E2E RWK Liste) | ✔ | 164 Zeichen Text |
| A1 Anzeige 10 (runde: E2E RWK Scheiben) | ✔ | 653 Zeichen Text |
| A1 Anzeige 11 (rwk_dynamisch: E2E RWK-Dynamisch) | ✔ | 371 Zeichen Text |
| A1 Anzeige 12 (preisschiessen: E2E Kiosk 2) | ✔ | 41 Zeichen Text |
| A1 Anzeige 13 (meisterschaft: E2E Meisterschaft alle) | ✔ | 956 Zeichen Text |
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

