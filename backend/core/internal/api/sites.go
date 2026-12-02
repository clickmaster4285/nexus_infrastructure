package api

import (
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"strings"
	"time"

	"github.com/clickmaster4285/nexus_infrastructure/backend/core/internal/db/sqlc"
	"github.com/go-chi/chi/v5"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgconn"
	"github.com/jackc/pgx/v5/pgtype"
	"github.com/jackc/pgx/v5/pgxpool"
)

// publicSite is the JSON shape the frontend sees (camelCase, string id).
type publicSite struct {
	ID          string    `json:"id"`
	Name        string    `json:"name"`
	Code        string    `json:"code"`
	City        string    `json:"city"`
	Country     string    `json:"country"`
	CountryCode string    `json:"countryCode"`
	Lat         float64   `json:"lat"`
	Lng         float64   `json:"lng"`
	Status      string    `json:"status"`
	CreatedAt   time.Time `json:"createdAt"`
	UpdatedAt   time.Time `json:"updatedAt"`
}

func siteToPublic(s sqlc.Site) publicSite {
	return publicSite{
		ID:          s.ID.String(),
		Name:        s.Name,
		Code:        s.Code,
		City:        s.City,
		Country:     s.Country,
		CountryCode: s.CountryCode,
		Lat:         s.Lat,
		Lng:         s.Lng,
		Status:      s.Status,
		CreatedAt:   s.CreatedAt.Time,
		UpdatedAt:   s.UpdatedAt.Time,
	}
}

// siteBody is used for both POST and PATCH. Pointers let PATCH tell
// "field omitted" (nil → keep current value) from "field set to zero value".
type siteBody struct {
	Name        *string  `json:"name"`
	Code        *string  `json:"code"`
	City        *string  `json:"city"`
	Country     *string  `json:"country"`
	CountryCode *string  `json:"countryCode"`
	Lat         *float64 `json:"lat"`
	Lng         *float64 `json:"lng"`
	Status      *string  `json:"status"`
}

var siteStatuses = map[string]bool{"healthy": true, "degraded": true, "offline": true, "maintenance": true}

// normalize trims strings and upper-cases code / countryCode.
func (b *siteBody) normalize() {
	for _, p := range []*string{b.Name, b.Code, b.City, b.Country, b.CountryCode, b.Status} {
		if p != nil {
			*p = strings.TrimSpace(*p)
		}
	}
	if b.Code != nil {
		*b.Code = strings.ToUpper(*b.Code)
	}
	if b.CountryCode != nil {
		*b.CountryCode = strings.ToUpper(*b.CountryCode)
	}
	if b.Status != nil {
		*b.Status = strings.ToLower(*b.Status)
	}
}

// validate checks the fields that are present. Required-ness is checked by the caller.
func (b *siteBody) validate() string {
	switch {
	case b.Name != nil && *b.Name == "":
		return "name must not be empty"
	case b.Code != nil && *b.Code == "":
		return "code must not be empty"
	case b.CountryCode != nil && *b.CountryCode != "" && len(*b.CountryCode) != 2:
		return "countryCode must be 2 letters (ISO 3166-1, e.g. US)"
	case b.Lat != nil && (*b.Lat < -90 || *b.Lat > 90):
		return "lat must be between -90 and 90"
	case b.Lng != nil && (*b.Lng < -180 || *b.Lng > 180):
		return "lng must be between -180 and 180"
	case b.Status != nil && !siteStatuses[*b.Status]:
		return "status must be one of healthy, degraded, offline, maintenance"
	}
	return ""
}

func writeJSON(w http.ResponseWriter, status int, v any) {
	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(status)
	_ = json.NewEncoder(w).Encode(v)
}

func isUniqueViolation(err error) bool {
	var pgErr *pgconn.PgError
	return errors.As(err, &pgErr) && pgErr.Code == "23505"
}

// siteIDFromURL parses {id} from the route; writes 400 and returns false if invalid.
func siteIDFromURL(w http.ResponseWriter, r *http.Request) (pgtype.UUID, bool) {
	var id pgtype.UUID
	if err := id.Scan(chi.URLParam(r, "id")); err != nil {
		http.Error(w, "invalid site id", http.StatusBadRequest)
		return id, false
	}
	return id, true
}

func handleListSites(pool *pgxpool.Pool) http.HandlerFunc {
	q := sqlc.New(pool)
	return func(w http.ResponseWriter, r *http.Request) {
		sites, err := q.ListSites(r.Context())
		if err != nil {
			http.Error(w, "could not list sites", http.StatusInternalServerError)
			return
		}
		out := make([]publicSite, 0, len(sites)) // [] not null when empty
		for _, s := range sites {
			out = append(out, siteToPublic(s))
		}
		writeJSON(w, http.StatusOK, out)
	}
}

