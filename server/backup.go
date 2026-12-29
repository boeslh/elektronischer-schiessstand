// ============================================================================
// backup.go – Komplettes DB-Backup/-Restore (Import/Export-Kachel, admin-only).
//
// Backups liegen in a.backupDir (Default: ../db-backups relativ zum
// WorkingDirectory des Service, siehe main.go) im pg_dump-Custom-Format
// (-F c). Bewusst AUSSERHALB von server/ bzw. dem Git-Repo, damit
// personenbezogene Daten nicht versehentlich eingecheckt werden koennen.
//
// Restore laeuft gegen die Live-DB, waehrend der Server-Prozess selbst per
// Connection-Pool verbunden bleibt - pg_restore --clean braucht kurzzeitig
// exklusive Sperren, parallele Anfragen koennen währenddessen kurz warten/
// fehlschlagen. Deshalb: vor jedem Restore automatisch ein frisches
// Sicherheits-Backup, und der Hinweis im Frontend, Restores nur bei
// ruhendem Schiessbetrieb durchzufuehren.
// ============================================================================
package main

import (
	"context"
	"fmt"
	"io"
	"log"
	"net/http"
	"os"
	"os/exec"
	"path/filepath"
	"sort"
	"strconv"
	"strings"
	"time"
)

// isSafeBackupFilename akzeptiert jeden einfachen Dateinamen, der auf .dump
// endet - kein Pfadanteil (schuetzt vor Path-Traversal), damit auch frei
// umbenannte Backups (siehe renameBackupHandler) erkannt werden.
func isSafeBackupFilename(name string) bool {
	if name == "" || name != filepath.Base(name) || strings.Contains(name, "..") {
		return false
	}
	return strings.HasSuffix(name, ".dump")
}

type BackupInfo struct {
	Filename  string `json:"filename"`
	SizeBytes int64  `json:"size_bytes"`
	CreatedAt string `json:"created_at"`
	mod       time.Time
}

func (a *APIServer) resolvePgTool(name string) (string, error) {
	path, err := exec.LookPath(name)
	if err != nil {
		return "", fmt.Errorf("%s nicht gefunden (PostgreSQL-Client-Tools installiert?): %w", name, err)
	}
	return path, nil
}

// uniqueBackupPath liefert einen freien Dateinamen fuer ein neues Backup
// (haengt bei Kollision _2/_3/... an).
func uniqueBackupPath(dir string) (filename, path string) {
	base := fmt.Sprintf("schiessstand_%s.dump", time.Now().Format("20060102_150405"))
	return uniquePathFor(dir, base)
}

// uniquePathFor liefert einen freien Dateinamen fuer den gewuenschten
// Basisnamen (haengt bei Kollision _2/_3/... vor der .dump-Endung an).
func uniquePathFor(dir, base string) (filename, path string) {
	filename = base
	path = filepath.Join(dir, filename)
	stem := strings.TrimSuffix(base, ".dump")
	for n := 2; ; n++ {
		if _, err := os.Stat(path); os.IsNotExist(err) {
			return filename, path
		}
		filename = fmt.Sprintf("%s_%d.dump", stem, n)
		path = filepath.Join(dir, filename)
	}
}

func (a *APIServer) createBackup(ctx context.Context) (string, error) {
	pgDump, err := a.resolvePgTool("pg_dump")
	if err != nil {
		return "", err
	}
	if err := os.MkdirAll(a.backupDir, 0o755); err != nil {
		return "", fmt.Errorf("Backup-Verzeichnis: %w", err)
	}
	filename, path := uniqueBackupPath(a.backupDir)
	cmd := exec.CommandContext(ctx, pgDump, a.dsn, "-F", "c", "-f", path)
	if out, err := cmd.CombinedOutput(); err != nil {
		os.Remove(path) // unvollstaendige Datei nicht liegen lassen
		return "", fmt.Errorf("pg_dump fehlgeschlagen: %s: %w", out, err)
	}
	return filename, nil
}

