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

// publicResource is the JSON shape the frontend sees (camelCase, string ids).
// Optional values are null in JSON, not "" (ip, publicIp, externalId, lastSeenAt).
type publicResource struct {
	ID          string          `json:"id"`
	SiteID      string          `json:"siteId"`
	Kind        string          `json:"kind"`
	Name        string          `json:"name"`
	Hostname    string          `json:"hostname"`
	IP          *string         `json:"ip"`
	PublicIP    *string         `json:"publicIp"`
	Vendor      string          `json:"vendor"`
	Model       string          `json:"model"`
	Environment string          `json:"environment"`
	Tags        []string        `json:"tags"`
	Status      string          `json:"status"`
	Source      string          `json:"source"`
	ExternalID  *string         `json:"externalId"`
	Attributes  json.RawMessage `json:"attributes"`
	LastSeenAt  *time.Time      `json:"lastSeenAt"`
	CreatedAt   time.Time       `json:"createdAt"`
	UpdatedAt   time.Time       `json:"updatedAt"`
}

func resourceToPublic(r sqlc.Resource) publicResource {
	out := publicResource{
		ID:          r.ID.String(),
		SiteID:      r.SiteID.String(),
		Kind:        r.Kind,
		Name:        r.Name,
		Hostname:    r.Hostname,
		Vendor:      r.Vendor,
		Model:       r.Model,
		Environment: r.Environment,
		Tags:        r.Tags,
		Status:      r.Status,
		Source:      r.Source,
		Attributes:  json.RawMessage(r.Attributes),
		CreatedAt:   r.CreatedAt.Time,
		UpdatedAt:   r.UpdatedAt.Time,
	}
	if out.Tags == nil {
		out.Tags = []string{} // [] not null
	}
	if len(out.Attributes) == 0 {
		out.Attributes = json.RawMessage("{}")
	}
	if r.Ip != nil {
		s := r.Ip.String()
		out.IP = &s
	}
	if r.PublicIp != nil {
		s := r.PublicIp.String()
		out.PublicIP = &s
	}
	if r.ExternalID.Valid {
		out.ExternalID = &r.ExternalID.String
	}
	if r.LastSeenAt.Valid {
		out.LastSeenAt = &r.LastSeenAt.Time
	}
	return out
}

// Mirrors the resources.kind CHECK constraint.
var resourceKinds = map[string]bool{"server": true, "network": true, "iot": true, "storage": true, "other": true}

// GET /api/resources?site_id=<uuid>&kind=<kind> — both filters optional.
func handleListResources(pool *pgxpool.Pool) http.HandlerFunc {
	q := sqlc.New(pool)
	return func(w http.ResponseWriter, r *http.Request) {
		var params sqlc.ListResourcesParams
		if v := r.URL.Query().Get("site_id"); v != "" {
			if err := params.SiteID.Scan(v); err != nil {
				http.Error(w, "invalid site_id", http.StatusBadRequest)
				return
			}
		}
		if v := r.URL.Query().Get("kind"); v != "" {
			if !resourceKinds[v] {
				http.Error(w, "kind must be one of server, network, iot, storage, other", http.StatusBadRequest)
				return
			}
			params.Kind = pgtype.Text{String: v, Valid: true}
		}

		resources, err := q.ListResources(r.Context(), params)
		if err != nil {
			http.Error(w, "could not list resources", http.StatusInternalServerError)
			return
		}
		out := make([]publicResource, 0, len(resources)) // [] not null when empty
		for _, res := range resources {
			out = append(out, resourceToPublic(res))
		}
		writeJSON(w, http.StatusOK, out)
	}
}

// GET /api/resources/{id}
func handleGetResource(pool *pgxpool.Pool) http.HandlerFunc {
	q := sqlc.New(pool)
	return func(w http.ResponseWriter, r *http.Request) {
		var id pgtype.UUID
		if err := id.Scan(chi.URLParam(r, "id")); err != nil {
			http.Error(w, "invalid resource id", http.StatusBadRequest)
			return
		}
		res, err := q.GetResource(r.Context(), id)
		if err != nil {
			if errors.Is(err, pgx.ErrNoRows) {
				http.Error(w, "resource not found", http.StatusNotFound)
				return
			}
			http.Error(w, "could not load resource", http.StatusInternalServerError)
			return
		}
		writeJSON(w, http.StatusOK, resourceToPublic(res))
	}
}
