// ============================================================================
// api.go – REST-API der Standsteuerung
//
// Endpunkte:
//
//	Verwaltung (Browser-UI / Aufsicht):
//	  GET  /api/lanes                     Standuebersicht mit Belegung
//	  POST /api/lanes/init {"count":n}    Staende 1..n anlegen
//	  GET  /api/shooters?q=...            Schuetzensuche
//	  POST /api/shooters                  Schuetze anlegen
//	  GET  /api/disciplines               aktive Disziplinen
//	  POST /api/lanes/{no}/assign         Stand belegen {shooter_id?,discipline_id}
//	  POST /api/sessions/{id}/status      {"status":"sighting|match|paused|finished|aborted"}
//	  POST /api/sessions/{id}/shots/{no}/annul  {"actor":"...","reason":"..."}
//	  GET  /api/sessions/{id}/shots       Schussliste
//
//	Stand-PC-Schnittstelle:
//	  GET  /api/lanes/{no}/session        aktive Session + Kalibrierung
//	                                      (null wenn Stand frei)
//	Live:
//	  GET  /events                        SSE: jeder Schuss aller Staende
//
// ============================================================================
package main

import (
	"bytes"
	"context"
	"embed"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"log"
	"math"
	"net/http"
	"strconv"
	"sync"
	"time"

	"github.com/jackc/pgx/v5"
)

//go:embed web
var webFS embed.FS

type APIServer struct {
	store               *Store
	live                *LiveHub
	lanePush            *LanePushHub // Weckruf an die Stand-PCs (lane_push.go)
	listen              string
	dsn                 string // fuer pg_dump/pg_restore (Import/Export-Kachel, siehe backup.go)
	backupDir           string
	migrationsDir       string           // fuer ApplyPendingMigrations nach einem Full Restore, siehe backup.go/migrations.go
	liveStates          sync.Map         // key=laneNo(int) → LaneLiveState
	links               laneLinks        // Auftraege zur Anbindung der Messplatinen (lanelink.go)
	wertmaschinePSK     []byte           // siehe wertmaschine_auth.go
	standpcPSK          []byte           // SCHIESSSTAND_STANDPC_PSK, siehe standpc_auth.go
	standpcAuthOptional bool             // SCHIESSSTAND_STANDPC_AUTH=optional
	standpcAuth         standpcAuthState // zuletzt beobachtete Signatur je Stand
	spiele              *SpielEngine     // Kachel Spiele, siehe spiele.go
}

func NewAPIServer(store *Store, live *LiveHub, listen, dsn, backupDir, migrationsDir string, wertmaschinePSK []byte) *APIServer {
	a := &APIServer{store: store, live: live, listen: listen, dsn: dsn, backupDir: backupDir, migrationsDir: migrationsDir, wertmaschinePSK: wertmaschinePSK,
		spiele: NewSpielEngine(store)}
	a.linkInit()
	a.loadStandpcPSK()
	return a
}

func serveHTML(fsys fs.FS, name string) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		data, err := fs.ReadFile(fsys, name)
		if err != nil {
			http.Error(w, "not found", http.StatusNotFound)
			return
		}
		w.Header().Set("Content-Type", "text/html; charset=utf-8")
		w.Write(data)
	}
}

