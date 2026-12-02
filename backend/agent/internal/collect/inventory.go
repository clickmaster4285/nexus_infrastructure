package collect

import (
	"bufio"
	"context"
	"os"
	"strings"

	"github.com/shirou/gopsutil/v4/cpu"
	"github.com/shirou/gopsutil/v4/disk"
	"github.com/shirou/gopsutil/v4/host"
	"github.com/shirou/gopsutil/v4/mem"
	"github.com/shirou/gopsutil/v4/net"

	"github.com/clickmaster4285/nexus_infrastructure/backend/agent/internal/wire"
)

// Inventory gathers a static-ish description of the host.
func Inventory(ctx context.Context, version string) wire.Inventory {
	inv := wire.Inventory{
		AgentVersion: version,
		IPs:          []string{},
		MACs:         []string{},
		Disks:        []wire.Disk{},
		OS:           osPrettyName(),
		Vendor:       readTrim("/sys/class/dmi/id/sys_vendor"),
		Model:        readTrim("/sys/class/dmi/id/product_name"),
	}
	if h, err := os.Hostname(); err == nil {
		inv.Hostname = h
	}
	if k, err := host.KernelVersionWithContext(ctx); err == nil {
		inv.Kernel = k
	}
	if info, err := cpu.InfoWithContext(ctx); err == nil && len(info) > 0 {
		inv.CPUModel = info[0].ModelName
	}
	if n, err := cpu.CountsWithContext(ctx, true); err == nil {
		inv.CPUCores = n
	}
	if m, err := mem.VirtualMemoryWithContext(ctx); err == nil {
		inv.MemoryBytes = m.Total
	}

	if parts, err := disk.PartitionsWithContext(ctx, false); err == nil {
		seen := map[string]bool{}
		for _, p := range parts {
			if !realFilesystem(p.Fstype) || seen[p.Mountpoint] {
				continue
			}
			seen[p.Mountpoint] = true
			if u, err := disk.UsageWithContext(ctx, p.Mountpoint); err == nil && u.Total > 0 {
				inv.Disks = append(inv.Disks, wire.Disk{Mount: p.Mountpoint, TotalBytes: u.Total})
			}
		}
	}

	if ifs, err := net.InterfacesWithContext(ctx); err == nil {
		for _, ifc := range ifs {
			if !physicalInterface(ifc.Name) {
				continue
			}
			if ifc.HardwareAddr != "" {
				inv.MACs = append(inv.MACs, ifc.HardwareAddr)
			}
			up, loop := false, false
			for _, f := range ifc.Flags {
				switch f {
				case "up":
					up = true
				case "loopback":
					loop = true
				}
			}
			for _, a := range ifc.Addrs {
				ip := strings.SplitN(a.Addr, "/", 2)[0]
				if ip == "" {
					continue
				}
				inv.IPs = append(inv.IPs, ip)
				if inv.PrimaryIP == "" && up && !loop && strings.Count(ip, ".") == 3 && !strings.Contains(ip, ":") {
					inv.PrimaryIP = ip
				}
			}
		}
	}
	return inv
}

func osPrettyName() string {
	f, err := os.Open("/etc/os-release")
	if err != nil {
		return ""
	}
	defer f.Close()
	sc := bufio.NewScanner(f)
	for sc.Scan() {
		if v, ok := strings.CutPrefix(sc.Text(), "PRETTY_NAME="); ok {
			return strings.Trim(v, `"'`)
		}
	}
	return ""
}

func readTrim(path string) string {
	b, err := os.ReadFile(path)
	if err != nil {
		return ""
	}
	return strings.TrimSpace(string(b))
}
