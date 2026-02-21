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

func formatDateCH(raw string) string {
	t, err := time.Parse("2006-01-02", raw)
	if err != nil {
		return raw
	}
	return t.Format("02.01.2006")
}

func normalizeChartMode(raw string) string {
	switch strings.TrimSpace(raw) {
	case "individuals":
		return "individuals"
	case "pairs_as_two":
		return "pairs_as_two"
	default:
		return "counted"
	}
}

func chartModeLabel(mode string) string {
	switch mode {
	case "individuals":
		return "nur Einzeltiere (Männchen + Weibchen + Unbestimmt)"
	case "pairs_as_two":
		return "Paare als 2 Tiere"
	default:
		return "alle erfassten Felder"
	}
}

func buildAmphibianTrendChart(totals []AmphibianTrendTotal, mode string) AmphibianTrendChart {
	mode = normalizeChartMode(mode)
	chart := AmphibianTrendChart{
		Width:      960,
		Height:     280,
		PlotLeft:   40,
		PlotRight:  940,
		PlotTop:    20,
		PlotBottom: 244,
		ModeLabel:  chartModeLabel(mode),
	}
	if len(totals) == 0 {
		return chart
	}

	maxTotal := 0
	sumTotal := 0
	dayTotals := make([]int, 0, len(totals))
	for _, item := range totals {
		dayTotal := item.Pairs + item.Males + item.Females + item.Unknown
		if mode == "individuals" {
			dayTotal = item.Males + item.Females + item.Unknown
		}
		if mode == "pairs_as_two" {
			dayTotal = (item.Pairs * 2) + item.Males + item.Females + item.Unknown
		}
		dayTotals = append(dayTotals, dayTotal)
		sumTotal += dayTotal
		if dayTotal > maxTotal {
			maxTotal = dayTotal
		}
	}

	plotWidth := chart.PlotRight - chart.PlotLeft
	plotHeight := chart.PlotBottom - chart.PlotTop
	points := make([]AmphibianTrendChartPoint, 0, len(totals))
	polyParts := make([]string, 0, len(totals))

	for idx, item := range totals {
		dayTotal := dayTotals[idx]
		x := chart.PlotLeft
		if len(totals) > 1 {
			x = chart.PlotLeft + (idx*plotWidth)/(len(totals)-1)
		} else {
			x = chart.PlotLeft + plotWidth/2
		}

		y := chart.PlotBottom
		if maxTotal > 0 {
			y = chart.PlotBottom - (dayTotal*plotHeight)/maxTotal
		}

		point := AmphibianTrendChartPoint{
			DateCH: formatDateCH(item.ReportDate),
			Total:  dayTotal,
			X:      x,
			Y:      y,
		}
		points = append(points, point)
		polyParts = append(polyParts, fmt.Sprintf("%d,%d", x, y))
	}

	chart.Points = points
	chart.PolylinePoints = strings.Join(polyParts, " ")
	chart.MaxTotal = maxTotal
	chart.TotalReports = len(totals)
	chart.TotalFound = sumTotal
	chart.FirstDateCH = points[0].DateCH
	chart.LastDateCH = points[len(points)-1].DateCH
	return chart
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
