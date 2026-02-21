package main

import (
	"context"
	"crypto/rand"
	"database/sql"
	"encoding/csv"
	"encoding/hex"
	"errors"
	"fmt"
	"html/template"
	"log"
	"net/http"
	"os"
	"path/filepath"
	"sort"
	"strconv"
	"strings"
	"time"

	_ "modernc.org/sqlite"
)

const (
	sessionCookieName = "amphibienzaun_session"
	sessionDuration   = 24 * time.Hour
)

type App struct {
	db            *sql.DB
	templates     *template.Template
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
	NowDate        string
	NowTime        string
	Report         Report
	Reports        []Report
	Species        []Species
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

	db, err := sql.Open("sqlite", dbPath)
	if err != nil {
		log.Fatalf("DB-Verbindung fehlgeschlagen: %v", err)
	}
	defer db.Close()

	if err := migrate(db); err != nil {
		log.Fatalf("Migration fehlgeschlagen: %v", err)
	}

	templates, err := template.ParseGlob("templates/*.html")
	if err != nil {
		log.Fatalf("Templates konnten nicht geladen werden: %v", err)
	}

	app := &App{
		db:            db,
		templates:     templates,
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
	mux.HandleFunc("GET /static/style.css", a.handleStaticCSS)
	mux.HandleFunc("GET /static/app.js", a.handleStaticJS)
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

func (a *App) requireFormOrAdmin(next http.HandlerFunc) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		session := a.currentSession(r)
		if session == nil || (session.Role != "form" && session.Role != "admin") {
			http.Redirect(w, r, "/login", http.StatusSeeOther)
			return
		}
		next(w, r)
	}
}

func (a *App) requireAdmin(next http.HandlerFunc) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		session := a.currentSession(r)
		if session == nil || session.Role != "admin" {
			http.Redirect(w, r, "/admin/login", http.StatusSeeOther)
			return
		}
		next(w, r)
	}
}

