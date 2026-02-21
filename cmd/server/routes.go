package main

import (
	"context"
	"net/http"
	"strings"
	"time"
)

func (qq *App) registerRoutes(mux *http.ServeMux) {
	mux.HandleFunc("GET /", qq.requireFormOrAdmin(qq.handleReportForm))
	mux.HandleFunc("POST /reports", qq.requireFormOrAdmin(qq.handleCreateReport))
	mux.HandleFunc("GET /trend", qq.requireFormOrAdmin(qq.handleTrendPage))

	mux.HandleFunc("GET /login", qq.handleFormLoginPage)
	mux.HandleFunc("POST /login", qq.handleFormLogin)
	mux.HandleFunc("GET /admin/login", qq.handleAdminLoginPage)
	mux.HandleFunc("POST /admin/login", qq.handleAdminLogin)
	mux.HandleFunc("POST /logout", qq.handleLogout)

	mux.HandleFunc("GET /admin", qq.requireAdmin(qq.handleAdminHome))
	mux.HandleFunc("GET /admin/reports", qq.requireAdmin(qq.handleAdminReports))
	mux.HandleFunc("GET /admin/reports/", qq.requireAdmin(qq.handleAdminReportEditPage))
	mux.HandleFunc("POST /admin/reports/", qq.requireAdmin(qq.handleAdminReportActions))

	mux.HandleFunc("GET /admin/species", qq.requireAdmin(qq.handleSpeciesPage))
	mux.HandleFunc("POST /admin/species", qq.requireAdmin(qq.handleCreateSpecies))
	mux.HandleFunc("POST /admin/species/", qq.requireAdmin(qq.handleSpeciesActions))

	mux.HandleFunc("GET /admin/export.csv", qq.requireAdmin(qq.handleCSVExport))
	mux.HandleFunc("GET /admin/database.sqlite3", qq.requireAdmin(qq.handleDatabaseDownload))

	mux.HandleFunc("GET /favicon.ico", func(rw http.ResponseWriter, req *http.Request) {
		http.Redirect(rw, req, "/static/frog-icon.svg", http.StatusMovedPermanently)
	})
	mux.HandleFunc("GET /manifest.webmanifest", qq.handleManifest)
	mux.HandleFunc("GET /service-worker.js", qq.handleServiceWorker)
	mux.Handle("GET /static/", qq.staticHandler)
}

func (qq *App) withSecurityHeaders(next http.Handler) http.Handler {
	return http.HandlerFunc(func(rw http.ResponseWriter, req *http.Request) {
		rw.Header().Set("X-Content-Type-Options", "nosniff")
		rw.Header().Set("X-Frame-Options", "DENY")
		rw.Header().Set("Referrer-Policy", "same-origin")
		next.ServeHTTP(rw, req)
	})
}

func (qq *App) withCSRFBasics(next http.Handler) http.Handler {
	return http.HandlerFunc(func(rw http.ResponseWriter, req *http.Request) {
		if req.Method != http.MethodPost {
			next.ServeHTTP(rw, req)
			return
		}

		origin := req.Header.Get("Origin")
		if origin != "" {
			host := "https://" + req.Host
			if strings.HasPrefix(strings.ToLower(origin), "http://") {
				host = "http://" + req.Host
			}
			if origin != host {
				http.Error(rw, "Ungültige Anfragequelle", http.StatusForbidden)
				return
			}
		}

		next.ServeHTTP(rw, req)
	})
}

func (qq *App) withSessionCleanup(next http.Handler) http.Handler {
	return http.HandlerFunc(func(rw http.ResponseWriter, req *http.Request) {
		ctx, cancel := context.WithTimeout(req.Context(), 2*time.Second)
		defer cancel()
		_, _ = qq.db.ExecContext(ctx, "DELETE FROM sessions WHERE expires_at < ?", time.Now().In(qq.tz).Format(time.RFC3339))
		next.ServeHTTP(rw, req)
	})
}

func (qq *App) requireFormOrAdmin(next http.HandlerFunc) http.HandlerFunc {
	return func(rw http.ResponseWriter, req *http.Request) {
		session := qq.currentSession(req)
		if session == nil || (session.Role != "user" && session.Role != "admin") {
			redirect(rw, req, "/login")
			return
		}
		qq.refreshSession(rw, req, session.ID)
		next(rw, req)
	}
}

func (qq *App) requireAdmin(next http.HandlerFunc) http.HandlerFunc {
	return func(rw http.ResponseWriter, req *http.Request) {
		session := qq.currentSession(req)
		if session == nil || session.Role != "admin" {
			redirect(rw, req, "/admin/login")
			return
		}
		qq.refreshSession(rw, req, session.ID)
		next(rw, req)
	}
}
