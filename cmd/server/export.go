package main

import (
	"encoding/csv"
	"net/http"
	"strconv"
	"strings"
)

func (qq *App) handleCSVExport(rw http.ResponseWriter, req *http.Request) {
	fromDate := strings.TrimSpace(req.URL.Query().Get("from"))
	toDate := strings.TrimSpace(req.URL.Query().Get("to"))

	species, err := qq.listSpecies(req.Context(), false, false)
	if err != nil {
		http.Error(rw, "Arten konnten nicht geladen werden", http.StatusInternalServerError)
		return
	}

	reports, err := qq.listReports(req.Context(), fromDate, toDate, false)
	if err != nil {
		http.Error(rw, "Meldungen konnten nicht geladen werden", http.StatusInternalServerError)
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

	rw.Header().Set("Content-Type", "text/csv; charset=utf-8")
	rw.Header().Set("Content-Disposition", `attachment; filename="meldungen.csv"`)

	writer := csv.NewWriter(rw)
	header := []string{"id", "datum", "uhrzeit", "zeitraum", "meldende_person"}
	for _, c := range columns {
		header = append(header, c.Header)
	}
	header = append(header, "weitere_arten", "bemerkungen", "created_at", "updated_at")
	if err := writer.Write(header); err != nil {
		http.Error(rw, "CSV konnte nicht geschrieben werden", http.StatusInternalServerError)
		return
	}

	for _, report := range reports {
		_, counts, err := qq.getReportWithCounts(req.Context(), report.ID)
		if err != nil {
			http.Error(rw, "CSV konnte nicht erstellt werden", http.StatusInternalServerError)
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
			http.Error(rw, "CSV konnte nicht geschrieben werden", http.StatusInternalServerError)
			return
		}
	}

	writer.Flush()
	if err := writer.Error(); err != nil {
		http.Error(rw, "CSV konnte nicht geschrieben werden", http.StatusInternalServerError)
		return
	}
}
