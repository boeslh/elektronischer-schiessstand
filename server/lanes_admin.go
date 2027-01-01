package main

// lanes_admin.go: Staende hinzufuegen/loeschen (Einstellungen → Stände, nur Admin).
//
//   - Ein Stand ist eine Zeile in lanes. Loeschen setzt active=false: die
//     Ergebnisse verweisen weiter auf den Stand, er verschwindet aber aus allen
//     Listen (ListLanes). Erneutes Hinzufuegen derselben Nummer reaktiviert ihn.
//   - Lokale Stand-PCs (auf diesem Rechner, 127.0.0.1) laufen als systemd-
//     Dienst. Anlegen/Entfernen braucht root - der Server legt dafuer einen
//     Auftrag in lanectlDir ab, schiessstand-lanectl.path startet
//     standpc/lanectl/schiessstand-lanectl.sh (gleiches Muster wie die
//     Update-Kachel). Ergebnis in status.json.

import (
	"crypto/rand"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"net/url"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"strconv"
	"strings"
	"time"
)

const lanectlDir = "/var/lib/schiessstand-lanectl"

func laneUnitName(no int) string {
	if no == 1 {
		return "schiessstand-standpc"
	}
	return fmt.Sprintf("schiessstand-standpc-lane%02d", no)
}

func laneUnitExists(no int) bool {
	_, err := os.Stat("/etc/systemd/system/" + laneUnitName(no) + ".service")
	return err == nil
}

func laneUnitState(no int) string {
	if !laneUnitExists(no) {
		return ""
	}
	out, _ := exec.Command("systemctl", "is-active", laneUnitName(no)+".service").Output()
	return strings.TrimSpace(string(out))
}

// lanectlAvailable: Hilfsdienst eingerichtet (Verzeichnis vorhanden und beschreibbar).
func lanectlAvailable() bool {
	f, err := os.CreateTemp(lanectlDir, ".probe-*")
	if err != nil {
		return false
	}
	f.Close()
	os.Remove(f.Name())
	return true
}

// lanectlPending: Auftrag wartet (request) oder laeuft noch (status.json
// "running", das Skript entfernt den Auftrag gleich zu Beginn).
func lanectlPending() bool {
	if _, err := os.Stat(filepath.Join(lanectlDir, "request")); err == nil {
		return true
	}
	st := lanectlStatus()
	if st == nil || st["state"] != "running" {
		return false
	}
	at, err := time.Parse(time.RFC3339Nano, fmt.Sprint(st["at"]))
	return err == nil && time.Since(at) < 10*time.Minute
}

func lanectlStatus() map[string]any {
	b, err := os.ReadFile(filepath.Join(lanectlDir, "status.json"))
	if err != nil {
		return nil
	}
	var m map[string]any
	if json.Unmarshal(b, &m) != nil {
		return nil
	}
	return m
}

type lanectlRequest struct {
	ID        string `json:"id"`
	Action    string `json:"action"`
	Lane      int    `json:"lane"`
	Transport string `json:"transport,omitempty"`
	Adapter   string `json:"adapter,omitempty"`
	Unit      string `json:"unit,omitempty"` // enable/disable/restart (dienste_admin.go)
}

func lanectlSubmit(req lanectlRequest) (string, error) {
	if !lanectlAvailable() {
		return "", errors.New("Hilfsdienst für lokale Stand-PC-Dienste ist nicht eingerichtet (install.sh ausführen)")
	}
	if lanectlPending() {
		return "", &httpError{code: http.StatusConflict, msg: "Es läuft bereits ein Auftrag für einen lokalen Dienst – bitte kurz warten"}
	}
	buf := make([]byte, 8)
	_, _ = rand.Read(buf)
	req.ID = hex.EncodeToString(buf)
	data, _ := json.Marshal(req)
	tmp := filepath.Join(lanectlDir, ".request.tmp")
	if err := os.WriteFile(tmp, data, 0o660); err != nil {
		return "", err
	}
	return req.ID, os.Rename(tmp, filepath.Join(lanectlDir, "request"))
}

func isLocalURL(u string) bool {
	p, err := url.Parse(u)
	if err != nil {
		return false
	}
	h := p.Hostname()
	return h == "127.0.0.1" || h == "localhost" || h == "::1"
}

type laneAdminRow struct {
	LaneNo     int    `json:"lane_no"`
	Name       string `json:"name"`
	StandPCURL string `json:"standpc_url"`
	Online     bool   `json:"online"`
	Lokal      bool   `json:"lokal"`  // URL auf diesem Rechner oder lokaler Dienst vorhanden
	Dienst     string `json:"dienst"` // systemctl is-active ("" = kein lokaler Dienst)
	DienstName string `json:"dienst_name,omitempty"`
	Belegt     bool   `json:"belegt"` // laufender Durchgang
	Sessions   int    `json:"sessions"`
}

