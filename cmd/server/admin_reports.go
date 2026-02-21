package main

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"net/http"
	"strings"
	"time"
)

func (qq *App) handleAdminHome(rw http.ResponseWriter, req *http.Request) {
	redirect(rw, req, "/admin/reports")
}

func (qq *App) handleAdminReports(rw http.ResponseWriter, req *http.Request) {
	fromDate := strings.TrimSpace(req.URL.Query().Get("from"))
	toDate := strings.TrimSpace(req.URL.Query().Get("to"))
	chartMode := normalizeChartMode(req.URL.Query().Get("chart_mode"))

	reports, err := qq.listReports(req.Context(), fromDate, toDate, false)
	if err != nil {
		http.Error(rw, "Meldungen konnten nicht geladen werden", http.StatusInternalServerError)
		return
	}

	deletedReports, err := qq.listReports(req.Context(), fromDate, toDate, true)
	if err != nil {
		http.Error(rw, "Meldungen konnten nicht geladen werden", http.StatusInternalServerError)
		return
	}

	trendTotals, err := qq.listAmphibianTotalsByDate(req.Context(), fromDate, toDate)
	if err != nil {
		http.Error(rw, "Trenddaten konnten nicht geladen werden", http.StatusInternalServerError)
		return
	}
	trendChart := buildAmphibianTrendChart(trendTotals, chartMode)

	qq.render(rw, "admin_reports.html", ViewData{
		Title:          "Meldungen",
		SessionRole:    "admin",
		Reports:        reports,
		DeletedReports: deletedReports,
		FromDate:       fromDate,
		ToDate:         toDate,
		ActivePath:     "/admin/reports",
		TrendChart:     trendChart,
		ChartMode:      chartMode,
	})
}

