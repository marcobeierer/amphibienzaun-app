package main

import (
	"context"
	"crypto/rand"
	"database/sql"
	"embed"
	"encoding/csv"
	"encoding/hex"
	"errors"
	"fmt"
	"html/template"
	"io/fs"
	"log"
	"net/http"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"time"

	gmigrate "github.com/golang-migrate/migrate/v4"
	_ "github.com/golang-migrate/migrate/v4/database/sqlite3"
	"github.com/golang-migrate/migrate/v4/source/iofs"
	_ "github.com/mattn/go-sqlite3"
	_ "modernc.org/sqlite"
)

//go:embed templates/*.html static/* migrations/*.sql
var runtimeFiles embed.FS

const (
	sessionCookieName = "amphibienzaun_session"
	sessionDuration   = 24 * time.Hour
)

type App struct {
	db            *sql.DB
	templates     *template.Template
	staticHandler http.Handler
	formPassword  string
	adminPassword string
	tz            *time.Location
	cookieSecure  bool
}

type Session struct {
	ID        string
	Role      string
	CreatedAt time.Time
	ExpiresAt time.Time
}

type Species struct {
	ID             int64
	Name           string
	Active         bool
	CollectPairs   bool
	CollectMales   bool
	CollectFemales bool
	CollectUnknown bool
	SortOrder      int
	DeletedAt      string
}

type Report struct {
	ID               int64
	ReportDate       string
	ReportTime       string
	Period           string
	ReporterName     string
	OtherSpeciesText string
	Notes            string
	CreatedAt        string
	UpdatedAt        string
	DeletedAt        string
}

type ReportSpeciesCount struct {
	SpeciesID    int64
	PairsCount   int
	MalesCount   int
	FemalesCount int
	UnknownCount int
}

type ViewData struct {
	Title          string
	SessionRole    string
	Error          string
	Message        string
	ReportSaved    bool
	NowDate        string
	NowTime        string
	Report         Report
	Reports        []Report
	DeletedReports []Report
	Species        []Species
	DeletedSpecies []Species
	Counts         map[int64]ReportSpeciesCount
	FromDate       string
	ToDate         string
	PendingSync    bool
	FormAction     string
	SubmitLabel    string
	ActivePath     string
	AdditionalHint string
}

func main() {
	formPassword := strings.TrimSpace(os.Getenv("FORM_PASSWORD"))
	adminPassword := strings.TrimSpace(os.Getenv("ADMIN_PASSWORD"))
	if formPassword == "" || adminPassword == "" {
		log.Fatal("FORM_PASSWORD und ADMIN_PASSWORD müssen gesetzt sein")
	}

	tz, err := time.LoadLocation("Europe/Zurich")
	if err != nil {
		log.Fatalf("Zeitzone laden fehlgeschlagen: %v", err)
	}

	dbPath := strings.TrimSpace(os.Getenv("SQLITE_PATH"))
	if dbPath == "" {
		dbPath = "data/app.db"
	}
	if err := os.MkdirAll(filepath.Dir(dbPath), 0o755); err != nil {
		log.Fatalf("Datenverzeichnis konnte nicht erstellt werden: %v", err)
	}

	if err := runMigrations(dbPath); err != nil {
		log.Fatalf("Migration fehlgeschlagen: %v", err)
	}

	db, err := sql.Open("sqlite", dbPath)
	if err != nil {
		log.Fatalf("DB-Verbindung fehlgeschlagen: %v", err)
	}
	defer db.Close()

	if err := seedInitialData(db, tz); err != nil {
		log.Fatalf("Initialdaten konnten nicht erstellt werden: %v", err)
	}

	templates, err := template.ParseFS(runtimeFiles, "templates/*.html")
	if err != nil {
		log.Fatalf("Templates konnten nicht geladen werden: %v", err)
	}

	staticFS, err := fs.Sub(runtimeFiles, "static")
	if err != nil {
		log.Fatalf("Static-Dateien konnten nicht geladen werden: %v", err)
	}

	app := &App{
		db:            db,
		templates:     templates,
		staticHandler: http.StripPrefix("/static/", http.FileServer(http.FS(staticFS))),
		formPassword:  formPassword,
		adminPassword: adminPassword,
		tz:            tz,
		cookieSecure:  strings.EqualFold(strings.TrimSpace(os.Getenv("COOKIE_SECURE")), "true"),
	}

	mux := http.NewServeMux()
	app.registerRoutes(mux)

	addr := strings.TrimSpace(os.Getenv("HTTP_ADDR"))
	if addr == "" {
		addr = ":8080"
	}

	server := &http.Server{
		Addr:         addr,
		Handler:      app.withSecurityHeaders(app.withSessionCleanup(app.withCSRFBasics(mux))),
		ReadTimeout:  10 * time.Second,
		WriteTimeout: 30 * time.Second,
		IdleTimeout:  60 * time.Second,
	}

	log.Printf("Server läuft auf http://localhost%s", addr)
	if err := server.ListenAndServe(); err != nil && !errors.Is(err, http.ErrServerClosed) {
		log.Fatalf("Serverfehler: %v", err)
	}
}

