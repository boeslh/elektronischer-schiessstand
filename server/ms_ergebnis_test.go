package main

import "testing"

func TestMSRankEinzel(t *testing.T) {
	mk := func(name string, tens int, ser ...float64) msResult {
		r := msResult{Series: ser, Tens: tens, Shots: 40, Complete: true}
		r.LastName = name
		for _, v := range ser {
			r.Total += v
		}
		return r
	}
	g := &msGroup{Einzel: []msResult{
		mk("A", 5, 90, 90, 90, 90),            // 360, gleiche Serien wie B, weniger Zehner
		mk("B", 8, 90, 90, 90, 90),            // 360, mehr Zehner -> vor A
		mk("C", 3, 95, 90, 90, 85),            // 360, letzte Serie 85 -> hinter A/B
		mk("D", 2, 85, 90, 90, 95),            // 360, letzte Serie 95 -> vorne
		mk("E", 5, 90, 90, 90, 90),            // wie A -> gleicher Platz
		mk("F", 0, 99, 99, 99, 99),            // 396 -> 1.
		{MSStarter: MSStarter{LastName: "G"}}, // ohne Ergebnis
	}}
	rankEinzel(g)
	want := []struct {
		name  string
		place int
	}{{"F", 1}, {"D", 2}, {"B", 3}, {"A", 4}, {"E", 4}, {"C", 6}, {"G", 0}}
	for i, w := range want {
		if g.Einzel[i].LastName != w.name || g.Einzel[i].Place != w.place {
			t.Fatalf("Platz %d: %s/%d, erwartet %s/%d", i+1, g.Einzel[i].LastName, g.Einzel[i].Place, w.name, w.place)
		}
	}
	if g.SeriesN != 4 {
		t.Fatalf("SeriesN %d", g.SeriesN)
	}
}

func TestMSRankAK(t *testing.T) {
	mk := func(name, ak string, total float64) msResult {
		r := msResult{Series: []float64{total}, Total: total, Shots: 10, Complete: true}
		r.LastName, r.AK = name, ak
		return r
	}
	g := &msGroup{Einzel: []msResult{
		mk("A", "", 90),
		mk("K", "ak", 99),          // bestes Ergebnis, aber AK -> Ende, ohne Platz
		mk("M", "mitarbeiter", 95), // Mitarbeiter-AK -> normal gewertet
		mk("L", "ak", 80),
		{MSStarter: MSStarter{LastName: "O"}}, // ohne Ergebnis
	}}
	rankEinzel(g)
	want := []struct {
		name  string
		place int
	}{{"M", 1}, {"A", 2}, {"O", 0}, {"K", 0}, {"L", 0}}
	for i, w := range want {
		if g.Einzel[i].LastName != w.name || g.Einzel[i].Place != w.place {
			t.Fatalf("Zeile %d: %s/%d, erwartet %s/%d", i+1, g.Einzel[i].LastName, g.Einzel[i].Place, w.name, w.place)
		}
	}
}

func TestMSCompareTeams(t *testing.T) {
	// Mannschaft: Seriensummen von hinten, dann Zehner
	g := &msGroup{Teams: []msTeamResult{
		{MSMannschaft: MSMannschaft{Name: "X"}, Series: []float64{270, 270}, Total: 540, Tens: 9},
		{MSMannschaft: MSMannschaft{Name: "Y"}, Series: []float64{265, 275}, Total: 540, Tens: 1},
		{MSMannschaft: MSMannschaft{Name: "Z"}, Series: []float64{270, 270}, Total: 540, Tens: 12},
	}}
	rankTeams(g)
	if g.Teams[0].Name != "Y" || g.Teams[1].Name != "Z" || g.Teams[2].Name != "X" || g.Teams[2].Place != 3 {
		t.Fatalf("%+v", g.Teams)
	}
}

func TestMSCSV(t *testing.T) {
	data := []byte("Passnummer;Nachname;Vorname;Disziplinnummer;Disziplin;Schie\xdfdatum;Schie\xdfzeit;Durchgang;Standnummer;Schie\xdfort\n" +
		"123;M\xfcller;Hans;=\"1.10\";Luftgewehr;2023-01-15;08:00:00;1;3;Neufahrn, Echingerstr.1\n")
	rows, err := parseMSFile(data)
	if err != nil || len(rows) != 1 {
		t.Fatalf("%v %d", err, len(rows))
	}
	r := rows[0]
	if r.get("Nachname") != "Müller" || r.get("Disziplinnummer") != "1.10" || msRowTime(r) == nil || r.int("Standnummer") != 3 {
		t.Fatalf("%v", r)
	}
	if normOrt(r.get("Schießort")) != "Neufahrn,Echingerstr.1" {
		t.Fatalf("ort %q", normOrt(r.get("Schießort")))
	}
}

