package main

// dienste_admin.go: Einstellungen → Dienste (nur Admin). Dienste der Anlage
// auf diesem Rechner ein-/ausschalten und neu starten: Preisanzeige,
// Wertmaschine(n), lokale Stand-PCs und nginx (https-Zugang).
//
//	GET  /api/dienst-admin  Zustand aller Dienste + Hilfsdienst/Auftrag
//	POST /api/dienst-admin  {"unit":"…","action":"enable|disable|restart","bestaetigt":bool}
//
// Der Server laeuft ohne root: Auftraege gehen an den Hilfsdienst
// schiessstand-lanectl (lanes_admin.go lanectlSubmit). Der Verwaltungsserver
// selbst ist nicht schaltbar. nginx abschalten, waehrend die Seite ueber nginx
// geoeffnet ist, sperrt den Browser aus - das verlangt "bestaetigt".

import (
	"fmt"
	"net/http"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"sort"
	"strconv"
	"strings"
)

var dienstAdminPaths = struct {
	units, nginxSite, nginxAus, nginxBin string
}{"/etc/systemd/system", "/etc/nginx/sites-available/schiessstand", "/etc/schiessstand/nginx-aus", "/usr/sbin/nginx"}

var dienstUnitRe = regexp.MustCompile(`^schiessstand-(preisanzeige|wertmaschine(-[0-9]{1,2})?|standpc(-lane[0-9]{2})?)$`)

type dienstAdminEintrag struct {
	Unit    string `json:"unit"`
	Name    string `json:"name"`
	Gruppe  string `json:"gruppe"` // anzeige | stand | nginx
	Lane    int    `json:"lane,omitempty"`
	Active  string `json:"active"`  // active, inactive, failed, activating …
	Enabled string `json:"enabled"` // enabled, disabled …
	Hinweis string `json:"hinweis,omitempty"`
}

// dienstUnits: installierte, schaltbare Dienste (ohne nginx).
func dienstUnits() []string {
	files, _ := filepath.Glob(filepath.Join(dienstAdminPaths.units, "schiessstand-*.service"))
	var out []string
	for _, f := range files {
		u := strings.TrimSuffix(filepath.Base(f), ".service")
		if dienstUnitRe.MatchString(u) {
			out = append(out, u)
		}
	}
	return out
}

// dienstZustand: ActiveState/UnitFileState aller Units mit einem systemctl-Aufruf.
var dienstZustand = func(units []string) map[string][2]string {
	out := map[string][2]string{}
	if len(units) == 0 {
		return out
	}
	args := []string{"show", "--property=Id,ActiveState,UnitFileState"}
	for _, u := range units {
		args = append(args, u+".service")
	}
	b, _ := exec.Command("systemctl", args...).Output()
	for _, block := range strings.Split(string(b), "\n\n") {
		var id, act, en string
		for _, l := range strings.Split(block, "\n") {
			k, v, _ := strings.Cut(l, "=")
			switch k {
			case "Id":
				id = strings.TrimSuffix(v, ".service")
			case "ActiveState":
				act = v
			case "UnitFileState":
				en = v
			}
		}
		if id != "" {
			out[id] = [2]string{act, en}
		}
	}
	return out
}

func dienstLaneNo(unit string) int {
	if unit == "schiessstand-standpc" {
		return 1
	}
	if n, err := strconv.Atoi(strings.TrimPrefix(unit, "schiessstand-standpc-lane")); err == nil {
		return n
	}
	return 0
}

func dienstExists(p string) bool { _, err := os.Stat(p); return err == nil }

