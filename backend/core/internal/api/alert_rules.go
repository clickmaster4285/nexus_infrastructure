package api

import (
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

// publicAlertRule is the JSON shape the client sees (camelCase).
type publicAlertRule struct {
	ID              string    `json:"id"`
	Name            string    `json:"name"`
	Description     string    `json:"description"`
	ResourceID      string    `json:"resourceId"`
	MetricName      string    `json:"metricName"`
	Operator        string    `json:"operator"`
	Threshold       float64   `json:"threshold"`
	DurationSeconds *int32    `json:"durationSeconds"` // null = no duration
	Severity        string    `json:"severity"`
	Enabled         bool      `json:"enabled"`
	CreatedAt       time.Time `json:"createdAt"`
	UpdatedAt       time.Time `json:"updatedAt"`
}

var alertRuleMetrics = map[string]bool{
	"cpu.usage_pct": true,
	"cpu.max":       true,
	"mem.used_pct":  true,
	"disk.used_pct": true,
	"net.rx_bps":    true,
	"net.tx_bps":    true,
}

var alertRuleSeverities = map[string]bool{
	"critical": true,
	"warning":  true,
	"info":     true,
}

// alertRuleBody: pointers = PATCH "omit vs set".
type alertRuleBody struct {
	Name            *string  `json:"name"`
	Description     *string  `json:"description"`
	ResourceID      *string  `json:"resourceId"`
	MetricName      *string  `json:"metricName"`
	Operator        *string  `json:"operator"`
	Threshold       *float64 `json:"threshold"`
	DurationSeconds *int32   `json:"durationSeconds"`
	Severity        *string  `json:"severity"`
	Enabled         *bool    `json:"enabled"`
}

func (b *alertRuleBody) normalize() {
	for _, p := range []*string{b.Name, b.Description, b.ResourceID, b.MetricName, b.Operator, b.Severity} {
		if p != nil {
			*p = strings.TrimSpace(*p)
		}
	}
	if b.Severity != nil {
		*b.Severity = strings.ToLower(*b.Severity)
	}
}

func (b *alertRuleBody) validate() string {
	switch {
	case b.Name != nil && *b.Name == "":
		return "name must not be empty"
	case b.MetricName != nil && !alertRuleMetrics[*b.MetricName]:
		return "metricName must be one of cpu.usage_pct, cpu.max, mem.used_pct, disk.used_pct, net.rx_bps, net.tx_bps"
	case b.Operator != nil && *b.Operator != ">":
		return "operator must be >"
	case b.Severity != nil && !alertRuleSeverities[*b.Severity]:
		return "severity must be one of critical, warning, info"
	case b.DurationSeconds != nil && *b.DurationSeconds < 0:
		return "durationSeconds must be >= 0"
	}
	return ""
}

func alertRuleToPublic(r sqlc.AlertRule) publicAlertRule {
	out := publicAlertRule{
		ID:          r.ID.String(),
		Name:        r.Name,
		Description: r.Description,
		ResourceID:  r.ResourceID.String(),
		MetricName:  r.MetricName,
		Operator:    r.Operator,
		Threshold:   r.Threshold,
		Severity:    r.Severity,
		Enabled:     r.Enabled,
		CreatedAt:   r.CreatedAt.Time,
		UpdatedAt:   r.UpdatedAt.Time,
	}
	if r.DurationSeconds.Valid {
		v := r.DurationSeconds.Int32
		out.DurationSeconds = &v
	}
	return out
}

func alertRuleIDFromURL(w http.ResponseWriter, r *http.Request) (pgtype.UUID, bool) {
	var id pgtype.UUID
	if err := id.Scan(chi.URLParam(r, "id")); err != nil {
		http.Error(w, "invalid alert rule id", http.StatusBadRequest)
		return id, false
	}
	return id, true
}

func handleListAlertRules(pool *pgxpool.Pool) http.HandlerFunc {
	q := sqlc.New(pool)
	return func(w http.ResponseWriter, r *http.Request) {
		rules, err := q.ListAlertRules(r.Context())
		if err != nil {
			http.Error(w, "could not list alert rules", http.StatusInternalServerError)
			return
		}
		out := make([]publicAlertRule, 0, len(rules)) // [] not null when empty
		for _, rule := range rules {
			out = append(out, alertRuleToPublic(rule))
		}
		writeJSON(w, http.StatusOK, out)
	}
}

func handleGetAlertRule(pool *pgxpool.Pool) http.HandlerFunc {
	q := sqlc.New(pool)
	return func(w http.ResponseWriter, r *http.Request) {
		id, ok := alertRuleIDFromURL(w, r)
		if !ok {
			return
		}
		rule, err := q.GetAlertRule(r.Context(), id)
		if err != nil {
			if errors.Is(err, pgx.ErrNoRows) {
				http.Error(w, "alert rule not found", http.StatusNotFound)
				return
			}
			http.Error(w, "could not load alert rule", http.StatusInternalServerError)
			return
		}
		writeJSON(w, http.StatusOK, alertRuleToPublic(rule))
	}
}

func handleCreateAlertRule(pool *pgxpool.Pool) http.HandlerFunc {
	q := sqlc.New(pool)
	return func(w http.ResponseWriter, r *http.Request) {
		var body alertRuleBody
		if err := json.NewDecoder(r.Body).Decode(&body); err != nil {
			http.Error(w, "invalid JSON body", http.StatusBadRequest)
			return
		}
		body.normalize()
		if body.Name == nil || body.ResourceID == nil || body.MetricName == nil || body.Threshold == nil {
			http.Error(w, "name, resourceId, metricName and threshold are required", http.StatusBadRequest)
			return
		}
		if body.Operator == nil {
			op := ">"
			body.Operator = &op
		}
		if body.Severity == nil {
			sev := "warning"
			body.Severity = &sev
		}
		if msg := body.validate(); msg != "" {
			http.Error(w, msg, http.StatusBadRequest)
			return
		}

		var resourceID pgtype.UUID
		if err := resourceID.Scan(*body.ResourceID); err != nil {
			http.Error(w, "invalid resourceId", http.StatusBadRequest)
			return
		}
		if _, err := q.GetResource(r.Context(), resourceID); err != nil {
			if errors.Is(err, pgx.ErrNoRows) {
				http.Error(w, "resource not found", http.StatusNotFound)
				return
			}
			http.Error(w, "could not create alert rule", http.StatusInternalServerError)
			return
		}

		params := sqlc.CreateAlertRuleParams{
			Name:       *body.Name,
			ResourceID: resourceID,
			MetricName: *body.MetricName,
			Operator:   *body.Operator,
			Threshold:  *body.Threshold,
			Severity:   *body.Severity,
			Enabled:    true,
		}
		if body.Description != nil {
			params.Description = *body.Description
		}
		if body.Enabled != nil {
			params.Enabled = *body.Enabled
		}
		if body.DurationSeconds != nil {
			params.DurationSeconds = pgtype.Int4{Int32: *body.DurationSeconds, Valid: true}
		}

		rule, err := q.CreateAlertRule(r.Context(), params)
		if err != nil {
			http.Error(w, "could not create alert rule", http.StatusInternalServerError)
			return
		}
		writeJSON(w, http.StatusCreated, alertRuleToPublic(rule))
	}
}

func handleUpdateAlertRule(pool *pgxpool.Pool) http.HandlerFunc {
	q := sqlc.New(pool)
	return func(w http.ResponseWriter, r *http.Request) {
		id, ok := alertRuleIDFromURL(w, r)
		if !ok {
			return
		}
		var body alertRuleBody
		if err := json.NewDecoder(r.Body).Decode(&body); err != nil {
			http.Error(w, "invalid JSON body", http.StatusBadRequest)
			return
		}
		body.normalize()
		if msg := body.validate(); msg != "" {
			http.Error(w, msg, http.StatusBadRequest)
			return
		}

		text := func(p *string) pgtype.Text {
			if p == nil {
				return pgtype.Text{}
			}
			return pgtype.Text{String: *p, Valid: true}
		}
		float := func(p *float64) pgtype.Float8 {
			if p == nil {
				return pgtype.Float8{}
			}
			return pgtype.Float8{Float64: *p, Valid: true}
		}
		boolp := func(p *bool) pgtype.Bool {
			if p == nil {
				return pgtype.Bool{}
			}
			return pgtype.Bool{Bool: *p, Valid: true}
		}
		int4 := func(p *int32) pgtype.Int4 {
			if p == nil {
				return pgtype.Int4{}
			}
			return pgtype.Int4{Int32: *p, Valid: true}
		}

		params := sqlc.UpdateAlertRuleParams{
			ID:              id,
			Name:            text(body.Name),
			Description:     text(body.Description),
			MetricName:      text(body.MetricName),
			Operator:        text(body.Operator),
			Threshold:       float(body.Threshold),
			DurationSeconds: int4(body.DurationSeconds),
			Severity:        text(body.Severity),
			Enabled:         boolp(body.Enabled),
		}

		if body.ResourceID != nil {
			var resourceID pgtype.UUID
			if err := resourceID.Scan(*body.ResourceID); err != nil {
				http.Error(w, "invalid resourceId", http.StatusBadRequest)
				return
			}
			if _, err := q.GetResource(r.Context(), resourceID); err != nil {
				if errors.Is(err, pgx.ErrNoRows) {
					http.Error(w, "resource not found", http.StatusNotFound)
					return
				}
				http.Error(w, "could not update alert rule", http.StatusInternalServerError)
				return
			}
			params.ResourceID = resourceID
		}

		rule, err := q.UpdateAlertRule(r.Context(), params)
		if err != nil {
			if errors.Is(err, pgx.ErrNoRows) {
				http.Error(w, "alert rule not found", http.StatusNotFound)
				return
			}
			http.Error(w, "could not update alert rule", http.StatusInternalServerError)
			return
		}
		writeJSON(w, http.StatusOK, alertRuleToPublic(rule))
	}
}

func handleDeleteAlertRule(pool *pgxpool.Pool) http.HandlerFunc {
	q := sqlc.New(pool)
	return func(w http.ResponseWriter, r *http.Request) {
		id, ok := alertRuleIDFromURL(w, r)
		if !ok {
			return
		}
		n, err := q.SoftDeleteAlertRule(r.Context(), id)
		if err != nil {
			http.Error(w, "could not delete alert rule", http.StatusInternalServerError)
			return
		}
		if n == 0 {
			http.Error(w, "alert rule not found", http.StatusNotFound)
			return
		}
		w.WriteHeader(http.StatusNoContent)
	}
}