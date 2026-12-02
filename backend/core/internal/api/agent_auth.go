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

// requireAgent authenticates a host agent by its Bearer key. Unknown or
// revoked keys and deleted resources all give the same 401.
func requireAgent(pool *pgxpool.Pool) func(http.Handler) http.Handler {
	q := sqlc.New(pool)
	return func(next http.Handler) http.Handler {
		return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			key, ok := strings.CutPrefix(r.Header.Get("Authorization"), "Bearer ")
			key = strings.TrimSpace(key)
			if !ok || key == "" {
				http.Error(w, "unauthorized", http.StatusUnauthorized)
				return
			}
			row, err := q.GetLiveAgentByKeyHash(r.Context(), hashToken(key))
			if errors.Is(err, pgx.ErrNoRows) {
				http.Error(w, "unauthorized", http.StatusUnauthorized)
				return
			}
			if err != nil {
				log.Printf("agent auth: %v", err)
				http.Error(w, "internal error", http.StatusInternalServerError)
				return
			}
			id := agentIdentity{AgentID: row.AgentID, ResourceID: row.ResourceID, SiteID: row.SiteID}

			now := time.Now()
			k := id.AgentID.String()
			if prev, ok := lastTouch.Load(k); !ok || now.Sub(prev.(time.Time)) >= agentTouchEvery {
				lastTouch.Store(k, now)
				if err := q.TouchAgent(r.Context(), sqlc.TouchAgentParams{AgentID: id.AgentID, ResourceID: id.ResourceID}); err != nil {
					log.Printf("agent auth: touch: %v", err)
				}
			}
			next.ServeHTTP(w, r.WithContext(context.WithValue(r.Context(), agentCtxKey{}, id)))
		})
	}
}
