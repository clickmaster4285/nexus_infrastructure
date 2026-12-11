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

// Enroll: the same decision as POST /agent/v1/enroll.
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

// Connect: one long-lived stream per agent. The agent is identified once,
// when the stream opens, by "authorization: Bearer <key>" in the request
// headers; never by anything inside a message. Every message counts as a
// sign of life (last_seen_at, throttled to once per 10 s).
func (s *agentService) Connect(ctx context.Context, stream *connect.BidiStream[agentv1.AgentMessage, agentv1.ServerMessage]) error {
	q := sqlc.New(s.pool)
	key, ok := strings.CutPrefix(stream.RequestHeader().Get("Authorization"), "Bearer ")
	if !ok {
		return connect.NewError(connect.CodeUnauthenticated, errAgentUnauthorized)
	}
	id, err := authAgentKey(ctx, q, key)
	if errors.Is(err, errAgentUnauthorized) {
		return connect.NewError(connect.CodeUnauthenticated, errAgentUnauthorized)
	}
	if err != nil {
		// A database problem, not the agent's fault: it keeps its data and retries.
		log.Printf("agent stream: auth: %v", err)
		return connect.NewError(connect.CodeUnavailable, errors.New("try again later"))
	}
	touchAgent(ctx, q, id)

	for {
		msg, err := stream.Receive()
		if errors.Is(err, io.EOF) {
			log.Printf("agent stream: %s closed by the agent", id.AgentID)
			return nil
		}
		if err != nil {
			// Agent gone, message over 1 MiB, or server shutting down.
			log.Printf("agent stream: %s ended: %v", id.AgentID, err)
			return err
		}
		touchAgent(ctx, q, id)

		switch m := msg.GetMsg().(type) {
		case *agentv1.AgentMessage_Hello:
			log.Printf("agent stream: %s connected (resource %s, version %q)",
				id.AgentID, id.ResourceID, cleanString(m.Hello.GetVersion(), maxStringLen))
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
		case *agentv1.AgentMessage_Inventory:
			// Same fields as PUT /agent/v1/inventory. No ack: a lost update is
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

// storeBatch validates and stores one batch, like POST /agent/v1/metrics.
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