func (a *App) registerRoutes(mux *http.ServeMux) {
	mux.HandleFunc("GET /", a.requireFormOrAdmin(a.handleReportForm))
	mux.HandleFunc("POST /reports", a.requireFormOrAdmin(a.handleCreateReport))

	mux.HandleFunc("GET /login", a.handleFormLoginPage)
	mux.HandleFunc("POST /login", a.handleFormLogin)
	mux.HandleFunc("GET /admin/login", a.handleAdminLoginPage)
	mux.HandleFunc("POST /admin/login", a.handleAdminLogin)
	mux.HandleFunc("POST /logout", a.handleLogout)

	mux.HandleFunc("GET /admin", a.requireAdmin(a.handleAdminHome))
	mux.HandleFunc("GET /admin/reports", a.requireAdmin(a.handleAdminReports))
	mux.HandleFunc("GET /admin/reports/", a.requireAdmin(a.handleAdminReportEditPage))
	mux.HandleFunc("POST /admin/reports/", a.requireAdmin(a.handleAdminReportActions))

	mux.HandleFunc("GET /admin/species", a.requireAdmin(a.handleSpeciesPage))
	mux.HandleFunc("POST /admin/species", a.requireAdmin(a.handleCreateSpecies))
	mux.HandleFunc("POST /admin/species/", a.requireAdmin(a.handleSpeciesActions))

	mux.HandleFunc("GET /admin/export.csv", a.requireAdmin(a.handleCSVExport))

	mux.HandleFunc("GET /manifest.webmanifest", a.handleManifest)
	mux.HandleFunc("GET /service-worker.js", a.handleServiceWorker)
	mux.Handle("GET /static/", a.staticHandler)
}

func (a *App) withSecurityHeaders(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("X-Content-Type-Options", "nosniff")
		w.Header().Set("X-Frame-Options", "DENY")
		w.Header().Set("Referrer-Policy", "same-origin")
		next.ServeHTTP(w, r)
	})
}

func (a *App) withCSRFBasics(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Method != http.MethodPost {
			next.ServeHTTP(w, r)
			return
		}

		origin := r.Header.Get("Origin")
		if origin != "" {
			host := "https://" + r.Host
			if strings.HasPrefix(strings.ToLower(origin), "http://") {
				host = "http://" + r.Host
			}
			if origin != host {
				http.Error(w, "Ungültige Anfragequelle", http.StatusForbidden)
				return
			}
		}

		next.ServeHTTP(w, r)
	})
}

func (a *App) withSessionCleanup(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		ctx, cancel := context.WithTimeout(r.Context(), 2*time.Second)
		defer cancel()
		_, _ = a.db.ExecContext(ctx, "DELETE FROM sessions WHERE expires_at < ?", time.Now().In(a.tz).Format(time.RFC3339))
		next.ServeHTTP(w, r)
	})
}

func isHTMX(r *http.Request) bool {
	return r.Header.Get("HX-Request") == "true"
}

func redirect(w http.ResponseWriter, r *http.Request, location string) {
	if isHTMX(r) {
		w.Header().Set("HX-Redirect", location)
		w.WriteHeader(http.StatusOK)
		return
	}
	http.Redirect(w, r, location, http.StatusSeeOther)
}

func (a *App) requireFormOrAdmin(next http.HandlerFunc) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		session := a.currentSession(r)
		if session == nil || (session.Role != "form" && session.Role != "admin") {
			redirect(w, r, "/login")
			return
		}
		next(w, r)
	}
}

func (a *App) requireAdmin(next http.HandlerFunc) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		session := a.currentSession(r)
		if session == nil || session.Role != "admin" {
			redirect(w, r, "/admin/login")
			return
		}
		next(w, r)
	}
}

func (a *App) handleFormLoginPage(w http.ResponseWriter, r *http.Request) {
	if session := a.currentSession(r); session != nil {
		redirect(w, r, "/")
		return
	}
	a.render(w, "login_form.html", ViewData{Title: "Login Formular", ActivePath: "/login"})
}

func (a *App) handleFormLogin(w http.ResponseWriter, r *http.Request) {
	if err := r.ParseForm(); err != nil {
		http.Error(w, "Ungültige Formulardaten", http.StatusBadRequest)
		return
	}
	password := strings.TrimSpace(r.FormValue("password"))
	if !strings.EqualFold(password, a.formPassword) {
		a.render(w, "login_form.html", ViewData{Title: "Login Formular", Error: "Passwort ist nicht korrekt.", ActivePath: "/login"})
		return
	}
	if err := a.createSession(w, "form"); err != nil {
		http.Error(w, "Session konnte nicht erstellt werden", http.StatusInternalServerError)
		return
	}
	redirect(w, r, "/")
}

func (a *App) handleAdminLoginPage(w http.ResponseWriter, r *http.Request) {
	if session := a.currentSession(r); session != nil && session.Role == "admin" {
		redirect(w, r, "/admin")
		return
	}
	a.render(w, "login_admin.html", ViewData{Title: "Admin Login", ActivePath: "/admin/login"})
}

func (a *App) handleAdminLogin(w http.ResponseWriter, r *http.Request) {
	if err := r.ParseForm(); err != nil {
		http.Error(w, "Ungültige Formulardaten", http.StatusBadRequest)
		return
	}
	password := strings.TrimSpace(r.FormValue("password"))
	if !strings.EqualFold(password, a.adminPassword) {
		a.render(w, "login_admin.html", ViewData{Title: "Admin Login", Error: "Passwort ist nicht korrekt.", ActivePath: "/admin/login"})
		return
	}
	if err := a.createSession(w, "admin"); err != nil {
		http.Error(w, "Session konnte nicht erstellt werden", http.StatusInternalServerError)
		return
	}
	redirect(w, r, "/admin")
}

func (a *App) handleLogout(w http.ResponseWriter, r *http.Request) {
	cookie, err := r.Cookie(sessionCookieName)
	if err == nil {
		ctx, cancel := context.WithTimeout(r.Context(), 3*time.Second)
		defer cancel()
		_, _ = a.db.ExecContext(ctx, "DELETE FROM sessions WHERE id = ?", cookie.Value)
	}

	http.SetCookie(w, &http.Cookie{
		Name:     sessionCookieName,
		Value:    "",
		Path:     "/",
		HttpOnly: true,
		Secure:   r.TLS != nil,
		SameSite: http.SameSiteLaxMode,
		Expires:  time.Unix(0, 0),
		MaxAge:   -1,
	})
	redirect(w, r, "/login")
}