// GET /api/lane-admin
func (a *APIServer) getLaneAdmin(w http.ResponseWriter, r *http.Request) (any, error) {
	rows, err := a.store.pool.Query(r.Context(), `
		SELECT l.lane_no, COALESCE(l.name,''), l.standpc_url,
		       EXISTS (SELECT 1 FROM sessions s WHERE s.lane_id = l.id
		               AND s.status IN ('assigned','sighting','match','paused')),
		       (SELECT count(*) FROM sessions s WHERE s.lane_id = l.id)
		FROM lanes l WHERE l.active AND NOT l.virtual ORDER BY l.lane_no`)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := []laneAdminRow{}
	for rows.Next() {
		var z laneAdminRow
		if err := rows.Scan(&z.LaneNo, &z.Name, &z.StandPCURL, &z.Belegt, &z.Sessions); err != nil {
			return nil, err
		}
		if v, ok := a.liveStates.Load(z.LaneNo); ok {
			z.Online = time.Since(v.(LaneLiveState).LastSeenAt) < 15*time.Second
		}
		z.Dienst = laneUnitState(z.LaneNo)
		if z.Dienst != "" {
			z.DienstName = laneUnitName(z.LaneNo)
		}
		z.Lokal = z.Dienst != "" || isLocalURL(z.StandPCURL)
		out = append(out, z)
	}
	if err := rows.Err(); err != nil {
		return nil, err
	}
	return map[string]any{"staende": out, "hilfsdienst": lanectlAvailable(),
		"auftrag_laeuft": lanectlPending(), "letzter_auftrag": lanectlStatus()}, nil
}

var reAdapterAddr = regexp.MustCompile(`^[A-Za-z0-9.-]{1,253}:[0-9]{1,5}$`)

// POST /api/lane-admin {lane_no, name, dienst, transport, adapter}
func (a *APIServer) postLaneAdmin(w http.ResponseWriter, r *http.Request) (any, error) {
	body, err := decodeBody[struct {
		LaneNo    int    `json:"lane_no"`
		Name      string `json:"name"`
		Dienst    bool   `json:"dienst"` // lokalen Stand-PC-Dienst einrichten
		Transport string `json:"transport"`
		Adapter   string `json:"adapter"`
	}](r)
	if err != nil {
		return nil, errBadRequest("ungültiger Body")
	}
	if body.LaneNo < 1 || body.LaneNo > 99 {
		return nil, errBadRequest("Standnummer 1–99")
	}
	body.Name = strings.TrimSpace(body.Name)
	body.Adapter = strings.TrimSpace(body.Adapter)
	switch body.Transport {
	case "", "tcp", "adapter", "tcp+adapter", "serial", "both":
	default:
		return nil, errBadRequest("ungültige Anbindung")
	}
	if body.Adapter != "" && !reAdapterAddr.MatchString(body.Adapter) {
		return nil, errBadRequest("Adapter-Adresse als HOST:PORT angeben, z. B. 192.168.9.75:1000")
	}
	if (body.Transport == "adapter" || body.Transport == "tcp+adapter") && body.Adapter == "" {
		return nil, errBadRequest("Für diese Anbindung wird die Adapter-Adresse benötigt")
	}
	ctx := r.Context()
	if body.Dienst {
		if !lanectlAvailable() {
			return nil, errBadRequest("Hilfsdienst für lokale Stand-PC-Dienste ist nicht eingerichtet (install.sh ausführen)")
		}
		if laneUnitExists(body.LaneNo) {
			return nil, errBadRequest(fmt.Sprintf("Für Stand %d gibt es bereits einen lokalen Dienst", body.LaneNo))
		}
		// vor dem Anlegen pruefen, sonst steht der Stand ohne Dienst in der Liste
		if lanectlPending() {
			return nil, &httpError{code: http.StatusConflict, msg: "Es läuft bereits ein Auftrag für einen lokalen Stand-PC-Dienst – bitte kurz warten"}
		}
	}

	var virtual, warAktiv bool
	var existiert bool
	err = a.store.pool.QueryRow(ctx, `SELECT virtual, active FROM lanes WHERE lane_no=$1`, body.LaneNo).Scan(&virtual, &warAktiv)
	existiert = err == nil
	if existiert && virtual {
		return nil, errBadRequest("Diese Nummer ist ein virtueller Stand")
	}
	if existiert && warAktiv && !body.Dienst {
		return nil, errBadRequest(fmt.Sprintf("Stand %d gibt es bereits", body.LaneNo))
	}
	url := ""
	if body.Dienst {
		url = fmt.Sprintf("http://127.0.0.1:%d", 9000+body.LaneNo)
	}
	if _, err := a.store.pool.Exec(ctx, `
		INSERT INTO lanes (lane_no, name, standpc_url) VALUES ($1, NULLIF($2,''), $3)
		ON CONFLICT (lane_no) DO UPDATE SET active = true,
		  name = COALESCE(NULLIF($2,''), lanes.name),
		  standpc_url = CASE WHEN $3 <> '' THEN $3 ELSE lanes.standpc_url END`,
		body.LaneNo, body.Name, url); err != nil {
		return nil, err
	}

	res := map[string]any{"lane_no": body.LaneNo, "reaktiviert": existiert && !warAktiv}
	details := map[string]any{"lane_no": body.LaneNo, "name": body.Name, "reaktiviert": existiert && !warAktiv}
	if body.Dienst {
		id, err := lanectlSubmit(lanectlRequest{Action: "create", Lane: body.LaneNo,
			Transport: body.Transport, Adapter: body.Adapter})
		if err != nil {
			return nil, fmt.Errorf("Stand %d angelegt, aber der lokale Dienst konnte nicht beauftragt werden: %w", body.LaneNo, err)
		}
		res["auftrag"] = id
		details["dienst"] = laneUnitName(body.LaneNo)
		details["anbindung"] = body.Transport
		details["adapter"] = body.Adapter
	}
	a.auditAfterDelete(ctx, "lane_added", details)
	return res, nil
}