func (a *APIServer) getDienstAdmin(w http.ResponseWriter, r *http.Request) (any, error) {
	units := dienstUnits()
	nginxInstalliert := dienstExists(dienstAdminPaths.nginxBin)
	abfrage := append([]string{}, units...)
	if nginxInstalliert {
		abfrage = append(abfrage, "nginx")
	}
	zust := dienstZustand(abfrage)

	laneNamen := map[int]string{}
	if lanes, err := a.store.ListLanes(r.Context()); err == nil {
		for _, l := range lanes {
			laneNamen[l.LaneNo] = l.Name
		}
	}
	liste := []dienstAdminEintrag{}
	for _, u := range units {
		e := dienstAdminEintrag{Unit: u, Active: zust[u][0], Enabled: zust[u][1]}
		switch {
		case u == "schiessstand-preisanzeige":
			e.Name, e.Gruppe = "Preisanzeige", "anzeige"
		case strings.HasPrefix(u, "schiessstand-wertmaschine"):
			e.Name, e.Gruppe = "Wertmaschine", "anzeige"
			if n := strings.TrimPrefix(u, "schiessstand-wertmaschine-"); n != u {
				e.Name = "Wertmaschine " + n
			}
		default:
			e.Lane = dienstLaneNo(u)
			e.Name, e.Gruppe = fmt.Sprintf("Stand-PC Stand %d", e.Lane), "stand"
			if nm := laneNamen[e.Lane]; nm != "" && nm != strconv.Itoa(e.Lane) {
				e.Name += " (" + nm + ")"
			}
			if _, ok := laneNamen[e.Lane]; !ok {
				e.Hinweis = "Stand gelöscht"
			}
		}
		liste = append(liste, e)
	}
	sort.SliceStable(liste, func(i, j int) bool {
		gi, gj := liste[i].Gruppe != "anzeige", liste[j].Gruppe != "anzeige"
		if gi != gj {
			return !gi
		}
		if liste[i].Lane != liste[j].Lane {
			return liste[i].Lane < liste[j].Lane
		}
		return liste[i].Unit < liste[j].Unit
	})

	eingerichtet := dienstExists(dienstAdminPaths.nginxSite)
	ng := dienstAdminEintrag{Unit: "nginx", Name: "nginx (https-Zugang)", Gruppe: "nginx"}
	switch {
	case nginxInstalliert:
		ng.Active, ng.Enabled = zust["nginx"][0], zust["nginx"][1]
		if !eingerichtet {
			ng.Hinweis = "https-Zugang noch nicht eingerichtet – Einschalten richtet ihn ein"
		}
	default:
		ng.Active, ng.Enabled = "inactive", "not-found"
		ng.Hinweis = "nicht installiert – Einschalten installiert nginx (braucht Internet) und richtet den https-Zugang ein"
	}
	if dienstExists(dienstAdminPaths.nginxAus) {
		ng.Hinweis = "über die Einstellungen abgeschaltet – startet auch nach Update/Neustart nicht"
	}
	liste = append(liste, ng)

	return map[string]any{
		"dienste":         liste,
		"ueber_nginx":     ueberNginx(r),
		"server_port":     dienstPort(a.listen),
		"hilfsdienst":     lanectlAvailable(),
		"auftrag_laeuft":  lanectlPending(),
		"letzter_auftrag": lanectlStatus(),
	}, nil
}

func (a *APIServer) postDienstAdmin(w http.ResponseWriter, r *http.Request) (any, error) {
	body, err := decodeBody[struct {
		Unit       string `json:"unit"`
		Action     string `json:"action"`
		Bestaetigt bool   `json:"bestaetigt"`
	}](r)
	if err != nil {
		return nil, errBadRequest("ungültiger Body")
	}
	switch body.Action {
	case "enable", "disable", "restart":
	default:
		return nil, errBadRequest("Aktion enable, disable oder restart")
	}
	if body.Unit == "nginx" {
		if body.Action != "enable" && !dienstExists(dienstAdminPaths.nginxBin) {
			return nil, errBadRequest("nginx ist nicht installiert")
		}
		if body.Action == "disable" && ueberNginx(r) && !body.Bestaetigt {
			return nil, &httpError{code: http.StatusConflict,
				msg: fmt.Sprintf("Diese Seite ist über nginx (https) geöffnet – nach dem Abschalten ist sie nur noch direkt über Port %d erreichbar. Bitte bestätigen.", dienstPort(a.listen))}
		}
	} else {
		if !dienstUnitRe.MatchString(body.Unit) {
			return nil, errBadRequest("unzulässiger Dienst")
		}
		if !dienstExists(filepath.Join(dienstAdminPaths.units, body.Unit+".service")) {
			return nil, &httpError{code: http.StatusNotFound, msg: "Dienst " + body.Unit + " ist nicht installiert"}
		}
	}
	id, err := lanectlSubmit(lanectlRequest{Action: body.Action, Unit: body.Unit})
	if err != nil {
		return nil, err
	}
	return map[string]any{"auftrag": id}, nil
}
