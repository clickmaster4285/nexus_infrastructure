package wire

import (
	agentv1 "github.com/clickmaster4285/nexus_infrastructure/backend/proto/gen/nexus/agent/v1"
)

// The buffer keeps samples as JSON (the types above). These conversions are
// the only place where protobuf types meet them: at the gRPC client's edge.

// SampleToProto converts one sample. TimeMs is whole Unix milliseconds, so a
// resend of the same buffered line carries exactly the same value and the
// core skips it as a duplicate.
func SampleToProto(s Sample) *agentv1.Sample {
	values := make([]*agentv1.Value, len(s.Values))
	for i, v := range s.Values {
		values[i] = &agentv1.Value{Name: v.Name, Device: v.Device, Value: v.Value}
	}
	return &agentv1.Sample{TimeMs: s.Time.UnixMilli(), Values: values}
}

func InventoryToProto(v Inventory) *agentv1.Inventory {
	disks := make([]*agentv1.Disk, len(v.Disks))
	for i, d := range v.Disks {
		disks[i] = &agentv1.Disk{Mount: d.Mount, TotalBytes: d.TotalBytes}
	}
	return &agentv1.Inventory{
		Hostname:     v.Hostname,
		Os:           v.OS,
		Kernel:       v.Kernel,
		CpuModel:     v.CPUModel,
		CpuCores:     int32(v.CPUCores),
		MemoryBytes:  v.MemoryBytes,
		PrimaryIp:    v.PrimaryIP,
		Ips:          v.IPs,
		Macs:         v.MACs,
		Disks:        disks,
		Vendor:       v.Vendor,
		Model:        v.Model,
		AgentVersion: v.AgentVersion,
	}
}

func EnrollToProto(r EnrollRequest) *agentv1.EnrollRequest {
	return &agentv1.EnrollRequest{
		Token:     r.Token,
		MachineId: r.MachineID,
		AgentKey:  r.AgentKey,
		Version:   r.Version,
		Inventory: InventoryToProto(r.Inventory),
	}
}

func EnrollFromProto(r *agentv1.EnrollResponse) EnrollResponse {
	return EnrollResponse{
		AgentID:         r.GetAgentId(),
		AgentKey:        r.GetAgentKey(),
		ResourceID:      r.GetResourceId(),
		IntervalSeconds: int(r.GetIntervalSeconds()),
	}
}
