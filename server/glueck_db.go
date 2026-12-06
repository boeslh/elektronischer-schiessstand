// ============================================================================
// glueck_db.go – Anbindung der Glücksscheiben (glueck.go) an Datenbank und
// Wertung des Servers.
//
//   - syncGlueckTargets legt beim Start je Katalogscheibe eine Zeile in
//     targets an (glueck_no = Katalognummer) bzw. hält Name/Maße aktuell.
//     Damit erscheinen die Glücksscheiben in der Disziplin-Verwaltung wie
//     jede andere Scheibe.
//   - TargetDef.Glueck/GlueckMethod: Scorer.Score und Scorer.WorstTeiler
//     werten dann nach dem Katalog statt nach Ringen (siehe simulator.go).
//   - Die Wertungsmethode steht an der Disziplin (disciplines.glueck_wertung)
//     und kommt über LoadSessionTargetDef an die Scheibe.
//
// ============================================================================
package main

import (
	"context"
	"fmt"
	"log"
)

// syncGlueckTargets: Katalog -> targets (idempotent).
func (s *Store) syncGlueckTargets(ctx context.Context) error {
	n := 0
	for _, t := range GlueckList() {
		card := 2 * t.WindowR
		if t.Source == "vordruck" {
			card = 176
		}
		tag, err := s.pool.Exec(ctx, `
			INSERT INTO targets (name, description, card_width_mm, card_height_mm, caliber_mm, edge_scoring, glueck_no)
			VALUES ($1, $2, $3, $3, 4.5, true, $4)
			ON CONFLICT (glueck_no) DO UPDATE
			   SET name = EXCLUDED.name, description = EXCLUDED.description,
			       card_width_mm = EXCLUDED.card_width_mm, card_height_mm = EXCLUDED.card_height_mm
			 WHERE targets.name IS DISTINCT FROM EXCLUDED.name
			    OR targets.description IS DISTINCT FROM EXCLUDED.description
			    OR targets.card_width_mm IS DISTINCT FROM EXCLUDED.card_width_mm`,
			glueckTargetName(t), glueckTargetDescription(t), card, t.No)
		if err != nil {
			return err
		}
		n += int(tag.RowsAffected())
	}
	if n > 0 {
		log.Printf("Glücksscheiben: %d Scheibe(n) in targets angelegt/aktualisiert", n)
	}
	return nil
}

// glueckTargetName: Name in der Scheibenliste. Beginnt immer mit "Glück",
// damit die Liste die Glücksscheiben zusammen anzeigt.
func glueckTargetName(t *GlueckTarget) string {
	if t.Source == "eigen" {
		return fmt.Sprintf("Glück: %s (%s)", t.Name, t.Size)
	}
	return "Glück: " + t.Name
}

func glueckTargetDescription(t *GlueckTarget) string {
	m := ""
	for _, x := range GlueckMethods {
		if x.Key == t.Scoring {
			m = x.Name
		}
	}
	src := "elektronisch (leeres Band)"
	if t.Source == "vordruck" {
		src = "gedruckte Karte"
	}
	if t.Source == "spiel" {
		return fmt.Sprintf("Spielscheibe Nr. %d für die Kachel Spiele: Ringe 1..6 im Spiegel der normalen %s-Scheibe, "+
			"Sechstel 1..6 statt Zehntel (4,3 = Ring 4, Sechstel 3)", t.No, t.Size)
	}
	return fmt.Sprintf("Glücksscheibe Nr. %d, %s, Werte %d..%d, vorgeschlagene Wertung: %s",
		t.No, src, t.MinV, t.MaxV, m)
}

// glueckByNo: Katalogscheibe oder nil.
func glueckByNo(no *int) *GlueckTarget {
	if no == nil {
		return nil
	}
	return GlueckCatalog()[*no]
}

// LoadSessionTargetDef: wie LoadTargetDef, ergänzt um die Wertungsmethode
// der Disziplin der Session (nur für Glücksscheiben relevant).
func (s *Store) LoadSessionTargetDef(ctx context.Context, sessionID, targetID string) (*TargetDef, error) {
	t, err := s.LoadTargetDef(ctx, targetID)
	if err != nil || t.Glueck == nil {
		return t, err
	}
	var m *string
	if err := s.pool.QueryRow(ctx, `
		SELECT d.glueck_wertung FROM sessions se JOIN disciplines d ON d.id = se.discipline_id
		WHERE se.id = $1`, sessionID).Scan(&m); err == nil && m != nil {
		t.GlueckMethod = *m
	}
	return t, nil
}

// normalizeGlueckDiscipline: prüft die Wertungsmethode und schaltet bei
// Glücksscheiben die Zehntelwertung ab (Punkte sind immer ganzzahlig). Bei
// Ringscheiben wird eine Methode verworfen.
func (s *Store) normalizeGlueckDiscipline(ctx context.Context, d *DisciplineFull) error {
	var no *int
	if err := s.pool.QueryRow(ctx, `SELECT glueck_no FROM targets WHERE id=$1::uuid`, d.TargetID).Scan(&no); err != nil {
		return err
	}
	if glueckByNo(no) == nil {
		d.GlueckWertung = ""
		return nil
	}
	if d.GlueckWertung != "" && !ValidGlueckMethod(d.GlueckWertung) {
		return errBadRequest("unbekannte Wertungsmethode: " + d.GlueckWertung)
	}
	d.DecimalScoring = false
	return nil
}