func (a *APIServer) Run(ctx context.Context) error {
	webSub, _ := fs.Sub(webFS, "web")
	mux := http.NewServeMux()

	mux.HandleFunc("GET /{$}", serveHTML(webSub, "index.html"))
	mux.HandleFunc("GET /lanes", a.serveHTMLGated(webSub, "lanes.html", "lanes"))
	mux.HandleFunc("GET /disciplines", a.serveHTMLGated(webSub, "disciplines.html", "disciplines"))
	mux.HandleFunc("GET /scheibendruck", a.serveHTMLGated(webSub, "scheibendruck.html", "disciplines"))

	// Kachel Spiele (spiele.go, spiel_*.go)
	go a.spiele.Run(ctx, a.live)
	mux.HandleFunc("GET /spiele", a.serveHTMLGated(webSub, "spiele.html", "spiele"))
	mux.HandleFunc("GET /spiele/anzeige/{id}", serveHTML(webSub, "spiel-anzeige.html"))
	mux.HandleFunc("GET /api/spiele/typen", a.h(a.spielTypen))
	mux.HandleFunc("GET /api/spiele", a.h(a.listSpiele))
	mux.HandleFunc("POST /api/spiele", a.h(a.createSpiel))
	mux.HandleFunc("GET /api/spiele/{id}", a.h(a.getSpiel))
	mux.HandleFunc("PUT /api/spiele/{id}", a.h(a.updateSpiel))
	mux.HandleFunc("DELETE /api/spiele/{id}", a.h(a.deleteSpiel))
	mux.HandleFunc("POST /api/spiele/{id}/start", a.h(a.spielAktion(a.spiele.Starten)))
	mux.HandleFunc("POST /api/spiele/{id}/abbrechen", a.h(a.spielAktion(a.spiele.Abbrechen)))
	mux.HandleFunc("POST /api/spiele/{id}/zuruecknehmen", a.h(a.spielAktion(a.spiele.Zuruecknehmen)))
	mux.HandleFunc("POST /api/spiele/{id}/werten", a.h(a.spielAktion(a.spiele.Werten)))
	mux.HandleFunc("POST /api/spiele/{id}/stand-anzeige", a.h(a.spielStandAnzeige))
	mux.HandleFunc("POST /api/spiele/{id}/unterbrechen", a.h(a.spielAktion(a.spiele.Unterbrechen)))
	mux.HandleFunc("POST /api/spiele/{id}/fortsetzen", a.h(a.spielFortsetzen))
	mux.HandleFunc("POST /api/spiele/{id}/spieler/{nr}/{aktion}", a.h(a.spielSpielerAktion))
	mux.HandleFunc("POST /api/spiele/{id}/anzeige", a.h(a.spielAnzeigeBelegen))
	mux.HandleFunc("POST /api/spiele/{id}/anzeige-freigeben", a.h(a.spielAktion(a.store.SpielAnzeigeFreigeben)))
	mux.HandleFunc("GET /api/spiele/{id}/anzeige.json", a.h(a.spielAnzeigeDaten))
	mux.HandleFunc("GET /api/lanes/{no}/spiel", a.h(a.laneSpiel))
	mux.HandleFunc("GET /settings", a.serveHTMLGated(webSub, "settings.html", "settings"))
	mux.Handle("GET /settings.js", http.FileServer(http.FS(webSub)))
	mux.Handle("GET /role.js", http.FileServer(http.FS(webSub)))
	mux.Handle("GET /glueck.js", http.FileServer(http.FS(webSub)))
	mux.Handle("GET /qr-ergebnis.js", http.FileServer(http.FS(webSub)))
	mux.Handle("GET /spiel.js", http.FileServer(http.FS(webSub)))
	mux.HandleFunc("GET /events", a.live.HandleSSE)

	mux.HandleFunc("GET /api/role", a.h(a.getRole))
	mux.HandleFunc("POST /api/role/switch", a.h(a.switchRole))
	mux.HandleFunc("GET /api/roles", a.h(a.listRoles))
	mux.HandleFunc("GET /api/roles/public", a.h(a.listRolesPublic))
	mux.HandleFunc("POST /api/roles", a.h(a.createRole))
	mux.HandleFunc("DELETE /api/roles/{key}", a.h(a.deleteRole))
	mux.HandleFunc("PUT /api/roles/{key}/tiles", a.h(a.setRoleTiles))
	mux.HandleFunc("PUT /api/roles/{key}/password", a.h(a.setRolePassword))
	mux.HandleFunc("PUT /api/roles/{key}/permissions", a.h(a.setRoleCorrection))
	mux.HandleFunc("PUT /api/roles/{key}/manage-preisschiessen", a.h(a.setRoleManagePreisschiessen))
	// Zertifikatsverwaltung (tls_admin.go), nur Admin
	mux.HandleFunc("GET /zertifikate", func(w http.ResponseWriter, r *http.Request) {
		if _, err := a.requireAdmin(w, r); err != nil {
			writeAccessDeniedPage(w, err)
			return
		}
		serveHTML(webSub, "zertifikate.html")(w, r)
	})
	mux.HandleFunc("GET /api/tls/warnung", a.h(a.getTLSWarnung))
	mux.HandleFunc("GET /api/tls/ca.crt", a.getTLSCA)
	mux.HandleFunc("GET /api/tls/status", a.h(a.getTLSStatus))
	mux.HandleFunc("POST /api/tls/auftrag", a.h(a.postTLSAuftrag))
	mux.HandleFunc("GET /benutzerverwaltung", func(w http.ResponseWriter, r *http.Request) {
		if _, err := a.requireAdmin(w, r); err != nil {
			writeAccessDeniedPage(w, err)
			return
		}
		serveHTML(webSub, "benutzerverwaltung.html")(w, r)
	})

	// Protokoll (protokoll.go): Anzeige mit Kachel, Bereinigung nur Admin
	mux.HandleFunc("GET /protokoll", a.serveHTMLGated(webSub, "protokoll.html", "protokoll"))
	mux.HandleFunc("GET /api/protokoll", a.h(a.withTile("protokoll", a.getProtokoll)))
	mux.HandleFunc("GET /api/protokoll.csv", a.getProtokollCSV)
	mux.HandleFunc("GET /api/protokoll/bereinigen", a.h(a.withAdmin(a.getProtokollBereinigen)))
	mux.HandleFunc("POST /api/protokoll/bereinigen", a.h(a.withAdmin(a.postProtokollBereinigen)))

	mux.HandleFunc("GET /api/admin/backups", a.h(a.listBackupsHandler))
	mux.HandleFunc("POST /api/admin/backups", a.h(a.createBackupHandler))
	mux.HandleFunc("GET /api/admin/backups/{filename}/download", a.downloadBackupHandler)
	mux.HandleFunc("PUT /api/admin/backups/{filename}/rename", a.h(a.renameBackupHandler))
	mux.HandleFunc("DELETE /api/admin/backups/{filename}", a.h(a.deleteBackupHandler))
	mux.HandleFunc("POST /api/admin/backups/{filename}/restore", a.h(a.restoreBackupHandler))
	mux.HandleFunc("POST /api/admin/restore-upload", a.h(a.restoreUploadHandler))
	mux.HandleFunc("POST /api/admin/backups/upload", a.h(a.uploadBackupHandler))
	mux.HandleFunc("POST /api/admin/export-selection", a.h(a.exportSelectionHandler))
	mux.HandleFunc("POST /api/admin/import-selection", a.h(a.importSelectionHandler))
	mux.HandleFunc("POST /api/admin/delete-selection", a.h(a.deleteSelectionHandler))
	mux.HandleFunc("POST /api/admin/factory-reset", a.h(a.factoryResetHandler))
	mux.HandleFunc("GET /update", func(w http.ResponseWriter, r *http.Request) {
		if _, err := a.requireAdmin(w, r); err != nil {
			writeAccessDeniedPage(w, err)
			return
		}
		serveHTML(webSub, "update.html")(w, r)
	})
	mux.HandleFunc("GET /api/update/status", a.h(a.getUpdateStatus))
	mux.HandleFunc("POST /api/update/start", a.h(a.postUpdateStart))
	mux.HandleFunc("POST /api/update/rollback", a.h(a.postUpdateRollback))
	mux.HandleFunc("POST /api/update/upload", a.h(a.postUpdateUpload))
	mux.HandleFunc("DELETE /api/update/upload", a.h(a.deleteUpdateUpload))
	mux.HandleFunc("POST /api/update/start-zip", a.h(a.postUpdateStartZip))
	mux.HandleFunc("GET /api/firmware/status", a.h(a.getFirmwareStatus))
	mux.HandleFunc("POST /api/firmware/build", a.h(a.postFirmwareBuild))
	mux.HandleFunc("POST /api/firmware/ota", a.h(a.postFirmwareOTA))
	mux.HandleFunc("GET /api/firmware/bin/{name}", a.getFirmwareBin)
	mux.HandleFunc("GET /api/firmware/images/{name}/zip", a.getFirmwareImageZip)
	mux.HandleFunc("POST /api/firmware/images/upload", a.h(a.postFirmwareImageUpload))
	mux.HandleFunc("DELETE /api/firmware/images/{name}", a.h(a.deleteFirmwareImage))
	mux.HandleFunc("GET /api/lanes/{no}/ota-job", a.h(a.standpcOnly(a.getLaneOTAJob)))
	mux.HandleFunc("POST /api/lanes/{no}/ota-status", a.h(a.standpcOnly(a.postLaneOTAStatus)))
	mux.HandleFunc("GET /import-export", func(w http.ResponseWriter, r *http.Request) {
		if _, err := a.requireAdmin(w, r); err != nil {
			writeAccessDeniedPage(w, err)
			return
		}
		serveHTML(webSub, "import-export.html")(w, r)
	})

	// Entwicklung: gleiche Berechtigung wie der Simulator (Kachel "simulator")
	mux.HandleFunc("GET /entwicklung", a.serveHTMLGated(webSub, "entwicklung.html", "simulator"))
	mux.HandleFunc("POST /api/admin/testdaten/generate", a.h(a.generateTestdatenHandler))
	mux.HandleFunc("POST /api/admin/testdaten/cleanup", a.h(a.cleanupTestdatenHandler))
	mux.HandleFunc("POST /api/admin/testdaten/bestand", a.h(a.generateBestandTestdatenHandler))
	mux.HandleFunc("GET /api/entwicklung/testschuesse", a.h(a.withTile("simulator", a.getTestschuesse)))
	mux.HandleFunc("POST /api/entwicklung/testschuesse", a.h(a.withTile("simulator", a.postTestschuesse)))
	mux.HandleFunc("POST /api/entwicklung/testschuesse/stop", a.h(a.withTile("simulator", a.postTestschuesseStop)))

	mux.HandleFunc("GET /api/wertmaschine/config", a.h(a.requireWertmaschinePSK(a.wertmaschineConfig)))
	mux.HandleFunc("GET /api/wertmaschine/preisschiessen-liste", a.h(a.requireWertmaschinePSK(a.wertmaschinePreisschiessenListe)))
	mux.HandleFunc("GET /api/wertmaschine/scheibe-lookup", a.h(a.requireWertmaschinePSK(a.wertmaschineScheibeLookup)))
	mux.HandleFunc("POST /api/wertmaschine/preisschiessen-scheibe", a.h(a.requireWertmaschinePSK(a.wertmaschinePreisschiessenScheibe)))
	mux.HandleFunc("POST /api/wertmaschine/rundenwettkampf", a.h(a.requireWertmaschinePSK(a.wertmaschineRundenwettkampf)))

	mux.HandleFunc("GET /api/lanes", a.h(a.listLanes))
	mux.HandleFunc("GET /api/dienste", a.h(a.getDienste))
	mux.HandleFunc("POST /api/lanes/init", a.h(a.initLanes))
	mux.HandleFunc("GET /api/lanes/{no}/session", a.h(a.laneSession))
	mux.HandleFunc("GET /api/lanes/{no}/events", a.laneEvents) // Weckruf-Verbindung (lane_push.go)
	mux.HandleFunc("PUT /api/lanes/{no}/livestate", a.h(a.standpcOnly(a.setLiveState)))
	// Staende hinzufuegen/loeschen (lanes_admin.go)
	mux.HandleFunc("GET /api/lane-admin", a.h(a.withAdmin(a.getLaneAdmin)))
	mux.HandleFunc("POST /api/lane-admin", a.h(a.withAdmin(a.postLaneAdmin)))
	mux.HandleFunc("DELETE /api/lane-admin/{no}", a.h(a.withAdmin(a.deleteLaneAdmin)))
	mux.HandleFunc("GET /api/dienst-admin", a.h(a.withAdmin(a.getDienstAdmin)))
	mux.HandleFunc("POST /api/dienst-admin", a.h(a.withAdmin(a.postDienstAdmin)))
	mux.HandleFunc("GET /api/lane-links", a.h(a.listLaneLinks))
	mux.HandleFunc("GET /api/standpc-auth", a.h(a.getStandpcAuth))
	mux.HandleFunc("PUT /api/lane-links/{no}", a.h(a.putLaneLink))
	mux.HandleFunc("DELETE /api/lane-links/{no}", a.h(a.deleteLaneLink))
	mux.HandleFunc("POST /api/lanes/{no}/assign", a.h(a.assignLane))
	mux.HandleFunc("POST /api/lanes/stechen", a.h(a.startStechen))
	mux.HandleFunc("POST /api/lanes/{no}/time-start", a.h(a.startLaneTime))
	mux.HandleFunc("POST /api/lanes/{no}/series-start", a.h(a.startLaneSeries))
	mux.HandleFunc("GET /api/lanes/{no}/ui-lock", a.h(a.getLaneUILock))
	mux.HandleFunc("PUT /api/lanes/{no}/ui-lock", a.h(a.putLaneUILock))
	mux.HandleFunc("GET /api/stechen/offen", a.h(a.listOpenStechen))
	mux.HandleFunc("POST /api/lanes/{no}/assign-maintenance", a.h(a.assignLaneMaintenance))
	mux.HandleFunc("PUT /api/lanes/{no}/maintenance-paper-feed", a.h(a.putMaintenancePaperFeed))
	mux.HandleFunc("GET /api/lanes/{no}/preisschiessen", a.h(a.getLanePreisschiessenInfo))
	// Wettkampf-Selbstbedienung (wk_selfservice.go)
	mux.HandleFunc("GET /api/lanes/{no}/wettkampf-selbstbedienung", a.h(a.getLaneWKSelfService))
	mux.HandleFunc("GET /api/lanes/{no}/wettkampf-selbstbedienung/starter", a.h(a.getLaneWKSelfServiceStarters))
	mux.HandleFunc("POST /api/lanes/{no}/wettkampf-selbstbedienung/starter", a.h(a.postLaneWKSelfServiceStarter))
	mux.HandleFunc("POST /api/competitions/{id}/selbstbedienung", a.h(a.postWKSelfService))
	mux.HandleFunc("POST /api/competitions/{id}/selbstbedienung-alle", a.h(a.postWKSelfServiceAll))
	mux.HandleFunc("DELETE /api/competitions/{id}/selbstbedienung/{no}", a.h(a.deleteWKSelfService))
	mux.HandleFunc("POST /api/lanes/{no}/preisschiessen/scheibe", a.h(a.postChooseScheibeAtLane))
	mux.HandleFunc("POST /api/lanes/{no}/preisschiessen/buchen", a.h(a.postBuchenAtLane))
	mux.HandleFunc("POST /api/lanes/{no}/preisschiessen/freigeben", a.h(a.postFreeLane))
	mux.HandleFunc("POST /api/lanes/{no}/preisschiessen/scheibe-abschliessen", a.h(a.postScheibeAbschliessenAtLane))
	mux.HandleFunc("GET /api/lanes/{no}/preisschiessen/teilnehmer-suche", a.h(a.getSearchTeilnehmerForSelfServiceLane))
	mux.HandleFunc("POST /api/lanes/{no}/preisschiessen/teilnehmer", a.h(a.postSelectTeilnehmerAtLane))
	mux.HandleFunc("POST /api/lanes/{no}/preisschiessen/verlassen", a.h(a.postLeaveSelfServiceMode))
	mux.HandleFunc("GET /api/lanes/{no}/ergebnis-ausgabe", a.h(a.getLaneErgebnisAusgabe))
	mux.HandleFunc("POST /api/lanes/{no}/ergebnis-ausgabe/mail", a.h(a.postLaneErgebnisMail))
	mux.HandleFunc("POST /api/lanes/{no}/ergebnis-ausgabe/print", a.h(a.postLaneErgebnisPrint))
	mux.HandleFunc("GET /api/lanes/{no}/ergebnis-ausgabe/qr.svg", a.getLaneErgebnisQR)
	mux.HandleFunc("GET /stammdaten", a.serveHTMLGated(webSub, "stammdaten.html", "stammdaten"))

	mux.HandleFunc("GET /api/gaue", a.h(a.listGaue))
	mux.HandleFunc("POST /api/gaue", a.h(a.createGau))
	mux.HandleFunc("PUT /api/gaue/{id}", a.h(a.updateGau))
	mux.HandleFunc("DELETE /api/gaue/{id}", a.h(a.deleteGau))

	mux.HandleFunc("GET /api/clubs", a.h(a.listClubs))
	mux.HandleFunc("POST /api/clubs", a.h(a.createClub))
	mux.HandleFunc("PUT /api/clubs/{id}", a.h(a.updateClub))
	mux.HandleFunc("DELETE /api/clubs/{id}", a.h(a.deleteClub))
	mux.HandleFunc("POST /api/clubs/import", a.h(a.importClubs))
	mux.HandleFunc("POST /api/clubs/recalculate-member-counts", a.h(a.recalculateClubMemberCounts))

	mux.HandleFunc("GET /api/shooter-classes", a.h(a.listShooterClasses))
	mux.HandleFunc("POST /api/shooter-classes", a.h(a.createShooterClass))
	mux.HandleFunc("PUT /api/shooter-classes/{id}", a.h(a.updateShooterClass))
	mux.HandleFunc("DELETE /api/shooter-classes/{id}", a.h(a.deleteShooterClass))
	mux.HandleFunc("POST /api/shooter-classes/import", a.h(a.importShooterClasses))
	mux.HandleFunc("GET /api/shooter-classes/export.csv", a.exportShooterClassesCSV)

	mux.HandleFunc("GET /api/shooters", a.h(a.listShooters))
	mux.HandleFunc("GET /api/shooters/list", a.h(a.listShootersFull))
	mux.HandleFunc("POST /api/shooters", a.h(a.createShooter))
	mux.HandleFunc("POST /api/shooters/full", a.h(a.createShooterFull))
	mux.HandleFunc("POST /api/shooters/import", a.h(a.importMembers))
	mux.HandleFunc("PUT /api/shooters/{id}", a.h(a.updateShooterFull))
	mux.HandleFunc("DELETE /api/shooters/{id}", a.h(a.deleteShooter))
	mux.HandleFunc("POST /api/shooters/recalculate-classes", a.h(a.recalculateSportsClasses))

	mux.HandleFunc("GET /api/teams", a.h(a.listTeams))
	mux.HandleFunc("POST /api/teams", a.h(a.createTeam))
	mux.HandleFunc("PUT /api/teams/{id}", a.h(a.updateTeam))
	mux.HandleFunc("DELETE /api/teams/{id}", a.h(a.deleteTeam))
	mux.HandleFunc("GET /api/teams/{id}/members", a.h(a.listTeamMembers))
	mux.HandleFunc("POST /api/teams/{id}/members", a.h(a.addTeamMember))
	mux.HandleFunc("DELETE /api/teams/{id}/members/{shooterID}", a.h(a.removeTeamMember))

	mux.HandleFunc("GET /wettkampf", a.serveHTMLGated(webSub, "wettkampf.html", "wettkampf"))
	a.registerMeisterschaftRoutes(mux, webSub)
	mux.HandleFunc("GET /wettkampf-bearbeiten", a.serveHTMLGated(webSub, "wettkampf-bearbeiten.html", "wettkampf"))
	mux.HandleFunc("GET /ergebnisse", a.serveHTMLGated(webSub, "ergebnisse.html", "ergebnisse"))
	mux.HandleFunc("GET /ergebnis-ansicht", a.serveHTMLGated(webSub, "ergebnis-ansicht.html", "ergebnisse"))
	mux.HandleFunc("GET /auswertung", a.serveHTMLGated(webSub, "auswertung.html", "auswertung"))
	mux.HandleFunc("GET /api/auswertung/rundenwettkampf", a.h(a.listRundenwettkampfResults))
	mux.HandleFunc("GET /api/auswertung/rundenwettkampf/pdf", a.getRundenwettkampfPDF)
	mux.HandleFunc("GET /api/auswertung/rundenwettkampf/paarung", a.h(a.getRundenPaarung))
	mux.HandleFunc("GET /api/auswertung/gruppenwettkampf", a.h(a.listGruppenwettkampfData))
	mux.HandleFunc("GET /api/auswertungen", a.h(a.listSavedAuswertungen))
	mux.HandleFunc("POST /api/auswertungen", a.h(a.createSavedAuswertung))
	mux.HandleFunc("DELETE /api/auswertungen/{id}", a.h(a.deleteSavedAuswertung))
	mux.HandleFunc("GET /api/variable-auswertung/optionen", a.h(a.getVariableOptionen))
	mux.HandleFunc("POST /api/variable-auswertung/berechnen", a.h(a.postVariableBerechnen))
	mux.HandleFunc("POST /api/variable-auswertung/pdf", a.postVariablePDF)
	mux.HandleFunc("GET /api/variable-auswertungen", a.h(a.listVariableAuswertungen))
	mux.HandleFunc("PUT /api/variable-auswertungen", a.h(a.putVariableAuswertung))
	mux.HandleFunc("DELETE /api/variable-auswertungen/{id}", a.h(a.deleteVariableAuswertung))
	mux.HandleFunc("GET /api/results", a.h(a.listResults))
	mux.HandleFunc("GET /api/competitions", a.h(a.listCompetitions))
	mux.HandleFunc("GET /api/competitions/{id}", a.h(a.getCompetition))
	mux.HandleFunc("POST /api/competitions", a.h(a.createCompetition))
	mux.HandleFunc("PUT /api/competitions/{id}", a.h(a.updateCompetition))
	mux.HandleFunc("DELETE /api/competitions/{id}", a.h(a.deleteCompetition))
	mux.HandleFunc("PUT /api/competitions/{id}/status", a.h(a.setCompetitionStatus))
	mux.HandleFunc("GET /api/competitions/{id}/participants", a.h(a.listParticipants))
	// Trainingswettkampf mit virtuellen Gegnern (training.go)
	mux.HandleFunc("GET /api/competitions/{id}/training", a.h(a.getTraining))
	mux.HandleFunc("POST /api/competitions/{id}/training/gegner", a.h(a.postTrainingGegner))
	mux.HandleFunc("PUT /api/competitions/{id}/training/gegner/{gid}", a.h(a.putTrainingGegner))
	mux.HandleFunc("DELETE /api/competitions/{id}/training/gegner/{gid}", a.h(a.deleteTrainingGegner))
	mux.HandleFunc("POST /api/competitions/{id}/training/reset", a.h(a.postTrainingReset))
	mux.HandleFunc("POST /api/competitions/{id}/training/mannschaft", a.h(a.postTrainingMannschaft))
	mux.HandleFunc("GET /api/competitions/{id}/training/quellen", a.h(a.getTrainingQuellen))
	mux.HandleFunc("GET /api/trainings/{id}/live", a.h(a.getTrainingLive))
	mux.HandleFunc("GET /api/lanes/{no}/training", a.h(a.getLaneTraining))
	mux.HandleFunc("GET /training-live", serveHTML(webSub, "training-live.html"))
	mux.Handle("GET /training.js", http.FileServer(http.FS(webSub)))
	mux.HandleFunc("POST /api/competitions/{id}/participants", a.h(a.addParticipant))
	mux.HandleFunc("DELETE /api/competitions/{id}/participants/{pid}", a.h(a.removeParticipant))
	mux.HandleFunc("GET /api/competitions/{id}/starters", a.h(a.listStarters))
	mux.HandleFunc("POST /api/competitions/{id}/starters", a.h(a.addStarter))
	mux.HandleFunc("POST /api/competitions/{id}/starters/import-team", a.h(a.importTeamStarters))
	mux.HandleFunc("PUT /api/competitions/{id}/starters/{sid}/role", a.h(a.setStarterRole))
	mux.HandleFunc("PUT /api/competitions/{id}/starters/{sid}/pair", a.h(a.setStarterPair))
	mux.HandleFunc("DELETE /api/competitions/{id}/starters/{sid}", a.h(a.removeStarter))
	mux.HandleFunc("POST /api/competitions/{id}/starters/{sid}/manual-result", a.h(a.manualResultStarter))

	mux.HandleFunc("GET /preisschiessen", a.serveHTMLGated(webSub, "preisschiessen.html", "preisschiessen"))
	mux.HandleFunc("GET /preisschiessen-liste", a.serveHTMLGated(webSub, "preisschiessen-liste.html", "preisschiessen"))
	mux.HandleFunc("GET /preisschiessen-bearbeiten", a.serveHTMLGated(webSub, "preisschiessen-bearbeiten.html", "preisschiessen"))
	mux.HandleFunc("GET /vereinsabende-liste", a.serveHTMLGated(webSub, "vereinsabende-liste.html", "preisschiessen"))
	mux.HandleFunc("GET /vereinsabende", a.serveHTMLGated(webSub, "vereinsabende.html", "preisschiessen"))
	mux.HandleFunc("GET /api/preisschiessen", a.h(a.listPreisschiessen))
	mux.HandleFunc("POST /api/preisschiessen", a.h(a.createPreisschiessen))
	mux.HandleFunc("GET /api/preisschiessen/{id}", a.h(a.getPreisschiessen))
	mux.HandleFunc("PUT /api/preisschiessen/{id}", a.h(a.updatePreisschiessen))
	mux.HandleFunc("DELETE /api/preisschiessen/{id}", a.h(a.deletePreisschiessen))
	mux.HandleFunc("PUT /api/preisschiessen/{id}/kind", a.h(a.putPreisschiessenKind))
	mux.HandleFunc("POST /api/preisschiessen/{id}/clone", a.h(a.clonePreisschiessen))
	mux.HandleFunc("GET /api/preisschiessen/{id}/scheiben-einheiten/by-physical-serial", a.h(a.scheibeEinheitByPhysicalSerial))
	mux.HandleFunc("POST /api/preisschiessen/{id}/scheiben-einheiten/{unit}/manual-result", a.h(a.manualResultScheibeEinheit))
	mux.HandleFunc("POST /api/preisschiessen/{id}/teilnehmer/{tid}/manual-result", a.h(a.manualResultNeueScheibe))
	mux.HandleFunc("GET /api/preisschiessen/{id}/scheiben", a.h(a.listScheiben))
	mux.HandleFunc("POST /api/preisschiessen/{id}/scheiben", a.h(a.createScheibe))
	mux.HandleFunc("PUT /api/preisschiessen/{id}/scheiben/{sid}", a.h(a.updateScheibe))
	mux.HandleFunc("DELETE /api/preisschiessen/{id}/scheiben/{sid}", a.h(a.deleteScheibe))
	mux.HandleFunc("PUT /api/preisschiessen/{id}/scheiben/{sid}/classes", a.h(a.setScheibeClasses))
	mux.HandleFunc("PUT /api/preisschiessen/{id}/scheiben/{sid}/clubs", a.h(a.setScheibeClubs))
	mux.HandleFunc("PUT /api/preisschiessen/{id}/scheiben/{sid}/requires", a.h(a.setScheibeRequiredSets))
	mux.HandleFunc("GET /api/preisschiessen/{id}/sets", a.h(a.listSets))
	mux.HandleFunc("POST /api/preisschiessen/{id}/sets", a.h(a.createSet))
	mux.HandleFunc("PUT /api/preisschiessen/{id}/sets/{setid}", a.h(a.updateSet))
	mux.HandleFunc("DELETE /api/preisschiessen/{id}/sets/{setid}", a.h(a.deleteSet))
	mux.HandleFunc("PUT /api/preisschiessen/{id}/sets/{setid}/items", a.h(a.setSetItems))
	mux.HandleFunc("PUT /api/preisschiessen/{id}/sets/{setid}/classes", a.h(a.setSetClasses))
	mux.HandleFunc("GET /api/preisschiessen/{id}/teilnehmer", a.h(a.listPSTeilnehmer))
	mux.HandleFunc("POST /api/preisschiessen/{id}/teilnehmer", a.h(a.createPSTeilnehmer))
	mux.HandleFunc("POST /api/preisschiessen/{id}/teilnehmer/recalculate-classes", a.h(a.recalcPSTeilnehmerClasses))
	mux.HandleFunc("GET /api/preisschiessen/{id}/teilnehmer/{tid}", a.h(a.getPSTeilnehmer))
	mux.HandleFunc("GET /api/preisschiessen/{id}/teilnehmer/{tid}/angebot", a.h(a.listAngebot))
	mux.HandleFunc("GET /api/preisschiessen/{id}/teilnehmer/{tid}/konto", a.h(a.listKonto))
	mux.HandleFunc("GET /api/preisschiessen/{id}/teilnehmer/{tid}/scheiben-einheiten", a.h(a.listKaufScheibenEinheiten))
	mux.HandleFunc("POST /api/preisschiessen/{id}/teilnehmer/{tid}/aufladung", a.h(a.buchAufladung))
	mux.HandleFunc("POST /api/preisschiessen/{id}/teilnehmer/{tid}/auszahlung", a.h(a.postAuszahlung))
	mux.HandleFunc("POST /api/preisschiessen/{id}/teilnehmer/{tid}/bezahlen", a.h(a.postBezahlen))
	mux.HandleFunc("POST /api/preisschiessen/{id}/kaeufe/{kid}/ruckgabe", a.h(a.postRuckgabe))
	mux.HandleFunc("POST /api/preisschiessen/{id}/kaeufe/{kid}/label", a.h(a.postKaufLabel))
	mux.HandleFunc("GET /api/papierscheiben/config", a.h(a.getPapierConfig))
	mux.HandleFunc("PUT /api/preisschiessen/{id}/kauf-scheiben/{ksid}/vor-nachschuss", a.h(a.putVorNachschuss))
	mux.HandleFunc("PUT /api/preisschiessen/{id}/kauf-scheiben/{ksid}/schiesstag", a.h(a.putSchiesstagOverride))
	mux.HandleFunc("PUT /api/preisschiessen/{id}/kauf-scheiben/{ksid}/scheibe", a.h(a.putReassignKaufScheibeType))
	mux.HandleFunc("GET /api/preisschiessen/{id}/abweichender-wochentag", a.h(a.getAbweichenderWochentag))
	mux.HandleFunc("GET /api/preisschiessen/{id}/vereinsabend/tagesergebnisse", a.h(a.getVereinsabendTagesergebnisse))
	mux.HandleFunc("GET /api/preisschiessen/{id}/vereinsabend/tageswertung", a.h(a.getVereinsabendTageswertung))
	mux.HandleFunc("GET /api/preisschiessen/{id}/vereinsabend/saisonwertung", a.h(a.getVereinsabendSaisonwertung))
	mux.HandleFunc("GET /api/preisschiessen/{id}/vereinsabend/saisonwertung/{wid}/teilnehmer/{tid}", a.h(a.getVereinsabendSaisonDetail))
	mux.HandleFunc("POST /api/preisschiessen/{id}/vereinsabend/pdf", a.postVereinsabendPDF)
	mux.HandleFunc("POST /api/preisschiessen/{id}/liste/pdf", a.postVereinsabendPDF) // allgemein: Liste aus der Oberflaeche als PDF
	mux.HandleFunc("GET /api/preisschiessen/{id}/vereinsabend/anwesenheit", a.h(a.getVereinsabendAnwesenheit))
	mux.HandleFunc("POST /api/preisschiessen/{id}/vereinsabend/anwesenheit", a.h(a.postVereinsabendAnwesenheit))
	mux.HandleFunc("DELETE /api/preisschiessen/{id}/vereinsabend/anwesenheit/{ksid}", a.h(a.deleteVereinsabendAnwesenheit))
	// Meyton-Import (meyton_import.go, migrations/104)
	mux.HandleFunc("GET /api/meyton/einstellungen", a.h(a.getMeytonEinstellungen))
	mux.HandleFunc("PUT /api/meyton/einstellungen", a.h(a.putMeytonEinstellungen))
	mux.HandleFunc("GET /api/meyton/starterlisten", a.h(a.getMeytonStarterlisten))
	mux.HandleFunc("POST /api/preisschiessen/{id}/meyton/vorschau", a.h(a.postMeytonVorschau))
	mux.HandleFunc("POST /api/preisschiessen/{id}/meyton/import", a.h(a.postMeytonImport))
	mux.HandleFunc("PUT /api/preisschiessen/{id}/meyton/starterliste", a.h(a.putMeytonStarterliste))
	mux.HandleFunc("POST /api/preisschiessen/{id}/teilnehmer/{tid}/stand", a.h(a.postAssignTeilnehmerLanePending))
	mux.HandleFunc("DELETE /api/preisschiessen/{id}/teilnehmer/{tid}/stand", a.h(a.deleteTeilnehmerLanePending))
	mux.HandleFunc("POST /api/preisschiessen/{id}/lane-selfservice", a.h(a.postAssignLaneSelfService))
	mux.HandleFunc("POST /api/preisschiessen/{id}/selbstbedienung-alle", a.h(a.postSelfServiceAll))
	mux.HandleFunc("GET /api/preisschiessen/pending-lanes", a.h(a.listPendingLanes))
	mux.HandleFunc("GET /api/preisschiessen/{id}/lanes-overview", a.h(a.listPSLaneOverview))
	mux.HandleFunc("GET /api/preisschiessen/{id}/auswertung", a.h(a.psAuswertung))

	// Preisschiessen-Auswertung (Meister/Punkt/Adler-Wertungen, siehe
	// preisschiessen_wertungen.go) - eigener Tab "Auswertung" auf der
	// Preisschiessen-Seite, nicht zu verwechseln mit der Kasse-Auswertung
	// oben oder der globalen Auswertung-Kachel (auswertung.html).
	mux.HandleFunc("GET /api/preisschiessen/{id}/wertungen", a.h(a.listWertungen))
	mux.HandleFunc("POST /api/preisschiessen/{id}/wertungen", a.h(a.createWertung))
	mux.HandleFunc("PUT /api/preisschiessen/{id}/wertungen/{wid}", a.h(a.updateWertung))
	mux.HandleFunc("DELETE /api/preisschiessen/{id}/wertungen/{wid}", a.h(a.deleteWertung))
	mux.HandleFunc("GET /api/preisschiessen/{id}/wertungen/{wid}/ergebnis", a.h(a.getWertungErgebnis))
	mux.HandleFunc("POST /api/preisschiessen/{id}/wertungen/{wid}/kopieren", a.h(a.kopiereWertung))
	mux.HandleFunc("GET /api/preisschiessen/{id}/auswertung-status", a.h(a.getAuswertungStatus))
	mux.HandleFunc("POST /api/preisschiessen/{id}/auswertung-recompute", a.h(a.postRecomputeAuswertung))
	mux.HandleFunc("PUT /api/preisschiessen/{id}/auswertung-settings", a.h(a.putAuswertungSettings))
	mux.HandleFunc("GET /api/preisschiessen/{id}/anzeige-config", a.h(a.getAnzeigeConfig))
	mux.HandleFunc("PUT /api/preisschiessen/{id}/anzeige-config", a.h(a.putAnzeigeConfig))

	// Vereins-Auswertungen (Anzahl/Prozent/Punkte je Verein, siehe
	// preisschiessen_vereine.go) - eigener Bereich, unabhängig von den
	// Teilnehmer-Wertungen oben.
	mux.HandleFunc("GET /api/preisschiessen/{id}/vereine/teilnahme", a.h(a.listVereinTeilnahme))
	mux.HandleFunc("PUT /api/preisschiessen/{id}/vereine/teilnahme", a.h(a.setVereinTeilnahme))
	mux.HandleFunc("GET /api/preisschiessen/{id}/vereine/zeitraeume", a.h(a.listVereinZeitraeume))
	mux.HandleFunc("PUT /api/preisschiessen/{id}/vereine/zeitraeume", a.h(a.setVereinZeitraeume))
	mux.HandleFunc("GET /api/preisschiessen/{id}/vereine/auswertung", a.h(a.getVereinsAuswertung))

	// Gewinne (Geldbeträge/Sachpreise) je Auswertungsliste und Platz, siehe
	// preisschiessen_gewinne.go.
	mux.HandleFunc("GET /api/preisschiessen/{id}/gewinne", a.h(a.listGewinne))
	mux.HandleFunc("PUT /api/preisschiessen/{id}/gewinne", a.h(a.setGewinne))

	mux.HandleFunc("GET /api/targets", a.h(a.listTargets))
	mux.HandleFunc("GET /api/targets/geometries", a.h(a.listTargetGeometries))
	mux.HandleFunc("GET /api/glueck/druck.pdf", a.glueckDruckPDF)
	mux.HandleFunc("GET /api/disciplines", a.h(a.listDisciplines))
	mux.HandleFunc("GET /api/disciplines/full", a.h(a.listDisciplinesFull))
	mux.HandleFunc("POST /api/disciplines", a.h(a.withTile("disciplines", a.createDiscipline)))
	mux.HandleFunc("PUT /api/disciplines/{id}", a.h(a.withTile("disciplines", a.updateDiscipline)))
	mux.HandleFunc("DELETE /api/disciplines/{id}", a.h(a.withTile("disciplines", a.deleteDiscipline)))
	mux.HandleFunc("POST /api/disciplines/rmiii-config-preview", a.h(a.withTile("disciplines", a.disciplineRMIIIConfigPreview)))
	mux.HandleFunc("POST /api/disciplines/rmiv-config-preview", a.h(a.withTile("disciplines", a.disciplineRMIVConfigPreview)))
	mux.HandleFunc("POST /api/sessions/{id}/status", a.h(a.setSessionStatus))
	mux.HandleFunc("GET /api/sessions/{id}/shots", a.h(a.sessionShots))
	mux.HandleFunc("GET /api/sessions/{id}/pdf", a.getSessionPDF)
	mux.HandleFunc("GET /api/sessions/{id}/qr.svg", a.getSessionQR)
	mux.HandleFunc("POST /api/sessions/{id}/shots/{no}/annul", a.h(a.annulShot))
	mux.HandleFunc("POST /api/sessions/{id}/shots/{no}/correct", a.h(a.correctShot))
	mux.HandleFunc("DELETE /api/sessions/{id}/shots/{no}/correct", a.h(a.revertShotCorrection))
	mux.HandleFunc("POST /api/sessions/{id}/apply-simulation", a.h(a.applySessionSimulation))

	mux.HandleFunc("GET /simulator", a.serveHTMLGated(webSub, "simulator.html", "simulator"))
	mux.HandleFunc("GET /api/sessions/{id}/simulator-shots", a.h(a.withTile("simulator", a.simulatorShots)))
	mux.HandleFunc("GET /api/sessions/{id}/target-geometry", a.h(a.sessionTargetGeometry))
	mux.HandleFunc("POST /api/sessions/{id}/simulate", a.h(a.withTile("simulator", a.simulateSession)))
	mux.HandleFunc("POST /api/sessions/{id}/calibrate", a.h(a.withTile("simulator", a.calibrateSession)))
	mux.HandleFunc("POST /api/sessions/{id}/calibrate-cluster9", a.h(a.withTile("simulator", a.calibrateCluster9)))
	mux.HandleFunc("POST /api/sessions/{id}/shots/{no}/solve-detail", a.h(a.withTile("simulator", a.solveShotDetail)))
	mux.HandleFunc("POST /api/sessions/{id}/simulator-export", a.h(a.withTile("simulator", a.exportSimulation)))
	mux.HandleFunc("POST /api/sessions/{id}/photo-calibrate", a.h(a.withTile("simulator", a.photoCalibrateSession)))
	mux.HandleFunc("POST /api/sessions/{id}/photo-calibrate-zones", a.h(a.withTile("simulator", a.photoCalibrateZones)))
	mux.HandleFunc("POST /api/sessions/{id}/photo-verify", a.h(a.withTile("simulator", a.photoVerifySession)))
	mux.HandleFunc("GET /api/sessions/{id}/photo", a.getSessionPhoto)
	mux.HandleFunc("GET /api/sessions/{id}/photo/meta", a.h(a.getSessionPhotoMeta))
	mux.HandleFunc("PUT /api/sessions/{id}/photo", a.h(a.putSessionPhoto))
	mux.HandleFunc("PUT /api/sessions/{id}/photo/markers", a.h(a.putSessionPhotoMarkers))
	mux.HandleFunc("DELETE /api/sessions/{id}/photo", a.h(a.deleteSessionPhoto))
	mux.Handle("GET /simulator-foto.js", http.FileServer(http.FS(webSub)))
	mux.HandleFunc("GET /bandkontrolle", a.serveHTMLGated(webSub, "bandkontrolle.html", stripTile))
	mux.HandleFunc("GET /api/sessions/{id}/strip-info", a.h(a.getStripInfo))
	mux.HandleFunc("POST /api/sessions/{id}/strip-match", a.h(a.postStripMatch))
	mux.HandleFunc("GET /api/sessions/{id}/strip-photos", a.h(a.listStripPhotos))
	mux.HandleFunc("POST /api/sessions/{id}/strip-photos", a.h(a.postStripPhoto))
	mux.HandleFunc("GET /api/sessions/{id}/strip-photos/{no}", a.getStripPhoto)
	mux.HandleFunc("PUT /api/sessions/{id}/strip-photos/{no}/markers", a.h(a.putStripPhotoMarkers))
	mux.HandleFunc("DELETE /api/sessions/{id}/strip-photos/{no}", a.h(a.deleteStripPhoto))
	mux.Handle("GET /variable-auswertung.js", http.FileServer(http.FS(webSub)))
	mux.HandleFunc("GET /api/simulator-configs", a.h(a.withTile("simulator", a.listSimulatorConfigs)))
	mux.HandleFunc("POST /api/simulator-configs", a.h(a.withTile("simulator", a.saveSimulatorConfig)))
	mux.HandleFunc("DELETE /api/simulator-configs/{id}", a.h(a.deleteSimulatorConfig))

	mux.HandleFunc("GET /archiv", a.serveHTMLGated(webSub, "archiv.html", "archiv"))
	mux.HandleFunc("GET /anzeigen", a.serveHTMLGated(webSub, "anzeigen.html", "anzeigen"))
	mux.HandleFunc("GET /api/anzeige-config", a.h(a.listAnzeigeConfigs))
	mux.HandleFunc("POST /api/anzeige-config", a.h(a.withTile("anzeigen", a.createAnzeigeConfig)))
	mux.HandleFunc("PUT /api/anzeige-config/{id}", a.h(a.withTile("anzeigen", a.updateAnzeigeConfig)))
	mux.HandleFunc("DELETE /api/anzeige-config/{id}", a.h(a.withTile("anzeigen", a.deleteAnzeigeConfig)))
	mux.HandleFunc("GET /api/archive/events", a.h(a.listArchivedEvents))
	mux.HandleFunc("POST /api/archive/export", a.archiveExport)
	mux.HandleFunc("POST /api/archive/export-delete", a.archiveExportDelete)
	mux.HandleFunc("POST /api/archive/import", a.archiveImport)

	mux.HandleFunc("GET /standaktion", a.serveHTMLGated(webSub, "standaktion.html", "standaktion"))
	mux.HandleFunc("PUT /api/lanes/{no}/standpc-url", a.h(a.withTile("settings", a.setLaneStandpcURL)))
	mux.HandleFunc("POST /api/lanes/{no}/config-snapshots", a.h(a.withTile("settings", a.postConfigSnapshot)))
	mux.HandleFunc("GET /api/config-snapshots", a.h(a.withTile("settings", a.getConfigSnapshots)))
	mux.HandleFunc("GET /api/config-snapshots/{id}", a.h(a.withTile("settings", a.getConfigSnapshot)))
	mux.HandleFunc("DELETE /api/config-snapshots/{id}", a.h(a.withTile("settings", a.deleteConfigSnapshot)))
	mux.HandleFunc("POST /api/lanes/{no}/geraetetest", a.h(a.withTile("settings", a.geraetetestProxy(http.MethodPost, ""))))
	mux.HandleFunc("GET /api/lanes/{no}/geraetetest", a.h(a.withTile("settings", a.geraetetestProxy(http.MethodGet, ""))))
	mux.HandleFunc("POST /api/lanes/{no}/geraetetest/stop", a.h(a.withTile("settings", a.geraetetestProxy(http.MethodPost, "/stop"))))
	mux.HandleFunc("GET /api/settings/standpc-dev-mode", a.h(a.getStandpcDevMode))
	mux.HandleFunc("PUT /api/settings/standpc-dev-mode", a.h(a.withTile("settings", a.setStandpcDevMode)))
	mux.HandleFunc("GET /api/settings/wettkampf-defaults", a.h(a.getWettkampfDefaults))
	mux.HandleFunc("GET /api/online/settings", a.h(a.getOnlineSettings))
	mux.HandleFunc("PUT /api/online/settings", a.h(a.putOnlineSettings))
	mux.HandleFunc("POST /api/online/test", a.h(a.postOnlineTest))
	mux.HandleFunc("GET /api/online/publications", a.h(a.listOnlinePublications))
	mux.HandleFunc("GET /api/online/candidates", a.h(a.listOnlineCandidates))
	mux.HandleFunc("POST /api/online/publications", a.h(a.postOnlinePublication))
	mux.HandleFunc("PUT /api/online/publications/{id}", a.h(a.putOnlinePublication))
	mux.HandleFunc("DELETE /api/online/publications/{id}", a.h(a.deleteOnlinePublication))
	mux.HandleFunc("GET /api/online/publications/{id}/vorschau", a.h(a.getOnlinePreview))
	mux.HandleFunc("PUT /api/settings/wettkampf-defaults", a.h(a.withTile("settings", a.putWettkampfDefaults)))
	mux.HandleFunc("GET /api/settings/font-sizes", a.h(a.getFontSizes))
	mux.HandleFunc("PUT /api/settings/font-sizes", a.h(a.withTile("settings", a.setFontSizes)))
	mux.HandleFunc("POST /api/settings/font-sizes/push", a.h(a.withTile("settings", a.pushFontSizes)))
	mux.HandleFunc("PUT /api/settings/standpc-admin-password", a.h(a.withAdmin(a.setStandpcAdminPassword)))
	mux.HandleFunc("POST /api/settings/standpc-admin-password/push", a.h(a.withAdmin(a.pushStandpcAdminPasswordHash)))
	mux.HandleFunc("GET /api/settings/ergebnis-ausgabe", a.h(a.getAusgabeSettings))
	mux.HandleFunc("PUT /api/settings/ergebnis-ausgabe", a.h(a.putAusgabeSettings))
	mux.HandleFunc("POST /api/settings/ergebnis-ausgabe/test-mail", a.h(a.postAusgabeTestMail))
	mux.HandleFunc("POST /api/settings/ergebnis-ausgabe/test-print", a.h(a.postAusgabeTestPrint))
	mux.HandleFunc("GET /api/settings/papierscheiben", a.h(a.getPapierSettings))
	mux.HandleFunc("PUT /api/settings/papierscheiben", a.h(a.putPapierSettings))
	mux.HandleFunc("POST /api/settings/papierscheiben/test-label", a.h(a.postPapierTestLabel))
	mux.HandleFunc("POST /api/settings/papierscheiben/printer-action", a.h(a.postPapierPrinterAction))
	mux.HandleFunc("POST /api/esp32-calibrations", a.h(a.standpcOnly(a.postESP32Calibration)))
	mux.HandleFunc("GET /api/esp32-calibrations/{mac}", a.h(a.standpcOnly(a.getESP32Calibration)))
	mux.HandleFunc("GET /api/esp32-calibrations", a.h(a.standpcOnly(a.getESP32CalibrationByLane)))
	mux.HandleFunc("POST /api/esp32-config", a.h(a.standpcOnly(a.postESP32Config)))
	mux.HandleFunc("GET /api/esp32-config/history", a.h(a.withTileOrStandpc("simulator", a.getESP32ConfigHistory)))
	mux.HandleFunc("GET /api/esp32-config/state", a.h(a.withTileOrStandpc("simulator", a.getESP32ConfigState)))
	mux.HandleFunc("GET /api/esp32-config/overview", a.h(a.withTileOrStandpc("simulator", a.getESP32ConfigOverview)))
	mux.HandleFunc("GET /geraetekonfiguration", a.serveHTMLGated(webSub, "geraetekonfiguration.html", "simulator"))
	mux.HandleFunc("GET /api/lanes/{no}/calibration-transfer", a.h(a.withTileOrStandpc("simulator", a.getCalibrationTransfer)))
	mux.HandleFunc("PUT /api/lanes/{no}/calibration-transfer", a.h(a.putCalibrationTransfer))
	mux.HandleFunc("POST /api/lanes/{no}/calibration-transfer/applied", a.h(a.standpcOnly(a.postCalibrationTransferApplied)))
	mux.HandleFunc("GET /api/lanes/{no}/simulator-configs", a.h(a.standpcOnly(a.listLaneSimulatorConfigs)))
	mux.HandleFunc("POST /api/lanes/{no}/calibration-transfer/from-config", a.h(a.standpcOnly(a.postCalibrationTransferFromConfig)))
	mux.HandleFunc("GET /api/lanes/{no}/local-sessions", a.h(a.proxyLocalSessions))
	mux.HandleFunc("GET /api/lanes/{no}/local-sessions/{sid}/shots", a.h(a.proxyLocalSessionShots))
	mux.HandleFunc("POST /api/lanes/{no}/local-sessions/{sid}/import", a.h(a.importLocalSession))
	mux.HandleFunc("POST /api/transfer", a.h(a.transferSession))
	mux.HandleFunc("POST /api/import-session", a.h(a.withTile("standaktion", a.importSession)))
	mux.HandleFunc("POST /api/lanes/{no}/push-disciplines", a.h(a.pushDisciplinesToStandPC))

	srv := &http.Server{Addr: a.listen, Handler: withRecover(withAuditInfo(a.withTileGate(mux)))}
	go func() {
		<-ctx.Done()
		c, cancel := context.WithTimeout(context.Background(), 2*time.Second)
		defer cancel()
		_ = srv.Shutdown(c)
	}()
	err := srv.ListenAndServe()
	if errors.Is(err, http.ErrServerClosed) {
		return nil
	}
	return err
}

