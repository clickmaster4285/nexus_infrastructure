package api

import (
	"encoding/json"
	"errors"
	"net/http"
	"net/netip"
	"strings"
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

// Statuses a person may set by hand. "pending" is reserved for discovered
// resources waiting for approval, so it can't be chosen on create.
var manualResourceStatuses = map[string]bool{"online": true, "degraded": true, "offline": true, "maintenance": true}

// createResourceBody is the POST /api/resources payload. source is not accepted:
// everything created through this endpoint is "manual".
type createResourceBody struct {
	SiteID      string          `json:"siteId"`
	Kind        string          `json:"kind"`
	Name        string          `json:"name"`
	Hostname    string          `json:"hostname"`
	IP          string          `json:"ip"`
	PublicIP    string          `json:"publicIp"`
	Vendor      string          `json:"vendor"`
	Model       string          `json:"model"`
	Environment string          `json:"environment"`
	Tags        []string        `json:"tags"`
	Status      string          `json:"status"`
	ExternalID  string          `json:"externalId"`
	Attributes  json.RawMessage `json:"attributes"`
}

// parseOptionalIP returns nil for "", or an error message for an invalid address.
func parseOptionalIP(raw, field string) (*netip.Addr, string) {
	if raw == "" {
		return nil, ""
	}
	addr, err := netip.ParseAddr(raw)
	if err != nil {
		return nil, field + " is not a valid IP address"
	}
	return &addr, ""
}

// parseAttributes checks raw is a JSON object (the DB CHECK says the same) and
// returns it re-encoded.
func parseAttributes(raw json.RawMessage) ([]byte, string) {
	attrs := map[string]any{}
	if err := json.Unmarshal(raw, &attrs); err != nil || attrs == nil {
		return nil, "attributes must be a JSON object"
	}
	out, _ := json.Marshal(attrs)
	return out, ""
}

// cleanTags trims tags and drops empties and duplicates, keeping order.
func cleanTags(in []string) []string {
	tags := []string{}
	seen := map[string]bool{}
	for _, t := range in {
		t = strings.TrimSpace(t)
		if t != "" && !seen[t] {
			seen[t] = true
			tags = append(tags, t)
		}
	}
	return tags
}

// toParams trims and validates the body. It returns a message for a 400 on bad input.
func (b *createResourceBody) toParams() (sqlc.CreateResourceParams, string) {
	var p sqlc.CreateResourceParams
	for _, f := range []*string{&b.SiteID, &b.Kind, &b.Name, &b.Hostname, &b.IP, &b.PublicIP, &b.Vendor, &b.Model, &b.Environment, &b.Status, &b.ExternalID} {
		*f = strings.TrimSpace(*f)
	}
	b.Kind = strings.ToLower(b.Kind)
	b.Status = strings.ToLower(b.Status)
	if b.Status == "" {
		b.Status = "online"
	}

	switch {
	case b.SiteID == "":
		return p, "siteId is required"
	case b.Name == "":
		return p, "name is required"
	case !resourceKinds[b.Kind]:
		return p, "kind must be one of server, network, iot, storage, other"
	case b.Status == "pending":
		return p, "pending is only for discovered resources; use online, degraded, offline or maintenance"
	case !manualResourceStatuses[b.Status]:
		return p, "status must be one of online, degraded, offline, maintenance"
	}
	if err := p.SiteID.Scan(b.SiteID); err != nil {
		return p, "invalid siteId"
	}
	var msg string
	if p.Ip, msg = parseOptionalIP(b.IP, "ip"); msg != "" {
		return p, msg
	}
	if p.PublicIp, msg = parseOptionalIP(b.PublicIP, "publicIp"); msg != "" {
		return p, msg
	}

	attrJSON := []byte("{}")
	if len(b.Attributes) > 0 && string(b.Attributes) != "null" {
		if attrJSON, msg = parseAttributes(b.Attributes); msg != "" {
			return p, msg
		}
	}
	tags := cleanTags(b.Tags)

	p.Kind = b.Kind
	p.Name = b.Name
	p.Hostname = b.Hostname
	p.Vendor = b.Vendor
	p.Model = b.Model
	p.Environment = b.Environment
	p.Tags = tags
	p.Status = b.Status
	p.Attributes = attrJSON
	if b.ExternalID != "" {
		p.ExternalID = pgtype.Text{String: b.ExternalID, Valid: true}
	}
	return p, ""
}

// POST /api/resources — manual add. 201 with the created resource.
func handleCreateResource(pool *pgxpool.Pool) http.HandlerFunc {
	q := sqlc.New(pool)
	return func(w http.ResponseWriter, r *http.Request) {
		var body createResourceBody
		if err := json.NewDecoder(r.Body).Decode(&body); err != nil {
			http.Error(w, "invalid JSON body", http.StatusBadRequest)
			return
		}
		params, msg := body.toParams()
		if msg != "" {
			http.Error(w, msg, http.StatusBadRequest)
			return
		}
		res, err := q.CreateResource(r.Context(), params)
		if err != nil {
			switch {
			case errors.Is(err, pgx.ErrNoRows):
				http.Error(w, "site not found", http.StatusBadRequest)
			case isUniqueViolation(err):
				http.Error(w, "a resource with this externalId already exists", http.StatusConflict)
			default:
				http.Error(w, "could not create resource", http.StatusInternalServerError)
			}
			return
		}
		writeJSON(w, http.StatusCreated, resourceToPublic(res))
	}
}

// updateResourceBody is the PATCH payload. Every field is optional: nil = keep.
// For ip, publicIp and externalId an empty string clears the value.
// source and lastSeenAt are not editable.
type updateResourceBody struct {
	SiteID      *string         `json:"siteId"`
	Kind        *string         `json:"kind"`
	Name        *string         `json:"name"`
	Hostname    *string         `json:"hostname"`
	IP          *string         `json:"ip"`
	PublicIP    *string         `json:"publicIp"`
	Vendor      *string         `json:"vendor"`
	Model       *string         `json:"model"`
	Environment *string         `json:"environment"`
	Tags        *[]string       `json:"tags"`
	Status      *string         `json:"status"`
	ExternalID  *string         `json:"externalId"`
	Attributes  json.RawMessage `json:"attributes"`
}

func (b *updateResourceBody) toParams(id pgtype.UUID) (sqlc.UpdateResourceParams, string) {
	p := sqlc.UpdateResourceParams{ID: id}
	trimmed := func(v *string) *string {
		if v == nil {
			return nil
		}
		t := strings.TrimSpace(*v)
		return &t
	}
	text := func(v *string) pgtype.Text {
		if v == nil {
			return pgtype.Text{}
		}
		return pgtype.Text{String: *v, Valid: true}
	}
	for _, f := range []**string{&b.SiteID, &b.Kind, &b.Name, &b.Hostname, &b.IP, &b.PublicIP, &b.Vendor, &b.Model, &b.Environment, &b.Status, &b.ExternalID} {
		*f = trimmed(*f)
	}

	if b.SiteID != nil {
		if err := p.SiteID.Scan(*b.SiteID); err != nil {
			return p, "invalid siteId"
		}
	}
	if b.Kind != nil {
		k := strings.ToLower(*b.Kind)
		if !resourceKinds[k] {
			return p, "kind must be one of server, network, iot, storage, other"
		}
		p.Kind = text(&k)
	}
	if b.Name != nil {
		if *b.Name == "" {
			return p, "name must not be empty"
		}
		p.Name = text(b.Name)
	}
	if b.Status != nil {
		st := strings.ToLower(*b.Status)
		if st == "pending" {
			return p, "a resource can't be set back to pending"
		}
		if !manualResourceStatuses[st] {
			return p, "status must be one of online, degraded, offline, maintenance"
		}
		p.Status = text(&st)
	}
	var msg string
	if b.IP != nil {
		p.SetIp = true
		if p.Ip, msg = parseOptionalIP(*b.IP, "ip"); msg != "" {
			return p, msg
		}
	}
	if b.PublicIP != nil {
		p.SetPublicIp = true
		if p.PublicIp, msg = parseOptionalIP(*b.PublicIP, "publicIp"); msg != "" {
			return p, msg
		}
	}
	if b.ExternalID != nil {
		p.SetExternalID = true
		if *b.ExternalID != "" {
			p.ExternalID = text(b.ExternalID)
		}
	}
	if len(b.Attributes) > 0 && string(b.Attributes) != "null" {
		if p.Attributes, msg = parseAttributes(b.Attributes); msg != "" {
			return p, msg
		}
	}
	if b.Tags != nil {
		p.Tags = cleanTags(*b.Tags)
	}
	p.Hostname = text(b.Hostname)
	p.Vendor = text(b.Vendor)
	p.Model = text(b.Model)
	p.Environment = text(b.Environment)
	return p, ""
}

// PATCH /api/resources/{id} — partial update. 200 with the updated resource.
func handleUpdateResource(pool *pgxpool.Pool) http.HandlerFunc {
	q := sqlc.New(pool)
	return func(w http.ResponseWriter, r *http.Request) {
		var id pgtype.UUID
		if err := id.Scan(chi.URLParam(r, "id")); err != nil {
			http.Error(w, "invalid resource id", http.StatusBadRequest)
			return
		}
		var body updateResourceBody
		if err := json.NewDecoder(r.Body).Decode(&body); err != nil {
			http.Error(w, "invalid JSON body", http.StatusBadRequest)
			return
		}
		params, msg := body.toParams(id)
		if msg != "" {
			http.Error(w, msg, http.StatusBadRequest)
			return
		}
		res, err := q.UpdateResource(r.Context(), params)
		if err != nil {
			switch {
			case errors.Is(err, pgx.ErrNoRows):
				// Either the resource is gone, or the new site isn't live.
				if params.SiteID.Valid {
					if _, getErr := q.GetResource(r.Context(), id); getErr == nil {
						http.Error(w, "site not found", http.StatusBadRequest)
						return
					}
				}
				http.Error(w, "resource not found", http.StatusNotFound)
			case isUniqueViolation(err):
				http.Error(w, "a resource with this externalId already exists", http.StatusConflict)
			default:
				http.Error(w, "could not update resource", http.StatusInternalServerError)
			}
			return
		}
		writeJSON(w, http.StatusOK, resourceToPublic(res))
	}
}

// DELETE /api/resources/{id} — soft delete. 204, or 404 if missing / already deleted.
func handleDeleteResource(pool *pgxpool.Pool) http.HandlerFunc {
	q := sqlc.New(pool)
	return func(w http.ResponseWriter, r *http.Request) {
		var id pgtype.UUID
		if err := id.Scan(chi.URLParam(r, "id")); err != nil {
			http.Error(w, "invalid resource id", http.StatusBadRequest)
			return
		}
		n, err := q.SoftDeleteResource(r.Context(), id)
		if err != nil {
			http.Error(w, "could not delete resource", http.StatusInternalServerError)
			return
		}
		if n == 0 {
			http.Error(w, "resource not found", http.StatusNotFound)
			return
		}
		agentStreams.closeResource(id.String()) // its agent's gRPC stream ends now
		w.WriteHeader(http.StatusNoContent)
	}
}
