package main

import (
	"crypto/rand"
	"database/sql"
	"encoding/hex"
	"errors"
	"fmt"
	"net/http"
	"path/filepath"
	"strconv"
	"strings"
	"time"

	gmigrate "github.com/golang-migrate/migrate/v4"
	_ "github.com/golang-migrate/migrate/v4/database/sqlite3"
	"github.com/golang-migrate/migrate/v4/source/iofs"
	_ "github.com/mattn/go-sqlite3"
)

func isHTMX(req *http.Request) bool {
	return req.Header.Get("HX-Request") == "true"
}

func redirect(rw http.ResponseWriter, req *http.Request, location string) {
	if isHTMX(req) {
		rw.Header().Set("HX-Redirect", location)
		rw.WriteHeader(http.StatusOK)
		return
	}
	http.Redirect(rw, req, location, http.StatusSeeOther)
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

func checkbox(req *http.Request, name string) bool {
	return req.FormValue(name) == "on"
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

func randomToken(size int) (string, error) {
	b := make([]byte, size)
	if _, err := rand.Read(b); err != nil {
		return "", err
	}
	return hex.EncodeToString(b), nil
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
