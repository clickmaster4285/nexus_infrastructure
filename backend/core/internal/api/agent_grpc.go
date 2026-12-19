package api

import (
	"context"
	"errors"
	"io"
	"log"
	"net/http"
	"strings"
	"time"

	"connectrpc.com/connect"
	"github.com/clickmaster4285/nexus_infrastructure/backend/core/internal/db/sqlc"
	agentv1 "github.com/clickmaster4285/nexus_infrastructure/backend/proto/gen/nexus/agent/v1"
	"github.com/clickmaster4285/nexus_infrastructure/backend/proto/gen/nexus/agent/v1/agentv1connect"
	"github.com/jackc/pgx/v5/pgxpool"
)

// agentService serves nexus.agent.v1.AgentService (gRPC) to host agents.
// It calls the same functions as the REST handlers; only the wire differs.
type agentService struct {
	agentv1connect.UnimplementedAgentServiceHandler
	pool *pgxpool.Pool
}

// newAgentServiceHandler returns the path prefix ("/nexus.agent.v1.AgentService/")
// and its handler. Messages over 1 MiB are refused (ResourceExhausted).
func newAgentServiceHandler(pool *pgxpool.Pool) (string, http.Handler) {
	return agentv1connect.NewAgentServiceHandler(&agentService{pool: pool},
		connect.WithReadMaxBytes(agentBodyLimit),
		connect.WithRecover(func(_ context.Context, spec connect.Spec, _ http.Header, p any) error {
			log.Printf("agent grpc: panic in %s: %v", spec.Procedure, p)
			return connect.NewError(connect.CodeInternal, errors.New("internal error"))
		}),
	)
}

// Enroll: the decision tree is in enroll (agent_enroll.go).
func (s *agentService) Enroll(ctx context.Context, req *connect.Request[agentv1.EnrollRequest]) (*connect.Response[agentv1.EnrollResponse], error) {
	m := req.Msg
	out, err := enroll(ctx, s.pool, enrollRequest{
		Token:     m.GetToken(),
		MachineID: m.GetMachineId(),
		AgentKey:  m.GetAgentKey(),
		Version:   m.GetVersion(),
		Inventory: inventoryFromProto(m.GetInventory()),
	})
	if err != nil {
		return nil, enrollConnectError(err)
	}
	return connect.NewResponse(&agentv1.EnrollResponse{
		AgentId:         out.AgentID,
		AgentKey:        out.AgentKey,
		ResourceId:      out.ResourceID,
		IntervalSeconds: int32(out.IntervalSeconds),
	}), nil
}

// agentRecheckEvery: how often an open stream checks its key in the DB again.
// A var so the scratch tests can shorten it.
var agentRecheckEvery = 60 * time.Second

