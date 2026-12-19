package api

import (
	"context"
	"encoding/json"
	"net/http"
	"time"

	"github.com/go-chi/chi/v5"
	"github.com/go-chi/chi/v5/middleware"
	"github.com/jackc/pgx/v5/pgxpool"
)

// NewRouter serves everything on one port: gRPC for host agents under
// /nexus.agent.v1.AgentService/ (no chi Logger/CORS: agents aren't browsers,
// and a stream would log only when it ends), and chi for the rest.
func NewRouter(pool *pgxpool.Pool) http.Handler {
	mux := http.NewServeMux()
	agentPath, agentHandler := newAgentServiceHandler(pool)
	mux.Handle(agentPath, agentHandler)
	mux.Handle("/", newChiRouter(pool))
	return mux
}

func newChiRouter(pool *pgxpool.Pool) http.Handler {
	r := chi.NewRouter()
	r.Use(withCORS)
	r.Use(middleware.Logger)
	r.Use(middleware.Recoverer)

	r.Get("/health", func(w http.ResponseWriter, req *http.Request) {
		handleHealth(w, req, pool)
	})
	r.Post("/auth/register", handleRegister(pool))
	r.Post("/auth/login", handleLogin(pool))
	r.Post("/auth/logout", handleLogout(pool))
	r.Get("/auth/me", handleMe(pool)) // cookie check inside handler is fine

	// protected (must be logged in)
	r.Group(func(pr chi.Router) {
		pr.Use(requireAuth(pool))
		pr.Get("/api/protected", func(w http.ResponseWriter, r *http.Request) {
			user, _ := UserFromContext(r.Context())
			w.Header().Set("Content-Type", "application/json")
			_ = json.NewEncoder(w).Encode(map[string]string{
				"ok":    "true",
				"email": user.Email,
			})
		})
		pr.Get("/api/config/timings", handleConfigTimings)

		pr.Route("/api/sites", func(sr chi.Router) {
			sr.Get("/", handleListSites(pool))
			sr.Post("/", handleCreateSite(pool))
			sr.Get("/{id}", handleGetSite(pool))
			sr.Patch("/{id}", handleUpdateSite(pool))
			sr.Delete("/{id}", handleDeleteSite(pool))
			sr.Post("/{id}/enrollment-tokens", handleCreateEnrollmentToken(pool))
			sr.Get("/{id}/enrollment-tokens", handleListEnrollmentTokens(pool))
		})

		pr.Route("/api/resources", func(rr chi.Router) {
			rr.Get("/", handleListResources(pool))
			rr.Post("/", handleCreateResource(pool))
			rr.Get("/{id}", handleGetResource(pool))
			rr.Patch("/{id}", handleUpdateResource(pool))
			rr.Delete("/{id}", handleDeleteResource(pool))
			rr.Get("/{id}/agent", handleGetResourceAgent(pool))
			rr.Delete("/{id}/agent", handleRevokeResourceAgent(pool))
			rr.Get("/{id}/metrics", handleResourceMetrics(pool))
			rr.Get("/{id}/metrics/latest", handleLatestMetrics(pool))
		})

		pr.Delete("/api/enrollment-tokens/{id}", handleRevokeEnrollmentToken(pool))

		// Alert rules and alerts 
		pr.Route("/api/alert-rules", func(ar chi.Router) {
			ar.Get("/", handleListAlertRules(pool))
			ar.Post("/", handleCreateAlertRule(pool))
			ar.Get("/{id}", handleGetAlertRule(pool))
			ar.Patch("/{id}", handleUpdateAlertRule(pool))
			ar.Delete("/{id}", handleDeleteAlertRule(pool))
		})

		// Alerts page 
		pr.Get("/api/alerts", handleListAlerts(pool))
		pr.Post("/api/alerts/{id}/acknowledge", handleAcknowledgeAlert(pool))
		pr.Post("/api/alerts/{id}/resolve", handleResolveAlert(pool))
		pr.Post("/api/alerts/{id}/assign", handleAssignAlert(pool))
		pr.Post("/api/alerts/{id}/silence", handleSilenceAlert(pool))

		// Incidents (thin v1)
		pr.Route("/api/incidents", func(ir chi.Router) {
			ir.Get("/", handleListIncidents(pool))
			ir.Post("/", handleCreateIncident(pool))
			ir.Get("/{id}", handleGetIncident(pool))
			ir.Patch("/{id}", handlePatchIncident(pool))
		})

		// Browser live metrics (Connect). Same cookie login as REST; chi CORS
		// / Logger / Recoverer apply. Agents stay on the top-level mux, not here.
		watchPath, watchHandler := newMetricsWatchHandler(pool)
		pr.Handle(watchPath+"*", watchHandler)
	})

	return r
}

func handleHealth(w http.ResponseWriter, r *http.Request, pool *pgxpool.Pool) {
	ctx, cancel := context.WithTimeout(r.Context(), 2*time.Second)
	defer cancel()

	status := map[string]any{"ok": true, "db": "up"}
	if err := pool.Ping(ctx); err != nil {
		status["ok"] = false
		status["db"] = "down"
		w.WriteHeader(http.StatusServiceUnavailable)
	}

	w.Header().Set("Content-Type", "application/json")
	_ = json.NewEncoder(w).Encode(status)
}
