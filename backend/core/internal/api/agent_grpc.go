package api

import (
	"context"
	"errors"
	"log"
	"net/http"

	"connectrpc.com/connect"
	agentv1 "github.com/clickmaster4285/nexus_infrastructure/backend/proto/gen/nexus/agent/v1"
	"github.com/clickmaster4285/nexus_infrastructure/backend/proto/gen/nexus/agent/v1/agentv1connect"
	"github.com/jackc/pgx/v5/pgxpool"
)

// agentService serves nexus.agent.v1.AgentService (gRPC) to host agents.
// It calls the same functions as the REST handlers; only the wire differs.
// Connect (the stream) is still the generated "Unimplemented" stub.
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