func (a *App) handleReportForm(w http.ResponseWriter, r *http.Request) {
	now := time.Now().In(a.tz)
	species, err := a.listSpecies(r.Context(), true, false)
	if err != nil {
		http.Error(w, "Arten konnten nicht geladen werden", http.StatusInternalServerError)
		return
	}

	session := a.currentSession(r)
	msg := ""
	reportSaved := false
	if r.URL.Query().Get("saved") == "1" {
		msg = "Meldung wurde erfolgreich gespeichert."
		reportSaved = true
	}
	a.render(w, "report_form.html", ViewData{
		Title:       "Amphibien erfassen",
		SessionRole: session.Role,
		NowDate:     now.Format("2006-01-02"),
		NowTime:     now.Format("15:04"),
		Species:     species,
		Message:     msg,
		ReportSaved: reportSaved,
		ActivePath:  "/",
	})
}

func parseNonNegativeInt(raw string) (int, error) {
	if strings.TrimSpace(raw) == "" {
		return 0, nil
	}
	v, err := strconv.Atoi(raw)
	if err != nil {
		return 0, fmt.Errorf("ungültige Zahl")
	}
	if v < 0 {
		return 0, fmt.Errorf("Wert darf nicht negativ sein")
	}
	return v, nil
}

func (a *App) handleCreateReport(w http.ResponseWriter, r *http.Request) {
	if err := r.ParseForm(); err != nil {
		http.Error(w, "Ungültige Formulardaten", http.StatusBadRequest)
		return
	}

	reportDate := strings.TrimSpace(r.FormValue("report_date"))
	reportTime := strings.TrimSpace(r.FormValue("report_time"))
	period := strings.TrimSpace(r.FormValue("period"))
	reporter := strings.TrimSpace(r.FormValue("reporter_name"))
	otherSpecies := strings.TrimSpace(r.FormValue("other_species_text"))
	notes := strings.TrimSpace(r.FormValue("notes"))

	if reportDate == "" || reportTime == "" || (period != "Morgens" && period != "Abends") || reporter == "" {
		a.writeReportResponse(w, r, http.StatusBadRequest, false, "Bitte fülle alle Pflichtfelder korrekt aus.")
		return
	}

	species, err := a.listSpecies(r.Context(), true, false)
	if err != nil {
		http.Error(w, "Arten konnten nicht geladen werden", http.StatusInternalServerError)
		return
	}

	counts := make([]ReportSpeciesCount, 0, len(species))
	for _, sp := range species {
		pairs, err := parseNonNegativeInt(r.FormValue(fmt.Sprintf("species_%d_pairs", sp.ID)))
		if err != nil {
			a.writeReportResponse(w, r, http.StatusBadRequest, false, fmt.Sprintf("%s: %v", sp.Name, err))
			return
		}
		males, err := parseNonNegativeInt(r.FormValue(fmt.Sprintf("species_%d_males", sp.ID)))
		if err != nil {
			a.writeReportResponse(w, r, http.StatusBadRequest, false, fmt.Sprintf("%s: %v", sp.Name, err))
			return
		}
		females, err := parseNonNegativeInt(r.FormValue(fmt.Sprintf("species_%d_females", sp.ID)))
		if err != nil {
			a.writeReportResponse(w, r, http.StatusBadRequest, false, fmt.Sprintf("%s: %v", sp.Name, err))
			return
		}
		unknown, err := parseNonNegativeInt(r.FormValue(fmt.Sprintf("species_%d_unknown", sp.ID)))
		if err != nil {
			a.writeReportResponse(w, r, http.StatusBadRequest, false, fmt.Sprintf("%s: %v", sp.Name, err))
			return
		}

		counts = append(counts, ReportSpeciesCount{
			SpeciesID:    sp.ID,
			PairsCount:   pairs,
			MalesCount:   males,
			FemalesCount: females,
			UnknownCount: unknown,
		})
	}

	ctx, cancel := context.WithTimeout(r.Context(), 5*time.Second)
	defer cancel()

	tx, err := a.db.BeginTx(ctx, nil)
	if err != nil {
		http.Error(w, "Speichern fehlgeschlagen", http.StatusInternalServerError)
		return
	}
	defer tx.Rollback()

	now := time.Now().In(a.tz).Format(time.RFC3339)
	result, err := tx.ExecContext(ctx, `INSERT INTO reports (report_date, report_time, period, reporter_name, other_species_text, notes, created_at, updated_at)
		VALUES (?, ?, ?, ?, ?, ?, ?, ?)`, reportDate, reportTime, period, reporter, otherSpecies, notes, now, now)
	if err != nil {
		http.Error(w, "Speichern fehlgeschlagen", http.StatusInternalServerError)
		return
	}
	reportID, err := result.LastInsertId()
	if err != nil {
		http.Error(w, "Speichern fehlgeschlagen", http.StatusInternalServerError)
		return
	}

	for _, c := range counts {
		_, err := tx.ExecContext(ctx, `INSERT INTO report_species_counts
			(report_id, species_id, pairs_count, males_count, females_count, unknown_count)
			VALUES (?, ?, ?, ?, ?, ?)`, reportID, c.SpeciesID, c.PairsCount, c.MalesCount, c.FemalesCount, c.UnknownCount)
		if err != nil {
			http.Error(w, "Speichern fehlgeschlagen", http.StatusInternalServerError)
			return
		}
	}

	if err := tx.Commit(); err != nil {
		http.Error(w, "Speichern fehlgeschlagen", http.StatusInternalServerError)
		return
	}

	a.writeReportResponse(w, r, http.StatusOK, true, "Meldung wurde erfolgreich gespeichert.")
}

