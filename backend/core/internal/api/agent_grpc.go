package api

import (
	"context"
	"errors"
	"io"
	"log"
	"net/http"
	"strings"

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
		default:
			// Batch and Inventory: next piece. Unknown kinds (a newer agent)
			// are ignored, as the contract promises.
		}
	}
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