// h: einheitlicher Handler-Wrapper (JSON-Fehler, Logging)
type handlerFunc func(w http.ResponseWriter, r *http.Request) (any, error)

func (a *APIServer) h(fn handlerFunc) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		result, err := fn(w, r)
		w.Header().Set("Content-Type", "application/json")
		if err != nil {
			status, msg := classifyErr(r, err)
			log.Printf("%s %s -> %v", r.Method, r.URL.Path, err)
			w.WriteHeader(status)
			json.NewEncoder(w).Encode(map[string]string{"error": msg})
			return
		}
		json.NewEncoder(w).Encode(result)
	}
}

func decodeBody[T any](r *http.Request) (T, error) {
	var v T
	err := json.NewDecoder(r.Body).Decode(&v)
	return v, err
}

// ----------------------------------------------------------------------------
// Handler
// ----------------------------------------------------------------------------

func (a *APIServer) listLanes(w http.ResponseWriter, r *http.Request) (any, error) {
	lanes, err := a.store.ListLanes(r.Context())
	if err != nil {
		return nil, err
	}
	for i := range lanes {
		if v, ok := a.liveStates.Load(lanes[i].LaneNo); ok {
			ls := v.(LaneLiveState)
			lanes[i].LiveMode = ls.Mode
			lanes[i].LiveWertungCount = ls.WertungCount
			lanes[i].LiveTotalRings = ls.TotalRings
			lanes[i].LiveTotalDecimal = ls.TotalDecimal
			lanes[i].LiveLastSeen = ls.LastSeenAt.Unix()
			age := time.Since(ls.LastSeenAt).Milliseconds()
			lanes[i].LiveAgeMs = &age
			lanes[i].Frame = laneFrameOf(ls)
		}
	}
	return lanes, nil
}

