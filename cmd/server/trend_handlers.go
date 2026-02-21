package main

import (
	"net/http"
	"strconv"
	"strings"
)

func (qq *App) handleTrendPage(rw http.ResponseWriter, req *http.Request) {
	fromDate := strings.TrimSpace(req.URL.Query().Get("from"))
	toDate := strings.TrimSpace(req.URL.Query().Get("to"))
	trendValue := normalizeTrendValue(req.URL.Query().Get("trend_value"))

	species, err := qq.listSpecies(req.Context(), false, false)
	if err != nil {
		http.Error(rw, "Arten konnten nicht geladen werden", http.StatusInternalServerError)
		return
	}

	selectedSpecies := parseTrendSpeciesIDs(req.URL.Query()["trend_species"], species)
	if toggle := strings.TrimSpace(req.URL.Query().Get("trend_toggle_species")); toggle != "" {
		toggleID, err := strconv.ParseInt(toggle, 10, 64)
		if err == nil {
			toggleTrendSpecies(selectedSpecies, species, toggleID)
		}
	}

	trendTotals, err := qq.listAmphibianTotalsByDate(req.Context(), fromDate, toDate)
	if err != nil {
		http.Error(rw, "Trenddaten konnten nicht geladen werden", http.StatusInternalServerError)
		return
	}
	trendChart := buildAmphibianTrendChart(species, trendTotals, selectedSpecies, trendValue)

	session := qq.currentSession(req)
	qq.render(rw, "trend.html", ViewData{
		Title:        "Trend",
		SessionRole:  session.Role,
		FromDate:     fromDate,
		ToDate:       toDate,
		ActivePath:   "/trend",
		TrendChart:   trendChart,
		TrendValue:   trendValue,
		TrendSpecies: buildTrendSpeciesFilters(species, selectedSpecies),
	})
}
