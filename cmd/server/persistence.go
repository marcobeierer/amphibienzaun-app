package main

import (
	"context"
	"net/http"
	"time"
)

func (qq *App) render(rw http.ResponseWriter, tpl string, data ViewData) {
	if err := qq.templates.ExecuteTemplate(rw, tpl, data); err != nil {
		http.Error(rw, "Seite konnte nicht gerendert werden", http.StatusInternalServerError)
	}
}

func (qq *App) listSpecies(ctx context.Context, onlyActive bool, onlyDeleted bool) ([]Species, error) {
	ctx, cancel := context.WithTimeout(ctx, 3*time.Second)
	defer cancel()
	query := `SELECT id, name, active, collect_pairs, collect_males, collect_females, collect_unknown, sort_order, COALESCE(deleted_at, '')
		FROM species WHERE 1=1`
	if onlyDeleted {
		query += " AND deleted_at IS NOT NULL"
	} else {
		query += " AND deleted_at IS NULL"
	}
	if onlyActive {
		query += " AND active = 1"
	}
	query += " ORDER BY sort_order ASC, name ASC"

	rows, err := qq.db.QueryContext(ctx, query)
	if err != nil {
		return nil, err
	}
	defer rows.Close()

	items := make([]Species, 0)
	for rows.Next() {
		var s Species
		if err := rows.Scan(&s.ID, &s.Name, &s.Active, &s.CollectPairs, &s.CollectMales, &s.CollectFemales, &s.CollectUnknown, &s.SortOrder, &s.DeletedAt); err != nil {
			return nil, err
		}
		items = append(items, s)
	}
	return items, rows.Err()
}

func (qq *App) listReports(ctx context.Context, fromDate, toDate string, onlyDeleted bool) ([]Report, error) {
	ctx, cancel := context.WithTimeout(ctx, 4*time.Second)
	defer cancel()
	query := `SELECT id, report_date, report_time, period, reporter_name, COALESCE(other_species_text, ''), COALESCE(notes, ''), created_at, updated_at, COALESCE(deleted_at, '')
		FROM reports WHERE 1=1`
	args := []any{}
	if onlyDeleted {
		query += " AND deleted_at IS NOT NULL"
	} else {
		query += " AND deleted_at IS NULL"
	}
	if fromDate != "" {
		query += " AND report_date >= ?"
		args = append(args, fromDate)
	}
	if toDate != "" {
		query += " AND report_date <= ?"
		args = append(args, toDate)
	}
	query += " ORDER BY report_date DESC, report_time DESC, id DESC"

	rows, err := qq.db.QueryContext(ctx, query, args...)
	if err != nil {
		return nil, err
	}
	defer rows.Close()

	reports := make([]Report, 0)
	for rows.Next() {
		var rep Report
		if err := rows.Scan(&rep.ID, &rep.ReportDate, &rep.ReportTime, &rep.Period, &rep.ReporterName, &rep.OtherSpeciesText, &rep.Notes, &rep.CreatedAt, &rep.UpdatedAt, &rep.DeletedAt); err != nil {
			return nil, err
		}
		reports = append(reports, rep)
	}
	return reports, rows.Err()
}

func (qq *App) getReportWithCounts(ctx context.Context, id int64) (Report, map[int64]ReportSpeciesCount, error) {
	ctx, cancel := context.WithTimeout(ctx, 4*time.Second)
	defer cancel()
	var rep Report
	err := qq.db.QueryRowContext(ctx, `SELECT id, report_date, report_time, period, reporter_name, COALESCE(other_species_text, ''), COALESCE(notes, ''), created_at, updated_at, COALESCE(deleted_at, '')
		FROM reports WHERE id = ? AND deleted_at IS NULL`, id).
		Scan(&rep.ID, &rep.ReportDate, &rep.ReportTime, &rep.Period, &rep.ReporterName, &rep.OtherSpeciesText, &rep.Notes, &rep.CreatedAt, &rep.UpdatedAt, &rep.DeletedAt)
	if err != nil {
		return Report{}, nil, err
	}

	rows, err := qq.db.QueryContext(ctx, `SELECT species_id, pairs_count, males_count, females_count, unknown_count
		FROM report_species_counts WHERE report_id = ?`, id)
	if err != nil {
		return Report{}, nil, err
	}
	defer rows.Close()

	counts := make(map[int64]ReportSpeciesCount)
	for rows.Next() {
		var c ReportSpeciesCount
		if err := rows.Scan(&c.SpeciesID, &c.PairsCount, &c.MalesCount, &c.FemalesCount, &c.UnknownCount); err != nil {
			return Report{}, nil, err
		}
		counts[c.SpeciesID] = c
	}
	return rep, counts, rows.Err()
}

func (qq *App) listAmphibianTotalsByDate(ctx context.Context, fromDate, toDate string) ([]AmphibianTrendSpeciesTotal, error) {
	ctx, cancel := context.WithTimeout(ctx, 4*time.Second)
	defer cancel()

	query := `SELECT c.species_id,
		COALESCE(s.name, ''),
		r.report_date,
		COALESCE(SUM(COALESCE(c.pairs_count, 0)), 0) AS pairs_found,
		COALESCE(SUM(COALESCE(c.males_count, 0)), 0) AS males_found,
		COALESCE(SUM(COALESCE(c.females_count, 0)), 0) AS females_found,
		COALESCE(SUM(COALESCE(c.unknown_count, 0)), 0) AS unknown_found
		FROM reports r
		JOIN report_species_counts c ON c.report_id = r.id
		LEFT JOIN species s ON s.id = c.species_id
		WHERE r.deleted_at IS NULL`
	args := []any{}
	if fromDate != "" {
		query += " AND r.report_date >= ?"
		args = append(args, fromDate)
	}
	if toDate != "" {
		query += " AND r.report_date <= ?"
		args = append(args, toDate)
	}
	query += " GROUP BY c.species_id, s.name, r.report_date ORDER BY r.report_date ASC, s.sort_order ASC, s.name ASC"

	rows, err := qq.db.QueryContext(ctx, query, args...)
	if err != nil {
		return nil, err
	}
	defer rows.Close()

	totals := make([]AmphibianTrendSpeciesTotal, 0)
	for rows.Next() {
		var item AmphibianTrendSpeciesTotal
		if err := rows.Scan(&item.SpeciesID, &item.SpeciesName, &item.ReportDate, &item.Pairs, &item.Males, &item.Females, &item.Unknown); err != nil {
			return nil, err
		}
		totals = append(totals, item)
	}
	return totals, rows.Err()
}
