// ============================================================================
// discipline_parts.go – Disziplinen aus mehreren Teilen (migrations/115).
//
// Beispiel 2.17 LP-Mehrkampf: Teil 1 Praezision (LP-Scheibe, 5 Probe, 4×5
// Wertung, je Serie 150 s), Teil 2 Schnellfeuer (Scheibe 8, 5 Probe, 4×5
// Wertung im Takt 7 s Pause / 3 s Feuer je Schuss). Ein Start bleibt EINE
// Session: der Stand-PC schiesst die Teile nacheinander (je Teil Probe, dann
// Wertung), wechselt dazwischen Scheibe und Wertung und vermerkt am Schuss
// den Teil (shots.part_no). Seriennummern laufen ueber alle Teile durch,
// Gesamt = Summe aller Wertungsschuesse - Ergebnislisten, PDF und Gleichstand
// brauchen deshalb keinen Sonderfall.
//
// Serienmodus je Teil ("Serie starten" durch den Schuetzen am Stand-PC oder
// zentral in der Standsteuerung, siehe StartSeries):
//
//	praezision    je Serie series_time_s Sekunden ab dem Start
//	schnellfeuer  je Schuss sf_pause_s Pause, dann sf_window_s Feuer
//
// Bei Zeitmodus "hard" wertet der Stand-PC Schuesse ausserhalb der Zeit
// nicht, sonst nur Signal (standpc/series.go).
// ============================================================================
package main

import (
	"context"
	"encoding/json"
	"fmt"
	"strings"
)

// DisciplinePart: ein Teil einer mehrteiligen Disziplin.
type DisciplinePart struct {
	Name           string `json:"name"`
	TargetID       string `json:"target_id"`
	TrialShots     int    `json:"trial_shots"`
	ScoringShots   int    `json:"scoring_shots"`
	ShotsPerSeries int    `json:"shots_per_series"`
	SeriesMode     string `json:"series_mode"` // "" | praezision | schnellfeuer
	SeriesTimeS    int    `json:"series_time_s"`
	SFPauseS       int    `json:"sf_pause_s"`
	SFWindowS      int    `json:"sf_window_s"`
}

// normalizeParts prueft die Teile und leitet die Kopfwerte der Disziplin ab
// (Scheibe = erster Teil, Wertungsschuesse = Summe, Serienlaenge = erster
// Teil). Weniger als zwei Teile = einteilige Disziplin (nil).
func normalizeParts(d *DisciplineFull) error {
	if len(d.Parts) == 0 {
		d.Parts = nil
		return nil
	}
	if len(d.Parts) < 2 {
		return errBadRequest("Eine mehrteilige Disziplin braucht mindestens zwei Teile")
	}
	sum := 0
	for i := range d.Parts {
		p := &d.Parts[i]
		p.Name = strings.TrimSpace(p.Name)
		if p.Name == "" {
			p.Name = fmt.Sprintf("Teil %d", i+1)
		}
		if p.TargetID == "" {
			return errBadRequest(p.Name + ": Scheibe fehlt")
		}
		if p.ScoringShots <= 0 {
			return errBadRequest(p.Name + ": Wertungsschüsse fehlen")
		}
		if p.TrialShots < 0 {
			p.TrialShots = 0
		}
		if p.ShotsPerSeries <= 0 {
			p.ShotsPerSeries = 10
		}
		switch p.SeriesMode {
		case "":
		case "praezision":
			if p.SeriesTimeS <= 0 {
				return errBadRequest(p.Name + ": Serienzeit fehlt")
			}
		case "schnellfeuer":
			if p.SFPauseS <= 0 || p.SFWindowS <= 0 {
				return errBadRequest(p.Name + ": Pause und Feuerzeit fehlen")
			}
		default:
			return errBadRequest(p.Name + ": unbekannter Serienmodus")
		}
		sum += p.ScoringShots
	}
	d.TargetID = d.Parts[0].TargetID
	d.MatchShotCount = sum
	d.ShotsPerSeries = d.Parts[0].ShotsPerSeries
	return nil
}

func partsJSON(parts []DisciplinePart) any {
	if len(parts) == 0 {
		return nil
	}
	b, _ := json.Marshal(parts)
	return string(b)
}

// currentPart: Teil (0-basiert), in dem eine Session gerade steht - nach
// den gueltigen Wertungsschuessen; ist ein Teil voll, beginnt der naechste.
func currentPart(parts []DisciplinePart, matchShots int) int {
	cum := 0
	for i, p := range parts {
		cum += p.ScoringShots
		if matchShots < cum {
			return i
		}
	}
	return len(parts) - 1
}

// sessionPartsInfo: Teile einer Session fuer den Stand-PC (mit Stand-PC-
// Scheibennummer) und Zaehler des aktuellen Teils.
type sessionPartsInfo struct {
	Parts       []map[string]any
	PartNo      int // 1-basiert
	ProbeInPart int // gueltige Probeschuesse im aktuellen Teil
}

