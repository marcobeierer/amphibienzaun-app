package main

import (
	"context"
	"fmt"
	"html/template"
	"net/http"
	"strings"
	"time"
)

func (qq *App) handleReportForm(rw http.ResponseWriter, req *http.Request) {
	now := time.Now().In(qq.tz)
	species, err := qq.listSpecies(req.Context(), true, false)
	if err != nil {
		http.Error(rw, "Arten konnten nicht geladen werden", http.StatusInternalServerError)
		return
	}

	session := qq.currentSession(req)
	msg := ""
	reportSaved := false
	if req.URL.Query().Get("saved") == "1" {
		msg = "Meldung wurde erfolgreich gespeichert."
		reportSaved = true
	}
	qq.render(rw, "report_form.html", ViewData{
		Title:       "Amphibien erfassen",
		SiteName:    qq.siteName,
		SessionRole: session.Role,
		NowDate:     now.Format("2006-01-02"),
		NowTime:     now.Format("15:04"),
		Species:     species,
		Message:     msg,
		ReportSaved: reportSaved,
		ActivePath:  "/",
	})
}

func (qq *App) handleCreateReport(rw http.ResponseWriter, req *http.Request) {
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
		qq.writeReportResponse(rw, req, http.StatusBadRequest, false, "Bitte fülle alle Pflichtfelder korrekt aus.")
		return
	}

	species, err := qq.listSpecies(req.Context(), true, false)
	if err != nil {
		http.Error(rw, "Arten konnten nicht geladen werden", http.StatusInternalServerError)
		return
	}

	counts := make([]ReportSpeciesCount, 0, len(species))
	for _, sp := range species {
		pairs, err := parseNonNegativeInt(req.FormValue(fmt.Sprintf("species_%d_pairs", sp.ID)))
		if err != nil {
			qq.writeReportResponse(rw, req, http.StatusBadRequest, false, fmt.Sprintf("%s: %v", sp.Name, err))
			return
		}
		males, err := parseNonNegativeInt(req.FormValue(fmt.Sprintf("species_%d_males", sp.ID)))
		if err != nil {
			qq.writeReportResponse(rw, req, http.StatusBadRequest, false, fmt.Sprintf("%s: %v", sp.Name, err))
			return
		}
		females, err := parseNonNegativeInt(req.FormValue(fmt.Sprintf("species_%d_females", sp.ID)))
		if err != nil {
			qq.writeReportResponse(rw, req, http.StatusBadRequest, false, fmt.Sprintf("%s: %v", sp.Name, err))
			return
		}
		unknown, err := parseNonNegativeInt(req.FormValue(fmt.Sprintf("species_%d_unknown", sp.ID)))
		if err != nil {
			qq.writeReportResponse(rw, req, http.StatusBadRequest, false, fmt.Sprintf("%s: %v", sp.Name, err))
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

	ctx, cancel := context.WithTimeout(req.Context(), 5*time.Second)
	defer cancel()

	tx, err := qq.db.BeginTx(ctx, nil)
	if err != nil {
		http.Error(rw, "Speichern fehlgeschlagen", http.StatusInternalServerError)
		return
	}
	defer tx.Rollback()

	now := time.Now().In(qq.tz).Format(time.RFC3339)
	result, err := tx.ExecContext(ctx, `INSERT INTO reports (report_date, report_time, period, reporter_name, other_species_text, notes, created_at, updated_at)
		VALUES (?, ?, ?, ?, ?, ?, ?, ?)`, reportDate, reportTime, period, reporter, otherSpecies, notes, now, now)
	if err != nil {
		http.Error(rw, "Speichern fehlgeschlagen", http.StatusInternalServerError)
		return
	}
	reportID, err := result.LastInsertId()
	if err != nil {
		http.Error(rw, "Speichern fehlgeschlagen", http.StatusInternalServerError)
		return
	}

	for _, c := range counts {
		_, err := tx.ExecContext(ctx, `INSERT INTO report_species_counts
			(report_id, species_id, pairs_count, males_count, females_count, unknown_count)
			VALUES (?, ?, ?, ?, ?, ?)`, reportID, c.SpeciesID, c.PairsCount, c.MalesCount, c.FemalesCount, c.UnknownCount)
		if err != nil {
			http.Error(rw, "Speichern fehlgeschlagen", http.StatusInternalServerError)
			return
		}
	}

	if err := tx.Commit(); err != nil {
		http.Error(rw, "Speichern fehlgeschlagen", http.StatusInternalServerError)
		return
	}

	qq.writeReportResponse(rw, req, http.StatusOK, true, "Meldung wurde erfolgreich gespeichert.")
}

func (qq *App) writeReportResponse(rw http.ResponseWriter, req *http.Request, status int, ok bool, msg string) {
	rw.WriteHeader(status)
	if req.Header.Get("HX-Request") == "true" || req.Header.Get("X-Offline-Sync") == "1" {
		if ok {
			fmt.Fprint(rw, `<section class="rounded-xl border border-emerald-300 bg-emerald-50 p-4"><h2 class="font-serif text-xl font-semibold">Meldung gespeichert</h2><p class="mt-1 text-sm text-emerald-800">`+template.HTMLEscapeString(msg)+`</p><a class="btn-primary mt-3" href="/">Neue Meldung erfassen</a></section>`)
			return
		}
		rw.Header().Set("HX-Retarget", "#report-response")
		fmt.Fprintf(rw, `<div class="rounded-lg border border-rose-300 bg-rose-50 px-3 py-2 text-sm text-rose-700">%s</div>`, template.HTMLEscapeString(msg))
		return
	}
	if ok {
		redirect(rw, req, "/?saved=1")
		return
	}
	http.Error(rw, msg, status)
}
