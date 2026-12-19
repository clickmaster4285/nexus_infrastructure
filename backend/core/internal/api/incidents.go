package api

import (
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"strings"
	"time"

	"github.com/clickmaster4285/nexus_infrastructure/backend/core/internal/db/sqlc"
	"github.com/go-chi/chi/v5"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgtype"
	"github.com/jackc/pgx/v5/pgxpool"
)

type publicIncidentTimelineEntry struct {
	ID     string    `json:"id"`
	At     time.Time `json:"at"`
	Type   string    `json:"type"`
	Author string    `json:"author"`
	Text   string    `json:"text"`
}

// publicIncident is the JSON shape the client sees (camelCase).
type publicIncident struct {
	ID               string                         `json:"id"`
	Title            string                         `json:"title"`
	Severity         string                         `json:"severity"`
	Status           string                         `json:"status"`
	Commander        string                         `json:"commander"`
	Assignee         string                         `json:"assignee"`
	Team             string                         `json:"team"`
	Impact           string                         `json:"impact"`
	RootCause        string                         `json:"rootCause"`
	AffectedServices []string                       `json:"affectedServices"`
	AffectedHosts    []string                       `json:"affectedHosts"`
	Tags             []string                       `json:"tags"`
	LinkedAlertIDs   []string                       `json:"linkedAlertIds"`
	StartedAt        time.Time                      `json:"startedAt"`
	AcknowledgedAt   *time.Time                     `json:"acknowledgedAt"`
	ResolvedAt       *time.Time                     `json:"resolvedAt"`
	Timeline         []publicIncidentTimelineEntry  `json:"timeline,omitempty"`
	CreatedAt        time.Time                      `json:"createdAt"`
	UpdatedAt        time.Time                      `json:"updatedAt"`
}

var incidentSeverities = map[string]bool{
	"SEV1": true, "SEV2": true, "SEV3": true, "SEV4": true,
}

var incidentStatuses = map[string]bool{
	"Investigating": true, "Identified": true, "Monitoring": true, "Resolved": true,
}

type createIncidentBody struct {
	Title            string   `json:"title"`
	Severity         string   `json:"severity"`
	Status           string   `json:"status"`
	Commander        string   `json:"commander"`
	Assignee         *string  `json:"assignee"`
	Team             string   `json:"team"`
	Impact           string   `json:"impact"`
	RootCause        string   `json:"rootCause"`
	AffectedServices []string `json:"affectedServices"`
	AffectedHosts    []string `json:"affectedHosts"`
	Tags             []string `json:"tags"`
	LinkedAlertIDs   []string `json:"linkedAlertIds"`
}

type patchIncidentBody struct {
	Title     *string `json:"title"`
	Severity  *string `json:"severity"`
	Status    *string `json:"status"`
	Commander *string `json:"commander"`
	Assignee  *string `json:"assignee"`
	Team      *string `json:"team"`
	Impact    *string `json:"impact"`
	RootCause *string `json:"rootCause"`
}

func incidentIDFromURL(w http.ResponseWriter, r *http.Request) (pgtype.UUID, bool) {
	var id pgtype.UUID
	if err := id.Scan(chi.URLParam(r, "id")); err != nil {
		http.Error(w, "invalid incident id", http.StatusBadRequest)
		return id, false
	}
	return id, true
}

func parseAlertUUIDs(ids []string) ([]pgtype.UUID, string) {
	out := make([]pgtype.UUID, 0, len(ids))
	seen := map[string]bool{}
	for _, raw := range ids {
		s := strings.TrimSpace(raw)
		if s == "" || seen[s] {
			continue
		}
		var id pgtype.UUID
		if err := id.Scan(s); err != nil {
			return nil, "linkedAlertIds must be valid alert UUIDs"
		}
		seen[s] = true
		out = append(out, id)
	}
	return out, ""
}