func handleGetSite(pool *pgxpool.Pool) http.HandlerFunc {
	q := sqlc.New(pool)
	return func(w http.ResponseWriter, r *http.Request) {
		id, ok := siteIDFromURL(w, r)
		if !ok {
			return
		}
		site, err := q.GetSite(r.Context(), id)
		if err != nil {
			if errors.Is(err, pgx.ErrNoRows) {
				http.Error(w, "site not found", http.StatusNotFound)
				return
			}
			http.Error(w, "could not load site", http.StatusInternalServerError)
			return
		}
		writeJSON(w, http.StatusOK, siteToPublic(site))
	}
}

func handleCreateSite(pool *pgxpool.Pool) http.HandlerFunc {
	q := sqlc.New(pool)
	return func(w http.ResponseWriter, r *http.Request) {
		var body siteBody
		if err := json.NewDecoder(r.Body).Decode(&body); err != nil {
			http.Error(w, "invalid JSON body", http.StatusBadRequest)
			return
		}
		body.normalize()
		if body.Name == nil || body.Code == nil || body.Lat == nil || body.Lng == nil {
			http.Error(w, "name, code, lat and lng are required", http.StatusBadRequest)
			return
		}
		if msg := body.validate(); msg != "" {
			http.Error(w, msg, http.StatusBadRequest)
			return
		}

		params := sqlc.CreateSiteParams{
			Name:   *body.Name,
			Code:   *body.Code,
			Lat:    *body.Lat,
			Lng:    *body.Lng,
			Status: "healthy",
		}
		if body.City != nil {
			params.City = *body.City
		}
		if body.Country != nil {
			params.Country = *body.Country
		}
		if body.CountryCode != nil {
			params.CountryCode = *body.CountryCode
		}
		if body.Status != nil {
			params.Status = *body.Status
		}

		site, err := q.CreateSite(r.Context(), params)
		if err != nil {
			if isUniqueViolation(err) {
				http.Error(w, "a site with this code already exists", http.StatusConflict)
				return
			}
			http.Error(w, "could not create site", http.StatusInternalServerError)
			return
		}
		writeJSON(w, http.StatusCreated, siteToPublic(site))
	}
}

func handleUpdateSite(pool *pgxpool.Pool) http.HandlerFunc {
	q := sqlc.New(pool)
	return func(w http.ResponseWriter, r *http.Request) {
		id, ok := siteIDFromURL(w, r)
		if !ok {
			return
		}
		var body siteBody
		if err := json.NewDecoder(r.Body).Decode(&body); err != nil {
			http.Error(w, "invalid JSON body", http.StatusBadRequest)
			return
		}
		body.normalize()
		if msg := body.validate(); msg != "" {
			http.Error(w, msg, http.StatusBadRequest)
			return
		}

		// nil pointer → Valid:false → SQL NULL → COALESCE keeps the current value.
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

		site, err := q.UpdateSite(r.Context(), sqlc.UpdateSiteParams{
			ID:          id,
			Name:        text(body.Name),
			Code:        text(body.Code),
			City:        text(body.City),
			Country:     text(body.Country),
			CountryCode: text(body.CountryCode),
			Lat:         float(body.Lat),
			Lng:         float(body.Lng),
			Status:      text(body.Status),
		})
		if err != nil {
			switch {
			case errors.Is(err, pgx.ErrNoRows):
				http.Error(w, "site not found", http.StatusNotFound)
			case isUniqueViolation(err):
				http.Error(w, "a site with this code already exists", http.StatusConflict)
			default:
				http.Error(w, "could not update site", http.StatusInternalServerError)
			}
			return
		}
		writeJSON(w, http.StatusOK, siteToPublic(site))
	}
}

// handleDeleteSite soft-deletes: the row stays, deleted_at is set, and the
// site disappears from list/get/update. Its code becomes free to reuse.
// A site that still has live resources is refused with 409.
func handleDeleteSite(pool *pgxpool.Pool) http.HandlerFunc {
	q := sqlc.New(pool)
	return func(w http.ResponseWriter, r *http.Request) {
		id, ok := siteIDFromURL(w, r)
		if !ok {
			return
		}
		n, err := q.SoftDeleteSite(r.Context(), id)
		if err != nil {
			http.Error(w, "could not delete site", http.StatusInternalServerError)
			return
		}
		if n == 0 {
			// Either the site is gone, or it still has resources attached.
			count, err := q.CountLiveResourcesForSite(r.Context(), id)
			if err != nil {
				http.Error(w, "could not delete site", http.StatusInternalServerError)
				return
			}
			if count > 0 {
				http.Error(w, fmt.Sprintf("this site still has %d resource(s); move or delete them first", count), http.StatusConflict)
				return
			}
			http.Error(w, "site not found", http.StatusNotFound)
			return
		}
		w.WriteHeader(http.StatusNoContent)
	}
}
