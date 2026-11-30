package api

import (
	"crypto/rand"
	"crypto/sha256"
	"encoding/base64"
	"encoding/hex"
	"net/http"
	"time"

	"github.com/clickmaster4285/nexus_infrastructure/backend/core/internal/db/sqlc"
	"github.com/jackc/pgx/v5/pgtype"
)

const (
	sessionCookieName = "nexus_session"
	sessionTTL        = 7 * 24 * time.Hour
)

func newSessionToken() (raw string, hash string, err error) {
	b := make([]byte, 32)
	if _, err = rand.Read(b); err != nil {
		return "", "", err
	}
	raw = base64.RawURLEncoding.EncodeToString(b)
	sum := sha256.Sum256([]byte(raw))
	hash = hex.EncodeToString(sum[:])
	return raw, hash, nil
}

func hashToken(raw string) string {
	sum := sha256.Sum256([]byte(raw))
	return hex.EncodeToString(sum[:])
}

func setSessionCookie(w http.ResponseWriter, rawToken string, expires time.Time) {
	http.SetCookie(w, &http.Cookie{
		Name:     sessionCookieName,
		Value:    rawToken,
		Path:     "/",
		Expires:  expires,
		HttpOnly: true,
		SameSite: http.SameSiteLaxMode,
		// Secure: true, // enable later with HTTPS
	})
}

func clearSessionCookie(w http.ResponseWriter) {
	http.SetCookie(w, &http.Cookie{
		Name:     sessionCookieName,
		Value:    "",
		Path:     "/",
		MaxAge:   -1,
		HttpOnly: true,
		SameSite: http.SameSiteLaxMode,
	})
}

func createSessionForUser(w http.ResponseWriter, r *http.Request, q *sqlc.Queries, userID pgtype.UUID) error {
	raw, hash, err := newSessionToken()
	if err != nil {
		return err
	}
	expires := time.Now().Add(sessionTTL)
	var exp pgtype.Timestamptz
	_ = exp.Scan(expires)

	_, err = q.CreateSession(r.Context(), sqlc.CreateSessionParams{
		UserID:    userID,
		TokenHash: hash,
		ExpiresAt: exp,
	})
	if err != nil {
		return err
	}
	setSessionCookie(w, raw, expires)
	return nil
}