func incidentToPublic(inc sqlc.Incident, linked []string, timeline []publicIncidentTimelineEntry) publicIncident {
	if linked == nil {
		linked = []string{}
	}
	if inc.AffectedServices == nil {
		inc.AffectedServices = []string{}
	}
	if inc.AffectedHosts == nil {
		inc.AffectedHosts = []string{}
	}
	if inc.Tags == nil {
		inc.Tags = []string{}
	}
	out := publicIncident{
		ID:               inc.ID.String(),
		Title:            inc.Title,
		Severity:         inc.Severity,
		Status:           inc.Status,
		Commander:        inc.Commander,
		Team:             inc.Team,
		Impact:           inc.Impact,
		RootCause:        inc.RootCause,
		AffectedServices: inc.AffectedServices,
		AffectedHosts:    inc.AffectedHosts,
		Tags:             inc.Tags,
		LinkedAlertIDs:   linked,
		StartedAt:        inc.StartedAt.Time,
		Timeline:         timeline,
		CreatedAt:        inc.CreatedAt.Time,
		UpdatedAt:        inc.UpdatedAt.Time,
	}
	if inc.Assignee.Valid {
		out.Assignee = inc.Assignee.String
	}
	if inc.AcknowledgedAt.Valid {
		t := inc.AcknowledgedAt.Time
		out.AcknowledgedAt = &t
	}
	if inc.ResolvedAt.Valid {
		t := inc.ResolvedAt.Time
		out.ResolvedAt = &t
	}
	return out
}

func loadLinkedAlertIDs(ctx context.Context, q *sqlc.Queries, incidentID pgtype.UUID) ([]string, error) {
	rows, err := q.ListIncidentAlertIDs(ctx, incidentID)
	if err != nil {
		return nil, err
	}
	out := make([]string, 0, len(rows))
	for _, id := range rows {
		out = append(out, id.String())
	}
	return out, nil
}

func loadTimeline(ctx context.Context, q *sqlc.Queries, incidentID pgtype.UUID) ([]publicIncidentTimelineEntry, error) {
	rows, err := q.ListTimelineEntries(ctx, incidentID)
	if err != nil {
		return nil, err
	}
	out := make([]publicIncidentTimelineEntry, 0, len(rows))
	for _, e := range rows {
		out = append(out, publicIncidentTimelineEntry{
			ID:     e.ID.String(),
			At:     e.At.Time,
			Type:   e.Type,
			Author: e.Author,
			Text:   e.Text,
		})
	}
	return out, nil
}

func authorFromRequest(r *http.Request) string {
	if u, ok := UserFromContext(r.Context()); ok {
		if strings.TrimSpace(u.Name) != "" {
			return u.Name
		}
		return u.Email
	}
	return "system"
}

func handleListIncidents(pool *pgxpool.Pool) http.HandlerFunc {
	q := sqlc.New(pool)
	return func(w http.ResponseWriter, r *http.Request) {
		rows, err := q.ListIncidents(r.Context())
		if err != nil {
			http.Error(w, "could not list incidents", http.StatusInternalServerError)
			return
		}
		out := make([]publicIncident, 0, len(rows))
		for _, inc := range rows {
			linked, err := loadLinkedAlertIDs(r.Context(), q, inc.ID)
			if err != nil {
				http.Error(w, "could not list incidents", http.StatusInternalServerError)
				return
			}
			out = append(out, incidentToPublic(inc, linked, nil))
		}
		writeJSON(w, http.StatusOK, out)
	}
}

func handleGetIncident(pool *pgxpool.Pool) http.HandlerFunc {
	q := sqlc.New(pool)
	return func(w http.ResponseWriter, r *http.Request) {
		id, ok := incidentIDFromURL(w, r)
		if !ok {
			return
		}
		inc, err := q.GetIncident(r.Context(), id)
		if err != nil {
			if errors.Is(err, pgx.ErrNoRows) {
				http.Error(w, "incident not found", http.StatusNotFound)
				return
			}
			http.Error(w, "could not get incident", http.StatusInternalServerError)
			return
		}
		linked, err := loadLinkedAlertIDs(r.Context(), q, id)
		if err != nil {
			http.Error(w, "could not get incident", http.StatusInternalServerError)
			return
		}
		timeline, err := loadTimeline(r.Context(), q, id)
		if err != nil {
			http.Error(w, "could not get incident", http.StatusInternalServerError)
			return
		}
		writeJSON(w, http.StatusOK, incidentToPublic(inc, linked, timeline))
	}
}

