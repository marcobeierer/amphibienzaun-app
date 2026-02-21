package main

import (
	"database/sql"
	"embed"
	"errors"
	"html/template"
	"io/fs"
	"log"
	"net/http"
	"os"
	"path/filepath"
	"strings"
	"time"

	_ "modernc.org/sqlite"
)

//go:embed templates/*.html static/* migrations/*.sql
var runtimeFiles embed.FS

const (
	sessionCookieName = "amphibienzaun_session"
	sessionDuration   = 30 * 24 * time.Hour
)

type App struct {
	db            *sql.DB
	templates     *template.Template
	staticHandler http.Handler
	formPassword  string
	adminPassword string
	sqlitePath    string
	siteName      string
	tz            *time.Location
	cookieSecure  bool
}

func main() {
	formPassword := strings.TrimSpace(os.Getenv("FORM_PASSWORD"))
	adminPassword := strings.TrimSpace(os.Getenv("ADMIN_PASSWORD"))
	if formPassword == "" || adminPassword == "" {
		log.Fatal("FORM_PASSWORD und ADMIN_PASSWORD müssen gesetzt sein")
	}

	siteName := strings.TrimSpace(os.Getenv("SITE_NAME"))
	if siteName == "" {
		siteName = "Eigen Spiez"
	}

	tz, err := time.LoadLocation("Europe/Zurich")
	if err != nil {
		log.Fatalf("Zeitzone laden fehlgeschlagen: %v", err)
	}

	dbPath := strings.TrimSpace(os.Getenv("SQLITE_PATH"))
	if dbPath == "" {
		dbPath = "data/app.sqlite3"
	}
	dbPath = ensureSQLite3Path(dbPath)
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
		sqlitePath:    dbPath,
		siteName:      siteName,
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
