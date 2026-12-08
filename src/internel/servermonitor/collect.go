package servermonitor

import (
	"cmp"
	"context"
	"os"
	"runtime"
	"slices"
	"strings"
	"time"

	"github.com/shirou/gopsutil/v4/cpu"
	"github.com/shirou/gopsutil/v4/disk"
	"github.com/shirou/gopsutil/v4/host"
	"github.com/shirou/gopsutil/v4/load"
	"github.com/shirou/gopsutil/v4/mem"
)

type Metrics struct {
	CPUPercent        *float64  `json:"cpuPercent"`
	LogicalCPUs       int       `json:"logicalCpus"`
	Memory            *Capacity `json:"memory"`
	Load              *Load     `json:"load"`
	Disks             []Disk    `json:"disks"`
	BusinessDatabase  *Database `json:"businessDatabase"`
	WCADatabase       *Database `json:"wcaDatabase"`
	HostUptimeSeconds *uint64   `json:"hostUptimeSeconds"`
	GoHeapBytes       uint64    `json:"goHeapBytes"`
	Goroutines        int       `json:"goroutines"`
}

type Capacity struct {
	TotalBytes     uint64  `json:"totalBytes"`
	UsedBytes      uint64  `json:"usedBytes"`
	AvailableBytes uint64  `json:"availableBytes"`
	UsedPercent    float64 `json:"usedPercent"`
}

type Disk struct {
	Mount string `json:"mount"`
	Capacity
}

type Load struct {
	One     float64 `json:"one"`
	Five    float64 `json:"five"`
	Fifteen float64 `json:"fifteen"`
}

func (m *Monitor) collect(ctx context.Context) Snapshot {
	at := time.Now().UTC().Truncate(time.Millisecond)
	metrics := Metrics{LogicalCPUs: runtime.NumCPU()}
	if values, err := cpu.PercentWithContext(ctx, 250*time.Millisecond, false); err == nil && len(values) > 0 {
		metrics.CPUPercent = &values[0]
	}
	if memory, err := mem.VirtualMemoryWithContext(ctx); err == nil && memory.Total > 0 {
		available := min(memory.Available, memory.Total)
		used := memory.Total - available
		metrics.Memory = &Capacity{
			TotalBytes: memory.Total, UsedBytes: used, AvailableBytes: available,
			UsedPercent: 100 * float64(used) / float64(memory.Total),
		}
	}
	if average, err := load.AvgWithContext(ctx); err == nil {
		metrics.Load = &Load{One: average.Load1, Five: average.Load5, Fifteen: average.Load15}
	}
	if uptime, err := host.UptimeWithContext(ctx); err == nil {
		metrics.HostUptimeSeconds = &uptime
	}
	metrics.Disks = localDisks(ctx)
	metrics.BusinessDatabase = databaseUsage(ctx, m.db)
	if m.wcaDB != nil {
		metrics.WCADatabase = databaseUsage(ctx, m.wcaDB())
	}
	var stats runtime.MemStats
	runtime.ReadMemStats(&stats)
	metrics.GoHeapBytes = stats.HeapAlloc
	metrics.Goroutines = runtime.NumGoroutine()
	return Snapshot{SampledAt: at, Metrics: metrics}
}

func localDisks(ctx context.Context) []Disk {
	partitions, _ := disk.PartitionsWithContext(ctx, false)
	if !slices.ContainsFunc(partitions, func(p disk.PartitionStat) bool { return p.Mountpoint == "/" }) {
		// A container's root filesystem can be excluded by the physical partition filter.
		partitions = append(partitions, disk.PartitionStat{Mountpoint: "/"})
	}
	slices.SortFunc(partitions, func(a, b disk.PartitionStat) int { return cmp.Compare(a.Mountpoint, b.Mountpoint) })
	disks := make([]Disk, 0, len(partitions))
	seen := make(map[string]bool, len(partitions))
	for _, p := range partitions {
		if ctx.Err() != nil {
			break
		}
		// macOS enumerates remote and pseudo filesystems even with all=false.
		if runtime.GOOS == "darwin" && p.Mountpoint != "/" && !strings.HasPrefix(p.Device, "/dev/") {
			continue
		}
		if seen[p.Mountpoint] {
			continue
		}
		if info, err := os.Stat(p.Mountpoint); err != nil || !info.IsDir() {
			continue
		}
		usage, err := disk.UsageWithContext(ctx, p.Mountpoint)
		if err != nil || usage.Total == 0 {
			continue
		}
		seen[p.Mountpoint] = true
		disks = append(disks, Disk{Mount: p.Mountpoint, Capacity: Capacity{
			TotalBytes: usage.Total, UsedBytes: usage.Used, AvailableBytes: usage.Free, UsedPercent: usage.UsedPercent,
		}})
	}
	return disks
}