func handleCreateIncident(pool *pgxpool.Pool) http.HandlerFunc {
	q := sqlc.New(pool)
	return func(w http.ResponseWriter, r *http.Request) {
		var body createIncidentBody
		if err := json.NewDecoder(r.Body).Decode(&body); err != nil {
			http.Error(w, "invalid JSON body", http.StatusBadRequest)
			return
		}
		body.Title = strings.TrimSpace(body.Title)
		body.Severity = strings.TrimSpace(body.Severity)
		body.Status = strings.TrimSpace(body.Status)
		body.Commander = strings.TrimSpace(body.Commander)
		body.Team = strings.TrimSpace(body.Team)
		body.Impact = strings.TrimSpace(body.Impact)
		body.RootCause = strings.TrimSpace(body.RootCause)
		if body.Title == "" {
			http.Error(w, "title must not be empty", http.StatusBadRequest)
			return
		}
		if !incidentSeverities[body.Severity] {
			http.Error(w, "severity must be one of SEV1, SEV2, SEV3, SEV4", http.StatusBadRequest)
			return
		}
		if body.Status != "" && !incidentStatuses[body.Status] {
			http.Error(w, "status must be Investigating, Identified, Monitoring, or Resolved", http.StatusBadRequest)
			return
		}
		if body.Status == "Resolved" {
			http.Error(w, "create with status Resolved is not allowed; create then patch", http.StatusBadRequest)
			return
		}

		alertIDs, errMsg := parseAlertUUIDs(body.LinkedAlertIDs)
		if errMsg != "" {
			http.Error(w, errMsg, http.StatusBadRequest)
			return
		}
		if len(alertIDs) > 0 {
			n, err := q.CountAlertsByIDs(r.Context(), alertIDs)
			if err != nil {
				http.Error(w, "could not create incident", http.StatusInternalServerError)
				return
			}
			if int(n) != len(alertIDs) {
				http.Error(w, "one or more linkedAlertIds do not exist", http.StatusBadRequest)
				return
			}
		}

		params := sqlc.CreateIncidentParams{
			Title:    body.Title,
			Severity: body.Severity,
		}
		if body.Status != "" {
			params.Status = body.Status
		}
		if body.Commander != "" {
			params.Commander = body.Commander
		}
		if body.Assignee != nil {
			params.Assignee = pgtype.Text{String: strings.TrimSpace(*body.Assignee), Valid: true}
		}
		if body.Team != "" {
			params.Team = body.Team
		}
		if body.Impact != "" {
			params.Impact = body.Impact
		}
		if body.RootCause != "" {
			params.RootCause = body.RootCause
		}
		if body.AffectedServices != nil {
			params.AffectedServices = body.AffectedServices
		}
		if body.AffectedHosts != nil {
			params.AffectedHosts = body.AffectedHosts
		}
		if body.Tags != nil {
			params.Tags = body.Tags
		}

		inc, err := q.CreateIncident(r.Context(), params)
		if err != nil {
			http.Error(w, "could not create incident", http.StatusInternalServerError)
			return
		}

		author := authorFromRequest(r)
		if _, err := q.InsertTimelineEntry(r.Context(), sqlc.InsertTimelineEntryParams{
			IncidentID: inc.ID,
			Type:       "created",
			Author:     author,
			Text:       "Incident created",
		}); err != nil {
			http.Error(w, "could not create incident timeline", http.StatusInternalServerError)
			return
		}

		linked := make([]string, 0, len(alertIDs))
		for _, aid := range alertIDs {
			if err := q.LinkIncidentAlert(r.Context(), sqlc.LinkIncidentAlertParams{
				IncidentID: inc.ID,
				AlertID:    aid,
			}); err != nil {
				http.Error(w, "could not link alerts", http.StatusInternalServerError)
				return
			}
			linked = append(linked, aid.String())
		}

		timeline, err := loadTimeline(r.Context(), q, inc.ID)
		if err != nil {
			http.Error(w, "could not create incident", http.StatusInternalServerError)
			return
		}
		writeJSON(w, http.StatusCreated, incidentToPublic(inc, linked, timeline))
	}
}

