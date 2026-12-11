package api

import (
	"encoding/json"
	"errors"
	"io"
	"log"
	"net/http"
	"strings"
	"time"
	"unicode/utf8"

	"github.com/clickmaster4285/nexus_infrastructure/backend/core/internal/db/sqlc"
	"github.com/go-chi/chi/v5"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgtype"
	"github.com/jackc/pgx/v5/pgxpool"
)

const (
	defaultTokenHours = 24
	maxTokenHours     = 168
	maxTokenLabelLen  = 80
)

// publicEnrollmentToken is the camelCase JSON shape; the token itself is only
// ever returned once, on create.
type publicEnrollmentToken struct {
	ID         string  `json:"id"`
	SiteID     string  `json:"siteId"`
	Label      string  `json:"label"`
	ResourceID *string `json:"resourceId"`
	ExpiresAt  string  `json:"expiresAt"`
	RevokedAt  *string `json:"revokedAt"`
	Uses       int32   `json:"uses"`
	CreatedAt  string  `json:"createdAt"`
	State      string  `json:"state"` // active | expired | revoked | used
}

type createdEnrollmentToken struct {
	publicEnrollmentToken
	Token string `json:"token"`
}

// tokenState: revoked wins, then used (spent attach token), then expired.
func tokenState(t sqlc.EnrollmentToken, now time.Time) string {
	switch {
	case t.RevokedAt.Valid:
		return "revoked"
	case t.ResourceID.Valid && t.Uses > 0:
		return "used"
	case !t.ExpiresAt.Time.After(now):
		return "expired"
	}
	return "active"
}

func enrollmentTokenToPublic(t sqlc.EnrollmentToken) publicEnrollmentToken {
	out := publicEnrollmentToken{
		ID:        t.ID.String(),
		SiteID:    t.SiteID.String(),
		Label:     t.Label,
		ExpiresAt: t.ExpiresAt.Time.UTC().Format(time.RFC3339),
		Uses:      t.Uses,
		CreatedAt: t.CreatedAt.Time.UTC().Format(time.RFC3339),
		State:     tokenState(t, time.Now()),
	}
	if t.ResourceID.Valid {
		s := t.ResourceID.String()
		out.ResourceID = &s
	}
	if t.RevokedAt.Valid {
		s := t.RevokedAt.Time.UTC().Format(time.RFC3339)
		out.RevokedAt = &s
	}
	return out
}

type createTokenBody struct {
	Label          string `json:"label"`
	ExpiresInHours *int   `json:"expiresInHours"`
	ResourceID     string `json:"resourceId"`
}

func handleCreateEnrollmentToken(pool *pgxpool.Pool) http.HandlerFunc {
	q := sqlc.New(pool)
	return func(w http.ResponseWriter, r *http.Request) {
		siteID, ok := siteIDFromURL(w, r)
		if !ok {
			return
		}
		var body createTokenBody
		if err := json.NewDecoder(http.MaxBytesReader(w, r.Body, 1<<16)).Decode(&body); err != nil && !errors.Is(err, io.EOF) {
			http.Error(w, "invalid JSON body", http.StatusBadRequest)
			return
		}
		hours := defaultTokenHours
		if body.ExpiresInHours != nil {
			hours = *body.ExpiresInHours
		}
		if hours < 1 || hours > maxTokenHours {
			http.Error(w, "expiresInHours must be between 1 and 168", http.StatusBadRequest)
			return
		}
		label := strings.TrimSpace(body.Label)
		if utf8.RuneCountInString(label) > maxTokenLabelLen {
			http.Error(w, "label must be at most 80 characters", http.StatusBadRequest)
			return
		}
		user, ok := UserFromContext(r.Context())
		if !ok {
			http.Error(w, "unauthorized", http.StatusUnauthorized)
			return
		}

		// The insert returns ErrNoRows for a missing site and for a bad
		// resource alike, so check each first to give the right status.
		if _, err := q.GetSite(r.Context(), siteID); err != nil {
			if errors.Is(err, pgx.ErrNoRows) {
				http.Error(w, "site not found", http.StatusNotFound)
				return
			}
			log.Printf("create token: get site: %v", err)
			http.Error(w, "could not create token", http.StatusInternalServerError)
			return
		}

		var resourceID pgtype.UUID
		if body.ResourceID != "" {
			if err := resourceID.Scan(body.ResourceID); err != nil {
				http.Error(w, "server not found at this site", http.StatusBadRequest)
				return
			}
			res, err := q.GetResource(r.Context(), resourceID)
			if errors.Is(err, pgx.ErrNoRows) || (err == nil && (res.Kind != "server" || res.SiteID != siteID)) {
				http.Error(w, "server not found at this site", http.StatusBadRequest)
				return
			}
			if err != nil {
				log.Printf("create token: get resource: %v", err)
				http.Error(w, "could not create token", http.StatusInternalServerError)
				return
			}
			if _, err := q.GetLiveAgentForResource(r.Context(), resourceID); err == nil {
				http.Error(w, "this server already has an agent", http.StatusConflict)
				return
			} else if !errors.Is(err, pgx.ErrNoRows) {
				log.Printf("create token: get agent: %v", err)
				http.Error(w, "could not create token", http.StatusInternalServerError)
				return
			}
			existing, err := q.ListEnrollmentTokensForSite(r.Context(), siteID)
			if err != nil {
				log.Printf("create token: list tokens: %v", err)
				http.Error(w, "could not create token", http.StatusInternalServerError)
				return
			}
			now := time.Now()
			for _, t := range existing {
				if t.ResourceID == resourceID && t.Uses == 0 && tokenState(t, now) == "active" {
					http.Error(w, "this server already has an unused attach token", http.StatusConflict)
					return
				}
			}
		}

		raw, hash, err := newSessionToken()
		if err != nil {
			http.Error(w, "could not create token", http.StatusInternalServerError)
			return
		}
		tok, err := q.CreateEnrollmentToken(r.Context(), sqlc.CreateEnrollmentTokenParams{
			Label:      label,
			TokenHash:  hash,
			ResourceID: resourceID,
			ExpiresAt:  pgtype.Timestamptz{Time: time.Now().Add(time.Duration(hours) * time.Hour), Valid: true},
			CreatedBy:  user.ID,
			SiteID:     siteID,
		})
		if errors.Is(err, pgx.ErrNoRows) {
			// Site or server vanished between the checks and the insert.
			http.Error(w, "site or server not found", http.StatusNotFound)
			return
		}
		if err != nil {
			log.Printf("create token: %v", err)
			http.Error(w, "could not create token", http.StatusInternalServerError)
			return
		}
		writeJSON(w, http.StatusCreated, createdEnrollmentToken{enrollmentTokenToPublic(tok), raw})
	}
}