// laneFrameOf: Messrahmen laut letzter Meldung des Stand-PCs - "ok" | "none";
// "" wenn der Stand-PC nicht aktuell meldet (> 10 s) oder es nicht mitteilt.
func laneFrameOf(ls LaneLiveState) string {
	if ls.Link == nil || ls.Link.Frame == nil || time.Since(ls.LastSeenAt) >= 10*time.Second {
		return ""
	}
	if *ls.Link.Frame {
		return "ok"
	}
	return "none"
}

// laneLive: letzte Meldung und Messrahmen eines Stands (fuer Stand-Leisten
// ausserhalb von /api/lanes, z.B. Preisschiessen).
func (a *APIServer) laneLive(no int) (lastSeen int64, ageMs *int64, frame string) {
	if v, ok := a.liveStates.Load(no); ok {
		ls := v.(LaneLiveState)
		age := time.Since(ls.LastSeenAt).Milliseconds()
		return ls.LastSeenAt.Unix(), &age, laneFrameOf(ls)
	}
	return 0, nil, ""
}

func (a *APIServer) setLiveState(w http.ResponseWriter, r *http.Request) (any, error) {
	no, err := strconv.Atoi(r.PathValue("no"))
	if err != nil {
		return nil, errBadRequest("ungueltige Standnummer")
	}
	// Erweiterter Body: enthält ggf. standpc_url für Discovery
	var body struct {
		LaneLiveState
		StandPCURL string `json:"standpc_url"`
	}
	if err := json.NewDecoder(r.Body).Decode(&body); err != nil {
		return nil, err
	}
	body.LastSeenAt = time.Now()

	// Auto-Discovery: URL in DB schreiben wenn vorhanden und geändert
	if body.StandPCURL != "" {
		prevURL := ""
		if prev, ok := a.liveStates.Load(no); ok {
			prevURL = prev.(LaneLiveState).StandPCURL
		}
		if body.StandPCURL != prevURL {
			log.Printf("Discovery Stand %d: URL %s", no, body.StandPCURL)
			go func(u string) {
				_ = a.store.RegisterLaneStandpc(context.Background(), no, u)
			}(body.StandPCURL)
		}
		body.LaneLiveState.StandPCURL = body.StandPCURL
	}
	a.liveStates.Store(no, body.LaneLiveState)
	linkReq := a.linkOnLiveState(no, body.Link)
	// Trainingswettkampf: der Stand-PC schaltet Probe -> Wertung selbst um und
	// meldet das nur hier - Wertungsbeginn festhalten, damit die virtuellen
	// Gegner (training.go) mit dem Umschalten starten, nicht erst mit dem
	// ersten Wertungsschuss
	if body.Mode == "wertung" {
		go a.store.trainingWertungMerken(context.Background(), no)
	}

	// Zusaetzlich in der DB persistieren (siehe store.go SetLaneLastSeen) -
	// asynchron, damit ein langsamer/haengender DB-Zugriff den Heartbeat
	// des Stand-PCs nicht verzoegert.
	go func(laneNo int) {
		_ = a.store.SetLaneLastSeen(context.Background(), laneNo)
	}(no)

	if linkReq != nil {
		return map[string]any{"ok": true, "link_request": linkReq}, nil
	}
	return map[string]any{"ok": true}, nil
}

func (a *APIServer) initLanes(w http.ResponseWriter, r *http.Request) (any, error) {
	body, err := decodeBody[struct {
		Count int `json:"count"`
	}](r)
	if err != nil || body.Count < 1 || body.Count > 100 {
		return nil, errBadRequest("count 1-100 erforderlich")
	}
	if err := a.store.EnsureLanes(r.Context(), body.Count); err != nil {
		return nil, err
	}
	return map[string]any{"ok": true, "count": body.Count}, nil
}

func (a *APIServer) laneSession(w http.ResponseWriter, r *http.Request) (any, error) {
	no, err := strconv.Atoi(r.PathValue("no"))
	if err != nil || no < 1 {
		return nil, errBadRequest("ungueltige Standnummer")
	}
	return a.store.ActiveSessionForLane(r.Context(), no)
}

func (a *APIServer) assignLane(w http.ResponseWriter, r *http.Request) (any, error) {
	no, err := strconv.Atoi(r.PathValue("no"))
	if err != nil {
		return nil, errBadRequest("ungueltige Standnummer")
	}
	body, err := decodeBody[struct {
		ShooterID    string `json:"shooter_id"`
		DisciplineID string `json:"discipline_id"`
		EventID      string `json:"event_id"`
	}](r)
	if err != nil || body.DisciplineID == "" {
		return nil, errBadRequest("discipline_id erforderlich")
	}
	// Echte Staende schiessen elektronisch - Papier-/Teilnahme-Disziplinen
	// (z.B. "Anwesenheit") nur auf der virtuellen Bahn (manuelle Eingabe).
	var virtuell bool
	var modus, dName string
	if err := a.store.pool.QueryRow(r.Context(), `
		SELECT COALESCE((SELECT virtual FROM lanes WHERE lane_no = $1), false), d.scoring_mode, d.name
		FROM disciplines d WHERE d.id::text = $2`, no, body.DisciplineID).Scan(&virtuell, &modus, &dName); err != nil {
		return nil, errBadRequest("Disziplin nicht gefunden")
	}
	if !virtuell && modus != "elektronisch" {
		return nil, errBadRequest(fmt.Sprintf("„%s“ ist keine elektronische Disziplin und kann nicht am Stand geschossen werden", dName))
	}
	id, err := a.store.AssignLane(r.Context(), no, body.ShooterID, body.DisciplineID, body.EventID)
	if err != nil {
		return nil, err
	}
	// Start des Wettkampfs verknuepfen, wenn eindeutig (Wettkampf, Schuetze,
	// Disziplin) - z. B. fuer die Sportklasse im Einzelergebnis-PDF; die
	// Ergebnislisten finden die Session sonst ueber Wettkampf + Schuetze.
	if body.EventID != "" && body.ShooterID != "" {
		_, _ = a.store.pool.Exec(r.Context(), `
			UPDATE sessions se SET starter_id = (
			    SELECT st.id FROM starters st WHERE st.event_id = $2::uuid AND st.shooter_id = $3::uuid
			      AND st.discipline_id = $4::uuid)
			WHERE se.id = $1::uuid AND se.starter_id IS NULL
			  AND (SELECT COUNT(*) FROM starters st WHERE st.event_id = $2::uuid AND st.shooter_id = $3::uuid
			      AND st.discipline_id = $4::uuid) = 1`, id, body.EventID, body.ShooterID, body.DisciplineID)
	}
	return map[string]string{"session_id": id}, nil
}

// assignLaneMaintenance belegt einen Stand mit dem Wartungs-Schuetzen
// (Standsteuerung, nur Admin) - die Schuesse werden wie bei jeder Session in
// der DB gespeichert und koennen danach im Simulator zur Kalibrierung
// herangezogen werden (Ergebnisfilter "Wartungs-Schütze").
func (a *APIServer) assignLaneMaintenance(w http.ResponseWriter, r *http.Request) (any, error) {
	if _, err := a.requireAdmin(w, r); err != nil {
		return nil, err
	}
	no, err := strconv.Atoi(r.PathValue("no"))
	if err != nil {
		return nil, errBadRequest("ungueltige Standnummer")
	}
	body, err := decodeBody[struct {
		DisciplineID string `json:"discipline_id"`
		PaperFeedOff bool   `json:"paper_feed_off"` // Fotokalibrierung: kein Papiervorschub
	}](r)
	if err != nil || body.DisciplineID == "" {
		return nil, errBadRequest("discipline_id erforderlich")
	}
	id, err := a.store.AssignLaneMaintenance(r.Context(), no, body.DisciplineID, body.PaperFeedOff)
	if err != nil {
		return nil, err
	}
	return map[string]string{"session_id": id}, nil
}

// putMaintenancePaperFeed: PUT /api/lanes/{no}/maintenance-paper-feed
// {"paper_feed_off": true|false} - Papiervorschub waehrend einer
// Wartungsbelegung ab- bzw. wieder einschalten (nur Admin).
func (a *APIServer) putMaintenancePaperFeed(w http.ResponseWriter, r *http.Request) (any, error) {
	if _, err := a.requireAdmin(w, r); err != nil {
		return nil, err
	}
	no, err := strconv.Atoi(r.PathValue("no"))
	if err != nil {
		return nil, errBadRequest("ungueltige Standnummer")
	}
	body, err := decodeBody[struct {
		PaperFeedOff bool `json:"paper_feed_off"`
	}](r)
	if err != nil {
		return nil, err
	}
	if err := a.store.SetMaintenancePaperFeed(r.Context(), no, body.PaperFeedOff); err != nil {
		return nil, err
	}
	return map[string]bool{"paper_feed_off": body.PaperFeedOff}, nil
}

func (a *APIServer) listShooters(w http.ResponseWriter, r *http.Request) (any, error) {
	q := r.URL.Query()
	return a.store.ListShooters(r.Context(), q.Get("q"), q.Get("prio") == "1")
}