func (a *App) writeReportResponse(w http.ResponseWriter, r *http.Request, status int, ok bool, msg string) {
	w.WriteHeader(status)
	if r.Header.Get("HX-Request") == "true" || r.Header.Get("X-Offline-Sync") == "1" {
		if ok {
			fmt.Fprint(w, `<section class="rounded-xl border border-emerald-300 bg-emerald-50 p-4"><h2 class="font-serif text-xl font-semibold">Meldung gespeichert</h2><p class="mt-1 text-sm text-emerald-800">`+template.HTMLEscapeString(msg)+`</p><a class="btn-primary mt-3" href="/">Neue Meldung erfassen</a></section>`)
			return
		}
		w.Header().Set("HX-Retarget", "#report-response")
		fmt.Fprintf(w, `<div class="rounded-lg border border-rose-300 bg-rose-50 px-3 py-2 text-sm text-rose-700">%s</div>`, template.HTMLEscapeString(msg))
		return
	}
	if ok {
		redirect(w, r, "/?saved=1")
		return
	}
	http.Error(w, msg, status)
}

func (a *App) handleAdminHome(w http.ResponseWriter, r *http.Request) {
	redirect(w, r, "/admin/reports")
}

func (a *App) handleAdminReports(w http.ResponseWriter, r *http.Request) {
	fromDate := strings.TrimSpace(r.URL.Query().Get("from"))
	toDate := strings.TrimSpace(r.URL.Query().Get("to"))

	reports, err := a.listReports(r.Context(), fromDate, toDate, false)
	if err != nil {
		http.Error(w, "Meldungen konnten nicht geladen werden", http.StatusInternalServerError)
		return
	}

	deletedReports, err := a.listReports(r.Context(), fromDate, toDate, true)
	if err != nil {
		http.Error(w, "Meldungen konnten nicht geladen werden", http.StatusInternalServerError)
		return
	}

	a.render(w, "admin_reports.html", ViewData{
		Title:          "Meldungen",
		SessionRole:    "admin",
		Reports:        reports,
		DeletedReports: deletedReports,
		FromDate:       fromDate,
		ToDate:         toDate,
		ActivePath:     "/admin/reports",
	})
}

func parseIDFromPath(path, prefix string) (int64, error) {
	raw := strings.TrimPrefix(path, prefix)
	raw = strings.Trim(raw, "/")
	if raw == "" {
		return 0, fmt.Errorf("fehlende id")
	}
	parts := strings.Split(raw, "/")
	id, err := strconv.ParseInt(parts[0], 10, 64)
	if err != nil {
		return 0, fmt.Errorf("ungültige id")
	}
	return id, nil
}

func (a *App) handleAdminReportEditPage(w http.ResponseWriter, r *http.Request) {
	if !strings.HasSuffix(r.URL.Path, "/edit") {
		http.NotFound(w, r)
		return
	}
	id, err := parseIDFromPath(strings.TrimSuffix(r.URL.Path, "/edit"), "/admin/reports/")
	if err != nil {
		http.NotFound(w, r)
		return
	}

	report, counts, err := a.getReportWithCounts(r.Context(), id)
	if err != nil {
		if errors.Is(err, sql.ErrNoRows) {
			http.NotFound(w, r)
			return
		}
		http.Error(w, "Meldung konnte nicht geladen werden", http.StatusInternalServerError)
		return
	}

	species, err := a.listSpecies(r.Context(), false, false)
	if err != nil {
		http.Error(w, "Arten konnten nicht geladen werden", http.StatusInternalServerError)
		return
	}

	a.render(w, "admin_report_edit.html", ViewData{
		Title:       "Meldung bearbeiten",
		SessionRole: "admin",
		Report:      report,
		Species:     species,
		Counts:      counts,
		FormAction:  fmt.Sprintf("/admin/reports/%d", id),
		SubmitLabel: "Änderungen speichern",
		ActivePath:  "/admin/reports",
	})
}

func (a *App) handleAdminReportActions(w http.ResponseWriter, r *http.Request) {
	if strings.HasSuffix(r.URL.Path, "/delete") {
		a.handleDeleteReport(w, r)
		return
	}
	if strings.HasSuffix(r.URL.Path, "/restore") {
		a.handleRestoreReport(w, r)
		return
	}
	a.handleUpdateReport(w, r)
}

