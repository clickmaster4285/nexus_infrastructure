package api

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"log"
	"net/http"
	"regexp"
	"strings"
	"time"

	"github.com/clickmaster4285/nexus_infrastructure/backend/core/internal/db/sqlc"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgtype"
	"github.com/jackc/pgx/v5/pgxpool"
)

const (
	agentBodyLimit       = 1 << 20 // 1 MB
	agentIntervalSeconds = 15
)

var machineIDPattern = regexp.MustCompile(`^[a-f0-9]{32}$`)

type enrollRequest struct {
	Token     string         `json:"token"`
	MachineID string         `json:"machineId"`
	AgentKey  string         `json:"agentKey"`
	Version   string         `json:"version"`
	Inventory agentInventory `json:"inventory"`
}

type enrollResponse struct {
	AgentID         string `json:"agentId"`
	AgentKey        string `json:"agentKey"`
	ResourceID      string `json:"resourceId"`
	IntervalSeconds int    `json:"intervalSeconds"`
}

// enrollError is a decision that ends the enrollment with a client-facing
// status. Returning it from the transaction rolls everything back.
type enrollError struct {
	status int
	msg    string
}

func (e *enrollError) Error() string { return e.msg }

func enrollFail(status int, msg string) error { return &enrollError{status: status, msg: msg} }

var errBadEnrollToken = enrollFail(http.StatusUnauthorized, "invalid or expired enrollment token")

// POST /agent/v1/enroll: a host agent trades an enrollment token for its own
// key. The rule it enforces: no host may take over another host's resource.
// A machine already enrolled elsewhere keeps its resource unless it proves
// itself with its old key (or re-enrolls at the same site, which sends the
// resource back to pending for a person to look at).
func handleAgentEnroll(pool *pgxpool.Pool) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		r.Body = http.MaxBytesReader(w, r.Body, agentBodyLimit)
		var body enrollRequest
		if err := json.NewDecoder(r.Body).Decode(&body); err != nil {
			var tooBig *http.MaxBytesError
			if errors.As(err, &tooBig) {
				http.Error(w, "request body too large", http.StatusRequestEntityTooLarge)
				return
			}
			http.Error(w, "invalid JSON body", http.StatusBadRequest)
			return
		}
		out, err := enroll(r.Context(), pool, body)
		if err != nil {
			var ee *enrollError
			if errors.As(err, &ee) {
				http.Error(w, ee.msg, ee.status)
				return
			}
			log.Printf("agent enroll: %v", err)
			http.Error(w, "could not enroll agent", http.StatusInternalServerError)
			return
		}
		writeJSON(w, http.StatusOK, out)
	}
}

// enroll checks the request, mints a key and runs enrollInTx in one
// transaction. Shared by REST and gRPC. Every client-facing decision is an
// *enrollError (with its HTTP status); any other error is internal.
func enroll(ctx context.Context, pool *pgxpool.Pool, body enrollRequest) (enrollResponse, error) {
	if !machineIDPattern.MatchString(body.MachineID) {
		return enrollResponse{}, enrollFail(http.StatusBadRequest, "machineId must be 32 lowercase hex characters")
	}
	if body.Token == "" {
		return enrollResponse{}, errBadEnrollToken
	}
	body.Version = cleanString(strings.TrimSpace(body.Version), maxStringLen)
	if body.Inventory.AgentVersion == "" {
		body.Inventory.AgentVersion = body.Version
	}

	rawKey, keyHash, err := newAgentKey()
	if err != nil {
		return enrollResponse{}, fmt.Errorf("new key: %w", err)
	}

	var out enrollResponse
	err = pgx.BeginFunc(ctx, pool, func(tx pgx.Tx) error {
		agent, resourceID, err := enrollInTx(ctx, sqlc.New(tx), body, keyHash)
		if err != nil {
			return err
		}
		out = enrollResponse{
			AgentID:         agent.ID.String(),
			AgentKey:        rawKey,
			ResourceID:      resourceID.String(),
			IntervalSeconds: agentIntervalSeconds,
		}
		return nil
	})
	var ee *enrollError
	if err != nil && !errors.As(err, &ee) && isUniqueViolation(err) {
		return enrollResponse{}, enrollFail(http.StatusConflict, "this machine is already enrolled")
	}
	if err != nil {
		return enrollResponse{}, err
	}
	// Committed: the resource's old key was revoked in the transaction, so a
	// stream still open with it ends now. The new key isn't connected yet.
	agentStreams.closeResource(out.ResourceID)
	return out, nil
}

