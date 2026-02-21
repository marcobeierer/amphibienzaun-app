package main

import (
	"context"
	"net/http"
	"strings"
	"time"
)

func (qq *App) handleSpeciesPage(rw http.ResponseWriter, req *http.Request) {
	species, err := qq.listSpecies(req.Context(), false, false)
	if err != nil {
		http.Error(rw, "Arten konnten nicht geladen werden", http.StatusInternalServerError)
		return
	}

	deletedSpecies, err := qq.listSpecies(req.Context(), false, true)
	if err != nil {
		http.Error(rw, "Arten konnten nicht geladen werden", http.StatusInternalServerError)
		return
	}

	message := ""
	success := strings.TrimSpace(req.URL.Query().Get("success"))
	switch success {
	case "created":
		message = "Art wurde gespeichert."
	case "updated":
		message = "Art wurde aktualisiert."
	case "archived":
		message = "Art wurde archiviert."
	case "restored":
		message = "Art wurde wiederhergestellt."
	case "moved":
		message = "Reihenfolge wurde aktualisiert."
	}

	qq.render(rw, "admin_species.html", ViewData{
		Title:          "Arten verwalten",
		SessionRole:    "admin",
		Species:        species,
		DeletedSpecies: deletedSpecies,
		Message:        message,
		ActivePath:     "/admin/species",
	})
}

func (qq *App) handleCreateSpecies(rw http.ResponseWriter, req *http.Request) {
	if err := req.ParseForm(); err != nil {
		http.Error(rw, "Ungültige Formulardaten", http.StatusBadRequest)
		return
	}
	name := strings.TrimSpace(req.FormValue("name"))
	if name == "" {
		http.Error(rw, "Name ist erforderlich", http.StatusBadRequest)
		return
	}
	sortOrder, err := qq.nextSpeciesSortOrder(req.Context())
	if err != nil {
		http.Error(rw, "Sortierung konnte nicht bestimmt werden", http.StatusInternalServerError)
		return
	}

	ctx, cancel := context.WithTimeout(req.Context(), 3*time.Second)
	defer cancel()
	now := time.Now().In(qq.tz).Format(time.RFC3339)
	_, err = qq.db.ExecContext(ctx, `INSERT INTO species (name, active, collect_pairs, collect_males, collect_females, collect_unknown, sort_order, created_at, updated_at)
		VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?)`,
		name,
		checkbox(req, "active"),
		checkbox(req, "collect_pairs"),
		checkbox(req, "collect_males"),
		checkbox(req, "collect_females"),
		checkbox(req, "collect_unknown"),
		sortOrder,
		now,
		now,
	)
	if err != nil {
		http.Error(rw, "Art konnte nicht gespeichert werden", http.StatusBadRequest)
		return
	}
	redirect(rw, req, "/admin/species?success=created")
}

func (qq *App) handleSpeciesActions(rw http.ResponseWriter, req *http.Request) {
	if strings.HasSuffix(req.URL.Path, "/delete") {
		qq.handleDeleteSpecies(rw, req)
		return
	}
	if strings.HasSuffix(req.URL.Path, "/restore") {
		qq.handleRestoreSpecies(rw, req)
		return
	}
	if strings.HasSuffix(req.URL.Path, "/up") {
		qq.handleMoveSpeciesUp(rw, req)
		return
	}
	if strings.HasSuffix(req.URL.Path, "/down") {
		qq.handleMoveSpeciesDown(rw, req)
		return
	}
	qq.handleUpdateSpecies(rw, req)
}

func (qq *App) handleMoveSpeciesUp(rw http.ResponseWriter, req *http.Request) {
	id, err := parseIDFromPath(strings.TrimSuffix(req.URL.Path, "/up"), "/admin/species/")
	if err != nil {
		http.NotFound(rw, req)
		return
	}
	if err := qq.reorderSpecies(req.Context(), id, -1); err != nil {
		http.Error(rw, "Reihenfolge konnte nicht aktualisiert werden", http.StatusInternalServerError)
		return
	}
	if isHTMX(req) {
		qq.renderSpeciesListArea(rw, req, "Reihenfolge wurde aktualisiert.", id)
		return
	}
	redirect(rw, req, "/admin/species?success=moved")
}

func (qq *App) handleMoveSpeciesDown(rw http.ResponseWriter, req *http.Request) {
	id, err := parseIDFromPath(strings.TrimSuffix(req.URL.Path, "/down"), "/admin/species/")
	if err != nil {
		http.NotFound(rw, req)
		return
	}
	if err := qq.reorderSpecies(req.Context(), id, 1); err != nil {
		http.Error(rw, "Reihenfolge konnte nicht aktualisiert werden", http.StatusInternalServerError)
		return
	}
	if isHTMX(req) {
		qq.renderSpeciesListArea(rw, req, "Reihenfolge wurde aktualisiert.", id)
		return
	}
	redirect(rw, req, "/admin/species?success=moved")
}

func (qq *App) renderSpeciesListArea(rw http.ResponseWriter, req *http.Request, message string, selectedID int64) {
	species, err := qq.listSpecies(req.Context(), false, false)
	if err != nil {
		http.Error(rw, "Arten konnten nicht geladen werden", http.StatusInternalServerError)
		return
	}
	qq.render(rw, "admin_species_list.html", ViewData{Species: species, Message: message, SelectedID: selectedID})
}