// Connect: one long-lived stream per agent. The agent is identified once,
// when the stream opens, by "authorization: Bearer <key>" in the request
// headers; never by anything inside a message. Every message counts as a
// sign of life (last_seen_at, throttled to once per 10 s).
func (s *agentService) Connect(ctx context.Context, stream *connect.BidiStream[agentv1.AgentMessage, agentv1.ServerMessage]) error {
	q := sqlc.New(s.pool)
	key, ok := strings.CutPrefix(stream.RequestHeader().Get("Authorization"), "Bearer ")
	if !ok {
		key = "" // not a Bearer header: authAgentKey refuses an empty key
	}
	id, err := streamAuth(ctx, q, key)
	if err != nil {
		return err
	}

	// From here a revoke, delete or re-enroll fires `closed`. Checking the key
	// once more after registering closes the gap where a revoke lands between
	// the first check and register (it would otherwise wait for the recheck).
	rid := id.ResourceID.String()
	closed, liveChanged, detailChanged, unregister := agentStreams.register(rid)
	defer unregister()
	if _, err := streamAuth(ctx, q, key); err != nil {
		return err
	}
	touchAgent(ctx, q, id)

	liveOn := false
	sendLive := func() error {
		if metricWatchers.liveWanted(rid) {
			if err := stream.Send(&agentv1.ServerMessage{Msg: &agentv1.ServerMessage_SetLive{
				SetLive: &agentv1.SetLive{
					IntervalSeconds: liveIntervalSeconds,
					TtlSeconds:      liveTTLSeconds,
				},
			}}); err != nil {
				return err
			}
			if !liveOn {
				log.Printf("agent stream: %s live on (every 2s)", id.AgentID)
				liveOn = true
			}
			return nil
		}
		if liveOn {
			if err := stream.Send(&agentv1.ServerMessage{Msg: &agentv1.ServerMessage_SetLive{
				SetLive: &agentv1.SetLive{}, // interval 0 = stop
			}}); err != nil {
				return err
			}
			log.Printf("agent stream: %s live off", id.AgentID)
			liveOn = false
		}
		return nil
	}

	detailOn := false
	sendDetail := func() error {
		if troubleState.Wanted(rid) {
			if err := stream.Send(&agentv1.ServerMessage{Msg: &agentv1.ServerMessage_SetStoreDetail{
				SetStoreDetail: &agentv1.SetStoreDetail{
					IntervalSeconds: troubleDetailIntervalSeconds,
					TtlSeconds:      troubleDetailTTLSeconds,
				},
			}}); err != nil {
				return err
			}
			if !detailOn {
				log.Printf("agent stream: %s store detail on (every %ds)", id.AgentID, troubleDetailIntervalSeconds)
				detailOn = true
			}
			// Count this renew window toward the hourly cap.
			troubleState.Credit(rid, int(troubleDetailRenewEvery/time.Second))
			return nil
		}
		if detailOn {
			if err := stream.Send(&agentv1.ServerMessage{Msg: &agentv1.ServerMessage_SetStoreDetail{
				SetStoreDetail: &agentv1.SetStoreDetail{}, // interval 0 = stop
			}}); err != nil {
				return err
			}
			log.Printf("agent stream: %s store detail off", id.AgentID)
			detailOn = false
		}
		return nil
	}

	// Right after register: a watcher may already be open (agent reconnect).
	if err := sendLive(); err != nil {
		log.Printf("agent stream: %s ended while sending SetLive: %v", id.AgentID, err)
		return err
	}

	if err := sendDetail(); err != nil {
		log.Printf("agent stream: %s ended while sending SetStoreDetail: %v", id.AgentID, err)
		return err
	}

	// Receive blocks, so it runs in its own goroutine and the loop below can
	// wait for a message and the hub's signal at the same time. When Connect
	// returns, the request ends, Receive fails and the goroutine exits.
	msgs := make(chan *agentv1.AgentMessage)
	recvErr := make(chan error, 1)
	go func() {
		for {
			msg, err := stream.Receive()
			if err != nil {
				recvErr <- err
				return
			}
			select {
			case msgs <- msg:
			case <-ctx.Done():
				return
			}
		}
	}()

	// The hub only hears about revokes made by this process. The recheck
	// catches the rest (a revoke straight in SQL, another core instance).
	recheck := time.NewTicker(agentRecheckEvery)
	defer recheck.Stop()
	liveRenew := time.NewTicker(liveRenewEvery)
	defer liveRenew.Stop()
	detailRenew := time.NewTicker(troubleDetailRenewEvery)
	defer detailRenew.Stop()

	var lastLiveBadLog time.Time

	for {
		var msg *agentv1.AgentMessage
		select {
		case <-closed:
			return streamRevoked(id)
		case <-liveChanged:
			if err := sendLive(); err != nil {
				log.Printf("agent stream: %s ended while sending SetLive: %v", id.AgentID, err)
				return err
			}
			continue
		case <-liveRenew.C:
			if !liveOn {
				continue
			}
			if err := sendLive(); err != nil {
				log.Printf("agent stream: %s ended while renewing SetLive: %v", id.AgentID, err)
				return err
			}
			continue
		case <-detailChanged:
			if err := sendDetail(); err != nil {
				log.Printf("agent stream: %s ended while sending SetStoreDetail: %v", id.AgentID, err)
				return err
			}
			continue
		case <-detailRenew.C:
			if !detailOn {
				continue
			}
			if err := sendDetail(); err != nil {
				log.Printf("agent stream: %s ended while renewing SetStoreDetail: %v", id.AgentID, err)
				return err
			}
			continue
		case <-recheck.C:
			_, err := authAgentKey(ctx, q, key)
			if errors.Is(err, errAgentUnauthorized) {
				return streamRevoked(id)
			}
			if err != nil {
				// The DB is down, not the key: keep the stream, the next recheck decides.
				log.Printf("agent stream: %s recheck: %v", id.AgentID, err)
			}
			continue
		case err := <-recvErr:
			if errors.Is(err, io.EOF) {
				log.Printf("agent stream: %s closed by the agent", id.AgentID)
				return nil
			}
			// Agent gone, message over 1 MiB, or server shutting down.
			log.Printf("agent stream: %s ended: %v", id.AgentID, err)
			return err
		case msg = <-msgs:
		}
		// A message and the signal can be ready together; the signal wins,
		// so nothing is stored after a revoke.
		select {
		case <-closed:
			return streamRevoked(id)
		default:
		}
		touchAgent(ctx, q, id)

		switch m := msg.GetMsg().(type) {
		case *agentv1.AgentMessage_Hello:
			version := cleanString(strings.TrimSpace(m.Hello.GetVersion()), maxStringLen)
			log.Printf("agent stream: %s connected (resource %s, version %q)",
				id.AgentID, id.ResourceID, version)
			// Keep agents.version current after an in-place upgrade. A failure
			// is only logged: the stream doesn't depend on it.
			if version != "" {
				if err := q.UpdateAgentVersion(ctx, sqlc.UpdateAgentVersionParams{AgentID: id.AgentID, Version: version}); err != nil {
					log.Printf("agent stream: %s version: %v", id.AgentID, err)
				}
			}
			// After Hello (and if the agent never sends Hello, register already did).
			if err := sendLive(); err != nil {
				log.Printf("agent stream: %s ended while sending SetLive: %v", id.AgentID, err)
				return err
			}
			
			if err := sendDetail(); err != nil {
				log.Printf("agent stream: %s ended while sending SetStoreDetail: %v", id.AgentID, err)
				return err
			}

		case *agentv1.AgentMessage_Batch:
			ack, err := storeBatch(ctx, q, id, m.Batch)
			if err != nil {
				// Not stored: end the stream without an Ack. The agent keeps
				// the batch and resends it after reconnecting.
				log.Printf("agent stream: %s batch %d: %v", id.AgentID, m.Batch.GetSeq(), err)
				return connect.NewError(connect.CodeUnavailable, errors.New("could not store metrics"))
			}
			if err := stream.Send(&agentv1.ServerMessage{Msg: &agentv1.ServerMessage_Ack{Ack: ack}}); err != nil {
				log.Printf("agent stream: %s ended while sending ack %d: %v", id.AgentID, ack.GetSeq(), err)
				return err
			}
			// Fan out to open browser watches (live=false = stored 15 s batch).
			// Rejected batches were not stored — don't show them either.
			if !ack.GetRejected() {
				metricWatchers.publish(rid, watchEvent{
					samples: toWatchSamples(m.Batch.GetSamples()),
					live:    false,
				})
			}
		case *agentv1.AgentMessage_LiveSample:
			// 2 s samples for watching browsers only: never ack, never store.
			samples := protoSamplesToMetric(m.LiveSample.GetSamples())
			if err := validateSamples(samples); err != nil {
				if time.Since(lastLiveBadLog) >= time.Minute {
					log.Printf("agent stream: %s live sample rejected: %v", id.AgentID, err)
					lastLiveBadLog = time.Now()
				}
				continue
			}
			// Same time window as stored ingest so a skewed host clock cannot
			// paint the live chart; log so ops can tell "clock wrong" from "no data".
			kept, dropped := samplesInTimeWindow(samples, time.Now())
			if dropped > 0 && time.Since(lastLiveBadLog) >= time.Minute {
				log.Printf("agent stream: %s live sample dropped: time outside window (%d values; fix host clock/NTP)",
					id.AgentID, dropped)
				lastLiveBadLog = time.Now()
			}
			if len(kept) == 0 {
				continue
			}
			metricWatchers.publish(rid, watchEvent{
				samples: metricSamplesToWatch(kept),
				live:    true,
			})
		case *agentv1.AgentMessage_Inventory:
			// Agent-owned fields only (see agentInventory.fields). No ack: a lost update is
			// simply sent again with the next one.
			hostname, ip, attrs := inventoryFromProto(m.Inventory).fields()
			if err := q.UpdateResourceInventory(ctx, sqlc.UpdateResourceInventoryParams{
				Hostname: hostname, Ip: ip, Attrs: attrs, ID: id.ResourceID,
			}); err != nil {
				log.Printf("agent stream: %s inventory: %v", id.AgentID, err)
			}
		default:
			// An unknown kind (a newer agent): ignored, as the contract promises.
		}
	}
}

