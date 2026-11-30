package api

import (
	"context"
	"net/http"
	"time"

	"github.com/clickmaster4285/nexus_infrastructure/backend/core/internal/db/sqlc"
	"github.com/jackc/pgx/v5/pgxpool"
)

type ctxKey int

const userCtxKey ctxKey = 1

func UserFromContext(ctx context.Context) (sqlc.User, bool) {
	u, ok := ctx.Value(userCtxKey).(sqlc.User)
	return u, ok
}

// loadUserFromRequest: cookie → session → user (same rules as /auth/me).
func loadUserFromRequest(r *http.Request, q *sqlc.Queries) (sqlc.User, error) {
	c, err := r.Cookie(sessionCookieName)
	if err != nil || c.Value == "" {
		return sqlc.User{}, errUnauthorized
	}
	sess, err := q.GetSessionByTokenHash(r.Context(), hashToken(c.Value))
	if err != nil {
		return sqlc.User{}, errUnauthorized
	}
	if sess.ExpiresAt.Valid && sess.ExpiresAt.Time.Before(time.Now()) {
		_ = q.DeleteSessionByTokenHash(r.Context(), hashToken(c.Value))
		return sqlc.User{}, errUnauthorized
	}
	user, err := q.GetUserByID(r.Context(), sess.UserID)
	if err != nil {
		return sqlc.User{}, errUnauthorized
	}
	return user, nil
}

var errUnauthorized = errStr("unauthorized")

type errStr string

func (e errStr) Error() string { return string(e) }

func requireAuth(pool *pgxpool.Pool) func(http.Handler) http.Handler {
	q := sqlc.New(pool)
	return func(next http.Handler) http.Handler {
		return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			user, err := loadUserFromRequest(r, q)
			if err != nil {
				http.Error(w, "unauthorized", http.StatusUnauthorized)
				return
			}
			ctx := context.WithValue(r.Context(), userCtxKey, user)
			next.ServeHTTP(w, r.WithContext(ctx))
		})
	}
}