func (qq *App) nextSpeciesSortOrder(ctx context.Context) (int, error) {
	ctx, cancel := context.WithTimeout(ctx, 3*time.Second)
	defer cancel()
	var maxSort int
	if err := qq.db.QueryRowContext(ctx, "SELECT COALESCE(MAX(sort_order), 0) FROM species WHERE deleted_at IS NULL").Scan(&maxSort); err != nil {
		return 0, err
	}
	return maxSort + 10, nil
}

func (qq *App) reorderSpecies(ctx context.Context, speciesID int64, direction int) error {
	ctx, cancel := context.WithTimeout(ctx, 4*time.Second)
	defer cancel()

	tx, err := qq.db.BeginTx(ctx, nil)
	if err != nil {
		return err
	}
	defer tx.Rollback()

	rows, err := tx.QueryContext(ctx, `SELECT id FROM species WHERE deleted_at IS NULL ORDER BY sort_order ASC, id ASC`)
	if err != nil {
		return err
	}
	defer rows.Close()

	ids := make([]int64, 0)
	for rows.Next() {
		var id int64
		if err := rows.Scan(&id); err != nil {
			return err
		}
		ids = append(ids, id)
	}
	if err := rows.Err(); err != nil {
		return err
	}

	current := -1
	for idx, id := range ids {
		if id == speciesID {
			current = idx
			break
		}
	}
	if current == -1 {
		return nil
	}

	target := current + direction
	if target < 0 || target >= len(ids) {
		return nil
	}
	ids[current], ids[target] = ids[target], ids[current]

	now := time.Now().In(qq.tz).Format(time.RFC3339)
	for idx, id := range ids {
		sortOrder := (idx + 1) * 10
		if _, err := tx.ExecContext(ctx, `UPDATE species SET sort_order = ?, updated_at = ? WHERE id = ?`, sortOrder, now, id); err != nil {
			return err
		}
	}

	return tx.Commit()
}

func (qq *App) handleUpdateSpecies(rw http.ResponseWriter, req *http.Request) {
	id, err := parseIDFromPath(req.URL.Path, "/admin/species/")
	if err != nil {
		http.NotFound(rw, req)
		return
	}
	if err := req.ParseForm(); err != nil {
		http.Error(rw, "Ungültige Formulardaten", http.StatusBadRequest)
		return
	}
	name := strings.TrimSpace(req.FormValue("name"))
	if name == "" {
		http.Error(rw, "Name ist erforderlich", http.StatusBadRequest)
		return
	}
	ctx, cancel := context.WithTimeout(req.Context(), 3*time.Second)
	defer cancel()
	now := time.Now().In(qq.tz).Format(time.RFC3339)
	_, err = qq.db.ExecContext(ctx, `UPDATE species
		SET name=?, active=?, collect_pairs=?, collect_males=?, collect_females=?, collect_unknown=?, updated_at=?
		WHERE id=? AND deleted_at IS NULL`,
		name,
		checkbox(req, "active"),
		checkbox(req, "collect_pairs"),
		checkbox(req, "collect_males"),
		checkbox(req, "collect_females"),
		checkbox(req, "collect_unknown"),
		now,
		id,
	)
	if err != nil {
		http.Error(rw, "Art konnte nicht gespeichert werden", http.StatusBadRequest)
		return
	}
	if isHTMX(req) {
		qq.renderSpeciesListArea(rw, req, "Art wurde aktualisiert.", id)
		return
	}
	redirect(rw, req, "/admin/species?success=updated")
}

func (qq *App) handleDeleteSpecies(rw http.ResponseWriter, req *http.Request) {
	id, err := parseIDFromPath(strings.TrimSuffix(req.URL.Path, "/delete"), "/admin/species/")
	if err != nil {
		http.NotFound(rw, req)
		return
	}
	ctx, cancel := context.WithTimeout(req.Context(), 3*time.Second)
	defer cancel()
	now := time.Now().In(qq.tz).Format(time.RFC3339)
	_, err = qq.db.ExecContext(ctx, "UPDATE species SET deleted_at = ?, updated_at = ? WHERE id = ? AND deleted_at IS NULL", now, now, id)
	if err != nil {
		http.Error(rw, "Art konnte nicht gelöscht werden", http.StatusBadRequest)
		return
	}
	redirect(rw, req, "/admin/species?success=archived")
}

func (qq *App) handleRestoreSpecies(rw http.ResponseWriter, req *http.Request) {
	id, err := parseIDFromPath(strings.TrimSuffix(req.URL.Path, "/restore"), "/admin/species/")
	if err != nil {
		http.NotFound(rw, req)
		return
	}
	ctx, cancel := context.WithTimeout(req.Context(), 3*time.Second)
	defer cancel()
	now := time.Now().In(qq.tz).Format(time.RFC3339)
	_, err = qq.db.ExecContext(ctx, "UPDATE species SET deleted_at = NULL, updated_at = ? WHERE id = ? AND deleted_at IS NOT NULL", now, id)
	if err != nil {
		http.Error(rw, "Art konnte nicht wiederhergestellt werden", http.StatusInternalServerError)
		return
	}
	redirect(rw, req, "/admin/species?success=restored")
}