func (a *App) handleFormLoginPage(w http.ResponseWriter, r *http.Request) {
	if session := a.currentSession(r); session != nil {
		http.Redirect(w, r, "/", http.StatusSeeOther)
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
	http.Redirect(w, r, "/", http.StatusSeeOther)
}

func (a *App) handleAdminLoginPage(w http.ResponseWriter, r *http.Request) {
	if session := a.currentSession(r); session != nil && session.Role == "admin" {
		http.Redirect(w, r, "/admin", http.StatusSeeOther)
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
	http.Redirect(w, r, "/admin", http.StatusSeeOther)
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
	http.Redirect(w, r, "/login", http.StatusSeeOther)
}

func (a *App) handleReportForm(w http.ResponseWriter, r *http.Request) {
	now := time.Now().In(a.tz)
	species, err := a.listSpecies(r.Context(), true)
	if err != nil {
		http.Error(w, "Arten konnten nicht geladen werden", http.StatusInternalServerError)
		return
	}

	session := a.currentSession(r)
	msg := ""
	if r.URL.Query().Get("saved") == "1" {
		msg = "Meldung wurde erfolgreich gespeichert."
	}
	a.render(w, "report_form.html", ViewData{
		Title:       "Amphibien erfassen",
		SessionRole: session.Role,
		NowDate:     now.Format("2006-01-02"),
		NowTime:     now.Format("15:04"),
		Species:     species,
		Message:     msg,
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

	species, err := a.listSpecies(r.Context(), true)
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
		className := "status-error"
		if ok {
			className = "status-ok"
		}
		fmt.Fprintf(w, `<div class="%s">%s</div>`, className, template.HTMLEscapeString(msg))
		return
	}
	if ok {
		http.Redirect(w, r, "/?saved=1", http.StatusSeeOther)
		return
	}
	http.Error(w, msg, status)
}

func (a *App) handleAdminHome(w http.ResponseWriter, r *http.Request) {
	http.Redirect(w, r, "/admin/reports", http.StatusSeeOther)
}

func (a *App) handleAdminReports(w http.ResponseWriter, r *http.Request) {
	fromDate := strings.TrimSpace(r.URL.Query().Get("from"))
	toDate := strings.TrimSpace(r.URL.Query().Get("to"))

	reports, err := a.listReports(r.Context(), fromDate, toDate)
	if err != nil {
		http.Error(w, "Meldungen konnten nicht geladen werden", http.StatusInternalServerError)
		return
	}

	a.render(w, "admin_reports.html", ViewData{
		Title:       "Meldungen",
		SessionRole: "admin",
		Reports:     reports,
		FromDate:    fromDate,
		ToDate:      toDate,
		ActivePath:  "/admin/reports",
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

	species, err := a.listSpecies(r.Context(), false)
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

	species, err := a.listSpecies(r.Context(), false)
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
	_, err = tx.ExecContext(ctx, `UPDATE reports SET report_date=?, report_time=?, period=?, reporter_name=?, other_species_text=?, notes=?, updated_at=? WHERE id=?`,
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

	http.Redirect(w, r, "/admin/reports", http.StatusSeeOther)
}

func (a *App) handleDeleteReport(w http.ResponseWriter, r *http.Request) {
	id, err := parseIDFromPath(strings.TrimSuffix(r.URL.Path, "/delete"), "/admin/reports/")
	if err != nil {
		http.NotFound(w, r)
		return
	}
	ctx, cancel := context.WithTimeout(r.Context(), 3*time.Second)
	defer cancel()
	_, err = a.db.ExecContext(ctx, "DELETE FROM reports WHERE id = ?", id)
	if err != nil {
		http.Error(w, "Löschen fehlgeschlagen", http.StatusInternalServerError)
		return
	}
	http.Redirect(w, r, "/admin/reports", http.StatusSeeOther)
}

func (a *App) handleSpeciesPage(w http.ResponseWriter, r *http.Request) {
	species, err := a.listSpecies(r.Context(), false)
	if err != nil {
		http.Error(w, "Arten konnten nicht geladen werden", http.StatusInternalServerError)
		return
	}
	a.render(w, "admin_species.html", ViewData{
		Title:       "Arten verwalten",
		SessionRole: "admin",
		Species:     species,
		ActivePath:  "/admin/species",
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
	http.Redirect(w, r, "/admin/species", http.StatusSeeOther)
}

func (a *App) handleSpeciesActions(w http.ResponseWriter, r *http.Request) {
	if strings.HasSuffix(r.URL.Path, "/delete") {
		a.handleDeleteSpecies(w, r)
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
		WHERE id=?`,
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
	http.Redirect(w, r, "/admin/species", http.StatusSeeOther)
}

func (a *App) handleDeleteSpecies(w http.ResponseWriter, r *http.Request) {
	id, err := parseIDFromPath(strings.TrimSuffix(r.URL.Path, "/delete"), "/admin/species/")
	if err != nil {
		http.NotFound(w, r)
		return
	}
	ctx, cancel := context.WithTimeout(r.Context(), 3*time.Second)
	defer cancel()
	_, err = a.db.ExecContext(ctx, "DELETE FROM species WHERE id = ?", id)
	if err != nil {
		http.Error(w, "Art kann nicht gelöscht werden, wenn sie bereits in Meldungen verwendet wurde", http.StatusBadRequest)
		return
	}
	http.Redirect(w, r, "/admin/species", http.StatusSeeOther)
}

func (a *App) handleCSVExport(w http.ResponseWriter, r *http.Request) {
	fromDate := strings.TrimSpace(r.URL.Query().Get("from"))
	toDate := strings.TrimSpace(r.URL.Query().Get("to"))

	species, err := a.listSpecies(r.Context(), false)
	if err != nil {
		http.Error(w, "Arten konnten nicht geladen werden", http.StatusInternalServerError)
		return
	}

	reports, err := a.listReports(r.Context(), fromDate, toDate)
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
	  "icons": []
	}`)
}

func (a *App) handleServiceWorker(w http.ResponseWriter, r *http.Request) {
	w.Header().Set("Content-Type", "application/javascript")
	fmt.Fprint(w, serviceWorkerJS)
}

func (a *App) handleStaticCSS(w http.ResponseWriter, r *http.Request) {
	w.Header().Set("Content-Type", "text/css; charset=utf-8")
	fmt.Fprint(w, styleCSS)
}

func (a *App) handleStaticJS(w http.ResponseWriter, r *http.Request) {
	w.Header().Set("Content-Type", "application/javascript")
	fmt.Fprint(w, appJS)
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

func (a *App) listSpecies(ctx context.Context, onlyActive bool) ([]Species, error) {
	ctx, cancel := context.WithTimeout(ctx, 3*time.Second)
	defer cancel()
	query := `SELECT id, name, active, collect_pairs, collect_males, collect_females, collect_unknown, sort_order
		FROM species`
	if onlyActive {
		query += " WHERE active = 1"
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
		if err := rows.Scan(&s.ID, &s.Name, &s.Active, &s.CollectPairs, &s.CollectMales, &s.CollectFemales, &s.CollectUnknown, &s.SortOrder); err != nil {
			return nil, err
		}
		items = append(items, s)
	}
	return items, rows.Err()
}

func (a *App) listReports(ctx context.Context, fromDate, toDate string) ([]Report, error) {
	ctx, cancel := context.WithTimeout(ctx, 4*time.Second)
	defer cancel()
	query := `SELECT id, report_date, report_time, period, reporter_name, COALESCE(other_species_text, ''), COALESCE(notes, ''), created_at, updated_at
		FROM reports WHERE 1=1`
	args := []any{}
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
		if err := rows.Scan(&rep.ID, &rep.ReportDate, &rep.ReportTime, &rep.Period, &rep.ReporterName, &rep.OtherSpeciesText, &rep.Notes, &rep.CreatedAt, &rep.UpdatedAt); err != nil {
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
	err := a.db.QueryRowContext(ctx, `SELECT id, report_date, report_time, period, reporter_name, COALESCE(other_species_text, ''), COALESCE(notes, ''), created_at, updated_at
		FROM reports WHERE id = ?`, id).
		Scan(&rep.ID, &rep.ReportDate, &rep.ReportTime, &rep.Period, &rep.ReporterName, &rep.OtherSpeciesText, &rep.Notes, &rep.CreatedAt, &rep.UpdatedAt)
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

func migrate(db *sql.DB) error {
	queries := []string{
		`PRAGMA foreign_keys = ON;`,
		`CREATE TABLE IF NOT EXISTS species (
			id INTEGER PRIMARY KEY AUTOINCREMENT,
			name TEXT NOT NULL UNIQUE,
			active INTEGER NOT NULL DEFAULT 1,
			collect_pairs INTEGER NOT NULL DEFAULT 1,
			collect_males INTEGER NOT NULL DEFAULT 1,
			collect_females INTEGER NOT NULL DEFAULT 1,
			collect_unknown INTEGER NOT NULL DEFAULT 1,
			sort_order INTEGER NOT NULL DEFAULT 0,
			created_at TEXT NOT NULL,
			updated_at TEXT NOT NULL
		);`,
		`CREATE TABLE IF NOT EXISTS reports (
			id INTEGER PRIMARY KEY AUTOINCREMENT,
			report_date TEXT NOT NULL,
			report_time TEXT NOT NULL,
			period TEXT NOT NULL CHECK (period IN ('Morgens', 'Abends')),
			reporter_name TEXT NOT NULL,
			other_species_text TEXT,
			notes TEXT,
			created_at TEXT NOT NULL,
			updated_at TEXT NOT NULL
		);`,
		`CREATE TABLE IF NOT EXISTS report_species_counts (
			id INTEGER PRIMARY KEY AUTOINCREMENT,
			report_id INTEGER NOT NULL,
			species_id INTEGER NOT NULL,
			pairs_count INTEGER NOT NULL DEFAULT 0 CHECK (pairs_count >= 0),
			males_count INTEGER NOT NULL DEFAULT 0 CHECK (males_count >= 0),
			females_count INTEGER NOT NULL DEFAULT 0 CHECK (females_count >= 0),
			unknown_count INTEGER NOT NULL DEFAULT 0 CHECK (unknown_count >= 0),
			UNIQUE (report_id, species_id),
			FOREIGN KEY(report_id) REFERENCES reports(id) ON DELETE CASCADE,
			FOREIGN KEY(species_id) REFERENCES species(id)
		);`,
		`CREATE TABLE IF NOT EXISTS sessions (
			id TEXT PRIMARY KEY,
			role TEXT NOT NULL CHECK (role IN ('form', 'admin')),
			created_at TEXT NOT NULL,
			expires_at TEXT NOT NULL
		);`,
	}

	for _, q := range queries {
		if _, err := db.Exec(q); err != nil {
			return err
		}
	}

	var count int
	err := db.QueryRow(`SELECT COUNT(*) FROM species`).Scan(&count)
	if err != nil {
		return err
	}
	if count == 0 {
		now := time.Now().Format(time.RFC3339)
		defaults := []string{"Erdkröte", "Grasfrosch", "Bergmolch"}
		sort.Strings(defaults)
		for idx, name := range defaults {
			_, err := db.Exec(`INSERT INTO species(name, active, collect_pairs, collect_males, collect_females, collect_unknown, sort_order, created_at, updated_at)
				VALUES (?, 1, 1, 1, 1, 1, ?, ?, ?)`, name, idx, now, now)
			if err != nil {
				return err
			}
		}
	}
	return nil
}

const styleCSS = `:root {
  --bg: #f7f4ea;
  --surface: #fffef9;
  --surface-2: #ece7d8;
  --ink: #203426;
  --muted: #516556;
  --accent: #2f5d50;
  --accent-2: #98c977;
  --danger: #9f2d2d;
  --ok: #1f7a3f;
  --line: #d6ddcf;
}

* {
  box-sizing: border-box;
}

body {
  margin: 0;
  font-family: "Source Sans 3", "Noto Sans", sans-serif;
  color: var(--ink);
  background:
    radial-gradient(circle at 10% -20%, #e2f0df 0%, transparent 45%),
    radial-gradient(circle at 90% 110%, #f1e4cc 0%, transparent 45%),
    var(--bg);
}

header {
  position: sticky;
  top: 0;
  z-index: 10;
  display: flex;
  justify-content: space-between;
  align-items: center;
  gap: 1rem;
  padding: 0.8rem 1rem;
  background: rgba(255, 254, 249, 0.92);
  border-bottom: 1px solid var(--line);
  backdrop-filter: blur(6px);
}

.brand {
  font-family: "Merriweather", "Noto Serif", serif;
  font-weight: 700;
  letter-spacing: 0.02em;
}

nav {
  display: flex;
  gap: 0.5rem;
  align-items: center;
  flex-wrap: wrap;
}

nav a,
button,
.button {
  border: 1px solid var(--line);
  background: var(--surface);
  color: var(--ink);
  border-radius: 0.7rem;
  padding: 0.5rem 0.8rem;
  text-decoration: none;
  font: inherit;
  cursor: pointer;
}

nav a.active {
  background: var(--accent);
  border-color: var(--accent);
  color: #fff;
}

main {
  max-width: 980px;
  margin: 0 auto;
  padding: 1rem;
}

.card {
  background: var(--surface);
  border: 1px solid var(--line);
  border-radius: 1rem;
  padding: 1rem;
  box-shadow: 0 8px 24px rgba(25, 44, 32, 0.06);
  margin-bottom: 1rem;
}

h1,
h2,
h3 {
  margin-top: 0;
  font-family: "Merriweather", "Noto Serif", serif;
}

.grid {
  display: grid;
  gap: 0.8rem;
}

.grid.two {
  grid-template-columns: repeat(2, minmax(0, 1fr));
}

label {
  font-weight: 600;
  display: block;
  margin-bottom: 0.2rem;
}

input,
select,
textarea {
  width: 100%;
  border: 1px solid var(--line);
  border-radius: 0.7rem;
  background: #fff;
  color: var(--ink);
  font: inherit;
  padding: 0.55rem 0.65rem;
}

input[type="checkbox"] {
  width: auto;
}

textarea {
  min-height: 6rem;
  resize: vertical;
}

.species-grid {
  display: grid;
  gap: 0.8rem;
}

.species-row {
  border: 1px solid var(--line);
  border-radius: 0.8rem;
  padding: 0.8rem;
  background: linear-gradient(180deg, #fff, #faf8f1);
}

.species-row h3 {
  margin: 0 0 0.5rem;
  font-size: 1rem;
}

.status-ok,
.status-error,
.status-muted {
  border-radius: 0.7rem;
  padding: 0.6rem 0.8rem;
  margin: 0.6rem 0;
}

.status-ok {
  border: 1px solid #7dbd91;
  background: #ecf8ef;
  color: var(--ok);
}

.status-error {
  border: 1px solid #e1aaaa;
  background: #fff1f1;
  color: var(--danger);
}

.status-muted {
  border: 1px solid #cfd8ca;
  background: #f2f5f0;
  color: var(--muted);
}

table {
  width: 100%;
  border-collapse: collapse;
}

th,
td {
  text-align: left;
  padding: 0.55rem;
  border-bottom: 1px solid var(--line);
  vertical-align: top;
}

th {
  font-size: 0.92rem;
  color: var(--muted);
}

.inline {
  display: flex;
  gap: 0.45rem;
  align-items: center;
  flex-wrap: wrap;
}

.danger {
  border-color: #dba4a4;
  color: #7c1d1d;
}

footer {
  color: var(--muted);
  text-align: center;
  padding: 1.2rem;
}

@media (max-width: 860px) {
  .grid.two {
    grid-template-columns: 1fr;
  }

  table,
  thead,
  tbody,
  tr,
  td,
  th {
    display: block;
    width: 100%;
  }

  tr {
    margin-bottom: 0.8rem;
    border: 1px solid var(--line);
    border-radius: 0.7rem;
    padding: 0.4rem;
    background: #fff;
  }

  td,
  th {
    border-bottom: none;
    padding: 0.2rem 0.4rem;
  }

  th {
    color: var(--muted);
  }
}`

const appJS = `(() => {
  if ('serviceWorker' in navigator) {
    navigator.serviceWorker.register('/service-worker.js').catch(() => {});
  }

  const form = document.querySelector('#report-form');
  const pendingBox = document.querySelector('#pending-sync-box');
  if (!form || !pendingBox) {
    return;
  }

  const STORAGE_KEY = 'amphibienzaun.pendingReports';

  function readQueue() {
    try {
      const raw = localStorage.getItem(STORAGE_KEY);
      if (!raw) return [];
      const parsed = JSON.parse(raw);
      return Array.isArray(parsed) ? parsed : [];
    } catch {
      return [];
    }
  }

  function writeQueue(items) {
    localStorage.setItem(STORAGE_KEY, JSON.stringify(items));
  }

  function encodeFormData(obj) {
    const params = new URLSearchParams();
    Object.entries(obj).forEach(([k, v]) => params.append(k, v));
    return params.toString();
  }

  function serializeForm(formData) {
    const result = {};
    for (const [key, value] of formData.entries()) {
      result[key] = value;
    }
    return result;
  }

  function renderQueue(message) {
    const queue = readQueue();
    const lines = queue.map((item, idx) => {
      return '<li>Meldung ' + (idx + 1) + ': ' + (item.report_date || '?') + ' ' + (item.report_time || '?') + ' – nicht synchronisiert</li>';
    });
    const hint = message ? '<div class="status-muted">' + message + '</div>' : '';
    pendingBox.innerHTML =
      hint +
      '<div class="status-muted">Offline-Queue: ' + queue.length + ' ausstehend</div>' +
      (lines.length ? '<ul>' + lines.join('') + '</ul>' : '');
  }

  async function syncQueue() {
    if (!navigator.onLine) {
      renderQueue('Keine Verbindung. Synchronisation wartet.');
      return;
    }
    const queue = readQueue();
    if (!queue.length) {
      renderQueue('Alle Meldungen sind synchronisiert.');
      return;
    }

    let remaining = [...queue];
    for (const item of queue) {
      try {
        const response = await fetch('/reports', {
          method: 'POST',
          headers: {
            'Content-Type': 'application/x-www-form-urlencoded',
            'X-Offline-Sync': '1'
          },
          credentials: 'same-origin',
          body: encodeFormData(item)
        });
        if (response.ok) {
          remaining = remaining.filter((entry) => entry !== item);
          writeQueue(remaining);
          renderQueue('Synchronisiere …');
        }
      } catch {
        break;
      }
    }

    if (!remaining.length) {
      renderQueue('Alle Meldungen wurden erfolgreich synchronisiert.');
    } else {
      renderQueue('Einige Meldungen konnten noch nicht synchronisiert werden.');
    }
  }

  form.addEventListener('submit', (event) => {
    if (navigator.onLine) return;
    event.preventDefault();
    const data = serializeForm(new FormData(form));
    const queue = readQueue();
    queue.push(data);
    writeQueue(queue);
    renderQueue('Meldung wurde offline gespeichert.');
    form.reset();
  });

  window.addEventListener('online', () => {
    syncQueue();
  });

  renderQueue();
  if (navigator.onLine) {
    syncQueue();
  }
})();`

const serviceWorkerJS = `const CACHE = 'amphibienzaun-v1';
const ASSETS = [
  '/',
  '/login',
  '/admin/login',
  '/static/style.css',
  '/static/app.js',
  '/manifest.webmanifest'
];

self.addEventListener('install', (event) => {
  event.waitUntil(caches.open(CACHE).then((cache) => cache.addAll(ASSETS)));
});

self.addEventListener('activate', (event) => {
  event.waitUntil(
    caches.keys().then((keys) => Promise.all(keys.filter((k) => k !== CACHE).map((k) => caches.delete(k))))
  );
});

self.addEventListener('fetch', (event) => {
  if (event.request.method !== 'GET') return;
  event.respondWith(
    fetch(event.request)
      .then((response) => {
        const cloned = response.clone();
        caches.open(CACHE).then((cache) => cache.put(event.request, cloned));
        return response;
      })
      .catch(() => caches.match(event.request).then((resp) => resp || caches.match('/login')))
  );
});`
