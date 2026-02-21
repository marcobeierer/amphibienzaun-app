package main

import (
	"context"
	"net/http"
	"strconv"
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
	sortOrder, _ := strconv.Atoi(strings.TrimSpace(req.FormValue("sort_order")))

	ctx, cancel := context.WithTimeout(req.Context(), 3*time.Second)
	defer cancel()
	now := time.Now().In(qq.tz).Format(time.RFC3339)
	_, err := qq.db.ExecContext(ctx, `INSERT INTO species (name, active, collect_pairs, collect_males, collect_females, collect_unknown, sort_order, created_at, updated_at)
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
	qq.handleUpdateSpecies(rw, req)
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
	sortOrder, _ := strconv.Atoi(strings.TrimSpace(req.FormValue("sort_order")))

	ctx, cancel := context.WithTimeout(req.Context(), 3*time.Second)
	defer cancel()
	now := time.Now().In(qq.tz).Format(time.RFC3339)
	_, err = qq.db.ExecContext(ctx, `UPDATE species
		SET name=?, active=?, collect_pairs=?, collect_males=?, collect_females=?, collect_unknown=?, sort_order=?, updated_at=?
		WHERE id=? AND deleted_at IS NULL`,
		name,
		checkbox(req, "active"),
		checkbox(req, "collect_pairs"),
		checkbox(req, "collect_males"),
		checkbox(req, "collect_females"),
		checkbox(req, "collect_unknown"),
		sortOrder,
		now,
		id,
	)
	if err != nil {
		http.Error(rw, "Art konnte nicht gespeichert werden", http.StatusBadRequest)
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