// protoSamplesToMetric copies wire samples into the shape validateSamples expects.
func protoSamplesToMetric(samples []*agentv1.Sample) []metricSample {
	out := make([]metricSample, 0, len(samples))
	for _, s := range samples {
		if s == nil {
			continue
		}
		values := make([]metricValue, 0, len(s.GetValues()))
		for _, v := range s.GetValues() {
			if v == nil {
				continue
			}
			values = append(values, metricValue{Name: v.GetName(), Device: v.GetDevice(), Value: v.GetValue()})
		}
		out = append(out, metricSample{Time: time.UnixMilli(s.GetTimeMs()), Values: values})
	}
	return out
}

// streamAuth checks the stream's key: Unauthenticated for a bad, revoked or
// deleted one, Unavailable for a database problem (the agent keeps its data
// and retries).
func streamAuth(ctx context.Context, q *sqlc.Queries, key string) (agentIdentity, error) {
	id, err := authAgentKey(ctx, q, key)
	if errors.Is(err, errAgentUnauthorized) {
		return agentIdentity{}, connect.NewError(connect.CodeUnauthenticated, errAgentUnauthorized)
	}
	if err != nil {
		log.Printf("agent stream: auth: %v", err)
		return agentIdentity{}, connect.NewError(connect.CodeUnavailable, errors.New("try again later"))
	}
	return id, nil
}