func (a *App) handleUpdateReport(w http.ResponseWriter, r *http.Request) {
	id, err := parseIDFromPath(r.URL.Path, "/admin/reports/")
	if err != nil {
		http.NotFound(w, r)
		return
	}

	if err := r.ParseForm(); err != nil {
		http.Error(w, "Ungültige Formulardaten", http.StatusBadRequest)
		return
	}

	reportDate := strings.TrimSpace(r.FormValue("report_date"))
	reportTime := strings.TrimSpace(r.FormValue("report_time"))
	period := strings.TrimSpace(r.FormValue("period"))
	reporter := strings.TrimSpace(r.FormValue("reporter_name"))
	otherSpecies := strings.TrimSpace(r.FormValue("other_species_text"))
	notes := strings.TrimSpace(r.FormValue("notes"))
	if reportDate == "" || reportTime == "" || (period != "Morgens" && period != "Abends") || reporter == "" {
		http.Error(w, "Pflichtfelder fehlen", http.StatusBadRequest)
		return
	}

	species, err := a.listSpecies(r.Context(), false, false)
	if err != nil {
		http.Error(w, "Arten konnten nicht geladen werden", http.StatusInternalServerError)
		return
	}

	ctx, cancel := context.WithTimeout(r.Context(), 6*time.Second)
	defer cancel()
	tx, err := a.db.BeginTx(ctx, nil)
	if err != nil {
		http.Error(w, "Speichern fehlgeschlagen", http.StatusInternalServerError)
		return
	}
	defer tx.Rollback()

	now := time.Now().In(a.tz).Format(time.RFC3339)
	_, err = tx.ExecContext(ctx, `UPDATE reports SET report_date=?, report_time=?, period=?, reporter_name=?, other_species_text=?, notes=?, updated_at=? WHERE id=? AND deleted_at IS NULL`,
		reportDate, reportTime, period, reporter, otherSpecies, notes, now, id)
	if err != nil {
		http.Error(w, "Speichern fehlgeschlagen", http.StatusInternalServerError)
		return
	}

	for _, sp := range species {
		pairs, err := parseNonNegativeInt(r.FormValue(fmt.Sprintf("species_%d_pairs", sp.ID)))
		if err != nil {
			http.Error(w, fmt.Sprintf("%s: %v", sp.Name, err), http.StatusBadRequest)
			return
		}
		males, err := parseNonNegativeInt(r.FormValue(fmt.Sprintf("species_%d_males", sp.ID)))
		if err != nil {
			http.Error(w, fmt.Sprintf("%s: %v", sp.Name, err), http.StatusBadRequest)
			return
		}
		females, err := parseNonNegativeInt(r.FormValue(fmt.Sprintf("species_%d_females", sp.ID)))
		if err != nil {
			http.Error(w, fmt.Sprintf("%s: %v", sp.Name, err), http.StatusBadRequest)
			return
		}
		unknown, err := parseNonNegativeInt(r.FormValue(fmt.Sprintf("species_%d_unknown", sp.ID)))
		if err != nil {
			http.Error(w, fmt.Sprintf("%s: %v", sp.Name, err), http.StatusBadRequest)
			return
		}

		_, err = tx.ExecContext(ctx, `INSERT INTO report_species_counts(report_id, species_id, pairs_count, males_count, females_count, unknown_count)
			VALUES (?, ?, ?, ?, ?, ?)
			ON CONFLICT(report_id, species_id) DO UPDATE SET
			pairs_count=excluded.pairs_count,
			males_count=excluded.males_count,
			females_count=excluded.females_count,
			unknown_count=excluded.unknown_count`,
			id, sp.ID, pairs, males, females, unknown)
		if err != nil {
			http.Error(w, "Speichern fehlgeschlagen", http.StatusInternalServerError)
			return
		}
	}

	if err := tx.Commit(); err != nil {
		http.Error(w, "Speichern fehlgeschlagen", http.StatusInternalServerError)
		return
	}

	redirect(w, r, "/admin/reports")
}

func (a *App) handleDeleteReport(w http.ResponseWriter, r *http.Request) {
	id, err := parseIDFromPath(strings.TrimSuffix(r.URL.Path, "/delete"), "/admin/reports/")
	if err != nil {
		http.NotFound(w, r)
		return
	}
	ctx, cancel := context.WithTimeout(r.Context(), 3*time.Second)
	defer cancel()
	now := time.Now().In(a.tz).Format(time.RFC3339)
	_, err = a.db.ExecContext(ctx, "UPDATE reports SET deleted_at = ?, updated_at = ? WHERE id = ? AND deleted_at IS NULL", now, now, id)
	if err != nil {
		http.Error(w, "Löschen fehlgeschlagen", http.StatusInternalServerError)
		return
	}
	redirect(w, r, "/admin/reports")
}

func (a *App) handleRestoreReport(w http.ResponseWriter, r *http.Request) {
	id, err := parseIDFromPath(strings.TrimSuffix(r.URL.Path, "/restore"), "/admin/reports/")
	if err != nil {
		http.NotFound(w, r)
		return
	}
	ctx, cancel := context.WithTimeout(r.Context(), 3*time.Second)
	defer cancel()
	now := time.Now().In(a.tz).Format(time.RFC3339)
	_, err = a.db.ExecContext(ctx, "UPDATE reports SET deleted_at = NULL, updated_at = ? WHERE id = ? AND deleted_at IS NOT NULL", now, id)
	if err != nil {
		http.Error(w, "Wiederherstellen fehlgeschlagen", http.StatusInternalServerError)
		return
	}
	redirect(w, r, "/admin/reports")
}

func (a *App) handleSpeciesPage(w http.ResponseWriter, r *http.Request) {
	species, err := a.listSpecies(r.Context(), false, false)
	if err != nil {
		http.Error(w, "Arten konnten nicht geladen werden", http.StatusInternalServerError)
		return
	}

	deletedSpecies, err := a.listSpecies(r.Context(), false, true)
	if err != nil {
		http.Error(w, "Arten konnten nicht geladen werden", http.StatusInternalServerError)
		return
	}
	a.render(w, "admin_species.html", ViewData{
		Title:          "Arten verwalten",
		SessionRole:    "admin",
		Species:        species,
		DeletedSpecies: deletedSpecies,
		ActivePath:     "/admin/species",
	})
}

func checkbox(r *http.Request, name string) bool {
	return r.FormValue(name) == "on"
}

func (a *App) handleCreateSpecies(w http.ResponseWriter, r *http.Request) {
	if err := r.ParseForm(); err != nil {
		http.Error(w, "Ungültige Formulardaten", http.StatusBadRequest)
		return
	}
	name := strings.TrimSpace(r.FormValue("name"))
	if name == "" {
		http.Error(w, "Name ist erforderlich", http.StatusBadRequest)
		return
	}
	sortOrder, _ := strconv.Atoi(strings.TrimSpace(r.FormValue("sort_order")))

	ctx, cancel := context.WithTimeout(r.Context(), 3*time.Second)
	defer cancel()
	now := time.Now().In(a.tz).Format(time.RFC3339)
	_, err := a.db.ExecContext(ctx, `INSERT INTO species (name, active, collect_pairs, collect_males, collect_females, collect_unknown, sort_order, created_at, updated_at)
		VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?)`,
		name,
		checkbox(r, "active"),
		checkbox(r, "collect_pairs"),
		checkbox(r, "collect_males"),
		checkbox(r, "collect_females"),
		checkbox(r, "collect_unknown"),
		sortOrder,
		now,
		now,
	)
	if err != nil {
		http.Error(w, "Art konnte nicht gespeichert werden", http.StatusBadRequest)
		return
	}
	redirect(w, r, "/admin/species")
}

