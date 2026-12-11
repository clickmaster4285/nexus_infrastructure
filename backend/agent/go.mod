module github.com/clickmaster4285/nexus_infrastructure/backend/agent

go 1.27.4

require (
	connectrpc.com/connect v1.21.1
	github.com/clickmaster4285/nexus_infrastructure/backend/proto v0.0.0-00010101000000-000000000000
	github.com/shirou/gopsutil/v4 v4.26.11
	gopkg.in/yaml.v3 v3.0.1
)

require (
	github.com/ebitengine/purego v0.11.3 // indirect
	github.com/go-ole/go-ole v1.2.6 // indirect
	github.com/lufia/plan9stats v0.0.0-20211012122336-39d0f177ccd0 // indirect
	github.com/power-devops/perfstat v0.0.0-20260916203055-22a1a467d9f0 // indirect
	github.com/tklauser/go-sysconf v0.4.0 // indirect
	github.com/tklauser/numcpus v0.12.0 // indirect
	github.com/yusufpapurcu/wmi v1.2.4 // indirect
	golang.org/x/sys v0.50.0 // indirect
	google.golang.org/protobuf v1.36.12 // indirect
)

replace github.com/clickmaster4285/nexus_infrastructure/backend/proto => ../proto
