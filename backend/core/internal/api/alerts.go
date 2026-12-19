package api

import (
	"encoding/json"
	"errors"
	"net/http"
	"time"

	"github.com/clickmaster4285/nexus_infrastructure/backend/core/internal/db/sqlc"
	"github.com/go-chi/chi/v5"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgtype"
	"github.com/jackc/pgx/v5/pgxpool"
)

type publicAlert struct {
	ID             string     `json:"id"`
	RuleID         string     `json:"ruleId"`
	RuleName       string     `json:"ruleName"`
	ResourceID     string     `json:"resourceId"`
	Host           string     `json:"host"`
	Status         string     `json:"status"`
	Severity       string     `json:"severity"`
	MetricName     string     `json:"metricName"`
	Threshold      float64    `json:"threshold"`
	Value          float64    `json:"value"`
	OpenedAt       time.Time  `json:"openedAt"`
	AcknowledgedAt *time.Time `json:"acknowledgedAt"`
	AcknowledgedBy string     `json:"acknowledgedBy"`
	Assignee       string     `json:"assignee"`
	SilencedUntil  *time.Time `json:"silencedUntil"`
	ResolvedAt     *time.Time `json:"resolvedAt"`
	ResolvedBy     string     `json:"resolvedBy"`
	UpdatedAt      time.Time  `json:"updatedAt"`
}

func alertRowToPublic(a sqlc.ListAlertsWithNamesRow) publicAlert {
	out := publicAlert{
		ID:             a.ID.String(),
		RuleID:         a.RuleID.String(),
		RuleName:       a.RuleName,
		ResourceID:     a.ResourceID.String(),
		Host:           a.HostName,
		Status:         a.Status,
		Severity:       a.Severity,
		MetricName:     a.MetricName,
		Threshold:      a.Threshold,
		Value:          a.Value,
		OpenedAt:       a.OpenedAt.Time,
		AcknowledgedBy: a.AcknowledgedBy,
		Assignee:       a.Assignee,
		ResolvedBy:     a.ResolvedBy,
		UpdatedAt:      a.UpdatedAt.Time,
	}
	if a.AcknowledgedAt.Valid {
		t := a.AcknowledgedAt.Time
		out.AcknowledgedAt = &t
	}
	if a.SilencedUntil.Valid {
		t := a.SilencedUntil.Time
		out.SilencedUntil = &t
	}
	if a.ResolvedAt.Valid {
		t := a.ResolvedAt.Time
		out.ResolvedAt = &t
	}
	return out
}

func alertToPublic(a sqlc.Alert, ruleName, host string) publicAlert {
	out := publicAlert{
		ID:             a.ID.String(),
		RuleID:         a.RuleID.String(),
		RuleName:       ruleName,
		ResourceID:     a.ResourceID.String(),
		Host:           host,
		Status:         a.Status,
		Severity:       a.Severity,
		MetricName:     a.MetricName,
		Threshold:      a.Threshold,
		Value:          a.Value,
		OpenedAt:       a.OpenedAt.Time,
		AcknowledgedBy: a.AcknowledgedBy,
		Assignee:       a.Assignee,
		ResolvedBy:     a.ResolvedBy,
		UpdatedAt:      a.UpdatedAt.Time,
	}
	if a.AcknowledgedAt.Valid {
		t := a.AcknowledgedAt.Time
		out.AcknowledgedAt = &t
	}
	if a.SilencedUntil.Valid {
		t := a.SilencedUntil.Time
		out.SilencedUntil = &t
	}
	if a.ResolvedAt.Valid {
		t := a.ResolvedAt.Time
		out.ResolvedAt = &t
	}
	return out
}

func alertIDFromURL(w http.ResponseWriter, r *http.Request) (pgtype.UUID, bool) {
	var id pgtype.UUID
	if err := id.Scan(chi.URLParam(r, "id")); err != nil {
		http.Error(w, "invalid alert id", http.StatusBadRequest)
		return id, false
	}
	return id, true
}

func handleListAlerts(pool *pgxpool.Pool) http.HandlerFunc {
	q := sqlc.New(pool)
	return func(w http.ResponseWriter, r *http.Request) {
		rows, err := q.ListAlertsWithNames(r.Context())
		if err != nil {
			http.Error(w, "could not list alerts", http.StatusInternalServerError)
			return
		}
		out := make([]publicAlert, 0, len(rows))
		for _, a := range rows {
			out = append(out, alertRowToPublic(a))
		}
		writeJSON(w, http.StatusOK, out)
	}
}

