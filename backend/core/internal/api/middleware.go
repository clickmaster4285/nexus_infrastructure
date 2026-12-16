package api

import (
	"context"
	"errors"
	"fmt"
	"log"
	"net/http"
	"time"

	"github.com/clickmaster4285/nexus_infrastructure/backend/core/internal/db/sqlc"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"
)

type ctxKey int

const userCtxKey ctxKey = 1

func UserFromContext(ctx context.Context) (sqlc.User, bool) {
	u, ok := ctx.Value(userCtxKey).(sqlc.User)
	return u, ok
}

// sessionUserFromHeader: Cookie header → session → user.
// Used by REST (loadUserFromRequest) and by the metrics watch stream
// recheck, which only has the original request headers, not a full *http.Request.
//
// errUnauthorized = missing/expired/unknown session (real logout).
// errSessionUnavailable = DB/transient failure (caller should retry, not treat as logout).
func sessionUserFromHeader(ctx context.Context, q *sqlc.Queries, h http.Header) (sqlc.User, error) {
	raw := cookieValueFromHeader(h, sessionCookieName)
	if raw == "" {
		return sqlc.User{}, errUnauthorized
	}
	sess, err := q.GetSessionByTokenHash(ctx, hashToken(raw))
	if err != nil {
		if errors.Is(err, pgx.ErrNoRows) {
			return sqlc.User{}, errUnauthorized
		}
		return sqlc.User{}, fmt.Errorf("%w: %v", errSessionUnavailable, err)
	}
	if sess.ExpiresAt.Valid && sess.ExpiresAt.Time.Before(time.Now()) {
		_ = q.DeleteSessionByTokenHash(ctx, hashToken(raw))
		return sqlc.User{}, errUnauthorized
	}
	user, err := q.GetUserByID(ctx, sess.UserID)
	if err != nil {
		if errors.Is(err, pgx.ErrNoRows) {
			return sqlc.User{}, errUnauthorized
		}
		return sqlc.User{}, fmt.Errorf("%w: %v", errSessionUnavailable, err)
	}
	return user, nil
}

func cookieValueFromHeader(h http.Header, name string) string {
	c, err := (&http.Request{Header: h}).Cookie(name)
	if err != nil || c.Value == "" {
		return ""
	}
	return c.Value
}

// loadUserFromRequest: cookie → session → user (same rules as /auth/me).
func loadUserFromRequest(r *http.Request, q *sqlc.Queries) (sqlc.User, error) {
	return sessionUserFromHeader(r.Context(), q, r.Header)
}

var (
	errUnauthorized       = errStr("unauthorized")
	errSessionUnavailable = errStr("session unavailable")
)

type errStr string

func (e errStr) Error() string { return string(e) }

func requireAuth(pool *pgxpool.Pool) func(http.Handler) http.Handler {
	q := sqlc.New(pool)
	return func(next http.Handler) http.Handler {
		return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			user, err := loadUserFromRequest(r, q)
			if err != nil {
				if errors.Is(err, errUnauthorized) {
					http.Error(w, "unauthorized", http.StatusUnauthorized)
					return
				}
				log.Printf("requireAuth: session lookup: %v", err)
				http.Error(w, "service unavailable", http.StatusServiceUnavailable)
				return
			}
			ctx := context.WithValue(r.Context(), userCtxKey, user)
			next.ServeHTTP(w, r.WithContext(ctx))
		})
	}
}