func (a *APIServer) createShooter(w http.ResponseWriter, r *http.Request) (any, error) {
	body, err := decodeBody[struct {
		LastName  string `json:"last_name"`
		FirstName string `json:"first_name"`
		PassNo    string `json:"pass_no"`
	}](r)
	if err != nil || body.LastName == "" {
		return nil, errBadRequest("last_name erforderlich")
	}
	id, err := a.store.CreateShooter(r.Context(),
		body.LastName, body.FirstName, body.PassNo)
	if err != nil {
		return nil, err
	}
	return map[string]string{"id": id}, nil
}

func (a *APIServer) listDisciplines(w http.ResponseWriter, r *http.Request) (any, error) {
	return a.store.ListDisciplines(r.Context())
}

func (a *APIServer) listTargets(w http.ResponseWriter, r *http.Request) (any, error) {
	return a.store.ListTargets(r.Context())
}

// listTargetGeometries: Zeichnung aller Scheiben (id -> Geometrie) für die
// grafische Scheibenauswahl. Scheiben ohne ladbare Geometrie fehlen.
func (a *APIServer) listTargetGeometries(w http.ResponseWriter, r *http.Request) (any, error) {
	list, err := a.store.ListTargets(r.Context())
	if err != nil {
		return nil, err
	}
	out := make(map[string]TargetGeometry, len(list))
	for _, t := range list {
		if geo, err := a.store.targetGeometryByID(r.Context(), t.ID); err == nil {
			out[t.ID] = geo
		}
	}
	return out, nil
}

func (a *APIServer) listDisciplinesFull(w http.ResponseWriter, r *http.Request) (any, error) {
	return a.store.ListDisciplinesFull(r.Context())
}

func (a *APIServer) createDiscipline(w http.ResponseWriter, r *http.Request) (any, error) {
	body, err := decodeBody[DisciplineFull](r)
	if err != nil || body.Name == "" || body.TargetID == "" {
		return nil, errBadRequest("name und target_id sind erforderlich")
	}
	if body.DistanceM == 0 {
		body.DistanceM = 10
	}
	if body.ShotsPerSeries == 0 {
		body.ShotsPerSeries = 10
	}
	body.Active = true
	if err := a.store.normalizeGlueckDiscipline(r.Context(), &body); err != nil {
		return nil, err
	}
	id, err := a.store.CreateDiscipline(r.Context(), body)
	if err != nil {
		return nil, err
	}
	w.WriteHeader(http.StatusCreated)
	return map[string]string{"id": id}, nil
}

func (a *APIServer) updateDiscipline(w http.ResponseWriter, r *http.Request) (any, error) {
	body, err := decodeBody[DisciplineFull](r)
	if err != nil || body.Name == "" || body.TargetID == "" {
		return nil, errBadRequest("name und target_id sind erforderlich")
	}
	body.ID = r.PathValue("id")
	if err := a.store.normalizeGlueckDiscipline(r.Context(), &body); err != nil {
		return nil, err
	}
	if err := a.store.UpdateDiscipline(r.Context(), body); err != nil {
		return nil, err
	}
	return map[string]any{"ok": true}, nil
}

func (a *APIServer) deleteDiscipline(w http.ResponseWriter, r *http.Request) (any, error) {
	if err := a.store.DeleteDiscipline(r.Context(), r.PathValue("id")); err != nil {
		return nil, err
	}
	return map[string]any{"ok": true}, nil
}

type rmiiiConfigPreviewBody struct {
	TargetID       string `json:"target_id"`
	MatchShotCount int    `json:"match_shot_count"`
	ShotsPerSeries int    `json:"shots_per_series"`
	DecimalScoring bool   `json:"decimal_scoring"`
}

// disciplineRMIIIConfigPreview liefert den automatisch berechneten RM-III-
// Einstellungsstring aus den uebergebenen (noch nicht gespeicherten)
// Formularwerten - fuer den "Standard einsetzen"-Button in disciplines.html,
// der so auch bei einer neuen bzw. noch ungespeicherten Disziplin
// funktioniert.
func (a *APIServer) disciplineRMIIIConfigPreview(w http.ResponseWriter, r *http.Request) (any, error) {
	body, err := decodeBody[rmiiiConfigPreviewBody](r)
	if err != nil || body.TargetID == "" {
		return nil, errBadRequest("target_id erforderlich")
	}
	if body.MatchShotCount <= 0 {
		body.MatchShotCount = 40
	}
	if body.ShotsPerSeries <= 0 {
		body.ShotsPerSeries = 10
	}
	cfg, err := a.store.ComputeRMIIIConfigPreview(r.Context(), body.TargetID, body.MatchShotCount, body.ShotsPerSeries, body.DecimalScoring)
	if err != nil {
		return nil, err
	}
	return map[string]string{"config_string": cfg}, nil
}

type rmivConfigPreviewBody struct {
	TargetID       string   `json:"target_id"`
	MatchShotCount int      `json:"match_shot_count"`
	ShotsPerSeries int      `json:"shots_per_series"`
	CaliberMM      *float64 `json:"caliber_mm"`
	// BandType/ShotsPerCard: 0 = automatisch, siehe ComputeRMIVConfigPreview.
	BandType     int `json:"band_type"`
	ShotsPerCard int `json:"shots_per_card"`
}

// disciplineRMIVConfigPreview liefert den automatisch berechneten RM-IV/
// RMIII-Win-Einstellungsstring aus den uebergebenen (noch nicht
// gespeicherten) Formularwerten - analog disciplineRMIIIConfigPreview, fuer
// den "Standard einsetzen"-Button beim RM-IV-Override-Feld.
func (a *APIServer) disciplineRMIVConfigPreview(w http.ResponseWriter, r *http.Request) (any, error) {
	body, err := decodeBody[rmivConfigPreviewBody](r)
	if err != nil || body.TargetID == "" {
		return nil, errBadRequest("target_id erforderlich")
	}
	if body.MatchShotCount <= 0 {
		body.MatchShotCount = 40
	}
	if body.ShotsPerSeries <= 0 {
		body.ShotsPerSeries = 10
	}
	cfg, err := a.store.ComputeRMIVConfigPreview(r.Context(), body.TargetID, body.MatchShotCount, body.ShotsPerSeries, body.CaliberMM, body.BandType, body.ShotsPerCard)
	if err != nil {
		return nil, err
	}
	return map[string]string{"config_string": cfg}, nil
}

func (a *APIServer) setSessionStatus(w http.ResponseWriter, r *http.Request) (any, error) {
	body, err := decodeBody[struct {
		Status string `json:"status"`
	}](r)
	if err != nil {
		return nil, errBadRequest("status erforderlich")
	}
	switch body.Status {
	case "sighting", "match", "paused", "finished", "aborted":
	default:
		return nil, errBadRequest("ungueltiger Status")
	}
	if err := a.store.SetSessionStatus(r.Context(),
		r.PathValue("id"), body.Status); err != nil {
		return nil, err
	}
	return map[string]any{"ok": true}, nil
}

func (a *APIServer) sessionShots(w http.ResponseWriter, r *http.Request) (any, error) {
	return a.store.SessionShots(r.Context(), r.PathValue("id"))
}

func (a *APIServer) annulShot(w http.ResponseWriter, r *http.Request) (any, error) {
	role, err := a.requireCorrection(w, r)
	if err != nil {
		return nil, err
	}
	no, err := strconv.Atoi(r.PathValue("no"))
	if err != nil {
		return nil, errBadRequest("ungueltige Schussnummer")
	}
	body, _ := decodeBody[struct {
		Reason string `json:"reason"`
	}](r)
	if err := a.store.AnnulShot(r.Context(),
		r.PathValue("id"), no, role.RoleKey, body.Reason); err != nil {
		return nil, err
	}
	return map[string]any{"ok": true}, nil
}

// ----------------------------------------------------------------------------
// Simulator (Kalibrier-Neuberechnung, siehe simulator.go)
// ----------------------------------------------------------------------------

func (a *APIServer) simulatorShots(w http.ResponseWriter, r *http.Request) (any, error) {
	shots, err := a.store.SessionShotsRaw(r.Context(), r.PathValue("id"))
	if err != nil {
		return nil, err
	}
	if shots == nil {
		shots = []SimShotRaw{}
	}
	return shots, nil
}

// sessionTargetGeometry liefert die visuelle Referenzscheibe (Ringe/gefuellt)
// fuer die SVG-Darstellung im Simulator. Nutzt die StandPC-Scheibennummer
// (disciplines.standpc_target_no), falls bekannt - sonst einen Fallback aus
// den rohen DB-Ringdurchmessern (siehe target_geometry.go).
func (a *APIServer) sessionTargetGeometry(w http.ResponseWriter, r *http.Request) (any, error) {
	return a.store.resolveTargetGeometry(r.Context(), r.PathValue("id"))
}

type simSideResult struct {
	XMM         float64 `json:"x_mm"`
	YMM         float64 `json:"y_mm"`
	Ring        int     `json:"ring"`
	Decimal     float64 `json:"decimal"`
	PosValid    bool    `json:"pos_valid,omitempty"`
	ClusterHits int     `json:"cluster_hits,omitempty"`
	// Schnittpunkt-Cluster Σ9 (nur Neuberechnung) - siehe clusterSum9
	ClusterSumUm     *int64 `json:"cluster_sum_um,omitempty"`
	ClusterSumN      int    `json:"cluster_sum_n,omitempty"`
	ClusterSumCorrUm *int64 `json:"cluster_sum_corr_um,omitempty"`
	ClusterSumCorrN  int    `json:"cluster_sum_corr_n,omitempty"`
	// Zone der Neuberechnung bei Zonen-Kalibrierung (sim_zones.go)
	Zone string `json:"zone,omitempty"`
}

type simShotResult struct {
	ShotNo int           `json:"shot_no"`
	Kind   string        `json:"kind"`
	HasRaw bool          `json:"has_raw"`
	Orig   simSideResult `json:"orig"`
	Sim    simSideResult `json:"sim"`
}

// simulateSession berechnet alle Schuesse einer Session unter den
// gegebenen Kalibrierparametern neu (aus den gespeicherten air_ns-
// Rohdaten) und liefert Original- neben Neuberechnungs-Werten. Probe-
// Schuesse (kind=sighting) werden - wie beim Stand-PC - ggf. gegen eine
// abweichende Probescheibe (sighting_target_id) gewertet.
func (a *APIServer) simulateSession(w http.ResponseWriter, r *http.Request) (any, error) {
	sessionID := r.PathValue("id")
	body, err := decodeBody[struct {
		Params SimParams `json:"params"`
	}](r)
	if err != nil {
		return nil, errBadRequest("ungueltiger Body: " + err.Error())
	}

	_, _, shotsPerSeries, _, err := a.store.SessionTargets(r.Context(), sessionID)
	if err != nil {
		return nil, err
	}
	// Scheibe je Schuss: Probe/Wertung bzw. Teil einer mehrteiligen Disziplin
	scorers, err := a.store.loadShotScorers(r.Context(), sessionID)
	if err != nil {
		return nil, err
	}

	shots, err := a.store.SessionShotsRaw(r.Context(), sessionID)
	if err != nil {
		return nil, err
	}

	out := make([]simShotResult, 0, len(shots))
	for _, sh := range shots {
		sc := scorers.For(sh.Kind, sh.PartNo)
		res := simShotResult{
			ShotNo: sh.ShotNo,
			Kind:   sh.Kind,
			HasRaw: sh.HasRaw,
			Orig: simSideResult{
				XMM: sh.XMM, YMM: sh.YMM, Ring: sh.Ring, Decimal: sh.Decimal,
			},
		}
		if sh.HasRaw {
			sim := SolveSimShot(sh, body.Params)
			res.Sim.PosValid = sim.PosValid
			res.Sim.ClusterHits = sim.ClusterHits
			res.Sim.ClusterSumUm = sim.ClusterSumUm
			res.Sim.ClusterSumN = sim.ClusterSumN
			res.Sim.ClusterSumCorrUm = sim.ClusterSumCorrUm
			res.Sim.ClusterSumCorrN = sim.ClusterSumCorrN
			res.Sim.Zone = sim.Zone
			if sim.PosValid {
				xmm := float64(sim.XUm) / 1000.0
				ymm := float64(sim.YUm) / 1000.0
				score := sc.Score(xmm, ymm)
				res.Sim.XMM = xmm
				res.Sim.YMM = ymm
				res.Sim.Ring = score.Ring
				res.Sim.Decimal = score.Decimal
			}
		}
		out = append(out, res)
	}

	return map[string]any{
		"shots_per_series": shotsPerSeries,
		"shots":            out,
	}, nil
}

// calibrateSession berechnet neue Entfernungskorrekturen (DIST0-DIST5) aus
// den vom Nutzer ausgewaehlten Kalibrier-Schuessen (siehe CalibrateMicDist,
// simulator.go) - Server-Pendant zu "CAL START" der Firmware, nur mit frei
// waehlbaren statt automatisch "naechste N" gesammelten Schuessen.
func (a *APIServer) calibrateSession(w http.ResponseWriter, r *http.Request) (any, error) {
	sessionID := r.PathValue("id")
	body, err := decodeBody[struct {
		Params  SimParams `json:"params"`
		ShotNos []int     `json:"shot_nos"`
	}](r)
	if err != nil {
		return nil, errBadRequest("ungueltiger Body: " + err.Error())
	}
	airNs, piezoNs, sounds, err := a.calibrationShots(r, sessionID, body.ShotNos, body.Params)
	if err != nil {
		return nil, err
	}

	dist, cost := CalibrateMicDist(airNs, sounds, body.Params)
	after := body.Params
	after.MicDistUm = dist
	resp := map[string]any{
		"mic_dist_um": dist,
		"cost":        cost,
		"shots_used":  len(airNs),
	}
	// Σ9-Mittelwert der Kalibrier-Schuesse vorher (aktuelle Korrekturen) und
	// nachher (neue Korrekturen) - zur Einordnung des Ergebnisses.
	if before, ok := meanClusterSum(airNs, piezoNs, sounds, body.Params); ok {
		resp["cluster_sum_before_mm"] = before
	}
	if a, ok := meanClusterSum(airNs, piezoNs, sounds, after); ok {
		resp["cluster_sum_after_mm"] = a
	}
	return resp, nil
}

// calibrationShots liefert die Rohdaten der ausgewaehlten Kalibrier-Schuesse
// einer Session (mind. 3 mit Rohdaten) - bereits mit der Pulsbreiten-
// Korrektur aus p (SimShotRaw.airFor) - sowie je Schuss die Schall-
// geschwindigkeit bei p.SoundFromShot (0 = aus p.TempC).
func (a *APIServer) calibrationShots(r *http.Request, sessionID string, shotNos []int, p SimParams) ([][6][]int64, []*int64, []float64, error) {
	if len(shotNos) < 3 {
		return nil, nil, nil, errBadRequest("mindestens 3 Kalibrier-Schuesse noetig")
	}
	shots, err := a.store.SessionShotsRaw(r.Context(), sessionID)
	if err != nil {
		return nil, nil, nil, err
	}
	wanted := make(map[int]bool, len(shotNos))
	for _, no := range shotNos {
		wanted[no] = true
	}
	var airNs [][6][]int64
	var piezoNs []*int64
	var sounds []float64
	for _, sh := range shots {
		if wanted[sh.ShotNo] && sh.HasRaw {
			airNs = append(airNs, sh.airFor(p))
			piezoNs = append(piezoNs, sh.PiezoNs)
			sounds = append(sounds, sh.soundFor(p))
		}
	}
	if len(airNs) < 3 {
		return nil, nil, nil, errBadRequest("zu wenige der ausgewaehlten Schuesse haben Rohdaten (mind. 3 noetig)")
	}
	return airNs, piezoNs, sounds, nil
}

