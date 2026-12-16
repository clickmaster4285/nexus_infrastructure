package api

import (
	"encoding/json"
	"errors"
	"log"
	"net/http"

	"github.com/clickmaster4285/nexus_infrastructure/backend/core/internal/db/sqlc"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"
	"golang.org/x/crypto/bcrypt"
)

type authBody struct {
	Email    string `json:"email"`
	Password string `json:"password"`
	Name     string `json:"name"`
}
type publicUser struct {
	ID    string `json:"id"`
	Email string `json:"email"`
	Name  string `json:"name"`
}

func userToPublic(u sqlc.User) publicUser {
	return publicUser{
		ID:    u.ID.String(),
		Email: u.Email,
		Name:  u.Name,
	}
}

func handleRegister(pool *pgxpool.Pool) http.HandlerFunc {
	q := sqlc.New(pool)
	return func(w http.ResponseWriter, r *http.Request) {
		var body authBody
		if err := json.NewDecoder(r.Body).Decode(&body); err != nil || body.Email == "" || body.Password == "" {
			http.Error(w, "email and password required", http.StatusBadRequest)
			return
		}
		hash, err := bcrypt.GenerateFromPassword([]byte(body.Password), bcrypt.DefaultCost)
		if err != nil {
			http.Error(w, "could not hash password", http.StatusInternalServerError)
			return
		}
		user, err := q.CreateUser(r.Context(), sqlc.CreateUserParams{
			Email:        body.Email,
			PasswordHash: string(hash),
			Name:         body.Name,
		})
		if err != nil {
			http.Error(w, "could not create user (email taken?)", http.StatusConflict)
			return
		}

		if err := createSessionForUser(w, r, q, user.ID); err != nil {
			http.Error(w, "could not create session", http.StatusInternalServerError)
			return
		}

		w.Header().Set("Content-Type", "application/json")
		w.WriteHeader(http.StatusCreated)
		_ = json.NewEncoder(w).Encode(userToPublic(user))
	}
}

func handleLogin(pool *pgxpool.Pool) http.HandlerFunc {
	q := sqlc.New(pool)
	return func(w http.ResponseWriter, r *http.Request) {
		var body authBody
		if err := json.NewDecoder(r.Body).Decode(&body); err != nil || body.Email == "" || body.Password == "" {
			http.Error(w, "email and password required", http.StatusBadRequest)
			return
		}
		user, err := q.GetUserByEmail(r.Context(), body.Email)
		if err != nil {
			if errors.Is(err, pgx.ErrNoRows) {
				http.Error(w, "invalid email or password", http.StatusUnauthorized)
				return
			}
			// Never send driver/DB details (user, host, port) to the browser.
			log.Printf("auth login: lookup failed: %v", err)
			http.Error(w, "could not sign in", http.StatusInternalServerError)
			return
		}
		if err := bcrypt.CompareHashAndPassword([]byte(user.PasswordHash), []byte(body.Password)); err != nil {
			http.Error(w, "invalid email or password", http.StatusUnauthorized)
			return
		}

		if err := createSessionForUser(w, r, q, user.ID); err != nil {
			http.Error(w, "could not create session", http.StatusInternalServerError)
			return
		}
		w.Header().Set("Content-Type", "application/json")
		_ = json.NewEncoder(w).Encode(userToPublic(user))
	}
}

func handleMe(pool *pgxpool.Pool) http.HandlerFunc {
	q := sqlc.New(pool)
	return func(w http.ResponseWriter, r *http.Request) {
		user, err := loadUserFromRequest(r, q)
		if err != nil {
			if errors.Is(err, errUnauthorized) {
				http.Error(w, "unauthorized", http.StatusUnauthorized)
				return
			}
			log.Printf("auth me: session lookup: %v", err)
			http.Error(w, "service unavailable", http.StatusServiceUnavailable)
			return
		}
		w.Header().Set("Content-Type", "application/json")
		_ = json.NewEncoder(w).Encode(userToPublic(user))
	}
}

func handleLogout(pool *pgxpool.Pool) http.HandlerFunc {
	q := sqlc.New(pool)
	return func(w http.ResponseWriter, r *http.Request) {
		if c, err := r.Cookie(sessionCookieName); err == nil && c.Value != "" {
			_ = q.DeleteSessionByTokenHash(r.Context(), hashToken(c.Value))
		}
		clearSessionCookie(w)
		w.WriteHeader(http.StatusNoContent)
	}
}