func (a *App) handleSpeciesActions(w http.ResponseWriter, r *http.Request) {
	if strings.HasSuffix(r.URL.Path, "/delete") {
		a.handleDeleteSpecies(w, r)
		return
	}
	if strings.HasSuffix(r.URL.Path, "/restore") {
		a.handleRestoreSpecies(w, r)
		return
	}
	a.handleUpdateSpecies(w, r)
}

func (a *App) handleUpdateSpecies(w http.ResponseWriter, r *http.Request) {
	id, err := parseIDFromPath(r.URL.Path, "/admin/species/")
	if err != nil {
		http.NotFound(w, r)
		return
	}
	if err := r.ParseForm(); err != nil {
		http.Error(w, "Ungültige Formulardaten", http.StatusBadRequest)
		return
	}
	name := strings.TrimSpace(r.FormValue("name"))
	if name == "" {
		http.Error(w, "Name ist erforderlich", http.StatusBadRequest)
		return
	}
	sortOrder, _ := strconv.Atoi(strings.TrimSpace(r.FormValue("sort_order")))

	ctx, cancel := context.WithTimeout(r.Context(), 3*time.Second)
	defer cancel()
	now := time.Now().In(a.tz).Format(time.RFC3339)
	_, err = a.db.ExecContext(ctx, `UPDATE species
		SET name=?, active=?, collect_pairs=?, collect_males=?, collect_females=?, collect_unknown=?, sort_order=?, updated_at=?
		WHERE id=? AND deleted_at IS NULL`,
		name,
		checkbox(r, "active"),
		checkbox(r, "collect_pairs"),
		checkbox(r, "collect_males"),
		checkbox(r, "collect_females"),
		checkbox(r, "collect_unknown"),
		sortOrder,
		now,
		id,
	)
	if err != nil {
		http.Error(w, "Art konnte nicht gespeichert werden", http.StatusBadRequest)
		return
	}
	redirect(w, r, "/admin/species")
}

func (a *App) handleDeleteSpecies(w http.ResponseWriter, r *http.Request) {
	id, err := parseIDFromPath(strings.TrimSuffix(r.URL.Path, "/delete"), "/admin/species/")
	if err != nil {
		http.NotFound(w, r)
		return
	}
	ctx, cancel := context.WithTimeout(r.Context(), 3*time.Second)
	defer cancel()
	now := time.Now().In(a.tz).Format(time.RFC3339)
	_, err = a.db.ExecContext(ctx, "UPDATE species SET deleted_at = ?, updated_at = ? WHERE id = ? AND deleted_at IS NULL", now, now, id)
	if err != nil {
		http.Error(w, "Art konnte nicht gelöscht werden", http.StatusBadRequest)
		return
	}
	redirect(w, r, "/admin/species")
}

func (a *App) handleRestoreSpecies(w http.ResponseWriter, r *http.Request) {
	id, err := parseIDFromPath(strings.TrimSuffix(r.URL.Path, "/restore"), "/admin/species/")
	if err != nil {
		http.NotFound(w, r)
		return
	}
	ctx, cancel := context.WithTimeout(r.Context(), 3*time.Second)
	defer cancel()
	now := time.Now().In(a.tz).Format(time.RFC3339)
	_, err = a.db.ExecContext(ctx, "UPDATE species SET deleted_at = NULL, updated_at = ? WHERE id = ? AND deleted_at IS NOT NULL", now, id)
	if err != nil {
		http.Error(w, "Art konnte nicht wiederhergestellt werden", http.StatusInternalServerError)
		return
	}
	redirect(w, r, "/admin/species")
}

func (a *App) handleCSVExport(w http.ResponseWriter, r *http.Request) {
	fromDate := strings.TrimSpace(r.URL.Query().Get("from"))
	toDate := strings.TrimSpace(r.URL.Query().Get("to"))

	species, err := a.listSpecies(r.Context(), false, false)
	if err != nil {
		http.Error(w, "Arten konnten nicht geladen werden", http.StatusInternalServerError)
		return
	}

	reports, err := a.listReports(r.Context(), fromDate, toDate, false)
	if err != nil {
		http.Error(w, "Meldungen konnten nicht geladen werden", http.StatusInternalServerError)
		return
	}

	type dynamicColumn struct {
		Header    string
		SpeciesID int64
		Field     string
	}

	columns := make([]dynamicColumn, 0)
	for _, sp := range species {
		slug := slugify(sp.Name)
		if sp.CollectPairs {
			columns = append(columns, dynamicColumn{Header: slug + "_paare", SpeciesID: sp.ID, Field: "pairs"})
		}
		if sp.CollectMales {
			columns = append(columns, dynamicColumn{Header: slug + "_maennchen", SpeciesID: sp.ID, Field: "males"})
		}
		if sp.CollectFemales {
			columns = append(columns, dynamicColumn{Header: slug + "_weibchen", SpeciesID: sp.ID, Field: "females"})
		}
		if sp.CollectUnknown {
			columns = append(columns, dynamicColumn{Header: slug + "_unbestimmt", SpeciesID: sp.ID, Field: "unknown"})
		}
	}

	w.Header().Set("Content-Type", "text/csv; charset=utf-8")
	w.Header().Set("Content-Disposition", `attachment; filename="meldungen.csv"`)

	writer := csv.NewWriter(w)
	header := []string{"id", "datum", "uhrzeit", "zeitraum", "meldende_person"}
	for _, c := range columns {
		header = append(header, c.Header)
	}
	header = append(header, "weitere_arten", "bemerkungen", "created_at", "updated_at")
	if err := writer.Write(header); err != nil {
		http.Error(w, "CSV konnte nicht geschrieben werden", http.StatusInternalServerError)
		return
	}

	for _, report := range reports {
		_, counts, err := a.getReportWithCounts(r.Context(), report.ID)
		if err != nil {
			http.Error(w, "CSV konnte nicht erstellt werden", http.StatusInternalServerError)
			return
		}
		row := []string{
			strconv.FormatInt(report.ID, 10),
			report.ReportDate,
			report.ReportTime,
			report.Period,
			report.ReporterName,
		}
		for _, c := range columns {
			count := counts[c.SpeciesID]
			value := 0
			switch c.Field {
			case "pairs":
				value = count.PairsCount
			case "males":
				value = count.MalesCount
			case "females":
				value = count.FemalesCount
			case "unknown":
				value = count.UnknownCount
			}
			row = append(row, strconv.Itoa(value))
		}
		row = append(row, report.OtherSpeciesText, report.Notes, report.CreatedAt, report.UpdatedAt)
		if err := writer.Write(row); err != nil {
			http.Error(w, "CSV konnte nicht geschrieben werden", http.StatusInternalServerError)
			return
		}
	}

	writer.Flush()
	if err := writer.Error(); err != nil {
		http.Error(w, "CSV konnte nicht geschrieben werden", http.StatusInternalServerError)
		return
	}
}

