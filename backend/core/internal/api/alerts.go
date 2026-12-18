package api

import (
	"net/http"
	"time"

	"github.com/clickmaster4285/nexus_infrastructure/backend/core/internal/db/sqlc"
	"github.com/jackc/pgx/v5/pgxpool"
)

type publicAlert struct {
	ID         string     `json:"id"`
	RuleID     string     `json:"ruleId"`
	ResourceID string     `json:"resourceId"`
	Status     string     `json:"status"`
	Severity   string     `json:"severity"`
	MetricName string     `json:"metricName"`
	Threshold  float64    `json:"threshold"`
	Value      float64    `json:"value"`
	OpenedAt   time.Time  `json:"openedAt"`
	ResolvedAt *time.Time `json:"resolvedAt"`
	UpdatedAt  time.Time  `json:"updatedAt"`
}

func alertToPublic(a sqlc.Alert) publicAlert {
	out := publicAlert{
		ID:         a.ID.String(),
		RuleID:     a.RuleID.String(),
		ResourceID: a.ResourceID.String(),
		Status:     a.Status,
		Severity:   a.Severity,
		MetricName: a.MetricName,
		Threshold:  a.Threshold,
		Value:      a.Value,
		OpenedAt:   a.OpenedAt.Time,
		UpdatedAt:  a.UpdatedAt.Time,
	}
	if a.ResolvedAt.Valid {
		t := a.ResolvedAt.Time
		out.ResolvedAt = &t
	}
	return out
}

func handleListAlerts(pool *pgxpool.Pool) http.HandlerFunc {
	q := sqlc.New(pool)
	return func(w http.ResponseWriter, r *http.Request) {
		rows, err := q.ListAlerts(r.Context())
		if err != nil {
			http.Error(w, "could not list alerts", http.StatusInternalServerError)
			return
		}
		out := make([]publicAlert, 0, len(rows))
		for _, a := range rows {
			out = append(out, alertToPublic(a))
		}
		writeJSON(w, http.StatusOK, out)
	}
}