func handlePatchIncident(pool *pgxpool.Pool) http.HandlerFunc {
	q := sqlc.New(pool)
	return func(w http.ResponseWriter, r *http.Request) {
		id, ok := incidentIDFromURL(w, r)
		if !ok {
			return
		}
		var body patchIncidentBody
		if err := json.NewDecoder(r.Body).Decode(&body); err != nil {
			http.Error(w, "invalid JSON body", http.StatusBadRequest)
			return
		}

		cur, err := q.GetIncident(r.Context(), id)
		if err != nil {
			if errors.Is(err, pgx.ErrNoRows) {
				http.Error(w, "incident not found", http.StatusNotFound)
				return
			}
			http.Error(w, "could not update incident", http.StatusInternalServerError)
			return
		}

		params := sqlc.UpdateIncidentParams{ID: id}
		author := authorFromRequest(r)
		var timelineType, timelineText string

		if body.Title != nil {
			t := strings.TrimSpace(*body.Title)
			if t == "" {
				http.Error(w, "title must not be empty", http.StatusBadRequest)
				return
			}
			params.Title = pgtype.Text{String: t, Valid: true}
		}
		if body.Severity != nil {
			s := strings.TrimSpace(*body.Severity)
			if !incidentSeverities[s] {
				http.Error(w, "severity must be one of SEV1, SEV2, SEV3, SEV4", http.StatusBadRequest)
				return
			}
			params.Severity = pgtype.Text{String: s, Valid: true}
		}
		if body.Commander != nil {
			params.Commander = pgtype.Text{String: strings.TrimSpace(*body.Commander), Valid: true}
		}
		if body.Team != nil {
			params.Team = pgtype.Text{String: strings.TrimSpace(*body.Team), Valid: true}
		}
		if body.Impact != nil {
			params.Impact = pgtype.Text{String: strings.TrimSpace(*body.Impact), Valid: true}
		}
		if body.RootCause != nil {
			params.RootCause = pgtype.Text{String: strings.TrimSpace(*body.RootCause), Valid: true}
		}
		if body.Assignee != nil {
			a := strings.TrimSpace(*body.Assignee)
			params.Assignee = pgtype.Text{String: a, Valid: true}
		}

		if body.Status != nil {
			s := strings.TrimSpace(*body.Status)
			if !incidentStatuses[s] {
				http.Error(w, "status must be Investigating, Identified, Monitoring, or Resolved", http.StatusBadRequest)
				return
			}
			params.Status = pgtype.Text{String: s, Valid: true}
			if s == "Resolved" {
				params.ResolvedAt = pgtype.Timestamptz{Time: time.Now().UTC(), Valid: true}
				timelineType, timelineText = "resolved", "Incident resolved"
			} else if cur.Status == "Resolved" {
				// Re-open: constraint needs resolved_at cleared. COALESCE cannot null it —
				// reject reopen in v1.
				http.Error(w, "reopening a resolved incident is not supported in v1", http.StatusBadRequest)
				return
			} else {
				timelineType, timelineText = "status_changed", "Status → "+s
			}
			if s != "Resolved" && !cur.AcknowledgedAt.Valid {
				params.AcknowledgedAt = pgtype.Timestamptz{Time: time.Now().UTC(), Valid: true}
				if timelineType == "" {
					timelineType, timelineText = "acknowledged", "Incident acknowledged"
				}
			}
		}

		inc, err := q.UpdateIncident(r.Context(), params)
		if err != nil {
			if errors.Is(err, pgx.ErrNoRows) {
				http.Error(w, "incident not found", http.StatusNotFound)
				return
			}
			http.Error(w, "could not update incident", http.StatusInternalServerError)
			return
		}

		if timelineType != "" {
			if _, err := q.InsertTimelineEntry(r.Context(), sqlc.InsertTimelineEntryParams{
				IncidentID: id,
				Type:       timelineType,
				Author:     author,
				Text:       timelineText,
			}); err != nil {
				http.Error(w, "could not update incident timeline", http.StatusInternalServerError)
				return
			}
		}

		linked, err := loadLinkedAlertIDs(r.Context(), q, id)
		if err != nil {
			http.Error(w, "could not update incident", http.StatusInternalServerError)
			return
		}
		timeline, err := loadTimeline(r.Context(), q, id)
		if err != nil {
			http.Error(w, "could not update incident", http.StatusInternalServerError)
			return
		}
		writeJSON(w, http.StatusOK, incidentToPublic(inc, linked, timeline))
	}
}