func (qq *App) handleAdminReportEditPage(rw http.ResponseWriter, req *http.Request) {
	if !strings.HasSuffix(req.URL.Path, "/edit") {
		http.NotFound(rw, req)
		return
	}
	id, err := parseIDFromPath(strings.TrimSuffix(req.URL.Path, "/edit"), "/admin/reports/")
	if err != nil {
		http.NotFound(rw, req)
		return
	}

	report, counts, err := qq.getReportWithCounts(req.Context(), id)
	if err != nil {
		if errors.Is(err, sql.ErrNoRows) {
			http.NotFound(rw, req)
			return
		}
		http.Error(rw, "Meldung konnte nicht geladen werden", http.StatusInternalServerError)
		return
	}

	species, err := qq.listSpecies(req.Context(), false, false)
	if err != nil {
		http.Error(rw, "Arten konnten nicht geladen werden", http.StatusInternalServerError)
		return
	}

	qq.render(rw, "admin_report_edit.html", ViewData{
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

func (qq *App) handleAdminReportActions(rw http.ResponseWriter, req *http.Request) {
	if strings.HasSuffix(req.URL.Path, "/delete") {
		qq.handleDeleteReport(rw, req)
		return
	}
	if strings.HasSuffix(req.URL.Path, "/restore") {
		qq.handleRestoreReport(rw, req)
		return
	}
	qq.handleUpdateReport(rw, req)
}

func (qq *App) handleUpdateReport(rw http.ResponseWriter, req *http.Request) {
	id, err := parseIDFromPath(req.URL.Path, "/admin/reports/")
	if err != nil {
		http.NotFound(rw, req)
		return
	}

	if err := req.ParseForm(); err != nil {
		http.Error(rw, "Ungültige Formulardaten", http.StatusBadRequest)
		return
	}

	reportDate := strings.TrimSpace(req.FormValue("report_date"))
	reportTime := strings.TrimSpace(req.FormValue("report_time"))
	period := strings.TrimSpace(req.FormValue("period"))
	reporter := strings.TrimSpace(req.FormValue("reporter_name"))
	otherSpecies := strings.TrimSpace(req.FormValue("other_species_text"))
	notes := strings.TrimSpace(req.FormValue("notes"))
	if reportDate == "" || reportTime == "" || (period != "Morgens" && period != "Abends") || reporter == "" {
		http.Error(rw, "Pflichtfelder fehlen", http.StatusBadRequest)
		return
	}

	species, err := qq.listSpecies(req.Context(), false, false)
	if err != nil {
		http.Error(rw, "Arten konnten nicht geladen werden", http.StatusInternalServerError)
		return
	}

	ctx, cancel := context.WithTimeout(req.Context(), 6*time.Second)
	defer cancel()
	tx, err := qq.db.BeginTx(ctx, nil)
	if err != nil {
		http.Error(rw, "Speichern fehlgeschlagen", http.StatusInternalServerError)
		return
	}
	defer tx.Rollback()

	now := time.Now().In(qq.tz).Format(time.RFC3339)
	_, err = tx.ExecContext(ctx, `UPDATE reports SET report_date=?, report_time=?, period=?, reporter_name=?, other_species_text=?, notes=?, updated_at=? WHERE id=? AND deleted_at IS NULL`,
		reportDate, reportTime, period, reporter, otherSpecies, notes, now, id)
	if err != nil {
		http.Error(rw, "Speichern fehlgeschlagen", http.StatusInternalServerError)
		return
	}

	for _, sp := range species {
		pairs, err := parseNonNegativeInt(req.FormValue(fmt.Sprintf("species_%d_pairs", sp.ID)))
		if err != nil {
			http.Error(rw, fmt.Sprintf("%s: %v", sp.Name, err), http.StatusBadRequest)
			return
		}
		males, err := parseNonNegativeInt(req.FormValue(fmt.Sprintf("species_%d_males", sp.ID)))
		if err != nil {
			http.Error(rw, fmt.Sprintf("%s: %v", sp.Name, err), http.StatusBadRequest)
			return
		}
		females, err := parseNonNegativeInt(req.FormValue(fmt.Sprintf("species_%d_females", sp.ID)))
		if err != nil {
			http.Error(rw, fmt.Sprintf("%s: %v", sp.Name, err), http.StatusBadRequest)
			return
		}
		unknown, err := parseNonNegativeInt(req.FormValue(fmt.Sprintf("species_%d_unknown", sp.ID)))
		if err != nil {
			http.Error(rw, fmt.Sprintf("%s: %v", sp.Name, err), http.StatusBadRequest)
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
			http.Error(rw, "Speichern fehlgeschlagen", http.StatusInternalServerError)
			return
		}
	}

	if err := tx.Commit(); err != nil {
		http.Error(rw, "Speichern fehlgeschlagen", http.StatusInternalServerError)
		return
	}

	redirect(rw, req, "/admin/reports")
}

func (qq *App) handleDeleteReport(rw http.ResponseWriter, req *http.Request) {
	id, err := parseIDFromPath(strings.TrimSuffix(req.URL.Path, "/delete"), "/admin/reports/")
	if err != nil {
		http.NotFound(rw, req)
		return
	}
	ctx, cancel := context.WithTimeout(req.Context(), 3*time.Second)
	defer cancel()
	now := time.Now().In(qq.tz).Format(time.RFC3339)
	_, err = qq.db.ExecContext(ctx, "UPDATE reports SET deleted_at = ?, updated_at = ? WHERE id = ? AND deleted_at IS NULL", now, now, id)
	if err != nil {
		http.Error(rw, "Löschen fehlgeschlagen", http.StatusInternalServerError)
		return
	}
	redirect(rw, req, "/admin/reports")
}

func (qq *App) handleRestoreReport(rw http.ResponseWriter, req *http.Request) {
	id, err := parseIDFromPath(strings.TrimSuffix(req.URL.Path, "/restore"), "/admin/reports/")
	if err != nil {
		http.NotFound(rw, req)
		return
	}
	ctx, cancel := context.WithTimeout(req.Context(), 3*time.Second)
	defer cancel()
	now := time.Now().In(qq.tz).Format(time.RFC3339)
	_, err = qq.db.ExecContext(ctx, "UPDATE reports SET deleted_at = NULL, updated_at = ? WHERE id = ? AND deleted_at IS NOT NULL", now, id)
	if err != nil {
		http.Error(rw, "Wiederherstellen fehlgeschlagen", http.StatusInternalServerError)
		return
	}
	redirect(rw, req, "/admin/reports")
}