// calibrateCluster9 optimiert Entfernungskorrekturen und (je nach Auswahl)
// Korrekturparameter auf minimalen Schnittpunkt-Cluster Σ9 - siehe
// sim_optimize.go.
func (a *APIServer) calibrateCluster9(w http.ResponseWriter, r *http.Request) (any, error) {
	body, err := decodeBody[struct {
		Params  SimParams        `json:"params"`
		ShotNos []int            `json:"shot_nos"`
		Options *Cluster9Options `json:"options"`
	}](r)
	if err != nil {
		return nil, errBadRequest("ungueltiger Body: " + err.Error())
	}
	// Sigma9-Optimierung bestimmt die Temperatur selbst - je
	// Schuss gespeicherte Werte (SoundFromShot) gelten hier nicht.
	airNs, _, _, err := a.calibrationShots(r, r.PathValue("id"), body.ShotNos, body.Params)
	if err != nil {
		return nil, err
	}
	opts := DefaultCluster9Options()
	if body.Options != nil {
		opts = *body.Options
	}
	return OptimizeCluster9(airNs, body.Params, opts), nil
}

// meanClusterSum: mittlerer Σ9-Wert (mm) ueber alle loesbaren Schuesse -
// ok=false, wenn kein Schuss loesbar ist.
func meanClusterSum(airNs [][6][]int64, piezoNs []*int64, sounds []float64, p SimParams) (float64, bool) {
	var sum float64
	n := 0
	for k, shot := range airNs {
		var pz *int64
		if k < len(piezoNs) {
			pz = piezoNs[k]
		}
		q := p
		if k < len(sounds) && sounds[k] > 0 {
			q.soundOverride = sounds[k]
		}
		if r := SolveShot(shot, pz, q); r.PosValid && r.ClusterSumUm != nil {
			sum += float64(*r.ClusterSumUm) / 1000
			n++
		}
	}
	if n == 0 {
		return 0, false
	}
	return sum / float64(n), true
}

// candidateOut/bulletShiftOut: API-Form von airCandidate/bulletShiftMic
// (simulator.go) - x/y der Kandidaten werden hier (statt in simulator.go)
// nach Scheibenkoordinaten (0.001mm inkl. OffsetXUm/OffsetYUm) umgerechnet,
// die Kugelkorrektur-Messwerte auf 2 Nachkommastellen (mm) gerundet, wie
// fuer die Detailanzeige gewuenscht.
type candidateOut struct {
	Ref        int     `json:"ref"`
	A          int     `json:"a"`
	B          int     `json:"b"`
	XUm        int64   `json:"x_um"`
	YUm        int64   `json:"y_um"`
	CorrXUm    int64   `json:"corr_x_um"` // wie XUm/YUm, aber MIT Kugeldurchmesser-Korrektur (siehe
	CorrYUm    int64   `json:"corr_y_um"` // airCandidate.CorrX/CorrY in simulator.go)
	ResidualMM float64 `json:"residual_mm"`
	Best       bool    `json:"best"`
	InCluster  bool    `json:"in_cluster"`
}

type bulletShiftOut struct {
	Mic              int     `json:"mic"`
	SignedResidualMM float64 `json:"signed_residual_mm"`
	ShiftMM          float64 `json:"shift_mm"`
}

func round2(v float64) float64 { return math.Round(v*100) / 100 }

// solveShotDetail liefert die vollstaendige Neuberechnung EINES Schusses
// (alle Werte aus SimResult: x_um/y_um/pos_res_um/precision_um/cluster_hits)
// plus alle geloesten 3er-Mikrofon-Kombinationen ("Schnittpunkte" inkl.
// beteiligter Mikrofone und Rest-Fehler) und die Kugeldurchmesser-Korrektur-
// Messwerte je verbleibendem Mikrofon (siehe SolveShotDetail() in
// simulator.go) - fuer die optionale Detailansicht, bewusst als eigener
// Endpoint statt Teil von /simulate, da diese Daten nur fuer jeweils EINEN
// angeklickten Schuss gebraucht werden.
func (a *APIServer) solveShotDetail(w http.ResponseWriter, r *http.Request) (any, error) {
	sessionID := r.PathValue("id")
	no, err := strconv.Atoi(r.PathValue("no"))
	if err != nil {
		return nil, errBadRequest("ungueltige Schussnummer")
	}
	body, err := decodeBody[struct {
		Params SimParams `json:"params"`
	}](r)
	if err != nil {
		return nil, errBadRequest("ungueltiger Body: " + err.Error())
	}

	shots, err := a.store.SessionShotsRaw(r.Context(), sessionID)
	if err != nil {
		return nil, err
	}
	var target *SimShotRaw
	for i := range shots {
		if shots[i].ShotNo == no {
			target = &shots[i]
			break
		}
	}
	if target == nil {
		return nil, &httpError{code: 404, msg: "Schuss nicht gefunden"}
	}
	if !target.HasRaw {
		return nil, errBadRequest("keine Rohdaten fuer diesen Schuss vorhanden")
	}

	res, candidates, bulletShift := SolveSimShotDetail(*target, body.Params)

	cands := make([]candidateOut, len(candidates))
	for i, c := range candidates {
		cands[i] = candidateOut{
			Ref:        c.Ref,
			A:          c.A,
			B:          c.B,
			XUm:        int64(math.Round(float64(c.X)*1000)) + res.EffOffsetXUm,
			YUm:        int64(math.Round(float64(c.Y)*1000)) + res.EffOffsetYUm,
			CorrXUm:    int64(math.Round(float64(c.CorrX)*1000)) + res.EffOffsetXUm,
			CorrYUm:    int64(math.Round(float64(c.CorrY)*1000)) + res.EffOffsetYUm,
			ResidualMM: round2(float64(c.ResidualMM)),
			Best:       c.Best,
			InCluster:  c.InCluster,
		}
	}
	bshifts := make([]bulletShiftOut, len(bulletShift))
	for i, b := range bulletShift {
		bshifts[i] = bulletShiftOut{
			Mic:              b.Mic,
			SignedResidualMM: round2(float64(b.SignedResidualMM)),
			ShiftMM:          round2(float64(b.ShiftMM)),
		}
	}

	return map[string]any{
		"sim":          res,
		"candidates":   cands,
		"bullet_shift": bshifts,
	}, nil
}

func (a *APIServer) listSimulatorConfigs(w http.ResponseWriter, r *http.Request) (any, error) {
	list, err := a.store.ListSimulatorConfigs(r.Context())
	if err != nil {
		return nil, err
	}
	if list == nil {
		list = []SimulatorConfig{}
	}
	return list, nil
}

func (a *APIServer) saveSimulatorConfig(w http.ResponseWriter, r *http.Request) (any, error) {
	body, err := decodeBody[struct {
		Name   string    `json:"name"`
		LaneNo *int      `json:"lane_no"`
		Params SimParams `json:"params"`
	}](r)
	if err != nil {
		return nil, errBadRequest("ungueltiger Body: " + err.Error())
	}
	if body.Name == "" {
		return nil, errBadRequest("name erforderlich")
	}
	id, err := a.store.SaveSimulatorConfig(r.Context(), body.Name, body.LaneNo, body.Params)
	if err != nil {
		return nil, err
	}
	return map[string]string{"id": id}, nil
}

func (a *APIServer) deleteSimulatorConfig(w http.ResponseWriter, r *http.Request) (any, error) {
	if _, err := a.requireTile(w, r, "simulator"); err != nil {
		return nil, err
	}
	return map[string]any{"ok": true}, a.store.DeleteSimulatorConfig(r.Context(), r.PathValue("id"))
}

// ----------------------------------------------------------------------------
// Stammdaten – Gaue
// ----------------------------------------------------------------------------

func (a *APIServer) listGaue(w http.ResponseWriter, r *http.Request) (any, error) {
	return a.store.ListGaue(r.Context())
}

func (a *APIServer) createGau(w http.ResponseWriter, r *http.Request) (any, error) {
	body, err := decodeBody[struct {
		GauNo string `json:"gau_no"`
		Name  string `json:"name"`
	}](r)
	if err != nil || body.GauNo == "" || body.Name == "" {
		return nil, errBadRequest("gau_no und name erforderlich")
	}
	id, err := a.store.CreateGau(r.Context(), body.GauNo, body.Name)
	if err != nil {
		return nil, err
	}
	w.WriteHeader(http.StatusCreated)
	return map[string]string{"id": id}, nil
}

func (a *APIServer) updateGau(w http.ResponseWriter, r *http.Request) (any, error) {
	body, err := decodeBody[struct {
		GauNo string `json:"gau_no"`
		Name  string `json:"name"`
	}](r)
	if err != nil || body.GauNo == "" || body.Name == "" {
		return nil, errBadRequest("gau_no und name erforderlich")
	}
	if err := a.store.UpdateGau(r.Context(), r.PathValue("id"), body.GauNo, body.Name); err != nil {
		return nil, err
	}
	return map[string]any{"ok": true}, nil
}

func (a *APIServer) deleteGau(w http.ResponseWriter, r *http.Request) (any, error) {
	if err := a.store.DeleteGau(r.Context(), r.PathValue("id")); err != nil {
		return nil, err
	}
	return map[string]any{"ok": true}, nil
}

// ----------------------------------------------------------------------------
// Stammdaten – Vereine
// ----------------------------------------------------------------------------

func (a *APIServer) listClubs(w http.ResponseWriter, r *http.Request) (any, error) {
	return a.store.ListClubsFull(r.Context())
}

func (a *APIServer) createClub(w http.ResponseWriter, r *http.Request) (any, error) {
	body, err := decodeBody[ClubFull](r)
	if err != nil || body.Name == "" {
		return nil, errBadRequest("name erforderlich")
	}
	id, err := a.store.CreateClub(r.Context(), body)
	if err != nil {
		return nil, err
	}
	w.WriteHeader(http.StatusCreated)
	return map[string]string{"id": id}, nil
}

func (a *APIServer) updateClub(w http.ResponseWriter, r *http.Request) (any, error) {
	body, err := decodeBody[ClubFull](r)
	if err != nil || body.Name == "" {
		return nil, errBadRequest("name erforderlich")
	}
	body.ID = r.PathValue("id")
	if err := a.store.UpdateClub(r.Context(), body); err != nil {
		return nil, err
	}
	return map[string]any{"ok": true}, nil
}

func (a *APIServer) deleteClub(w http.ResponseWriter, r *http.Request) (any, error) {
	if err := a.store.DeleteClub(r.Context(), r.PathValue("id")); err != nil {
		return nil, err
	}
	return map[string]any{"ok": true}, nil
}

func (a *APIServer) importClubs(w http.ResponseWriter, r *http.Request) (any, error) {
	body, err := decodeBody[struct {
		Clubs      []ImportClubEntry `json:"clubs"`
		CreateGaue bool              `json:"create_gaue"`
	}](r)
	if err != nil || len(body.Clubs) == 0 {
		return nil, errBadRequest("clubs erforderlich")
	}
	created, updated, err := a.store.ImportClubs(r.Context(), body.Clubs, body.CreateGaue)
	if err != nil {
		return nil, err
	}
	return map[string]any{"created": created, "updated": updated}, nil
}

func (a *APIServer) recalculateClubMemberCounts(w http.ResponseWriter, r *http.Request) (any, error) {
	count, err := a.store.RecalculateAllClubMemberCounts(r.Context())
	if err != nil {
		return nil, err
	}
	return map[string]any{"count": count}, nil
}

// ----------------------------------------------------------------------------
// Stammdaten – Schützen (vollständig)
// ----------------------------------------------------------------------------

func (a *APIServer) listShootersFull(w http.ResponseWriter, r *http.Request) (any, error) {
	q := r.URL.Query().Get("q")
	clubID := r.URL.Query().Get("club_id")
	page, _ := strconv.Atoi(r.URL.Query().Get("page"))
	if page < 1 {
		page = 1
	}
	pageSize, _ := strconv.Atoi(r.URL.Query().Get("page_size"))
	if pageSize < 10 || pageSize > 500 {
		pageSize = 50
	}
	list, total, err := a.store.ListShootersFull(r.Context(), q, clubID, pageSize, (page-1)*pageSize)
	if err != nil {
		return nil, err
	}
	return map[string]any{"shooters": list, "total": total, "page": page, "page_size": pageSize}, nil
}

func (a *APIServer) createShooterFull(w http.ResponseWriter, r *http.Request) (any, error) {
	body, err := decodeBody[ShooterFull](r)
	if err != nil || body.LastName == "" {
		return nil, errBadRequest("last_name erforderlich")
	}
	id, err := a.store.CreateShooterFull(r.Context(), body)
	if err != nil {
		return nil, err
	}
	w.WriteHeader(http.StatusCreated)
	return map[string]string{"id": id}, nil
}

func (a *APIServer) updateShooterFull(w http.ResponseWriter, r *http.Request) (any, error) {
	body, err := decodeBody[ShooterFull](r)
	if err != nil || body.LastName == "" {
		return nil, errBadRequest("last_name erforderlich")
	}
	body.ID = r.PathValue("id")
	if err := a.store.UpdateShooterFull(r.Context(), body); err != nil {
		return nil, err
	}
	return map[string]any{"ok": true}, nil
}

func (a *APIServer) deleteShooter(w http.ResponseWriter, r *http.Request) (any, error) {
	snap := a.auditSnapshot(r.Context(), sqlSnapshotShooter, r.PathValue("id"))
	if err := a.store.DeleteShooterFull(r.Context(), r.PathValue("id")); err != nil {
		return nil, err
	}
	a.auditAfterDelete(r.Context(), "shooter_deleted", snap)
	return map[string]any{"ok": true}, nil
}

func (a *APIServer) recalculateSportsClasses(w http.ResponseWriter, r *http.Request) (any, error) {
	body, err := decodeBody[struct {
		Year int `json:"year"`
	}](r)
	if err != nil || body.Year < 1900 || body.Year > 2200 {
		return nil, errBadRequest("gueltiges Sportjahr erforderlich")
	}
	return a.store.RecalculateSportsClasses(r.Context(), body.Year)
}

func (a *APIServer) importMembers(w http.ResponseWriter, r *http.Request) (any, error) {
	body, err := decodeBody[struct {
		Rows []MemberRow `json:"rows"`
	}](r)
	if err != nil || len(body.Rows) == 0 {
		return nil, errBadRequest("rows erforderlich")
	}
	created, updated, skipped, err := a.store.ImportMembers(r.Context(), body.Rows)
	if err != nil {
		return nil, err
	}
	return map[string]any{"created": created, "updated": updated, "skipped": skipped}, nil
}

// ----------------------------------------------------------------------------
// Mannschaften
// ----------------------------------------------------------------------------

func (a *APIServer) listTeams(w http.ResponseWriter, r *http.Request) (any, error) {
	q := r.URL.Query()
	list, err := a.store.ListTeams(r.Context(),
		q.Get("club_id"), q.Get("gau_id"),
		q.Get("active") == "1")
	if err != nil {
		return nil, err
	}
	return list, nil
}

func (a *APIServer) createTeam(w http.ResponseWriter, r *http.Request) (any, error) {
	body, err := decodeBody[Team](r)
	if err != nil || body.Name == "" {
		return nil, errBadRequest("name erforderlich")
	}
	id, err := a.store.CreateTeam(r.Context(), body)
	if err != nil {
		return nil, err
	}
	w.WriteHeader(http.StatusCreated)
	return map[string]string{"id": id}, nil
}

func (a *APIServer) updateTeam(w http.ResponseWriter, r *http.Request) (any, error) {
	body, err := decodeBody[Team](r)
	if err != nil || body.Name == "" {
		return nil, errBadRequest("name erforderlich")
	}
	body.ID = r.PathValue("id")
	if err := a.store.UpdateTeam(r.Context(), body); err != nil {
		return nil, err
	}
	return map[string]any{"ok": true}, nil
}

func (a *APIServer) deleteTeam(w http.ResponseWriter, r *http.Request) (any, error) {
	if err := a.store.DeleteTeam(r.Context(), r.PathValue("id")); err != nil {
		return nil, err
	}
	return map[string]any{"ok": true}, nil
}

func (a *APIServer) listTeamMembers(w http.ResponseWriter, r *http.Request) (any, error) {
	list, err := a.store.ListTeamMembers(r.Context(), r.PathValue("id"))
	if err != nil {
		return nil, err
	}
	return list, nil
}