func handleListEnrollmentTokens(pool *pgxpool.Pool) http.HandlerFunc {
	q := sqlc.New(pool)
	return func(w http.ResponseWriter, r *http.Request) {
		siteID, ok := siteIDFromURL(w, r)
		if !ok {
			return
		}
		rows, err := q.ListEnrollmentTokensForSite(r.Context(), siteID)
		if err != nil {
			log.Printf("list tokens: %v", err)
			http.Error(w, "could not list tokens", http.StatusInternalServerError)
			return
		}
		out := make([]publicEnrollmentToken, 0, len(rows))
		for _, t := range rows {
			out = append(out, enrollmentTokenToPublic(t))
		}
		writeJSON(w, http.StatusOK, out)
	}
}

func handleRevokeEnrollmentToken(pool *pgxpool.Pool) http.HandlerFunc {
	q := sqlc.New(pool)
	return func(w http.ResponseWriter, r *http.Request) {
		var id pgtype.UUID
		if err := id.Scan(chi.URLParam(r, "id")); err != nil {
			http.Error(w, "invalid token id", http.StatusBadRequest)
			return
		}
		n, err := q.RevokeEnrollmentToken(r.Context(), id)
		if err != nil {
			log.Printf("revoke token: %v", err)
			http.Error(w, "could not revoke token", http.StatusInternalServerError)
			return
		}
		if n == 0 {
			http.Error(w, "token not found", http.StatusNotFound)
			return
		}
		w.WriteHeader(http.StatusNoContent)
	}
}

type publicAgent struct {
	ID         string  `json:"id"`
	ResourceID string  `json:"resourceId"`
	MachineID  string  `json:"machineId"`
	Version    string  `json:"version"`
	EnrolledAt string  `json:"enrolledAt"`
	LastSeenAt *string `json:"lastSeenAt"`
}

func resourceIDFromURL(w http.ResponseWriter, r *http.Request) (pgtype.UUID, bool) {
	var id pgtype.UUID
	if err := id.Scan(chi.URLParam(r, "id")); err != nil {
		http.Error(w, "invalid resource id", http.StatusBadRequest)
		return id, false
	}
	return id, true
}

func handleGetResourceAgent(pool *pgxpool.Pool) http.HandlerFunc {
	q := sqlc.New(pool)
	return func(w http.ResponseWriter, r *http.Request) {
		id, ok := resourceIDFromURL(w, r)
		if !ok {
			return
		}
		a, err := q.GetLiveAgentForResource(r.Context(), id)
		if errors.Is(err, pgx.ErrNoRows) {
			http.Error(w, "no agent", http.StatusNotFound)
			return
		}
		if err != nil {
			log.Printf("get agent: %v", err)
			http.Error(w, "could not load agent", http.StatusInternalServerError)
			return
		}
		out := publicAgent{
			ID:         a.ID.String(),
			ResourceID: a.ResourceID.String(),
			MachineID:  a.MachineID,
			Version:    a.Version,
			EnrolledAt: a.CreatedAt.Time.UTC().Format(time.RFC3339),
		}
		if a.LastSeenAt.Valid {
			s := a.LastSeenAt.Time.UTC().Format(time.RFC3339)
			out.LastSeenAt = &s
		}
		writeJSON(w, http.StatusOK, out)
	}
}

func handleRevokeResourceAgent(pool *pgxpool.Pool) http.HandlerFunc {
	q := sqlc.New(pool)
	return func(w http.ResponseWriter, r *http.Request) {
		id, ok := resourceIDFromURL(w, r)
		if !ok {
			return
		}
		// Check-then-revoke: the query returns no row count, and a race only
		// means a second revoke of an already-dead agent (harmless).
		if _, err := q.GetLiveAgentForResource(r.Context(), id); err != nil {
			if errors.Is(err, pgx.ErrNoRows) {
				http.Error(w, "no agent", http.StatusNotFound)
				return
			}
			log.Printf("revoke agent: get: %v", err)
			http.Error(w, "could not revoke agent", http.StatusInternalServerError)
			return
		}
		if err := q.RevokeLiveAgentsForResource(r.Context(), id); err != nil {
			log.Printf("revoke agent: %v", err)
			http.Error(w, "could not revoke agent", http.StatusInternalServerError)
			return
		}
		agentStreams.closeResource(id.String()) // its open gRPC stream ends now
		w.WriteHeader(http.StatusNoContent)
	}
}