func slugify(input string) string {
	v := strings.ToLower(strings.TrimSpace(input))
	v = strings.ReplaceAll(v, "ä", "ae")
	v = strings.ReplaceAll(v, "ö", "oe")
	v = strings.ReplaceAll(v, "ü", "ue")
	v = strings.ReplaceAll(v, "ß", "ss")
	v = strings.ReplaceAll(v, " ", "_")
	v = strings.Map(func(r rune) rune {
		if (r >= 'a' && r <= 'z') || (r >= '0' && r <= '9') || r == '_' {
			return r
		}
		return -1
	}, v)
	if v == "" {
		return "art"
	}
	return v
}

func (a *App) handleManifest(w http.ResponseWriter, r *http.Request) {
	w.Header().Set("Content-Type", "application/manifest+json")
	fmt.Fprint(w, `{
	  "name": "Amphibienzaun App",
	  "short_name": "Amphibienzaun",
	  "start_url": "/",
	  "display": "standalone",
	  "background_color": "#f7f4ea",
	  "theme_color": "#2f5d50",
	  "lang": "de-CH",
	  "icons": [
	    {
	      "src": "/static/frog-icon.svg",
	      "sizes": "any",
	      "type": "image/svg+xml",
	      "purpose": "any"
	    }
	  ]
	}`)
}

func (a *App) handleServiceWorker(w http.ResponseWriter, r *http.Request) {
	file, err := runtimeFiles.ReadFile("static/service-worker.js")
	if err != nil {
		http.Error(w, "Service Worker nicht verfügbar", http.StatusInternalServerError)
		return
	}
	w.Header().Set("Content-Type", "application/javascript")
	_, _ = w.Write(file)
}

func (a *App) render(w http.ResponseWriter, tpl string, data ViewData) {
	if err := a.templates.ExecuteTemplate(w, tpl, data); err != nil {
		http.Error(w, "Seite konnte nicht gerendert werden", http.StatusInternalServerError)
	}
}

func (a *App) currentSession(r *http.Request) *Session {
	cookie, err := r.Cookie(sessionCookieName)
	if err != nil || cookie.Value == "" {
		return nil
	}
	ctx, cancel := context.WithTimeout(r.Context(), 3*time.Second)
	defer cancel()
	row := a.db.QueryRowContext(ctx, "SELECT id, role, created_at, expires_at FROM sessions WHERE id = ?", cookie.Value)
	var s Session
	var createdAtStr, expiresAtStr string
	if err := row.Scan(&s.ID, &s.Role, &createdAtStr, &expiresAtStr); err != nil {
		return nil
	}
	createdAt, err := time.Parse(time.RFC3339, createdAtStr)
	if err != nil {
		return nil
	}
	expiresAt, err := time.Parse(time.RFC3339, expiresAtStr)
	if err != nil {
		return nil
	}
	if expiresAt.Before(time.Now().In(a.tz)) {
		return nil
	}
	s.CreatedAt = createdAt
	s.ExpiresAt = expiresAt
	return &s
}

func (a *App) createSession(w http.ResponseWriter, role string) error {
	token, err := randomToken(32)
	if err != nil {
		return err
	}
	now := time.Now().In(a.tz)
	expiresAt := now.Add(sessionDuration)

	ctx, cancel := context.WithTimeout(context.Background(), 3*time.Second)
	defer cancel()
	_, err = a.db.ExecContext(ctx, "INSERT INTO sessions(id, role, created_at, expires_at) VALUES (?, ?, ?, ?)", token, role, now.Format(time.RFC3339), expiresAt.Format(time.RFC3339))
	if err != nil {
		return err
	}

	http.SetCookie(w, &http.Cookie{
		Name:     sessionCookieName,
		Value:    token,
		Path:     "/",
		HttpOnly: true,
		Secure:   a.cookieSecure,
		SameSite: http.SameSiteLaxMode,
		Expires:  expiresAt,
	})
	return nil
}

func randomToken(size int) (string, error) {
	b := make([]byte, size)
	if _, err := rand.Read(b); err != nil {
		return "", err
	}
	return hex.EncodeToString(b), nil
}

