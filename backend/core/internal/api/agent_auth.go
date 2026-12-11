package api

import (
	"context"
	"errors"
	"log"
	"net/http"
	"strings"
	"sync"
	"time"

	"github.com/clickmaster4285/nexus_infrastructure/backend/core/internal/db/sqlc"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgtype"
	"github.com/jackc/pgx/v5/pgxpool"
)

// newAgentKey mints a per-agent key: the raw value goes to the agent once,
// only its SHA-256 hash is stored (agents.key_hash), like session tokens.
func newAgentKey() (raw, hash string, err error) {
	return newSessionToken()
}

type agentIdentity struct {
	AgentID, ResourceID, SiteID pgtype.UUID
}

type agentCtxKey struct{}

func agentFromContext(ctx context.Context) (agentIdentity, bool) {
	a, ok := ctx.Value(agentCtxKey{}).(agentIdentity)
	return a, ok
}

const agentTouchEvery = 10 * time.Second

// lastTouch maps agent id (string) -> time of the last TouchAgent attempt.
var lastTouch sync.Map

// errAgentUnauthorized: the key is missing, unknown or revoked, or its
// resource was deleted. Callers turn it into 401 (REST) or Unauthenticated (gRPC).
var errAgentUnauthorized = errors.New("unauthorized")

// authAgentKey finds the live agent for a raw key. Shared by the REST
// middleware and the gRPC stream; any other error is a database failure.
func authAgentKey(ctx context.Context, q *sqlc.Queries, rawKey string) (agentIdentity, error) {
	rawKey = strings.TrimSpace(rawKey)
	if rawKey == "" {
		return agentIdentity{}, errAgentUnauthorized
	}
	row, err := q.GetLiveAgentByKeyHash(ctx, hashToken(rawKey))
	if errors.Is(err, pgx.ErrNoRows) {
		return agentIdentity{}, errAgentUnauthorized
	}
	if err != nil {
		return agentIdentity{}, err
	}
	return agentIdentity{AgentID: row.AgentID, ResourceID: row.ResourceID, SiteID: row.SiteID}, nil
}

// touchAgent updates last_seen_at, at most once per agentTouchEvery per agent.
// A failure is only logged: it must never block a report.
func touchAgent(ctx context.Context, q *sqlc.Queries, id agentIdentity) {
	now := time.Now()
	k := id.AgentID.String()
	if prev, ok := lastTouch.Load(k); ok && now.Sub(prev.(time.Time)) < agentTouchEvery {
		return
	}
	lastTouch.Store(k, now)
	if err := q.TouchAgent(ctx, sqlc.TouchAgentParams{AgentID: id.AgentID, ResourceID: id.ResourceID}); err != nil {
		log.Printf("agent auth: touch: %v", err)
	}
}

// requireAgent authenticates a host agent by its Bearer key. Unknown or
// revoked keys and deleted resources all give the same 401.
func requireAgent(pool *pgxpool.Pool) func(http.Handler) http.Handler {
	q := sqlc.New(pool)
	return func(next http.Handler) http.Handler {
		return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			key, ok := strings.CutPrefix(r.Header.Get("Authorization"), "Bearer ")
			if !ok {
				http.Error(w, "unauthorized", http.StatusUnauthorized)
				return
			}
			id, err := authAgentKey(r.Context(), q, key)
			if errors.Is(err, errAgentUnauthorized) {
				http.Error(w, "unauthorized", http.StatusUnauthorized)
				return
			}
			if err != nil {
				log.Printf("agent auth: %v", err)
				http.Error(w, "internal error", http.StatusInternalServerError)
				return
			}
			touchAgent(r.Context(), q, id)
			next.ServeHTTP(w, r.WithContext(context.WithValue(r.Context(), agentCtxKey{}, id)))
		})
	}
}