// DELETE /api/lane-admin/{no}?dienst=0|1 (Standard 1: lokalen Dienst mit entfernen)
func (a *APIServer) deleteLaneAdmin(w http.ResponseWriter, r *http.Request) (any, error) {
	no, err := strconv.Atoi(r.PathValue("no"))
	if err != nil || no < 1 || no > 99 {
		return nil, errBadRequest("Standnummer 1–99")
	}
	ctx := r.Context()
	var laneID, url string
	var virtual, belegt bool
	if err := a.store.pool.QueryRow(ctx, `
		SELECT id, virtual, standpc_url,
		       EXISTS (SELECT 1 FROM sessions s WHERE s.lane_id = l.id
		               AND s.status IN ('assigned','sighting','match','paused'))
		FROM lanes l WHERE lane_no=$1 AND active`, no).Scan(&laneID, &virtual, &url, &belegt); err != nil {
		return nil, &httpError{code: http.StatusNotFound, msg: fmt.Sprintf("Stand %d nicht gefunden", no)}
	}
	if virtual {
		return nil, errBadRequest("Virtuelle Stände können hier nicht gelöscht werden")
	}
	if belegt {
		return nil, errBadRequest(fmt.Sprintf("Auf Stand %d läuft noch ein Durchgang – erst freigeben, dann löschen", no))
	}
	dienstEntfernen := r.URL.Query().Get("dienst") != "0" && laneUnitExists(no)
	if dienstEntfernen && !lanectlAvailable() {
		return nil, errBadRequest("Hilfsdienst für lokale Stand-PC-Dienste ist nicht eingerichtet – Dienst kann nicht entfernt werden")
	}

	tx, err := a.store.pool.Begin(ctx)
	if err != nil {
		return nil, err
	}
	defer tx.Rollback(ctx)
	for _, q := range []string{
		`UPDATE lanes SET active = false, standpc_url = '', ui_locked = false WHERE id = $1`,
		`DELETE FROM ps_lane_pending WHERE lane_id = $1`,
		`DELETE FROM ps_lane_selfservice WHERE lane_id = $1`,
		`UPDATE starters SET planned_lane = NULL WHERE planned_lane = $1`,
	} {
		if _, err := tx.Exec(ctx, q, laneID); err != nil {
			return nil, err
		}
	}
	details := map[string]any{"lane_no": no, "standpc_url": url}
	res := map[string]any{"lane_no": no}
	if dienstEntfernen {
		id, err := lanectlSubmit(lanectlRequest{Action: "delete", Lane: no})
		if err != nil {
			return nil, err
		}
		res["auftrag"] = id
		details["dienst"] = laneUnitName(no)
	}
	if err := writeAudit(ctx, tx, auditEntry{Action: "lane_removed", Details: details}); err != nil {
		return nil, err
	}
	if err := tx.Commit(ctx); err != nil {
		return nil, err
	}
	a.liveStates.Delete(no)
	return res, nil
}