// enrollInTx runs the whole decision, in the order of the Phase 3 plan.
func enrollInTx(ctx context.Context, q *sqlc.Queries, body enrollRequest, keyHash string) (sqlc.Agent, pgtype.UUID, error) {
	// 1. The token.
	tok, err := q.GetEnrollmentTokenByHash(ctx, hashToken(body.Token))
	if errors.Is(err, pgx.ErrNoRows) {
		return sqlc.Agent{}, pgtype.UUID{}, errBadEnrollToken
	}
	if err != nil {
		return sqlc.Agent{}, pgtype.UUID{}, err
	}
	attach := tok.ResourceID.Valid
	if tok.RevokedAt.Valid || !tok.ExpiresAt.Time.After(time.Now()) || (attach && tok.Uses > 0) {
		// An attach token is single-use: once spent it is as dead as an expired one.
		return sqlc.Agent{}, pgtype.UUID{}, errBadEnrollToken
	}

	// 2. Is this machine already a live resource?
	externalID := "machine:" + body.MachineID
	existing, err := q.GetLiveResourceByExternalID(ctx, pgtype.Text{String: externalID, Valid: true})
	hasExisting := err == nil
	if err != nil && !errors.Is(err, pgx.ErrNoRows) {
		return sqlc.Agent{}, pgtype.UUID{}, err
	}

	hostname, ip, attrs := body.Inventory.fields()
	claim := func(id, siteID pgtype.UUID, resetPending bool) (pgtype.UUID, error) {
		res, err := q.ClaimResourceForAgent(ctx, sqlc.ClaimResourceForAgentParams{
			ExternalID:   externalID,
			Hostname:     hostname,
			Ip:           ip,
			Attrs:        attrs,
			ResetPending: resetPending,
			ID:           id,
			SiteID:       siteID,
		})
		if errors.Is(err, pgx.ErrNoRows) {
			// Deleted or moved between our checks and the update.
			return pgtype.UUID{}, enrollFail(http.StatusConflict, "the resource changed during enrollment, try again")
		}
		return res.ID, err
	}

	var resourceID pgtype.UUID
	switch {
	case attach:
		// 3. Attach token: adopt exactly the resource the token names.
		if hasExisting && existing.ID != tok.ResourceID {
			return sqlc.Agent{}, pgtype.UUID{}, enrollFail(http.StatusConflict,
				"this machine is already enrolled as "+existing.Name)
		}
		target, err := q.GetResource(ctx, tok.ResourceID)
		if errors.Is(err, pgx.ErrNoRows) {
			return sqlc.Agent{}, pgtype.UUID{}, enrollFail(http.StatusConflict, "the server this token was made for no longer exists")
		}
		if err != nil {
			return sqlc.Agent{}, pgtype.UUID{}, err
		}
		if target.Kind != "server" || target.SiteID != tok.SiteID {
			return sqlc.Agent{}, pgtype.UUID{}, enrollFail(http.StatusConflict, "the token's resource is not a server at the token's site")
		}
		if !hasExisting {
			_, err := q.GetLiveAgentForResource(ctx, target.ID)
			if err == nil {
				return sqlc.Agent{}, pgtype.UUID{}, enrollFail(http.StatusConflict,
					target.Name+" already has an enrolled agent")
			}
			if !errors.Is(err, pgx.ErrNoRows) {
				return sqlc.Agent{}, pgtype.UUID{}, err
			}
		}
		if resourceID, err = claim(target.ID, tok.SiteID, false); err != nil {
			return sqlc.Agent{}, pgtype.UUID{}, err
		}

	case hasExisting:
		// 4. Plain token, machine already known.
		if existing.Kind != "server" {
			return sqlc.Agent{}, pgtype.UUID{}, enrollFail(http.StatusConflict,
				"this machine id belongs to "+existing.Name+", which is not a server")
		}
		proven := false
		if body.AgentKey != "" {
			live, err := q.GetLiveAgentByKeyHash(ctx, hashToken(body.AgentKey))
			if err != nil && !errors.Is(err, pgx.ErrNoRows) {
				return sqlc.Agent{}, pgtype.UUID{}, err
			}
			proven = err == nil && live.ResourceID == existing.ID
		}
		switch {
		case proven:
			// Proof → reuse and keep the status. The resource never moves sites,
			// so the guard uses its own site, not the token's.
			resourceID, err = claim(existing.ID, existing.SiteID, false)
		case existing.SiteID == tok.SiteID:
			// Same site, no proof (reinstall, lost key): reuse, but a person
			// must approve it again.
			resourceID, err = claim(existing.ID, tok.SiteID, true)
		default:
			code := "another site"
			if site, serr := q.GetSite(ctx, existing.SiteID); serr == nil {
				code = site.Code
			} else if !errors.Is(serr, pgx.ErrNoRows) {
				return sqlc.Agent{}, pgtype.UUID{}, serr
			}
			return sqlc.Agent{}, pgtype.UUID{}, enrollFail(http.StatusConflict,
				"this machine is already enrolled at "+code)
		}
		if err != nil {
			return sqlc.Agent{}, pgtype.UUID{}, err
		}

	default:
		// 5. A new machine: a pending server at the token's site.
		res, err := q.CreateAgentResource(ctx, sqlc.CreateAgentResourceParams{
			Hostname:   hostname,
			Ip:         ip,
			ExternalID: externalID,
			Attrs:      attrs,
			SiteID:     tok.SiteID,
		})
		if errors.Is(err, pgx.ErrNoRows) { // site deleted
			return sqlc.Agent{}, pgtype.UUID{}, errBadEnrollToken
		}
		if err != nil {
			return sqlc.Agent{}, pgtype.UUID{}, err
		}
		resourceID = res.ID
	}

	// 6. One live key per resource: the new one replaces any old one.
	if err := q.RevokeLiveAgentsForResource(ctx, resourceID); err != nil {
		return sqlc.Agent{}, pgtype.UUID{}, err
	}
	agent, err := q.CreateAgent(ctx, sqlc.CreateAgentParams{
		ResourceID:  resourceID,
		KeyHash:     keyHash,
		MachineID:   body.MachineID,
		Version:     body.Version,
		EnrolledVia: tok.ID,
	})
	if err != nil {
		return sqlc.Agent{}, pgtype.UUID{}, err
	}

	// 7. Spend the token last; 0 rows means a parallel enroll spent an attach
	// token, or it expired/was revoked meanwhile. The error rolls back.
	n, err := q.SpendEnrollmentToken(ctx, tok.ID)
	if err != nil {
		return sqlc.Agent{}, pgtype.UUID{}, err
	}
	if n == 0 {
		return sqlc.Agent{}, pgtype.UUID{}, errBadEnrollToken
	}
	return agent, resourceID, nil
}
