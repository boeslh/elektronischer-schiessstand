package main

// geraetetest.go: Verkabelungstest eines Stands (Einstellungen → Schießstände
// → „Test“). Der Stand-PC fuehrt den Test ueber seine Anbindung des
// Messrahmens aus (standpc/geraetetest.go), der Server reicht nur weiter.

import (
	"bytes"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"strconv"
	"strings"
	"time"
)

func (a *APIServer) geraetetestLaneURL(r *http.Request) (int, string, error) {
	no, err := strconv.Atoi(r.PathValue("no"))
	if err != nil || no < 1 {
		return 0, "", errBadRequest("ungültige Standnummer")
	}
	lanes, err := a.store.ListLanes(r.Context())
	if err != nil {
		return 0, "", err
	}
	for _, l := range lanes {
		if l.LaneNo == no {
			if l.StandPCURL == "" {
				return no, "", &httpError{code: http.StatusConflict, msg: fmt.Sprintf("Stand %d hat keine Stand-PC-Adresse", no)}
			}
			return no, strings.TrimRight(l.StandPCURL, "/"), nil
		}
	}
	return no, "", errNotFound(fmt.Sprintf("Stand %d gibt es nicht", no))
}

// geraetetestProxy: Anfrage an den Stand-PC weiterreichen, Antwort als JSON.
func (a *APIServer) geraetetestProxy(method, sub string) handlerFunc {
	return func(w http.ResponseWriter, r *http.Request) (any, error) {
		no, url, err := a.geraetetestLaneURL(r)
		if err != nil {
			return nil, err
		}
		var body []byte
		if method == http.MethodPost && sub == "" {
			// Start: nicht waehrend eines Durchgangs
			sess, err := a.store.ActiveSessionForLane(r.Context(), no)
			if err != nil {
				return nil, err
			}
			if sess != nil {
				return nil, &httpError{code: http.StatusConflict, msg: fmt.Sprintf("Auf Stand %d läuft ein Durchgang – zuerst freigeben", no)}
			}
			body, _ = io.ReadAll(io.LimitReader(r.Body, 4096))
		}
		target := url + "/api/geraetetest" + sub
		if q := r.URL.RawQuery; q != "" && method == http.MethodGet {
			target += "?" + q
		}
		req, err := http.NewRequestWithContext(r.Context(), method, target, bytes.NewReader(body))
		if err != nil {
			return nil, err
		}
		req.Header.Set("Content-Type", "application/json")
		resp, err := standpcHTTPClient(10 * time.Second).Do(req)
		if err != nil {
			return nil, &httpError{code: http.StatusBadGateway, msg: "Stand-PC nicht erreichbar: " + err.Error()}
		}
		defer resp.Body.Close()
		data, _ := io.ReadAll(io.LimitReader(resp.Body, 1<<20))
		if resp.StatusCode == http.StatusNotFound {
			return nil, &httpError{code: http.StatusBadGateway, msg: "Stand-PC kennt den Test noch nicht (Stand-PC aktualisieren)"}
		}
		if resp.StatusCode != http.StatusOK {
			code := resp.StatusCode
			if code < 400 || code >= 500 {
				code = http.StatusBadGateway
			}
			return nil, &httpError{code: code, msg: strings.TrimSpace(string(data))}
		}
		return json.RawMessage(data), nil
	}
}