func listBackups(dir string) ([]BackupInfo, error) {
	entries, err := os.ReadDir(dir)
	if err != nil {
		if os.IsNotExist(err) {
			return []BackupInfo{}, nil
		}
		return nil, err
	}
	out := []BackupInfo{}
	for _, e := range entries {
		if e.IsDir() || !isSafeBackupFilename(e.Name()) {
			continue
		}
		info, err := e.Info()
		if err != nil {
			continue
		}
		out = append(out, BackupInfo{
			Filename: e.Name(), SizeBytes: info.Size(),
			CreatedAt: info.ModTime().Format(time.RFC3339),
			mod:       info.ModTime(),
		})
	}
	// neueste zuerst (nach Dateinamen sortiert standen Exporte und
	// hochgeladene Dateien hinter allen "schiessstand_..."-Sicherungen)
	sort.Slice(out, func(i, j int) bool {
		if !out[i].mod.Equal(out[j].mod) {
			return out[i].mod.After(out[j].mod)
		}
		return out[i].Filename > out[j].Filename
	})
	return out, nil
}

// safeBackupPath validiert filename gegen isSafeBackupFilename (schuetzt vor
// Path-Traversal/fremden Dateien) und liefert den vollen Pfad.
func safeBackupPath(dir, filename string) (string, error) {
	if !isSafeBackupFilename(filename) {
		return "", errBadRequest("ungueltiger Backup-Dateiname")
	}
	return filepath.Join(dir, filename), nil
}

// restoreFromFile stellt path per "pg_restore --clean" wieder her (ersetzt
// den kompletten aktuellen Inhalt) und zieht danach automatisch alle
// Migrationen nach, die im wiederhergestellten (ggf. aelteren) Datenbestand
// noch fehlen - siehe migrations.go ApplyPendingMigrations. Liefert die
// Liste der dabei neu angewandten Migrationsdateien (leer = Backup war
// bereits auf dem aktuellen Stand).
func (a *APIServer) restoreFromFile(ctx context.Context, path string) ([]string, error) {
	pgRestore, err := a.resolvePgTool("pg_restore")
	if err != nil {
		return nil, err
	}
	if err := a.checkDumpFile(ctx, path); err != nil {
		return nil, err
	}
	// Sicherheits-Backup vor jedem Restore - Restore ueberschreibt sonst
	// unwiderruflich den aktuellen Stand.
	if _, err := a.createBackup(ctx); err != nil {
		return nil, fmt.Errorf("Sicherheits-Backup vor Restore fehlgeschlagen, Restore abgebrochen: %w", err)
	}
	// Protokoll sichern: pg_restore --clean ersetzt audit_log durch den Stand
	// des Backups - neuere Eintraege werden danach wieder eingespielt.
	var auditRows []byte
	if err := a.store.pool.QueryRow(ctx,
		`SELECT COALESCE(jsonb_agg(to_jsonb(a) - 'id'), '[]'::jsonb) FROM audit_log a`,
	).Scan(&auditRows); err != nil {
		return nil, fmt.Errorf("Protokoll vor Restore sichern fehlgeschlagen, Restore abgebrochen: %w", err)
	}
	if err := a.replaceDatabaseFromDump(ctx, pgRestore, path); err != nil {
		return nil, err
	}
	// pg_restore --clean legt Tabellen/Typen neu an - zwischengespeicherte
	// Statements der bestehenden Verbindungen verweisen auf die alten Objekte.
	a.store.pool.Reset()
	applied, err := ApplyPendingMigrations(ctx, a.store.pool, a.migrationsDir)
	if err != nil {
		return nil, fmt.Errorf("Datenbank wiederhergestellt, aber Migrationen danach fehlgeschlagen "+
			"(Backup war vermutlich aelter als der aktuelle Stand): %w", err)
	}
	tag, err := a.store.pool.Exec(ctx, `
		INSERT INTO audit_log (occurred_at, action, session_id, shot_id, lane_id, actor, details, ip)
		SELECT x.occurred_at, x.action::action_type, x.session_id, x.shot_id, x.lane_id,
		       x.actor, x.details, x.ip
		FROM jsonb_to_recordset($1::jsonb) AS x(occurred_at timestamptz, action text,
		       session_id uuid, shot_id uuid, lane_id uuid, actor text, details jsonb, ip text)
		WHERE NOT EXISTS (SELECT 1 FROM audit_log a
		                  WHERE a.occurred_at = x.occurred_at AND a.action::text = x.action
		                    AND a.actor = x.actor)
		ORDER BY x.occurred_at`, auditRows)
	if err != nil {
		return applied, fmt.Errorf("Datenbank wiederhergestellt, aber Protokoll konnte nicht ergaenzt werden: %w", err)
	}
	if err := writeAudit(ctx, a.store.pool, auditEntry{Action: "backup_restored", Details: map[string]any{
		"datei": filepath.Base(path), "protokoll_ergaenzt": tag.RowsAffected(), "migrationen": applied}}); err != nil {
		log.Printf("Protokoll backup_restored: %v", err)
	}
	return applied, nil
}

