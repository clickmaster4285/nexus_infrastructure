// Package wire holds the JSON types exchanged with the Nexus core
// (/agent/v1/*). Tags mirror backend/core/internal/api.
package wire

import "time"

type Value struct {
	Name   string  `json:"name"`
	Device string  `json:"device"`
	Value  float64 `json:"value"`
}

type Sample struct {
	// Whole milliseconds. A resend must carry exactly this value: the API
	// skips duplicate points by (resource, name, device, time).
	Time   time.Time `json:"time"`
	Values []Value   `json:"values"`
}

type MetricsRequest struct {
	Samples []Sample `json:"samples"`
}

type MetricsResponse struct {
	Accepted int `json:"accepted"`
	Dropped  int `json:"dropped"`
}

type Disk struct {
	Mount      string `json:"mount"`
	TotalBytes uint64 `json:"totalBytes"`
}

type Inventory struct {
	Hostname     string   `json:"hostname"`
	OS           string   `json:"os"`
	Kernel       string   `json:"kernel"`
	CPUModel     string   `json:"cpuModel"`
	CPUCores     int      `json:"cpuCores"`
	MemoryBytes  uint64   `json:"memoryBytes"`
	PrimaryIP    string   `json:"primaryIp"`
	IPs          []string `json:"ips"`
	MACs         []string `json:"macs"`
	Disks        []Disk   `json:"disks"`
	Vendor       string   `json:"vendor"`
	Model        string   `json:"model"`
	AgentVersion string   `json:"agentVersion"`
}

type EnrollRequest struct {
	Token     string    `json:"token"`
	MachineID string    `json:"machineId"`
	AgentKey  string    `json:"agentKey"`
	Version   string    `json:"version"`
	Inventory Inventory `json:"inventory"`
}

type EnrollResponse struct {
	AgentID         string `json:"agentId"`
	AgentKey        string `json:"agentKey"`
	ResourceID      string `json:"resourceId"`
	IntervalSeconds int    `json:"intervalSeconds"`
}