// streamRevoked ends a stream whose key stopped being valid while it was open.
func streamRevoked(id agentIdentity) error {
	log.Printf("agent stream: %s closed: key revoked, resource deleted or agent re-enrolled", id.AgentID)
	return connect.NewError(connect.CodeUnauthenticated, errors.New("agent key revoked"))
}

// storeBatch validates and stores one batch. Points that already exist (a
// resend after a lost ack) are skipped and counted as duplicates.
// An invalid batch gives Ack{rejected, reason}: the agent drops it and never
// resends it. err means a database failure (nothing acked, agent resends).
func storeBatch(ctx context.Context, q *sqlc.Queries, id agentIdentity, b *agentv1.Batch) (*agentv1.Ack, error) {
	samples := make([]metricSample, 0, len(b.GetSamples()))
	for _, s := range b.GetSamples() {
		values := make([]metricValue, 0, len(s.GetValues()))
		for _, v := range s.GetValues() {
			values = append(values, metricValue{Name: v.GetName(), Device: v.GetDevice(), Value: v.GetValue()})
		}
		samples = append(samples, metricSample{Time: time.UnixMilli(s.GetTimeMs()), Values: values})
	}
	if err := validateSamples(samples); err != nil {
		return &agentv1.Ack{Seq: b.GetSeq(), Rejected: true, Reason: err.Error()}, nil
	}
	accepted, duplicates, dropped, err := ingestSamples(ctx, q, id.ResourceID, samples, time.Now())
	if err != nil {
		return nil, err
	}
	// Counts fit: validateSamples allows at most maxMetricValues per batch.
	return &agentv1.Ack{
		Seq:        b.GetSeq(),
		Accepted:   uint32(accepted),
		Duplicates: uint32(duplicates),
		Dropped:    uint32(dropped),
	}, nil
}

// enrollConnectError maps enroll's errors to gRPC codes, keeping the same
// message text as the REST answer.
func enrollConnectError(err error) error {
	var ee *enrollError
	if !errors.As(err, &ee) {
		log.Printf("agent enroll (grpc): %v", err)
		return connect.NewError(connect.CodeInternal, errors.New("could not enroll agent"))
	}
	code := connect.CodeInternal
	switch ee.status {
	case http.StatusBadRequest:
		code = connect.CodeInvalidArgument
	case http.StatusUnauthorized:
		code = connect.CodeUnauthenticated
	case http.StatusConflict:
		code = connect.CodeAlreadyExists
	}
	return connect.NewError(code, errors.New(ee.msg))
}

// inventoryFromProto converts the wire inventory; nil gives an empty one.
// Cleaning and limits happen later in agentInventory.fields().
func inventoryFromProto(p *agentv1.Inventory) agentInventory {
	disks := make([]agentDisk, 0, len(p.GetDisks()))
	for _, d := range p.GetDisks() {
		disks = append(disks, agentDisk{Mount: d.GetMount(), TotalBytes: d.GetTotalBytes()})
	}
	return agentInventory{
		Hostname:     p.GetHostname(),
		OS:           p.GetOs(),
		Kernel:       p.GetKernel(),
		CPUModel:     p.GetCpuModel(),
		CPUCores:     int(p.GetCpuCores()),
		MemoryBytes:  p.GetMemoryBytes(),
		PrimaryIP:    p.GetPrimaryIp(),
		IPs:          p.GetIps(),
		MACs:         p.GetMacs(),
		Disks:        disks,
		Vendor:       p.GetVendor(),
		Model:        p.GetModel(),
		AgentVersion: p.GetAgentVersion(),
	}
}
