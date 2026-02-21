package main

import (
	"context"
	"net/http"
	"strings"
	"time"
)

func (qq *App) handleFormLoginPage(rw http.ResponseWriter, req *http.Request) {
	if session := qq.currentSession(req); session != nil {
		redirect(rw, req, "/")
		return
	}
	qq.render(rw, "login_form.html", ViewData{Title: "Login Formular", ActivePath: "/login"})
}

func (qq *App) handleFormLogin(rw http.ResponseWriter, req *http.Request) {
	if err := req.ParseForm(); err != nil {
		http.Error(rw, "Ungültige Formulardaten", http.StatusBadRequest)
		return
	}
	password := strings.TrimSpace(req.FormValue("password"))
	if !strings.EqualFold(password, qq.formPassword) {
		qq.render(rw, "login_form.html", ViewData{Title: "Login Formular", Error: "Passwort ist nicht korrekt.", ActivePath: "/login"})
		return
	}
	if err := qq.createSession(rw, "form"); err != nil {
		http.Error(rw, "Session konnte nicht erstellt werden", http.StatusInternalServerError)
		return
	}
	redirect(rw, req, "/")
}

func (qq *App) handleAdminLoginPage(rw http.ResponseWriter, req *http.Request) {
	if session := qq.currentSession(req); session != nil && session.Role == "admin" {
		redirect(rw, req, "/admin")
		return
	}
	qq.render(rw, "login_admin.html", ViewData{Title: "Admin Login", ActivePath: "/admin/login"})
}

func (qq *App) handleAdminLogin(rw http.ResponseWriter, req *http.Request) {
	if err := req.ParseForm(); err != nil {
		http.Error(rw, "Ungültige Formulardaten", http.StatusBadRequest)
		return
	}
	password := strings.TrimSpace(req.FormValue("password"))
	if !strings.EqualFold(password, qq.adminPassword) {
		qq.render(rw, "login_admin.html", ViewData{Title: "Admin Login", Error: "Passwort ist nicht korrekt.", ActivePath: "/admin/login"})
		return
	}
	if err := qq.createSession(rw, "admin"); err != nil {
		http.Error(rw, "Session konnte nicht erstellt werden", http.StatusInternalServerError)
		return
	}
	redirect(rw, req, "/admin")
}

func (qq *App) handleLogout(rw http.ResponseWriter, req *http.Request) {
	cookie, err := req.Cookie(sessionCookieName)
	if err == nil {
		ctx, cancel := context.WithTimeout(req.Context(), 3*time.Second)
		defer cancel()
		_, _ = qq.db.ExecContext(ctx, "DELETE FROM sessions WHERE id = ?", cookie.Value)
	}

	http.SetCookie(rw, &http.Cookie{
		Name:     sessionCookieName,
		Value:    "",
		Path:     "/",
		HttpOnly: true,
		Secure:   req.TLS != nil,
		SameSite: http.SameSiteLaxMode,
		Expires:  time.Unix(0, 0),
		MaxAge:   -1,
	})
	redirect(rw, req, "/login")
}

func (qq *App) currentSession(req *http.Request) *Session {
	cookie, err := req.Cookie(sessionCookieName)
	if err != nil || cookie.Value == "" {
		return nil
	}
	ctx, cancel := context.WithTimeout(req.Context(), 3*time.Second)
	defer cancel()
	row := qq.db.QueryRowContext(ctx, "SELECT id, role, created_at, expires_at FROM sessions WHERE id = ?", cookie.Value)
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
	if expiresAt.Before(time.Now().In(qq.tz)) {
		return nil
	}
	s.CreatedAt = createdAt
	s.ExpiresAt = expiresAt
	return &s
}

func (qq *App) refreshSession(rw http.ResponseWriter, req *http.Request, sessionID string) {
	if strings.TrimSpace(sessionID) == "" {
		return
	}

	now := time.Now().In(qq.tz)
	expiresAt := now.Add(sessionDuration)

	ctx, cancel := context.WithTimeout(req.Context(), 3*time.Second)
	defer cancel()
	if _, err := qq.db.ExecContext(ctx, "UPDATE sessions SET expires_at = ? WHERE id = ?", expiresAt.Format(time.RFC3339), sessionID); err != nil {
		return
	}

	http.SetCookie(rw, &http.Cookie{
		Name:     sessionCookieName,
		Value:    sessionID,
		Path:     "/",
		HttpOnly: true,
		Secure:   qq.cookieSecure,
		SameSite: http.SameSiteLaxMode,
		Expires:  expiresAt,
	})
}

func (qq *App) createSession(rw http.ResponseWriter, role string) error {
	token, err := randomToken(32)
	if err != nil {
		return err
	}
	now := time.Now().In(qq.tz)
	expiresAt := now.Add(sessionDuration)

	ctx, cancel := context.WithTimeout(context.Background(), 3*time.Second)
	defer cancel()
	_, err = qq.db.ExecContext(ctx, "INSERT INTO sessions(id, role, created_at, expires_at) VALUES (?, ?, ?, ?)", token, role, now.Format(time.RFC3339), expiresAt.Format(time.RFC3339))
	if err != nil {
		return err
	}

	http.SetCookie(rw, &http.Cookie{
		Name:     sessionCookieName,
		Value:    token,
		Path:     "/",
		HttpOnly: true,
		Secure:   qq.cookieSecure,
		SameSite: http.SameSiteLaxMode,
		Expires:  expiresAt,
	})
	return nil
}
