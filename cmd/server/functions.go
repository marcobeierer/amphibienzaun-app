package main

import (
	"crypto/rand"
	"database/sql"
	"encoding/hex"
	"errors"
	"fmt"
	"net/http"
	"path/filepath"
	"slices"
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

func normalizeTrendValue(raw string) string {
	switch strings.TrimSpace(raw) {
	case "pairs":
		return "pairs"
	case "males":
		return "males"
	case "females":
		return "females"
	case "unknown":
		return "unknown"
	default:
		return "all"
	}
}

func trendValueLabel(value string) string {
	labels := map[string]string{
		"all":     "Alle (Paare als 2 Tiere)",
		"pairs":   "Paare",
		"males":   "Männchen (inkl. Anteil aus Paaren)",
		"females": "Weibchen (inkl. Anteil aus Paaren)",
		"unknown": "Unbestimmt",
	}
	return labels[normalizeTrendValue(value)]
}

func trendMetricValue(item AmphibianTrendSpeciesTotal, value string) int {
	mode := normalizeTrendValue(value)
	switch mode {
	case "pairs":
		return item.Pairs
	case "males":
		return item.Males + item.Pairs
	case "females":
		return item.Females + item.Pairs
	case "unknown":
		return item.Unknown
	default:
		return (item.Pairs * 2) + item.Males + item.Females + item.Unknown
	}
}

func chartLineColor(index int) string {
	colors := []string{
		"rgb(21 128 61)",
		"rgb(194 65 12)",
		"rgb(37 99 235)",
		"rgb(168 85 247)",
		"rgb(15 118 110)",
		"rgb(219 39 119)",
		"rgb(161 98 7)",
	}
	if index < 0 {
		index = 0
	}
	return colors[index%len(colors)]
}

func buildAmphibianTrendChart(species []Species, totals []AmphibianTrendSpeciesTotal, selected map[int64]bool, valueMode string) AmphibianTrendChart {
	valueMode = normalizeTrendValue(valueMode)
	chart := AmphibianTrendChart{
		Width:      960,
		Height:     280,
		PlotLeft:   40,
		PlotRight:  940,
		PlotTop:    20,
		PlotBottom: 244,
		ModeLabel:  trendValueLabel(valueMode),
	}
	if len(species) == 0 || len(totals) == 0 {
		return chart
	}

	dateSet := make(map[string]struct{})
	valuesBySpecies := make(map[int64]map[string]int)
	for _, item := range totals {
		dateSet[item.ReportDate] = struct{}{}
		if _, ok := valuesBySpecies[item.SpeciesID]; !ok {
			valuesBySpecies[item.SpeciesID] = make(map[string]int)
		}
		valuesBySpecies[item.SpeciesID][item.ReportDate] += trendMetricValue(item, valueMode)
	}

	dates := make([]string, 0, len(dateSet))
	for reportDate := range dateSet {
		dates = append(dates, reportDate)
	}
	slices.Sort(dates)
	if len(dates) == 0 {
		return chart
	}

	maxTotal := 0
	totalFound := 0
	visibleCount := 0
	series := make([][]int, 0, len(species))
	for _, sp := range species {
		lineValues := make([]int, 0, len(dates))
		sumLine := 0
		for _, reportDate := range dates {
			value := valuesBySpecies[sp.ID][reportDate]
			lineValues = append(lineValues, value)
			sumLine += value
			if selected[sp.ID] && value > maxTotal {
				maxTotal = value
			}
		}
		if selected[sp.ID] {
			totalFound += sumLine
			visibleCount++
		}
		series = append(series, lineValues)
	}

	if visibleCount == 0 {
		return chart
	}

	plotWidth := chart.PlotRight - chart.PlotLeft
	plotHeight := chart.PlotBottom - chart.PlotTop
	lines := make([]AmphibianTrendChartLine, 0, len(species))

	for idx, sp := range species {
		line := AmphibianTrendChartLine{
			SpeciesID:   sp.ID,
			SpeciesName: sp.Name,
			Color:       chartLineColor(idx),
			Visible:     selected[sp.ID],
		}
		if !line.Visible {
			lines = append(lines, line)
			continue
		}

		polyParts := make([]string, 0, len(dates))
		points := make([]AmphibianTrendChartPoint, 0, len(dates))
		for dayIdx, reportDate := range dates {
			total := series[idx][dayIdx]
			x := chart.PlotLeft
			if len(dates) > 1 {
				x = chart.PlotLeft + (dayIdx*plotWidth)/(len(dates)-1)
			} else {
				x = chart.PlotLeft + plotWidth/2
			}

			y := chart.PlotBottom
			if maxTotal > 0 {
				y = chart.PlotBottom - (total*plotHeight)/maxTotal
			}

			points = append(points, AmphibianTrendChartPoint{
				DateCH: formatDateCH(reportDate),
				Total:  total,
				X:      x,
				Y:      y,
			})
			polyParts = append(polyParts, fmt.Sprintf("%d,%d", x, y))
		}
		line.Points = points
		line.PolylinePoints = strings.Join(polyParts, " ")
		lines = append(lines, line)
	}

	chart.Lines = lines
	chart.MaxTotal = maxTotal
	chart.TotalReports = len(dates)
	chart.TotalFound = totalFound
	chart.FirstDateCH = formatDateCH(dates[0])
	chart.LastDateCH = formatDateCH(dates[len(dates)-1])
	return chart
}

func parseTrendSpeciesIDs(rawValues []string, species []Species) map[int64]bool {
	allowed := make(map[int64]bool, len(species))
	for _, sp := range species {
		allowed[sp.ID] = true
	}

	selected := make(map[int64]bool, len(species))
	for _, raw := range rawValues {
		id, err := strconv.ParseInt(strings.TrimSpace(raw), 10, 64)
		if err != nil {
			continue
		}
		if allowed[id] {
			selected[id] = true
		}
	}

	if len(selected) == 0 {
		for _, sp := range species {
			selected[sp.ID] = true
		}
	}

	return selected
}

func buildTrendSpeciesFilters(species []Species, selected map[int64]bool) []AmphibianTrendSpeciesFilter {
	filters := make([]AmphibianTrendSpeciesFilter, 0, len(species))
	for _, sp := range species {
		filters = append(filters, AmphibianTrendSpeciesFilter{
			ID:       sp.ID,
			Name:     sp.Name,
			Selected: selected[sp.ID],
		})
	}
	return filters
}

func toggleTrendSpecies(selected map[int64]bool, allSpecies []Species, speciesID int64) {
	if !selected[speciesID] {
		selected[speciesID] = true
		return
	}

	selectedCount := 0
	for _, sp := range allSpecies {
		if selected[sp.ID] {
			selectedCount++
		}
	}
	if selectedCount <= 1 {
		return
	}
	delete(selected, speciesID)
}

func randomToken(size int) (string, error) {
	b := make([]byte, size)
	if _, err := rand.Read(b); err != nil {
		return "", err
	}
	return hex.EncodeToString(b), nil
}

func ensureSQLite3Path(path string) string {
	trimmed := strings.TrimSpace(path)
	if trimmed == "" {
		return ""
	}
	ext := filepath.Ext(trimmed)
	if strings.EqualFold(ext, ".sqlite3") {
		return trimmed
	}
	if ext == "" {
		return trimmed + ".sqlite3"
	}
	return strings.TrimSuffix(trimmed, ext) + ".sqlite3"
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
