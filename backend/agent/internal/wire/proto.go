package wire

import (
	"strings"

	agentv1 "github.com/clickmaster4285/nexus_infrastructure/backend/proto/gen/nexus/agent/v1"
)

// The buffer keeps samples as JSON (the types above). These conversions are
// the only place where protobuf types meet them: at the gRPC client's edge.
//
// Every string goes through toUTF8: protobuf refuses to encode a string that
// isn't valid UTF-8, and Linux allows any bytes in hostnames, mount points
// and firmware (DMI) strings. One bad byte would fail every inventory send,
// so nothing would ever be sent. Bad bytes become U+FFFD, as JSON did.

func toUTF8(s string) string { return strings.ToValidUTF8(s, "\uFFFD") }

func toUTF8List(in []string) []string {
	out := make([]string, len(in))
	for i, s := range in {
		out[i] = toUTF8(s)
	}
	return out
}

// SampleToProto converts one sample. TimeMs is whole Unix milliseconds, so a
// resend of the same buffered line carries exactly the same value and the
// core skips it as a duplicate.
func SampleToProto(s Sample) *agentv1.Sample {
	values := make([]*agentv1.Value, len(s.Values))
	for i, v := range s.Values {
		values[i] = &agentv1.Value{Name: toUTF8(v.Name), Device: toUTF8(v.Device), Value: v.Value}
	}
	return &agentv1.Sample{TimeMs: s.Time.UnixMilli(), Values: values}
}

// LiveToProto wraps samples as a LiveSample message for the core (Task 4).
// No seq, never acked, never buffered — values still go through toUTF8.
func LiveToProto(samples []Sample) *agentv1.AgentMessage {
	ps := make([]*agentv1.Sample, len(samples))
	for i, s := range samples {
		ps[i] = SampleToProto(s)
	}
	return &agentv1.AgentMessage{Msg: &agentv1.AgentMessage_LiveSample{
		LiveSample: &agentv1.LiveSample{Samples: ps},
	}}
}

func InventoryToProto(v Inventory) *agentv1.Inventory {
	disks := make([]*agentv1.Disk, len(v.Disks))
	for i, d := range v.Disks {
		disks[i] = &agentv1.Disk{Mount: toUTF8(d.Mount), TotalBytes: d.TotalBytes}
	}
	return &agentv1.Inventory{
		Hostname:     toUTF8(v.Hostname),
		Os:           toUTF8(v.OS),
		Kernel:       toUTF8(v.Kernel),
		CpuModel:     toUTF8(v.CPUModel),
		CpuCores:     int32(v.CPUCores),
		MemoryBytes:  v.MemoryBytes,
		PrimaryIp:    toUTF8(v.PrimaryIP),
		Ips:          toUTF8List(v.IPs),
		Macs:         toUTF8List(v.MACs),
		Disks:        disks,
		Vendor:       toUTF8(v.Vendor),
		Model:        toUTF8(v.Model),
		AgentVersion: toUTF8(v.AgentVersion),
	}
}

func EnrollToProto(r EnrollRequest) *agentv1.EnrollRequest {
	return &agentv1.EnrollRequest{
		Token:     toUTF8(r.Token),
		MachineId: toUTF8(r.MachineID),
		AgentKey:  toUTF8(r.AgentKey),
		Version:   toUTF8(r.Version),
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