func (s *Store) loadSessionParts(ctx context.Context, sessionID string, raw []byte, matchShots int) (*sessionPartsInfo, error) {
	var parts []DisciplinePart
	if len(raw) == 0 || json.Unmarshal(raw, &parts) != nil || len(parts) < 2 {
		return nil, nil
	}
	info := &sessionPartsInfo{PartNo: currentPart(parts, matchShots) + 1}
	for _, p := range parts {
		var name string
		var glueckNo *int
		_ = s.pool.QueryRow(ctx, `SELECT name, glueck_no FROM targets WHERE id = $1::uuid`, p.TargetID).Scan(&name, &glueckNo)
		no, _ := matchTargetNoByName(name)
		if g := glueckByNo(glueckNo); g != nil {
			no = g.No
		}
		info.Parts = append(info.Parts, map[string]any{
			"name": p.Name, "target_no": no, "target_name": name,
			"trial_shots": p.TrialShots, "scoring_shots": p.ScoringShots,
			"shots_per_series": p.ShotsPerSeries, "series_mode": p.SeriesMode,
			"series_time_s": p.SeriesTimeS, "sf_pause_s": p.SFPauseS, "sf_window_s": p.SFWindowS,
		})
	}
	_ = s.pool.QueryRow(ctx, `SELECT COUNT(*) FROM shots WHERE session_id = $1::uuid
		AND kind = 'sighting' AND status = 'valid' AND COALESCE(part_no, 1) = $2`,
		sessionID, info.PartNo).Scan(&info.ProbeInPart)
	return info, nil
}

// StartSeries: "Serie starten" (Standsteuerung) fuer die aktive Session
// eines Stands - der Stand-PC beginnt die Serienzeit bzw. den
// Schnellfeuer-Takt.
func (s *Store) StartSeries(ctx context.Context, laneNo int) error {
	tag, err := s.pool.Exec(ctx, `
		UPDATE sessions se SET series_start_at = now(), series_seq = series_seq + 1
		FROM lanes l, disciplines d
		WHERE l.id = se.lane_id AND l.lane_no = $1 AND d.id = se.discipline_id
		  AND d.parts IS NOT NULL
		  AND se.status IN ('assigned','sighting','match','paused')`, laneNo)
	if err != nil {
		return err
	}
	if tag.RowsAffected() == 0 {
		return errBadRequest(fmt.Sprintf("Stand %d: kein Start mit Serien-Modus", laneNo))
	}
	return nil
}

// setMatchPart: Wertungsfreigabe (Standsteuerung) bei einer mehrteiligen
// Disziplin gilt fuer den Teil, in dem die Session gerade steht.
func (s *Store) setMatchPart(ctx context.Context, sessionID string) {
	var raw []byte
	var matchShots int
	if err := s.pool.QueryRow(ctx, `SELECT d.parts,
		       (SELECT COUNT(*) FROM shots WHERE session_id = se.id AND kind = 'match' AND status = 'valid')
		FROM sessions se JOIN disciplines d ON d.id = se.discipline_id WHERE se.id = $1::uuid`,
		sessionID).Scan(&raw, &matchShots); err != nil || len(raw) == 0 {
		return
	}
	var parts []DisciplinePart
	if json.Unmarshal(raw, &parts) != nil || len(parts) < 2 {
		return
	}
	_, _ = s.pool.Exec(ctx, `UPDATE sessions SET match_part = $2 WHERE id = $1::uuid`,
		sessionID, currentPart(parts, matchShots)+1)
}

// ── Scheibe je Schuss ────────────────────────────────────────────────────

// sessionPartTargets: Scheiben der Teile einer Session (nil = einteilig).
func (s *Store) sessionPartTargets(ctx context.Context, sessionID string) []DisciplinePart {
	var raw []byte
	if err := s.pool.QueryRow(ctx, `SELECT d.parts FROM sessions se JOIN disciplines d ON d.id = se.discipline_id
		WHERE se.id = $1::uuid`, sessionID).Scan(&raw); err != nil || len(raw) == 0 {
		return nil
	}
	var parts []DisciplinePart
	if json.Unmarshal(raw, &parts) != nil || len(parts) < 2 {
		return nil
	}
	return parts
}

// shotScorers: Wertung eines Schusses mit der Scheibe seines Teils bzw.
// Probe-/Wertungsscheibe (Neuberechnung im Simulator, Korrektur,
// Bandkontrolle, Export).
type shotScorers struct {
	match, sighting *Scorer
	parts           []*Scorer
}

func (s *Store) loadShotScorers(ctx context.Context, sessionID string) (*shotScorers, error) {
	targetID, sightingTargetID, _, _, err := s.SessionTargets(ctx, sessionID)
	if err != nil {
		return nil, err
	}
	mt, err := s.LoadSessionTargetDef(ctx, sessionID, targetID)
	if err != nil {
		return nil, err
	}
	sc := &shotScorers{match: NewScorer(mt)}
	sc.sighting = sc.match
	if sightingTargetID != "" {
		st, err := s.LoadSessionTargetDef(ctx, sessionID, sightingTargetID)
		if err != nil {
			return nil, err
		}
		sc.sighting = NewScorer(st)
	}
	for _, p := range s.sessionPartTargets(ctx, sessionID) {
		t, err := s.LoadSessionTargetDef(ctx, sessionID, p.TargetID)
		if err != nil {
			return nil, err
		}
		sc.parts = append(sc.parts, NewScorer(t))
	}
	return sc, nil
}

// For: Scorer fuer einen Schuss (kind sighting|match, partNo 0 = einteilig).
func (x *shotScorers) For(kind string, partNo int) *Scorer {
	if len(x.parts) > 0 {
		if partNo < 1 {
			partNo = 1
		}
		if partNo <= len(x.parts) {
			return x.parts[partNo-1]
		}
	}
	if kind == "sighting" {
		return x.sighting
	}
	return x.match
}

// shotPartNos: Teil je Schuss (shot_no -> part_no) einer Session.
func (s *Store) shotPartNos(ctx context.Context, sessionID string) map[int]int {
	out := map[int]int{}
	rows, err := s.pool.Query(ctx, `SELECT shot_no, COALESCE(part_no, 0) FROM shots WHERE session_id = $1::uuid`, sessionID)
	if err != nil {
		return out
	}
	defer rows.Close()
	for rows.Next() {
		var no, p int
		if rows.Scan(&no, &p) == nil {
			out[no] = p
		}
	}
	return out
}