func handleAcknowledgeAlert(pool *pgxpool.Pool) http.HandlerFunc {
	q := sqlc.New(pool)
	return func(w http.ResponseWriter, r *http.Request) {
		id, ok := alertIDFromURL(w, r)
		if !ok {
			return
		}
		user, _ := UserFromContext(r.Context())
		alert, err := q.AcknowledgeAlert(r.Context(), sqlc.AcknowledgeAlertParams{
			ID:             id,
			AcknowledgedBy: user.Email,
		})
		if err != nil {
			if errors.Is(err, pgx.ErrNoRows) {
				http.Error(w, "alert not found or not firing", http.StatusNotFound)
				return
			}
			http.Error(w, "could not acknowledge alert", http.StatusInternalServerError)
			return
		}
		troubleState.Sync(r.Context(), q, alert.ResourceID)
		writeJSON(w, http.StatusOK, alertToPublic(alert, "", ""))
	}
}

func handleResolveAlert(pool *pgxpool.Pool) http.HandlerFunc {
	q := sqlc.New(pool)
	return func(w http.ResponseWriter, r *http.Request) {
		id, ok := alertIDFromURL(w, r)
		if !ok {
			return
		}
		user, _ := UserFromContext(r.Context())
		alert, err := q.GetAlert(r.Context(), id)
		if err != nil {
			if errors.Is(err, pgx.ErrNoRows) {
				http.Error(w, "alert not found", http.StatusNotFound)
				return
			}
			http.Error(w, "could not resolve alert", http.StatusInternalServerError)
			return
		}
		resolved, err := q.ResolveAlert(r.Context(), sqlc.ResolveAlertParams{
			ID:         id,
			Value:      alert.Value,
			ResolvedBy: pgtype.Text{String: user.Email, Valid: true},
		})
		if err != nil {
			if errors.Is(err, pgx.ErrNoRows) {
				http.Error(w, "alert not found or already resolved", http.StatusNotFound)
				return
			}
			http.Error(w, "could not resolve alert", http.StatusInternalServerError)
			return
		}
		troubleState.Sync(r.Context(), q, resolved.ResourceID)
		writeJSON(w, http.StatusOK, alertToPublic(resolved, "", ""))
	}
}

func handleAssignAlert(pool *pgxpool.Pool) http.HandlerFunc {
	q := sqlc.New(pool)
	return func(w http.ResponseWriter, r *http.Request) {
		id, ok := alertIDFromURL(w, r)
		if !ok {
			return
		}
		var body struct {
			Assignee *string `json:"assignee"`
		}
		if err := json.NewDecoder(r.Body).Decode(&body); err != nil {
			http.Error(w, "invalid JSON body", http.StatusBadRequest)
			return
		}
		assignee := ""
		if body.Assignee != nil {
			assignee = *body.Assignee
		}
		alert, err := q.AssignAlert(r.Context(), sqlc.AssignAlertParams{
			ID:       id,
			Assignee: assignee,
		})
		if err != nil {
			if errors.Is(err, pgx.ErrNoRows) {
				http.Error(w, "alert not found or not open", http.StatusNotFound)
				return
			}
			http.Error(w, "could not assign alert", http.StatusInternalServerError)
			return
		}
		troubleState.Sync(r.Context(), q, alert.ResourceID)
		writeJSON(w, http.StatusOK, alertToPublic(alert, "", ""))
	}
}

func handleSilenceAlert(pool *pgxpool.Pool) http.HandlerFunc {
	q := sqlc.New(pool)
	return func(w http.ResponseWriter, r *http.Request) {
		id, ok := alertIDFromURL(w, r)
		if !ok {
			return
		}
		var body struct {
			Hours int `json:"hours"`
		}
		if err := json.NewDecoder(r.Body).Decode(&body); err != nil || body.Hours <= 0 {
			http.Error(w, "hours must be a positive integer", http.StatusBadRequest)
			return
		}
		until := time.Now().Add(time.Duration(body.Hours) * time.Hour)
		alert, err := q.SilenceAlert(r.Context(), sqlc.SilenceAlertParams{
			ID:            id,
			SilencedUntil: pgtype.Timestamptz{Time: until, Valid: true},
		})
		if err != nil {
			if errors.Is(err, pgx.ErrNoRows) {
				http.Error(w, "alert not found or not open", http.StatusNotFound)
				return
			}
			http.Error(w, "could not silence alert", http.StatusInternalServerError)
			return
		}
		troubleState.Sync(r.Context(), q, alert.ResourceID)
		writeJSON(w, http.StatusOK, alertToPublic(alert, "", ""))
	}
}