package main

// dienste.go: GET /api/dienste - Schnellzugriffe in der Kopfzeile der
// Hauptseite (Stand-PC-Anzeigen als Auswahlliste, Preisanzeige,
// Wertmaschinen). Ports wie nginx-einrichten.sh aus /etc/schiessstand/*.json;
// kommt die Anfrage ueber nginx (https-/Pfad-Zugang), werden die Pfade
// /standNN/, /preisanzeige/, /wertmaschine/ verlinkt, sonst Host:Port.

import (
	"encoding/json"
	"fmt"
	"net"
	"net/http"
	"net/url"
	"os"
	"path/filepath"
	"regexp"
	"sort"
	"strconv"
	"strings"
	"time"
)

var dienstePaths = struct{ etc, nginx, units string }{
	"/etc/schiessstand", tlsNginxOn, "/etc/systemd/system",
}

type dienstStand struct {
	No     int    `json:"no"`
	Name   string `json:"name,omitempty"`
	URL    string `json:"url"`
	Online bool   `json:"online"`
	Belegt bool   `json:"belegt"`
	Frame  string `json:"frame,omitempty"`
}

type dienstAnzeige struct {
	ID   int    `json:"id"`
	Name string `json:"name"`
	Typ  string `json:"typ"`
	Info string `json:"info,omitempty"` // Preisschiessen-Slot: Kiosk und Preisschiessen
	URL  string `json:"url"`
}

type dienstLink struct {
	Key    string `json:"key"`
	Name   string `json:"name"`
	Icon   string `json:"icon"`
	URL    string `json:"url"`
	Online bool   `json:"online"`
}

// dienstPort: Port aus einem Listen-Wert wie ":8091" oder "0.0.0.0:8092".
func dienstPort(listen string) int {
	listen = strings.TrimSpace(listen)
	if i := strings.LastIndex(listen, ":"); i >= 0 {
		listen = listen[i+1:]
	}
	p, err := strconv.Atoi(listen)
	if err != nil || p < 1 || p > 65535 {
		return 0
	}
	return p
}

func dienstJSONPort(file, key string) int {
	b, err := os.ReadFile(file)
	if err != nil {
		return 0
	}
	var m map[string]any
	if json.Unmarshal(b, &m) != nil {
		return 0
	}
	s, _ := m[key].(string)
	return dienstPort(s)
}

func dienstErreichbar(port int) bool {
	c, err := net.DialTimeout("tcp", fmt.Sprintf("127.0.0.1:%d", port), 300*time.Millisecond)
	if err != nil {
		return false
	}
	c.Close()
	return true
}

var nginxPfadRe = regexp.MustCompile(`location \^~ (/[a-z0-9]+)/ \{`)

// nginxPfade: im nginx-Zugang eingerichtete Pfade ("/stand01", "/preisanzeige", …).
func nginxPfade() map[string]bool {
	out := map[string]bool{}
	b, err := os.ReadFile(dienstePaths.nginx)
	if err != nil {
		return out
	}
	for _, m := range nginxPfadRe.FindAllStringSubmatch(string(b), -1) {
		out[m[1]] = true
	}
	return out
}

// ueberNginx: Anfrage kam ueber den lokalen nginx (setzt X-Forwarded-Proto).
func ueberNginx(r *http.Request) bool {
	host, _, err := net.SplitHostPort(r.RemoteAddr)
	if err != nil {
		return false
	}
	ip := net.ParseIP(strings.TrimPrefix(host, "::ffff:"))
	return ip != nil && ip.IsLoopback() && r.Header.Get("X-Forwarded-Proto") != ""
}

// anfrageHost: Hostname, unter dem der Browser den Server erreicht (ohne Port).
func anfrageHost(r *http.Request) string {
	h := r.Host
	if hh, _, err := net.SplitHostPort(h); err == nil {
		h = hh
	}
	if strings.Contains(h, ":") {
		h = "[" + h + "]"
	}
	return h
}

