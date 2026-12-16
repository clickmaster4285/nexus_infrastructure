package api

import (
	"context"
	"errors"
	"log"
	"net/http"
	"time"

	"connectrpc.com/connect"
	"github.com/clickmaster4285/nexus_infrastructure/backend/core/internal/db/sqlc"
	metricsv1 "github.com/clickmaster4285/nexus_infrastructure/backend/proto/gen/nexus/metrics/v1"
	"github.com/clickmaster4285/nexus_infrastructure/backend/proto/gen/nexus/metrics/v1/metricsv1connect"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgtype"
	"github.com/jackc/pgx/v5/pgxpool"
)

// metricsWatchService serves nexus.metrics.v1.MetricsService to browsers.
type metricsWatchService struct {
	metricsv1connect.UnimplementedMetricsServiceHandler
	pool *pgxpool.Pool
}

type watchResponseWriterKey struct{}

// How long a single stream.Send may block before we give up on a stalled client.
// Var so scratch tests can shorten it.
var watchSendTimeout = 10 * time.Second

// newMetricsWatchHandler returns the Connect path prefix and handler for
// WatchMetrics. Mount it behind requireAuth (same cookie login as REST).
// The wrapper stashes the ResponseWriter so sends can use a write deadline.
func newMetricsWatchHandler(pool *pgxpool.Pool) (string, http.Handler) {
	path, inner := metricsv1connect.NewMetricsServiceHandler(&metricsWatchService{pool: pool},
		connect.WithRecover(func(_ context.Context, spec connect.Spec, _ http.Header, p any) error {
			log.Printf("metrics watch: panic in %s: %v", spec.Procedure, p)
			return connect.NewError(connect.CodeInternal, errors.New("internal error"))
		}),
	)
	return path, http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		ctx := context.WithValue(r.Context(), watchResponseWriterKey{}, w)
		inner.ServeHTTP(w, r.WithContext(ctx))
	})
}

// sendWatch sends msg with a write deadline so a stalled browser cannot pin
// this handler inside stream.Send after the hub already dropped it.
func sendWatch(
	ctx context.Context,
	stream *connect.ServerStream[metricsv1.WatchMetricsResponse],
	msg *metricsv1.WatchMetricsResponse,
) error {
	if w, ok := ctx.Value(watchResponseWriterKey{}).(http.ResponseWriter); ok {
		rc := http.NewResponseController(w)
		_ = rc.SetWriteDeadline(time.Now().Add(watchSendTimeout))
		defer func() { _ = rc.SetWriteDeadline(time.Time{}) }() // clear
	}
	return stream.Send(msg)
}

// WatchMetrics: one long-lived stream per browser tab for one resource.
// First message is an empty heartbeat so the UI knows the stream is up.
// Later messages are stored batches (live=false) or 2 s live samples (Task 3).
func (s *metricsWatchService) WatchMetrics(
	ctx context.Context,
	req *connect.Request[metricsv1.WatchMetricsRequest],
	stream *connect.ServerStream[metricsv1.WatchMetricsResponse],
) error {
	q := sqlc.New(s.pool)

	var id pgtype.UUID
	if err := id.Scan(req.Msg.GetResourceId()); err != nil {
		return connect.NewError(connect.CodeInvalidArgument, errors.New("invalid resource_id"))
	}
	if _, err := q.GetResource(ctx, id); err != nil {
		if errors.Is(err, pgx.ErrNoRows) {
			return connect.NewError(connect.CodeNotFound, errors.New("resource not found"))
		}
		return connect.NewError(connect.CodeInternal, errors.New("could not load resource"))
	}

	rid := id.String()
	events, dropped, cancel := metricWatchers.subscribe(rid, req.Msg.GetLive())
	defer cancel()

	// Immediate heartbeat: browser knows the door is open.
	if err := sendWatch(ctx, stream, &metricsv1.WatchMetricsResponse{}); err != nil {
		return err
	}

	heartbeat := time.NewTicker(watchHeartbeatEvery)
	defer heartbeat.Stop()
	recheck := time.NewTicker(watchSessionRecheckEvery)
	defer recheck.Stop()

	// Keep the original headers so we can re-check the session cookie later
	// without a full HTTP request (logout in another tab must end this stream).
	headers := req.Header().Clone()

	for {
		select {
		case <-ctx.Done():
			return nil
		case <-dropped:
			return connect.NewError(connect.CodeResourceExhausted, errors.New("watcher fell behind"))
		case ev := <-events:
			if err := sendWatch(ctx, stream, &metricsv1.WatchMetricsResponse{
				Samples: ev.samples,
				Live:    ev.live,
			}); err != nil {
				return err
			}
		case <-heartbeat.C:
			if err := sendWatch(ctx, stream, &metricsv1.WatchMetricsResponse{}); err != nil {
				return err
			}
		case <-recheck.C:
			if _, err := sessionUserFromHeader(ctx, q, headers); err != nil {
				// Real logout / expired session → stop forever (browser stays off).
				// Transient DB errors → Unavailable so the client reconnects.
				if errors.Is(err, errUnauthorized) {
					return connect.NewError(connect.CodeUnauthenticated, errors.New("unauthorized"))
				}
				log.Printf("metrics watch: session recheck: %v", err)
				return connect.NewError(connect.CodeUnavailable, errors.New("session recheck failed"))
			}
		}
	}
}