func TestMSMeyton(t *testing.T) {
	for code, want := range map[string]struct {
		ext   string
		shots int
	}{"210040": {"2.10", 40}, "211030": {"2.11", 30}, "110020": {"1.10", 20}, "2170005": {"2.17", 5}} {
		ext, shots, ok := msMeytonDis(code)
		if !ok || ext != want.ext || shots != want.shots {
			t.Fatalf("%s: %s %d %v", code, ext, shots, ok)
		}
	}
	data := []byte("2817;\"B\xf6sl, Hubert\";41807475;\"SpSch Isar-Ilmtaler Massenhausen 1\";1;\"SpSch Isar-Ilmtaler Massenhausen\";418029;5;-c;\"14\";-t;\"LP Herren III\";-m;\"210040\";-D;\"202302041630\"\r\n" +
		"2828;\"Muster, Eva\";41801422;\"SpSch Isar-Ilmtaler Massenhausen\";0;\"SpSch Isar-Ilmtaler Massenhausen\";418029;6;-c;\"11\";-t;\"LP Damen I\";-m;\"211030\";-D;\"202301220930\"\r\n\r\n")
	rows, err := parseMSFile(data)
	if err != nil || len(rows) != 2 {
		t.Fatalf("rows %d err %v", len(rows), err)
	}
	r := rows[0]
	if !r.meyton() || r.get("Nachname") != "Bösl" || r.get("Vorname") != "Hubert" || r.get("Disziplinnummer") != "2.10" ||
		r.int("_schuss") != 40 || r.get("_team") != "SpSch Isar-Ilmtaler Massenhausen 1" || r.int("Standnummer") != 5 ||
		r.get("Klassennummer") != "14" || r.get("Vereinsnummer") != "418029" {
		t.Fatalf("Zeile 1: %v", r)
	}
	if at := msRowTime(r); at == nil || at.Format("2006-01-02 15:04") != "2023-02-04 16:30" {
		t.Fatalf("Termin %v", at)
	}
	if r.int("_teamno") != 1 || rows[1].get("_team") != "" || msMeytonTeamNo("SV Beispiel 2") != 2 || msMeytonTeamNo("SV Beispiel") != 1 {
		t.Fatal("Mannschaft")
	}
	discs := []Discipline{{ID: "a", RuleNo: "2.10", MatchShotCount: 40}, {ID: "b", RuleNo: "2.10", MatchShotCount: 60},
		{ID: "c", RuleNo: "2.10.14", MatchShotCount: 20}}
	if id, ok := suggestDisciplineRule("2.10", 40, discs); id != "a" || !ok {
		t.Fatal("2.10/40")
	}
	if id, ok := suggestDisciplineRule("2.10", 0, discs); id != "b" || !ok {
		t.Fatal("2.10 ohne Schusszahl")
	}
	if id, ok := suggestDisciplineRule("2.17", 5, append(discs, Discipline{ID: "mk", RuleNo: "2.17", MatchShotCount: 40, Teile: 2})); id != "mk" || !ok {
		t.Fatal("Mehrkampf 2.17")
	}
	if _, ok := suggestDisciplineRule("2.10", 20, discs); ok {
		t.Fatal("2.10/20 darf nicht passen (2.10.14 ist eine andere Nummer)")
	}
}

func TestMSMeytonTeamClass(t *testing.T) {
	km := map[string]string{"1.10|15": "15", "1.10|18": "16", "2.10|18": "14"}
	r := msCSVRow{"Disziplinnummer": "2.10", "Klassennummer": "18"}
	if c, ok := msMeytonTeamClass(km, r); c != "14" || !ok {
		t.Fatalf("2.10/18: %s %v", c, ok)
	}
	r = msCSVRow{"Disziplinnummer": "1.11", "Klassennummer": "80"}
	if c, ok := msMeytonTeamClass(km, r); c != "80" || ok {
		t.Fatalf("ohne Zuordnung: %s %v", c, ok)
	}
}