func (a *APIServer) addTeamMember(w http.ResponseWriter, r *http.Request) (any, error) {
	body, err := decodeBody[struct {
		ShooterID string `json:"shooter_id"`
		Position  *int   `json:"position"`
		JoinedAt  string `json:"joined_at"`
		Notes     string `json:"notes"`
	}](r)
	if err != nil || body.ShooterID == "" {
		return nil, errBadRequest("shooter_id erforderlich")
	}
	if err := a.store.AddTeamMember(r.Context(),
		r.PathValue("id"), body.ShooterID, body.Position, body.JoinedAt, body.Notes,
	); err != nil {
		return nil, err
	}
	return map[string]any{"ok": true}, nil
}

func (a *APIServer) removeTeamMember(w http.ResponseWriter, r *http.Request) (any, error) {
	if err := a.store.RemoveTeamMember(r.Context(),
		r.PathValue("id"), r.PathValue("shooterID"),
	); err != nil {
		return nil, err
	}
	return map[string]any{"ok": true}, nil
}

// ----------------------------------------------------------------------------
// Sportklassen
// ----------------------------------------------------------------------------

func (a *APIServer) listShooterClasses(w http.ResponseWriter, r *http.Request) (any, error) {
	return a.store.ListShooterClasses(r.Context())
}

func (a *APIServer) createShooterClass(w http.ResponseWriter, r *http.Request) (any, error) {
	body, err := decodeBody[ShooterClass](r)
	if err != nil || body.Code == "" || body.Name == "" {
		return nil, errBadRequest("code und name erforderlich")
	}
	id, err := a.store.CreateShooterClass(r.Context(), body)
	if err != nil {
		return nil, err
	}
	w.WriteHeader(http.StatusCreated)
	return map[string]string{"id": id}, nil
}

func (a *APIServer) updateShooterClass(w http.ResponseWriter, r *http.Request) (any, error) {
	body, err := decodeBody[ShooterClass](r)
	if err != nil || body.Code == "" || body.Name == "" {
		return nil, errBadRequest("code und name erforderlich")
	}
	body.ID = r.PathValue("id")
	if err := a.store.UpdateShooterClass(r.Context(), body); err != nil {
		return nil, err
	}
	return map[string]any{"ok": true}, nil
}

func (a *APIServer) deleteShooterClass(w http.ResponseWriter, r *http.Request) (any, error) {
	if err := a.store.DeleteShooterClass(r.Context(), r.PathValue("id")); err != nil {
		return nil, err
	}
	return map[string]any{"ok": true}, nil
}

func (a *APIServer) importShooterClasses(w http.ResponseWriter, r *http.Request) (any, error) {
	body, err := decodeBody[struct {
		Classes []ShooterClass `json:"classes"`
	}](r)
	if err != nil || len(body.Classes) == 0 {
		return nil, errBadRequest("classes erforderlich")
	}
	created, updated, err := a.store.ImportShooterClasses(r.Context(), body.Classes)
	if err != nil {
		return nil, err
	}
	return map[string]any{"created": created, "updated": updated}, nil
}

// ----------------------------------------------------------------------------
// Wettkämpfe
// ----------------------------------------------------------------------------

func (a *APIServer) listCompetitions(w http.ResponseWriter, r *http.Request) (any, error) {
	q := r.URL.Query()
	status := q.Get("status")
	// Archivierte Wettkämpfe werden standardmäßig ausgeblendet;
	// include_archived=1 oder status=archived schaltet sie ein.
	includeArchived := q.Get("include_archived") == "1" || status == "archived"
	list, err := a.store.ListCompetitions(r.Context(),
		q.Get("type"), status, q.Get("active") == "1", includeArchived)
	if err != nil {
		return nil, err
	}
	return list, nil
}

func (a *APIServer) getCompetition(w http.ResponseWriter, r *http.Request) (any, error) {
	c, err := a.store.GetCompetition(r.Context(), r.PathValue("id"))
	if err != nil {
		if errors.Is(err, pgx.ErrNoRows) {
			return nil, &httpError{code: http.StatusNotFound, msg: "Wettkampf nicht gefunden"}
		}
		return nil, err
	}
	return c, nil
}

func (a *APIServer) createCompetition(w http.ResponseWriter, r *http.Request) (any, error) {
	body, err := decodeBody[Competition](r)
	if err != nil || body.Name == "" || body.Type == "" {
		return nil, errBadRequest("name und type erforderlich")
	}
	if body.Status == "" {
		body.Status = "planned"
	}
	if err := checkTrainingFlag(&body); err != nil {
		return nil, err
	}
	id, err := a.store.CreateCompetition(r.Context(), body)
	if err != nil {
		return nil, err
	}
	w.WriteHeader(http.StatusCreated)
	return map[string]string{"id": id}, nil
}

func (a *APIServer) updateCompetition(w http.ResponseWriter, r *http.Request) (any, error) {
	body, err := decodeBody[Competition](r)
	if err != nil || body.Name == "" {
		return nil, errBadRequest("name erforderlich")
	}
	body.ID = r.PathValue("id")
	if body.Status == "" {
		body.Status = "planned"
	}
	if err := checkTrainingFlag(&body); err != nil {
		return nil, err
	}
	if !body.Training {
		var n int
		_ = a.store.pool.QueryRow(r.Context(), `SELECT count(*) FROM training_gegner WHERE event_id::text = $1`, body.ID).Scan(&n)
		if n > 0 {
			return nil, &httpError{code: http.StatusConflict, msg: "Der Wettkampf hat virtuelle Gegner – zuerst entfernen, dann „Trainingswettkampf“ abschalten."}
		}
	}
	if err := a.store.UpdateCompetition(r.Context(), body); err != nil {
		return nil, err
	}
	return map[string]any{"ok": true}, nil
}

func (a *APIServer) deleteCompetition(w http.ResponseWriter, r *http.Request) (any, error) {
	snap := a.auditSnapshot(r.Context(), sqlSnapshotCompetition, r.PathValue("id"))
	if err := a.store.DeleteCompetition(r.Context(), r.PathValue("id")); err != nil {
		return nil, err
	}
	a.auditAfterDelete(r.Context(), "competition_deleted", snap)
	return map[string]any{"ok": true}, nil
}

func (a *APIServer) setCompetitionStatus(w http.ResponseWriter, r *http.Request) (any, error) {
	body, err := decodeBody[struct {
		Status string `json:"status"`
	}](r)
	if err != nil || body.Status == "" {
		return nil, errBadRequest("status erforderlich")
	}
	if err := a.store.SetCompetitionStatus(r.Context(), r.PathValue("id"), body.Status); err != nil {
		return nil, err
	}
	return map[string]any{"ok": true}, nil
}

func (a *APIServer) listParticipants(w http.ResponseWriter, r *http.Request) (any, error) {
	list, err := a.store.ListParticipants(r.Context(), r.PathValue("id"))
	if err != nil {
		return nil, err
	}
	return list, nil
}

func (a *APIServer) addParticipant(w http.ResponseWriter, r *http.Request) (any, error) {
	body, err := decodeBody[CompetitionParticipant](r)
	if err != nil {
		return nil, err
	}
	if body.TeamID == "" && body.ClubID == "" && body.GauID == "" {
		return nil, errBadRequest("team_id, club_id oder gau_id erforderlich")
	}
	id, err := a.store.AddParticipant(r.Context(), r.PathValue("id"), body)
	if err != nil {
		return nil, err
	}
	w.WriteHeader(http.StatusCreated)
	return map[string]string{"id": id}, nil
}

func (a *APIServer) removeParticipant(w http.ResponseWriter, r *http.Request) (any, error) {
	if err := a.store.RemoveParticipant(r.Context(), r.PathValue("pid")); err != nil {
		return nil, err
	}
	return map[string]any{"ok": true}, nil
}

func (a *APIServer) listStarters(w http.ResponseWriter, r *http.Request) (any, error) {
	list, err := a.store.ListStarters(r.Context(), r.PathValue("id"))
	if err != nil {
		return nil, err
	}
	return list, nil
}

func (a *APIServer) addStarter(w http.ResponseWriter, r *http.Request) (any, error) {
	body, err := decodeBody[struct {
		ShooterID    string `json:"shooter_id"`
		DisciplineID string `json:"discipline_id"`
		TeamID       string `json:"team_id"`
		StartNo      string `json:"start_no"`
		Role         string `json:"role"`
	}](r)
	if err != nil || body.ShooterID == "" {
		return nil, errBadRequest("shooter_id erforderlich")
	}
	// Bei einem Rundenwettkampf muss jeder Starter einer Mannschaft (Heim/Gast)
	// zugeordnet sein - sonst taucht er in der Auswertung als "(Ohne
	// Mannschaft)" auf, was es dort per Definition nicht geben darf. Das
	// UI verhindert das inzwischen auch (wettkampf-bearbeiten.html
	// renderStarters), diese Pruefung ist die serverseitige Absicherung.
	if body.TeamID == "" {
		comp, err := a.store.GetCompetition(r.Context(), r.PathValue("id"))
		if err == nil && comp.Type == "runde" {
			return nil, errBadRequest("bei einem Rundenwettkampf muss jeder Starter einer Mannschaft zugeordnet werden")
		}
	}
	id, err := a.store.AddStarter(r.Context(),
		r.PathValue("id"), body.ShooterID, body.DisciplineID, body.TeamID, body.StartNo, body.Role)
	if err != nil {
		return nil, err
	}
	w.WriteHeader(http.StatusCreated)
	return map[string]string{"id": id}, nil
}

func (a *APIServer) importTeamStarters(w http.ResponseWriter, r *http.Request) (any, error) {
	body, err := decodeBody[struct {
		TeamID string `json:"team_id"`
	}](r)
	if err != nil || body.TeamID == "" {
		return nil, errBadRequest("team_id erforderlich")
	}
	n, err := a.store.ImportTeamStarters(r.Context(), r.PathValue("id"), body.TeamID)
	if err != nil {
		return nil, err
	}
	return map[string]any{"added": n}, nil
}

// getLaneUILock / putLaneUILock: Bedienung an der Schuetzenanzeige sperren
// (Standsteuerung setzt, der Stand-PC pollt - siehe standpc/uilock.go).
func (a *APIServer) getLaneUILock(w http.ResponseWriter, r *http.Request) (any, error) {
	no, err := strconv.Atoi(r.PathValue("no"))
	if err != nil {
		return nil, errBadRequest("ungueltige Standnummer")
	}
	var locked bool
	err = a.store.pool.QueryRow(r.Context(), `SELECT ui_locked FROM lanes WHERE lane_no=$1`, no).Scan(&locked)
	if errors.Is(err, pgx.ErrNoRows) {
		return map[string]bool{"locked": false}, nil
	}
	return map[string]bool{"locked": locked}, err
}

func (a *APIServer) putLaneUILock(w http.ResponseWriter, r *http.Request) (any, error) {
	no, err := strconv.Atoi(r.PathValue("no"))
	if err != nil {
		return nil, errBadRequest("ungueltige Standnummer")
	}
	body, err := decodeBody[struct {
		Locked bool `json:"locked"`
	}](r)
	if err != nil {
		return nil, errBadRequest("ungueltiger Body")
	}
	tag, err := a.store.pool.Exec(r.Context(), `UPDATE lanes SET ui_locked=$1 WHERE lane_no=$2`, body.Locked, no)
	if err != nil {
		return nil, err
	}
	if tag.RowsAffected() == 0 {
		return nil, errBadRequest(fmt.Sprintf("Stand %d unbekannt", no))
	}
	return map[string]bool{"locked": body.Locked}, nil
}

// startLaneTime: POST /api/lanes/{no}/time-start - "Zeit starten".
func (a *APIServer) startLaneTime(w http.ResponseWriter, r *http.Request) (any, error) {
	no, err := strconv.Atoi(r.PathValue("no"))
	if err != nil {
		return nil, errBadRequest("ungueltige Standnummer")
	}
	if err := a.store.StartSessionTime(r.Context(), no); err != nil {
		return nil, errBadRequest(err.Error())
	}
	return map[string]any{"ok": true}, nil
}

// startLaneSeries: POST /api/lanes/{no}/series-start - "Serie starten"
// (mehrteilige Disziplin mit Serienmodus, discipline_parts.go).
func (a *APIServer) startLaneSeries(w http.ResponseWriter, r *http.Request) (any, error) {
	no, err := strconv.Atoi(r.PathValue("no"))
	if err != nil {
		return nil, errBadRequest("ungueltige Standnummer")
	}
	if err := a.store.StartSeries(r.Context(), no); err != nil {
		return nil, err
	}
	return map[string]any{"ok": true}, nil
}

// setStarterPair: PUT .../starters/{sid}/pair {pair_no: 1..5 | null}
func (a *APIServer) setStarterPair(w http.ResponseWriter, r *http.Request) (any, error) {
	body, err := decodeBody[struct {
		PairNo *int `json:"pair_no"`
	}](r)
	if err != nil {
		return nil, errBadRequest("ungueltiger Body")
	}
	if body.PairNo != nil && (*body.PairNo < 1 || *body.PairNo > 5) {
		return nil, errBadRequest("Paarung 1 bis 5")
	}
	if err := a.store.SetStarterPair(r.Context(), r.PathValue("id"), r.PathValue("sid"), body.PairNo); err != nil {
		return nil, err
	}
	return map[string]any{"ok": true}, nil
}

func (a *APIServer) setStarterRole(w http.ResponseWriter, r *http.Request) (any, error) {
	body, err := decodeBody[struct {
		Role string `json:"role"`
	}](r)
	if err != nil || body.Role == "" {
		return nil, errBadRequest("role erforderlich (S, E oder AK)")
	}
	if body.Role != "S" && body.Role != "E" && body.Role != "AK" {
		return nil, errBadRequest("ungültige Rolle – erlaubt: S, E, AK")
	}
	if err := a.store.SetStarterRole(r.Context(), r.PathValue("sid"), body.Role); err != nil {
		return nil, err
	}
	return map[string]any{"ok": true}, nil
}

func (a *APIServer) removeStarter(w http.ResponseWriter, r *http.Request) (any, error) {
	snap := a.auditSnapshot(r.Context(), sqlSnapshotStarter, r.PathValue("sid"))
	if err := a.store.RemoveStarter(r.Context(), r.PathValue("sid")); err != nil {
		return nil, err
	}
	a.auditAfterDelete(r.Context(), "starter_removed", snap)
	return map[string]any{"ok": true}, nil
}

func (a *APIServer) listResults(w http.ResponseWriter, r *http.Request) (any, error) {
	q := r.URL.Query()
	results, err := a.store.ListResults(r.Context(),
		q.Get("date"), q.Get("name"), q.Get("event_id"), q.Get("raw_data_only") == "1",
		q.Get("maintenance"))
	if err != nil {
		return nil, err
	}
	// Live-Daten einmergen: Schüsse vom StandPC die noch nicht in der DB sind
	for i := range results {
		if results[i].ShotCount > 0 {
			continue
		}
		v, ok := a.liveStates.Load(results[i].LaneNo)
		if !ok {
			continue
		}
		ls := v.(LaneLiveState)
		if ls.WertungCount == 0 {
			continue
		}
		results[i].ShotCount = ls.WertungCount
		results[i].TotalRings = ls.TotalRings
		results[i].TotalDecimal = ls.TotalDecimal
		results[i].LiveData = true
	}
	return results, nil
}

// ── Standaktion: StandPC-URL ─────────────────────────────────────────────────

func (a *APIServer) setLaneStandpcURL(w http.ResponseWriter, r *http.Request) (any, error) {
	no, err := strconv.Atoi(r.PathValue("no"))
	if err != nil {
		return nil, errBadRequest("ungültige Lane-Nummer")
	}
	var body struct {
		URL string `json:"url"`
	}
	if err := json.NewDecoder(r.Body).Decode(&body); err != nil {
		return nil, errBadRequest("ungültiger Body")
	}
	if err := a.store.SetLaneStandpcURL(r.Context(), no, body.URL); err != nil {
		return nil, err
	}
	return map[string]string{"status": "ok"}, nil
}

// ── Standaktion: Proxy zu StandPC ───────────────────────────────────────────

func standpcURL(lanes []Lane, laneNo int) (string, error) {
	for _, l := range lanes {
		if l.LaneNo == laneNo {
			if l.StandPCURL == "" {
				return "", fmt.Errorf("keine StandPC-URL für Stand %d konfiguriert", laneNo)
			}
			return l.StandPCURL, nil
		}
	}
	return "", errNotFound(fmt.Sprintf("Stand %d nicht gefunden", laneNo))
}