// checkDumpFile liest das Backup einmal komplett (ohne etwas einzuspielen) -
// erkennt fremde, defekte und abgeschnittene Dateien.
func (a *APIServer) checkDumpFile(ctx context.Context, path string) error {
	pgRestore, err := a.resolvePgTool("pg_restore")
	if err != nil {
		return err
	}
	if out, err := exec.CommandContext(ctx, pgRestore, "-f", os.DevNull, path).CombinedOutput(); err != nil {
		return errBadRequest("Die Datei ist kein vollständiges Datenbank-Backup: " + strings.TrimSpace(string(out)))
	}
	return nil
}

// replaceDatabaseFromDump ersetzt den kompletten Inhalt der Datenbank durch
// das Backup - in EINER Transaktion: Schema public leeren, Backup einspielen.
// Schlaegt irgendetwas fehl, bleibt die Datenbank unveraendert.
//
// Frueher: pg_restore --clean. Das loescht nur Objekte, die im Backup
// vorkommen; bei einem aelteren Backup blockieren seitdem hinzugekommene
// Tabellen mit Fremdschluesseln (z.B. spiel_zuege -> shots) das Loeschen,
// und die Datenbank blieb halb ueberschrieben zurueck.
//
// --no-owner/--no-privileges: Backups anderer Installationen (anderer
// Datenbank-Benutzer) lassen sich so ebenfalls einspielen. Voraussetzung:
// der Datenbank-Benutzer ist Eigentuemer der Datenbank (install.sh).
func (a *APIServer) replaceDatabaseFromDump(ctx context.Context, pgRestore, path string) error {
	psql, err := a.resolvePgTool("psql")
	if err != nil {
		return err
	}
	// erst das komplette SQL erzeugen - ein abgebrochener Datenstrom darf nie
	// teilweise eingespielt werden
	tmp, err := os.CreateTemp("", "schiessstand-restore-*.sql")
	if err != nil {
		return err
	}
	defer os.Remove(tmp.Name())
	// Schema wie bei einer neu angelegten Datenbank (PostgreSQL 15)
	tmp.WriteString("SET client_min_messages = warning;\nDROP SCHEMA public CASCADE;\n" +
		"CREATE SCHEMA public AUTHORIZATION pg_database_owner;\n" +
		"GRANT USAGE ON SCHEMA public TO PUBLIC;\n" +
		"COMMENT ON SCHEMA public IS 'standard public schema';\n")
	gen := exec.CommandContext(ctx, pgRestore, "--no-owner", "--no-privileges", "-f", "-", path)
	gen.Stdout = tmp
	var genErr strings.Builder
	gen.Stderr = &genErr
	err = gen.Run()
	if cerr := tmp.Close(); err == nil {
		err = cerr
	}
	if err != nil {
		return fmt.Errorf("Backup nicht lesbar, die Datenbank ist unverändert: %s %v", strings.TrimSpace(genErr.String()), err)
	}
	out, err := exec.CommandContext(ctx, psql, "-X", "-q", "-v", "ON_ERROR_STOP=1", "--single-transaction",
		"-d", a.dsn, "-f", tmp.Name()).CombinedOutput()
	if err != nil {
		return fmt.Errorf("Wiederherstellung fehlgeschlagen, die Datenbank ist unverändert: %s", strings.TrimSpace(string(out)))
	}
	return nil
}