func (a *App) listSpecies(ctx context.Context, onlyActive bool, onlyDeleted bool) ([]Species, error) {
	ctx, cancel := context.WithTimeout(ctx, 3*time.Second)
	defer cancel()
	query := `SELECT id, name, active, collect_pairs, collect_males, collect_females, collect_unknown, sort_order, COALESCE(deleted_at, '')
		FROM species WHERE 1=1`
	if onlyDeleted {
		query += " AND deleted_at IS NOT NULL"
	} else {
		query += " AND deleted_at IS NULL"
	}
	if onlyActive {
		query += " AND active = 1"
	}
	query += " ORDER BY sort_order ASC, name ASC"

	rows, err := a.db.QueryContext(ctx, query)
	if err != nil {
		return nil, err
	}
	defer rows.Close()

	items := make([]Species, 0)
	for rows.Next() {
		var s Species
		if err := rows.Scan(&s.ID, &s.Name, &s.Active, &s.CollectPairs, &s.CollectMales, &s.CollectFemales, &s.CollectUnknown, &s.SortOrder, &s.DeletedAt); err != nil {
			return nil, err
		}
		items = append(items, s)
	}
	return items, rows.Err()
}

func (a *App) listReports(ctx context.Context, fromDate, toDate string, onlyDeleted bool) ([]Report, error) {
	ctx, cancel := context.WithTimeout(ctx, 4*time.Second)
	defer cancel()
	query := `SELECT id, report_date, report_time, period, reporter_name, COALESCE(other_species_text, ''), COALESCE(notes, ''), created_at, updated_at, COALESCE(deleted_at, '')
		FROM reports WHERE 1=1`
	args := []any{}
	if onlyDeleted {
		query += " AND deleted_at IS NOT NULL"
	} else {
		query += " AND deleted_at IS NULL"
	}
	if fromDate != "" {
		query += " AND report_date >= ?"
		args = append(args, fromDate)
	}
	if toDate != "" {
		query += " AND report_date <= ?"
		args = append(args, toDate)
	}
	query += " ORDER BY report_date DESC, report_time DESC, id DESC"

	rows, err := a.db.QueryContext(ctx, query, args...)
	if err != nil {
		return nil, err
	}
	defer rows.Close()

	reports := make([]Report, 0)
	for rows.Next() {
		var rep Report
		if err := rows.Scan(&rep.ID, &rep.ReportDate, &rep.ReportTime, &rep.Period, &rep.ReporterName, &rep.OtherSpeciesText, &rep.Notes, &rep.CreatedAt, &rep.UpdatedAt, &rep.DeletedAt); err != nil {
			return nil, err
		}
		reports = append(reports, rep)
	}
	return reports, rows.Err()
}

func (a *App) getReportWithCounts(ctx context.Context, id int64) (Report, map[int64]ReportSpeciesCount, error) {
	ctx, cancel := context.WithTimeout(ctx, 4*time.Second)
	defer cancel()
	var rep Report
	err := a.db.QueryRowContext(ctx, `SELECT id, report_date, report_time, period, reporter_name, COALESCE(other_species_text, ''), COALESCE(notes, ''), created_at, updated_at, COALESCE(deleted_at, '')
		FROM reports WHERE id = ? AND deleted_at IS NULL`, id).
		Scan(&rep.ID, &rep.ReportDate, &rep.ReportTime, &rep.Period, &rep.ReporterName, &rep.OtherSpeciesText, &rep.Notes, &rep.CreatedAt, &rep.UpdatedAt, &rep.DeletedAt)
	if err != nil {
		return Report{}, nil, err
	}

	rows, err := a.db.QueryContext(ctx, `SELECT species_id, pairs_count, males_count, females_count, unknown_count
		FROM report_species_counts WHERE report_id = ?`, id)
	if err != nil {
		return Report{}, nil, err
	}
	defer rows.Close()

	counts := make(map[int64]ReportSpeciesCount)
	for rows.Next() {
		var c ReportSpeciesCount
		if err := rows.Scan(&c.SpeciesID, &c.PairsCount, &c.MalesCount, &c.FemalesCount, &c.UnknownCount); err != nil {
			return Report{}, nil, err
		}
		counts[c.SpeciesID] = c
	}
	return rep, counts, rows.Err()
}

func runMigrations(dbPath string) error {
	absPath, err := filepath.Abs(dbPath)
	if err != nil {
		return err
	}

	sourceDriver, err := iofs.New(runtimeFiles, "migrations")
	if err != nil {
		return err
	}

	m, err := gmigrate.NewWithSourceInstance("iofs", sourceDriver, "sqlite3://"+filepath.ToSlash(absPath))
	if err != nil {
		return err
	}
	defer m.Close()

	if err := m.Up(); err != nil && !errors.Is(err, gmigrate.ErrNoChange) {
		return err
	}

	return nil
}

func seedInitialData(db *sql.DB, tz *time.Location) error {
	var count int
	if err := db.QueryRow(`SELECT COUNT(*) FROM species WHERE deleted_at IS NULL`).Scan(&count); err != nil {
		return err
	}
	if count > 0 {
		return nil
	}

	now := time.Now().In(tz).Format(time.RFC3339)
	defaults := []struct {
		name      string
		sortOrder int
	}{
		{name: "Bergmolch", sortOrder: 0},
		{name: "Erdkröte", sortOrder: 1},
		{name: "Grasfrosch", sortOrder: 2},
	}

	for _, sp := range defaults {
		_, err := db.Exec(`INSERT INTO species(name, active, collect_pairs, collect_males, collect_females, collect_unknown, sort_order, created_at, updated_at)
			VALUES (?, 1, 1, 1, 1, 1, ?, ?, ?)`, sp.name, sp.sortOrder, now, now)
		if err != nil {
			return err
		}
	}

	return nil
}