func (a *APIServer) proxyLocalSessionShots(w http.ResponseWriter, r *http.Request) (any, error) {
	no, err := strconv.Atoi(r.PathValue("no"))
	if err != nil {
		return nil, errBadRequest("ungültige Lane-Nummer")
	}
	sid := r.PathValue("sid")
	lanes, err := a.store.ListLanes(r.Context())
	if err != nil {
		return nil, err
	}
	base, err := standpcURL(lanes, no)
	if err != nil {
		return nil, err
	}
	return proxyGet(base + "/api/local-sessions/" + sid + "/shots")
}

func proxyGet(url string) (any, error) {
	client := standpcHTTPClient(5 * time.Second)
	resp, err := client.Get(url)
	if err != nil {
		return nil, fmt.Errorf("StandPC nicht erreichbar: %w", err)
	}
	defer resp.Body.Close()
	var result any
	if err := json.NewDecoder(resp.Body).Decode(&result); err != nil {
		return nil, fmt.Errorf("StandPC-Antwort ungültig: %w", err)
	}
	return result, nil
}

// ── Standaktion: Transfer ───────────────────────────────────────────────────

func (a *APIServer) transferSession(w http.ResponseWriter, r *http.Request) (any, error) {
	var body struct {
		SessionID string `json:"session_id"`
		ToLaneNo  int    `json:"to_lane_no"`
	}
	if err := json.NewDecoder(r.Body).Decode(&body); err != nil {
		return nil, errBadRequest("ungültiger Body")
	}
	if body.SessionID == "" || body.ToLaneNo == 0 {
		return nil, errBadRequest("session_id und to_lane_no erforderlich")
	}
	if err := a.spiele.TransferSession(r.Context(), body.SessionID, body.ToLaneNo); err != nil {
		return nil, err
	}
	return map[string]string{"status": "ok"}, nil
}

// ── Standaktion: Import ─────────────────────────────────────────────────────

func (a *APIServer) importSession(w http.ResponseWriter, r *http.Request) (any, error) {
	var body struct {
		SessionID string       `json:"session_id"` // Ziel-Session in DB
		LaneNo    int          `json:"lane_no"`    // StandPC für Schüsse
		LocalSID  string       `json:"local_sid"`  // Session-ID im lokalen Log
		Shots     []ImportShot `json:"shots"`      // direkt mitgeliefert ODER
	}
	if err := json.NewDecoder(r.Body).Decode(&body); err != nil {
		return nil, errBadRequest("ungültiger Body")
	}
	if body.SessionID == "" {
		return nil, errBadRequest("session_id erforderlich")
	}

	shots := body.Shots

	// Wenn keine Schüsse direkt mitgeliefert wurden, vom StandPC nachladen
	if len(shots) == 0 && body.LaneNo > 0 && body.LocalSID != "" {
		lanes, err := a.store.ListLanes(r.Context())
		if err != nil {
			return nil, err
		}
		base, err := standpcURL(lanes, body.LaneNo)
		if err != nil {
			return nil, err
		}
		client := &http.Client{Timeout: 10 * time.Second}
		resp, err := client.Get(base + "/api/local-sessions/" + body.LocalSID + "/shots")
		if err != nil {
			return nil, fmt.Errorf("StandPC nicht erreichbar: %w", err)
		}
		defer resp.Body.Close()
		raw, _ := io.ReadAll(resp.Body)

		// StandPC liefert []Shot (standpc-Format), in ImportShot umwandeln
		var rawShots []struct {
			ShotNo         int     `json:"shot_no"`
			Mode           string  `json:"mode"`
			FiredAt        string  `json:"fired_at"`
			XMM            float64 `json:"x_mm"`
			YMM            float64 `json:"y_mm"`
			Ring           int     `json:"ring"`
			Decimal        float64 `json:"decimal"`
			InnerTen       bool    `json:"inner_ten"`
			CenterDistance float64 `json:"center_distance"`
			Seq            int     `json:"seq"`
			RawTNs         []int64 `json:"raw_t_ns"`
			SensorHits     int     `json:"sensor_hits"`
			Confidence     float64 `json:"confidence"`
			Rejected       bool    `json:"rejected"`
		}
		if err := json.Unmarshal(raw, &rawShots); err != nil {
			return nil, fmt.Errorf("StandPC-Antwort ungültig: %w", err)
		}
		shotNo := 1
		for _, s := range rawShots {
			if s.Rejected {
				continue
			}
			shots = append(shots, ImportShot{
				ShotNo:         shotNo,
				Kind:           s.Mode,
				FiredAt:        s.FiredAt,
				XMM:            s.XMM,
				YMM:            s.YMM,
				Ring:           s.Ring,
				Decimal:        s.Decimal,
				InnerTen:       s.InnerTen,
				CenterDistance: s.CenterDistance,
				Seq:            s.Seq,
				RawTNs:         s.RawTNs,
				SensorHits:     s.SensorHits,
				Confidence:     s.Confidence,
			})
			shotNo++
		}
	}

	if err := a.store.ImportShots(r.Context(), body.SessionID, shots); err != nil {
		return nil, err
	}
	return map[string]any{"imported": len(shots)}, nil
}

func errBadRequest(msg string) error {
	return &httpError{code: http.StatusBadRequest, msg: msg}
}

type httpError struct {
	code int
	msg  string
}

func (e *httpError) Error() string { return e.msg }

// ── Standaktion: Disziplinen übertragen ─────────────────────────────────────

func (a *APIServer) pushDisciplinesToStandPC(w http.ResponseWriter, r *http.Request) (any, error) {
	no, err := strconv.Atoi(r.PathValue("no"))
	if err != nil {
		return nil, errBadRequest("ungültige Lane-Nummer")
	}

	// Body: { "default": "LG-40", "discipline_ids": ["uuid1","uuid2",...] }
	var body struct {
		Default       string   `json:"default"`
		DisciplineIDs []string `json:"discipline_ids"`
	}
	if err := json.NewDecoder(r.Body).Decode(&body); err != nil {
		return nil, errBadRequest("ungültiger Body")
	}

	// Alle aktiven Disziplinen laden
	all, err := a.store.ListDisciplinesFull(r.Context())
	if err != nil {
		return nil, err
	}

	// Filtern nach übergebenen IDs; wenn keine IDs übergeben → alle aktiven
	type standpcDef struct {
		Name           string `json:"name"`
		TargetNo       int    `json:"target_no"`
		TrialShots     int    `json:"trial_shots"`
		ScoringShots   int    `json:"scoring_shots"`
		ShotsPerSeries int    `json:"shots_per_series"`
		DecimalScoring bool   `json:"decimal_scoring"`
		Anzeige        string `json:"anzeige"`
		GlueckWertung  string `json:"glueck_wertung,omitempty"`
	}

	idSet := map[string]bool{}
	for _, id := range body.DisciplineIDs {
		idSet[id] = true
	}

	var defs []standpcDef
	for _, d := range all {
		if !d.Active {
			continue
		}
		if len(idSet) > 0 && !idSet[d.ID] {
			continue
		}
		targetNo, ok := matchTargetNoByName(d.TargetName)
		if g := glueckByNo(d.TargetGlueckNo); g != nil {
			targetNo, ok = g.No, true // Glücksscheibe: Katalognummer
		}
		if !ok {
			continue // Scheibenname enthaelt keines der bekannten Kuerzel LG/ZS/SP/LP
		}
		trialShots := 100
		if d.MaxSightingShots != nil {
			trialShots = *d.MaxSightingShots
		}
		defs = append(defs, standpcDef{
			Name:           d.Name,
			TargetNo:       targetNo,
			TrialShots:     trialShots,
			ScoringShots:   d.MatchShotCount,
			ShotsPerSeries: d.ShotsPerSeries,
			DecimalScoring: d.DecimalScoring,
			Anzeige:        d.Anzeige,
			GlueckWertung:  d.GlueckWertung,
		})
	}

	if len(defs) == 0 {
		return nil, &httpError{code: 400, msg: "keine übertragbaren Disziplinen (Scheibenname enthält keines der Kürzel LG/ZS/SP/LP und ist keine Glücksscheibe)"}
	}

	if body.Default == "" && len(defs) > 0 {
		body.Default = defs[0].Name
	}

	payload := map[string]any{
		"default":     body.Default,
		"disciplines": defs,
	}

	lanes, err := a.store.ListLanes(r.Context())
	if err != nil {
		return nil, err
	}
	base, err := standpcURL(lanes, no)
	if err != nil {
		return nil, err
	}

	data, _ := json.Marshal(payload)
	client := standpcHTTPClient(5 * time.Second)
	req, err := http.NewRequest(http.MethodPut, base+"/api/disciplines/config",
		io.NopCloser(io.Reader(bytes.NewReader(data))))
	if err != nil {
		return nil, err
	}
	req.Header.Set("Content-Type", "application/json")
	resp, err := client.Do(req)
	if err != nil {
		return nil, fmt.Errorf("StandPC nicht erreichbar: %w", err)
	}
	defer resp.Body.Close()
	var result any
	json.NewDecoder(resp.Body).Decode(&result)
	return result, nil
}

// ── Auswertung ──────────────────────────────────────────────────────────────

func (a *APIServer) listRundenwettkampfResults(w http.ResponseWriter, r *http.Request) (any, error) {
	eventID := r.URL.Query().Get("event_id")
	if eventID == "" {
		return nil, errBadRequest("event_id erforderlich")
	}
	return a.store.ListRundenwettkampfResults(r.Context(), eventID)
}

func (a *APIServer) listGruppenwettkampfData(w http.ResponseWriter, r *http.Request) (any, error) {
	eventID := r.URL.Query().Get("event_id")
	if eventID == "" {
		return nil, errBadRequest("event_id erforderlich")
	}
	return a.store.ListGruppenwettkampfData(r.Context(), eventID)
}

func (a *APIServer) listSavedAuswertungen(w http.ResponseWriter, r *http.Request) (any, error) {
	eventID := r.URL.Query().Get("event_id")
	list, err := a.store.ListSavedAuswertungen(r.Context(), eventID)
	if err != nil {
		return nil, err
	}
	if list == nil {
		list = []SavedAuswertung{}
	}
	return list, nil
}

func (a *APIServer) createSavedAuswertung(w http.ResponseWriter, r *http.Request) (any, error) {
	var body struct {
		Name    string         `json:"name"`
		Type    string         `json:"type"`
		EventID string         `json:"event_id"`
		Params  map[string]any `json:"params"`
	}
	if err := json.NewDecoder(r.Body).Decode(&body); err != nil {
		return nil, err
	}
	if body.Name == "" {
		return nil, errBadRequest("name erforderlich")
	}
	if body.Type == "" {
		body.Type = "runde"
	}
	if body.Params == nil {
		body.Params = map[string]any{}
	}
	id, err := a.store.CreateSavedAuswertung(r.Context(), body.Name, body.Type, body.EventID, body.Params)
	if err != nil {
		return nil, err
	}
	return map[string]string{"id": id}, nil
}

func (a *APIServer) deleteSavedAuswertung(w http.ResponseWriter, r *http.Request) (any, error) {
	id := r.PathValue("id")
	return nil, a.store.DeleteSavedAuswertung(r.Context(), id)
}

// ─────────────────────────────────────────────────────────────────────────────
// Archiv
// ─────────────────────────────────────────────────────────────────────────────

func (a *APIServer) listArchivedEvents(w http.ResponseWriter, r *http.Request) (any, error) {
	return a.store.ListArchivedEventsWithStats(r.Context())
}

type archiveRequest struct {
	EventIDs       []string `json:"event_ids"`
	IncludeOrphans bool     `json:"include_orphans"`
}

// archiveExport exportiert die angegebenen Events als JSON-Datei (kein Löschen).
func (a *APIServer) archiveExport(w http.ResponseWriter, r *http.Request) {
	var req archiveRequest
	if err := json.NewDecoder(r.Body).Decode(&req); err != nil || len(req.EventIDs) == 0 {
		http.Error(w, `{"error":"event_ids erforderlich"}`, http.StatusBadRequest)
		return
	}
	bundle, err := a.store.ExportArchivedEvents(r.Context(), req.EventIDs, req.IncludeOrphans)
	if err != nil {
		http.Error(w, fmt.Sprintf(`{"error":%q}`, err.Error()), http.StatusInternalServerError)
		return
	}
	sendBundleDownload(w, bundle)
}

// archiveExportDelete exportiert UND löscht die angegebenen Events.
func (a *APIServer) archiveExportDelete(w http.ResponseWriter, r *http.Request) {
	var req archiveRequest
	if err := json.NewDecoder(r.Body).Decode(&req); err != nil || len(req.EventIDs) == 0 {
		http.Error(w, `{"error":"event_ids erforderlich"}`, http.StatusBadRequest)
		return
	}
	bundle, err := a.store.ExportArchivedEvents(r.Context(), req.EventIDs, req.IncludeOrphans)
	if err != nil {
		http.Error(w, fmt.Sprintf(`{"error":%q}`, err.Error()), http.StatusInternalServerError)
		return
	}
	snap := a.auditSnapshot(r.Context(), sqlSnapshotEvents, req.EventIDs)
	psIDs, err := a.store.DeleteArchivedEvents(r.Context(), req.EventIDs, req.IncludeOrphans)
	if err != nil {
		code := http.StatusInternalServerError
		var he *httpError
		if errors.As(err, &he) {
			code = he.code
		}
		http.Error(w, fmt.Sprintf(`{"error":%q}`, err.Error()), code)
		return
	}
	// Auswertungen betroffener Preisschiessen neu berechnen
	for _, id := range psIDs {
		if ok, err := a.store.claimAuswertungJobNow(r.Context(), id); err == nil && ok {
			go runAuswertungJob(context.Background(), a.store, a.store.pool, id)
		}
	}
	snap["verwaiste_entfernt"] = req.IncludeOrphans
	a.auditAfterDelete(r.Context(), "archive_deleted", snap)
	sendBundleDownload(w, bundle)
}

// archiveImport importiert eine zuvor exportierte Archivdatei.
func (a *APIServer) archiveImport(w http.ResponseWriter, r *http.Request) {
	r.Body = http.MaxBytesReader(w, r.Body, 500<<20) // 500 MB Limit
	if err := r.ParseMultipartForm(32 << 20); err != nil {
		http.Error(w, `{"error":"Multipart-Formular konnte nicht gelesen werden"}`, http.StatusBadRequest)
		return
	}
	f, _, err := r.FormFile("file")
	if err != nil {
		http.Error(w, `{"error":"Kein Datei-Feld 'file'"}`, http.StatusBadRequest)
		return
	}
	defer f.Close()

	var bundle ArchiveBundle
	if err := json.NewDecoder(f).Decode(&bundle); err != nil {
		http.Error(w, fmt.Sprintf(`{"error":"Ungültige Archivdatei: %s"}`, err.Error()), http.StatusBadRequest)
		return
	}
	if bundle.Version != archiveBundleVersion {
		http.Error(w, fmt.Sprintf(`{"error":"Unbekannte Bundle-Version %d"}`, bundle.Version), http.StatusBadRequest)
		return
	}

	result, err := a.store.ImportArchiveBundle(r.Context(), &bundle)
	if err != nil {
		http.Error(w, fmt.Sprintf(`{"error":%q}`, err.Error()), http.StatusInternalServerError)
		return
	}
	w.Header().Set("Content-Type", "application/json")
	json.NewEncoder(w).Encode(result)
}

func sendBundleDownload(w http.ResponseWriter, bundle *ArchiveBundle) {
	data, err := json.MarshalIndent(bundle, "", "  ")
	if err != nil {
		http.Error(w, `{"error":"JSON-Serialisierung fehlgeschlagen"}`, http.StatusInternalServerError)
		return
	}
	filename := fmt.Sprintf("schiessstand_archiv_%s.json", time.Now().UTC().Format("2006-01-02"))
	w.Header().Set("Content-Type", "application/json")
	w.Header().Set("Content-Disposition", `attachment; filename="`+filename+`"`)
	w.Header().Set("Content-Length", strconv.Itoa(len(data)))
	w.Write(data)
}