func (a *APIServer) getDienste(w http.ResponseWriter, r *http.Request) (any, error) {
	viaNginx := ueberNginx(r)
	pfade := map[string]bool{}
	if viaNginx {
		pfade = nginxPfade()
	}
	host := anfrageHost(r)
	link := func(pfad string, port int) string {
		if pfade[pfad] {
			return pfad + "/"
		}
		return fmt.Sprintf("http://%s:%d/", host, port)
	}

	var dienste []dienstLink
	anzeigen := []dienstAnzeige{}
	if _, err := os.Stat(filepath.Join(dienstePaths.units, "schiessstand-preisanzeige.service")); err == nil {
		if p := dienstJSONPort(filepath.Join(dienstePaths.etc, "preisanzeige.json"), "listen_addr"); p > 0 {
			basis := link("/preisanzeige", p)
			dienste = append(dienste, dienstLink{Key: "preisanzeige", Name: "Preisanzeige", Icon: "🏆",
				URL: basis, Online: dienstErreichbar(p)})
			// Preisschiessen-Slots: welcher Kiosk welches Preisschiessens
			psNamen := map[string]string{}
			aktuell := ""
			rows, err := a.store.pool.Query(r.Context(), `SELECT id::text, name, aktuell FROM preisschiessen`)
			if err != nil {
				return nil, err
			}
			for rows.Next() {
				var id, name string
				var akt bool
				if err := rows.Scan(&id, &name, &akt); err != nil {
					rows.Close()
					return nil, err
				}
				psNamen[id] = name
				if akt {
					aktuell = name
				}
			}
			rows.Close()
			// Anzeige-Slots (Kachel Anzeigen) liefert der Preisanzeige-Dienst aus
			slots, err := a.store.ListAnzeigeSlots(r.Context())
			if err != nil {
				return nil, err
			}
			for _, sl := range slots {
				da := dienstAnzeige{ID: sl.ID, Name: sl.Name, Typ: sl.Type,
					URL: fmt.Sprintf("%sanzeige/%d", basis, sl.ID)}
				if sl.Type == "preisschiessen" {
					var pp struct {
						PS    string `json:"preisschiessen_id"`
						Kiosk int    `json:"kiosk"`
					}
					_ = json.Unmarshal(sl.Params, &pp)
					k := 1
					if pp.Kiosk == 2 {
						k = 2
					}
					switch {
					case pp.PS == "aktuell" && aktuell != "":
						da.Info = fmt.Sprintf("Kiosk %d · aktuell: %s", k, aktuell)
					case pp.PS == "aktuell":
						da.Info = fmt.Sprintf("Kiosk %d · kein Preisschießen aktuell markiert", k)
					case psNamen[pp.PS] != "":
						da.Info = fmt.Sprintf("Kiosk %d · %s", k, psNamen[pp.PS])
					case pp.PS != "":
						da.Info = fmt.Sprintf("Kiosk %d · Preisschießen gelöscht", k)
					default:
						da.Info = "kein Preisschießen gewählt"
					}
				}
				anzeigen = append(anzeigen, da)
			}
		}
	}
	type wm struct{ n, port int }
	var wms []wm
	if p := dienstJSONPort(filepath.Join(dienstePaths.etc, "wertmaschine.json"), "http_listen"); p > 0 {
		wms = append(wms, wm{1, p})
	}
	files, _ := filepath.Glob(filepath.Join(dienstePaths.etc, "wertmaschine-*.json"))
	for _, f := range files {
		n, err := strconv.Atoi(strings.TrimSuffix(strings.TrimPrefix(filepath.Base(f), "wertmaschine-"), ".json"))
		if err != nil || n < 2 {
			continue
		}
		if p := dienstJSONPort(f, "http_listen"); p > 0 {
			wms = append(wms, wm{n, p})
		}
	}
	sort.Slice(wms, func(i, j int) bool { return wms[i].n < wms[j].n })
	for _, m := range wms {
		name, pfad := "Wertmaschine", "/wertmaschine"
		if m.n > 1 {
			name, pfad = fmt.Sprintf("Wertmaschine %d", m.n), fmt.Sprintf("/wertmaschine%d", m.n)
		}
		dienste = append(dienste, dienstLink{Key: strings.TrimPrefix(pfad, "/"), Name: name, Icon: "🖨",
			URL: link(pfad, m.port), Online: dienstErreichbar(m.port)})
	}

	lanes, err := a.store.ListLanes(r.Context())
	if err != nil {
		return nil, err
	}
	staende := []dienstStand{}
	for _, l := range lanes {
		if l.Virtual {
			continue
		}
		pfad := fmt.Sprintf("/stand%02d", l.LaneNo)
		u := ""
		switch {
		case pfade[pfad]:
			u = pfad + "/"
		case l.StandPCURL != "":
			u = strings.TrimRight(l.StandPCURL, "/") + "/"
			// lokale Stand-PCs (127.0.0.1/localhost) unter der Adresse des Servers
			if pu, err := url.Parse(u); err == nil {
				if h := pu.Hostname(); h == "localhost" || (net.ParseIP(h) != nil && net.ParseIP(h).IsLoopback()) {
					port := pu.Port()
					pu.Host = host
					if port != "" {
						pu.Host = host + ":" + port
					}
					u = pu.String()
				}
			}
		default:
			continue
		}
		st := dienstStand{No: l.LaneNo, Name: l.Name, URL: u, Belegt: l.SessionID != ""}
		if v, ok := a.liveStates.Load(l.LaneNo); ok {
			ls := v.(LaneLiveState)
			st.Online = time.Since(ls.LastSeenAt) < 10*time.Second
			st.Frame = laneFrameOf(ls)
		}
		staende = append(staende, st)
	}
	sort.Slice(staende, func(i, j int) bool { return staende[i].No < staende[j].No })
	return map[string]any{"staende": staende, "dienste": dienste, "anzeigen": anzeigen}, nil
}