// ----------------------------------------------------------------------------
// HTTP-Handler
// ----------------------------------------------------------------------------

func (a *APIServer) listBackupsHandler(w http.ResponseWriter, r *http.Request) (any, error) {
	if _, err := a.requireAdmin(w, r); err != nil {
		return nil, err
	}
	backups, err := listBackups(a.backupDir)
	if err != nil {
		return nil, err
	}
	return map[string]any{"backups": backups}, nil
}

func (a *APIServer) createBackupHandler(w http.ResponseWriter, r *http.Request) (any, error) {
	if _, err := a.requireAdmin(w, r); err != nil {
		return nil, err
	}
	filename, err := a.createBackup(r.Context())
	if err != nil {
		return nil, err
	}
	return map[string]any{"filename": filename}, nil
}

func (a *APIServer) renameBackupHandler(w http.ResponseWriter, r *http.Request) (any, error) {
	if _, err := a.requireAdmin(w, r); err != nil {
		return nil, err
	}
	oldPath, err := safeBackupPath(a.backupDir, r.PathValue("filename"))
	if err != nil {
		return nil, err
	}
	if _, err := os.Stat(oldPath); err != nil {
		return nil, &httpError{code: http.StatusNotFound, msg: "Backup nicht gefunden"}
	}
	body, err := decodeBody[struct {
		NewName string `json:"new_name"`
	}](r)
	if err != nil {
		return nil, errBadRequest("ungueltiger Body: " + err.Error())
	}
	newName := strings.TrimSpace(body.NewName)
	if newName == "" {
		return nil, errBadRequest("neuer Name erforderlich")
	}
	if !strings.HasSuffix(newName, ".dump") {
		newName += ".dump"
	}
	newPath, err := safeBackupPath(a.backupDir, newName)
	if err != nil {
		return nil, err
	}
	if newPath == oldPath {
		return map[string]any{"ok": true, "filename": newName}, nil
	}
	if _, err := os.Stat(newPath); err == nil {
		return nil, errBadRequest("es existiert bereits ein Backup mit diesem Namen")
	}
	if err := os.Rename(oldPath, newPath); err != nil {
		return nil, fmt.Errorf("umbenennen fehlgeschlagen: %w", err)
	}
	return map[string]any{"ok": true, "filename": newName}, nil
}

// DELETE /api/admin/backups/{filename}: Backup bzw. Export-Datei loeschen.
func (a *APIServer) deleteBackupHandler(w http.ResponseWriter, r *http.Request) (any, error) {
	if _, err := a.requireAdmin(w, r); err != nil {
		return nil, err
	}
	path, err := safeBackupPath(a.backupDir, r.PathValue("filename"))
	if err != nil {
		return nil, err
	}
	if _, err := os.Stat(path); err != nil {
		return nil, &httpError{code: http.StatusNotFound, msg: "Backup nicht gefunden"}
	}
	if err := os.Remove(path); err != nil {
		return nil, fmt.Errorf("löschen fehlgeschlagen: %w", err)
	}
	return map[string]any{"ok": true}, nil
}

func (a *APIServer) downloadBackupHandler(w http.ResponseWriter, r *http.Request) {
	if _, err := a.requireAdmin(w, r); err != nil {
		writeAccessDeniedPage(w, err)
		return
	}
	path, err := safeBackupPath(a.backupDir, r.PathValue("filename"))
	if err != nil {
		http.Error(w, "ungueltiger Dateiname", http.StatusBadRequest)
		return
	}
	f, err := os.Open(path)
	if err != nil {
		http.Error(w, "Backup nicht gefunden", http.StatusNotFound)
		return
	}
	defer f.Close()
	info, err := f.Stat()
	if err != nil {
		http.Error(w, "Backup nicht lesbar", http.StatusInternalServerError)
		return
	}
	w.Header().Set("Content-Type", "application/octet-stream")
	w.Header().Set("Content-Disposition", `attachment; filename="`+filepath.Base(path)+`"`)
	w.Header().Set("Content-Length", strconv.FormatInt(info.Size(), 10))
	io.Copy(w, f)
}

func (a *APIServer) restoreBackupHandler(w http.ResponseWriter, r *http.Request) (any, error) {
	if _, err := a.requireAdmin(w, r); err != nil {
		return nil, err
	}
	path, err := safeBackupPath(a.backupDir, r.PathValue("filename"))
	if err != nil {
		return nil, err
	}
	if _, err := os.Stat(path); err != nil {
		return nil, &httpError{code: http.StatusNotFound, msg: "Backup nicht gefunden"}
	}
	applied, err := a.restoreFromFile(r.Context(), path)
	if err != nil {
		return nil, err
	}
	return map[string]any{"ok": true, "migrations_applied": applied}, nil
}

// uploadBackupHandler speichert eine hochgeladene Datei als neues Backup,
// OHNE sie wiederherzustellen (im Gegensatz zu restoreUploadHandler) - fuer
// den selektiven Import als Quelle.
func (a *APIServer) uploadBackupHandler(w http.ResponseWriter, r *http.Request) (any, error) {
	if _, err := a.requireAdmin(w, r); err != nil {
		return nil, err
	}
	r.Body = http.MaxBytesReader(w, r.Body, 1<<30) // 1 GB Limit
	if err := r.ParseMultipartForm(32 << 20); err != nil {
		return nil, errBadRequest("Multipart-Formular konnte nicht gelesen werden (evtl. zu groß)")
	}
	src, _, err := r.FormFile("file")
	if err != nil {
		return nil, errBadRequest("Kein Datei-Feld 'file'")
	}
	defer src.Close()

	if err := os.MkdirAll(a.backupDir, 0o755); err != nil {
		return nil, err
	}
	filename, path := uniqueBackupPath(a.backupDir)
	dst, err := os.Create(path)
	if err != nil {
		return nil, err
	}
	if _, err := io.Copy(dst, src); err != nil {
		dst.Close()
		os.Remove(path)
		return nil, fmt.Errorf("Hochladen fehlgeschlagen: %w", err)
	}
	dst.Close()
	if err := a.checkDumpFile(r.Context(), path); err != nil {
		os.Remove(path)
		return nil, err
	}
	return map[string]any{"ok": true, "filename": filename}, nil
}

func (a *APIServer) restoreUploadHandler(w http.ResponseWriter, r *http.Request) (any, error) {
	if _, err := a.requireAdmin(w, r); err != nil {
		return nil, err
	}
	r.Body = http.MaxBytesReader(w, r.Body, 1<<30) // 1 GB Limit
	if err := r.ParseMultipartForm(32 << 20); err != nil {
		return nil, errBadRequest("Multipart-Formular konnte nicht gelesen werden (evtl. zu groß)")
	}
	src, _, err := r.FormFile("file")
	if err != nil {
		return nil, errBadRequest("Kein Datei-Feld 'file'")
	}
	defer src.Close()

	if err := os.MkdirAll(a.backupDir, 0o755); err != nil {
		return nil, err
	}
	filename, path := uniqueBackupPath(a.backupDir)
	dst, err := os.Create(path)
	if err != nil {
		return nil, err
	}
	if _, err := io.Copy(dst, src); err != nil {
		dst.Close()
		os.Remove(path)
		return nil, fmt.Errorf("Hochladen fehlgeschlagen: %w", err)
	}
	dst.Close()
	if err := a.checkDumpFile(r.Context(), path); err != nil {
		os.Remove(path)
		return nil, err
	}

	// Die hochgeladene Datei bleibt als Backup erhalten (zaehlt selbst als
	// Sicherung), restoreFromFile legt zusaetzlich ein Vorher-Backup an.
	applied, err := a.restoreFromFile(r.Context(), path)
	if err != nil {
		return nil, err
	}
	return map[string]any{"ok": true, "filename": filename, "migrations_applied": applied}, nil
}
