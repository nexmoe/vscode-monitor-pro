package main

import (
	"context"
	"encoding/json"
	"net/http"
	"runtime"
	"strings"
	"sync"
	"time"

	"github.com/distatus/battery"
	"github.com/shirou/gopsutil/v4/cpu"
	"github.com/shirou/gopsutil/v4/disk"
	"github.com/shirou/gopsutil/v4/host"
	"github.com/shirou/gopsutil/v4/mem"
	"github.com/shirou/gopsutil/v4/net"
	"github.com/shirou/gopsutil/v4/sensors"
)

const (
	diskUsageTimeout = 2 * time.Second
	// GPU readings are supplementary; a stalled counter provider must not delay
	// the aggregate endpoint beyond a fraction of the polling interval.
	gpuCollectionTimeout = 800 * time.Millisecond
)

type batteryInfo struct {
	HasBattery bool    `json:"hasBattery"`
	State      string  `json:"state"`
	Percent    float64 `json:"percent"`
	PowerRate  float64 `json:"powerRate"`
	Health     float64 `json:"health"`
	Current    float64 `json:"current"`
	Full       float64 `json:"full"`
	Design     float64 `json:"design"`
	Voltage    float64 `json:"voltage"`
}

func getBatteryData() batteryInfo {
	batteries, _ := battery.GetAll()
	if len(batteries) == 0 {
		return batteryInfo{HasBattery: false}
	}

	bat := batteries[0]

	percent := 0.0
	if bat.Full > 0 {
		percent = (bat.Current / bat.Full) * 100
	}

	health := 0.0
	if bat.Design > 0 {
		health = (bat.Full / bat.Design) * 100
	}

	return batteryInfo{
		HasBattery: true,
		State:      bat.State.String(),
		Percent:    percent,
		PowerRate:  currentBatteryWatts(),
		Health:     health,
		Current:    bat.Current,
		Full:       bat.Full,
		Design:     bat.Design,
		Voltage:    bat.Voltage,
	}
}

func usageWithTimeout(mountpoint string) *disk.UsageStat {
	type result struct {
		u *disk.UsageStat
	}
	ch := make(chan result, 1)
	go func() {
		u, err := disk.Usage(mountpoint)
		if err == nil && u.Total > 0 {
			ch <- result{u}
		}
		close(ch)
	}()
	select {
	case r := <-ch:
		return r.u
	case <-time.After(diskUsageTimeout):
		return nil
	}
}

func partitionsWithTimeout(timeout time.Duration) []disk.PartitionStat {
	type result struct {
		p []disk.PartitionStat
	}
	ch := make(chan result, 1)
	go func() {
		ctx, cancel := context.WithTimeout(context.Background(), timeout)
		defer cancel()
		p, _ := disk.PartitionsWithContext(ctx, false)
		ch <- result{p}
	}()
	select {
	case r := <-ch:
		return r.p
	case <-time.After(timeout + time.Second):
		return nil
	}
}

// gpuAdaptersWithTimeout bounds the platform GPU query, which talks to PDH and
// DXGI and is the only part of /all that depends on external drivers.
func gpuAdaptersWithTimeout(timeout time.Duration) []gpuAdapter {
	ch := make(chan []gpuAdapter, 1)
	go func() {
		ch <- queryGPUUtilization()
	}()
	select {
	case adapters := <-ch:
		return adapters
	case <-time.After(timeout):
		return nil
	}
}

func ioCountersWithTimeout(timeout time.Duration) map[string]disk.IOCountersStat {
	type result struct {
		m map[string]disk.IOCountersStat
	}
	ch := make(chan result, 1)
	go func() {
		ctx, cancel := context.WithTimeout(context.Background(), timeout)
		defer cancel()
		m, _ := disk.IOCountersWithContext(ctx)
		ch <- result{m}
	}()
	select {
	case r := <-ch:
		return r.m
	case <-time.After(timeout + time.Second):
		return nil
	}
}

// collectDiskData gathers partition list, per-partition usage and per-device IO counters
// as one atomic unit. Both /disk and /all need exactly the same three-part disk payload,
// and they must agree on the edge cases below, so the collection lives in a single place:
// a scattered re-implementation would silently drift and make the aggregate endpoint
// disagree with the dedicated one.
func collectDiskData() ([]disk.PartitionStat, []*disk.UsageStat, map[string]disk.IOCountersStat) {
	partitions := partitionsWithTimeout(10 * time.Second)

	// Usage errors and zero-capacity filesystems (e.g. squashfs) are dropped, and the
	// partition is dropped along with them, so `partitions` and `usage` stay index-aligned
	// for clients that zip the two arrays together.
	usage := make([]*disk.UsageStat, 0)
	validParts := make([]disk.PartitionStat, 0, len(partitions))
	hasRoot := false
	for _, p := range partitions {
		u := usageWithTimeout(p.Mountpoint)
		if u != nil {
			usage = append(usage, u)
			validParts = append(validParts, p)
			if p.Mountpoint == "/" {
				hasRoot = true
			}
		}
	}
	// On unix-like systems disk.Partitions can omit "/" (overlay/container filesystems,
	// bind-mounted roots), which would leave the UI without a system-disk figure; Windows
	// has no "/" mountpoint at all, so the fallback must not run there.
	if runtime.GOOS != "windows" && !hasRoot {
		if u := usageWithTimeout("/"); u != nil {
			usage = append(usage, u)
		}
	}

	ioCounters := ioCountersWithTimeout(2 * time.Second)

	return validParts, usage, ioCounters
}

func getBattery(w http.ResponseWriter, r *http.Request) {
	writeJSON(w, Response{Success: true, Data: getBatteryData()})
}

func writeJSON(w http.ResponseWriter, v interface{}) {
	w.Header().Set("Content-Type", "application/json")
	json.NewEncoder(w).Encode(v)
}

func healthCheck(w http.ResponseWriter, r *http.Request) {
	writeJSON(w, Response{Success: true, Data: "ok"})
}

func getBasicMetrics(w http.ResponseWriter, r *http.Request) {
	cpuPct := currentCPUPercent()
	// mem.VirtualMemory returns nil together with its error, so the failure has
	// to be handled before any field below is read. The sibling handlers keep
	// the pointer and let it serialise to null, which is safe; this one derefs.
	vm, err := mem.VirtualMemory()
	if err != nil || vm == nil {
		writeJSON(w, Response{Success: false})
		return
	}

	writeJSON(w, Response{Success: true, Data: map[string]interface{}{
		"cpuPercent":   cpuPct,
		"memPercent":   vm.UsedPercent,
		"memTotal":     vm.Total,
		"memUsed":      vm.Used,
		"memFree":      vm.Free,
		"memAvailable": vm.Available,
		"memBuffCache": vm.Buffers + vm.Cached,
	}})
}

func getCPU(w http.ResponseWriter, r *http.Request) {
	info, _ := cpu.Info()
	info = patchCPUFreq(info)
	perc := []float64{currentCPUPercent()}
	times, _ := cpu.Times(true)

	writeJSON(w, Response{Success: true, Data: struct {
		Info    []cpu.InfoStat  `json:"info"`
		Percent []float64       `json:"percent"`
		Times   []cpu.TimesStat `json:"times"`
	}{
		Info:    info,
		Percent: perc,
		Times:   times,
	}})
}

func getMemory(w http.ResponseWriter, r *http.Request) {
	vmem, _ := mem.VirtualMemory()
	smem, _ := mem.SwapMemory()

	writeJSON(w, Response{Success: true, Data: struct {
		Virtual *mem.VirtualMemoryStat `json:"virtual"`
		Swap    *mem.SwapMemoryStat    `json:"swap"`
	}{
		Virtual: vmem,
		Swap:    smem,
	}})
}

func getDisk(w http.ResponseWriter, r *http.Request) {
	validParts, usage, ioCounters := collectDiskData()

	writeJSON(w, Response{Success: true, Data: struct {
		Partitions []disk.PartitionStat           `json:"partitions"`
		Usage      []*disk.UsageStat              `json:"usage"`
		IOCounters map[string]disk.IOCountersStat `json:"ioCounters"`
	}{
		Partitions: validParts,
		Usage:      usage,
		IOCounters: ioCounters,
	}})
}

func getNetwork(w http.ResponseWriter, r *http.Request) {
	counters, _ := net.IOCounters(true)

	writeJSON(w, Response{Success: true, Data: struct {
		IOCounters []net.IOCountersStat `json:"ioCounters"`
	}{
		IOCounters: counters,
	}})
}

func getHost(w http.ResponseWriter, r *http.Request) {
	info, _ := host.Info()
	sensorData, _ := sensors.SensorsTemperatures()

	writeJSON(w, Response{Success: true, Data: struct {
		Info    *host.InfoStat            `json:"info"`
		Sensors []sensors.TemperatureStat `json:"sensors"`
	}{
		Info:    info,
		Sensors: sensorData,
	}})
}

func getAll(w http.ResponseWriter, r *http.Request) {
	var (
		mu sync.Mutex
		wg sync.WaitGroup

		cpuInfo     []cpu.InfoStat
		cpuPerc     []float64
		cpuTimes    []cpu.TimesStat
		vmem        *mem.VirtualMemoryStat
		smem        *mem.SwapMemoryStat
		parts       []disk.PartitionStat
		usage       []*disk.UsageStat
		ioCounters  map[string]disk.IOCountersStat
		netCounters []net.IOCountersStat
		hostInfo    *host.InfoStat
		sensorData  []sensors.TemperatureStat
		batData     batteryInfo
		gpuData     []gpuAdapter
	)

	// Parse ?metrics=cpu,memory,... to decide which dimensions to actually collect (true on-demand query).
	// Falls back to full collection when the parameter is absent (backward compatibility).
	enabled := parseEnabledMetrics(r)

	needCPU := enabled == nil || enabled["cpu"] || enabled["cpuSpeed"]
	needMem := enabled == nil || enabled["memory"] || enabled["swap"]
	needDisk := enabled == nil || enabled["diskSpace"] || enabled["fileSystem"]
	needNet := enabled == nil || enabled["network"]
	needHost := enabled == nil || enabled["osDistro"] || enabled["cpuTemp"] || enabled["uptime"]
	needBattery := enabled == nil || enabled["battery"]
	// Utilization, temperature and memory are three UI metrics on one Go
	// payload; any of them being enabled has to drive the collection.
	needGPU := enabled == nil || enabled["gpu"] || enabled["gpuTemp"] || enabled["gpuMem"]

	// CPU group
	if needCPU {
		wg.Add(1)
		go func() {
			defer wg.Done()
			ctx, cancel := context.WithTimeout(context.Background(), 2*time.Second)
			defer cancel()

			info, _ := cpu.InfoWithContext(ctx)
			info = patchCPUFreq(info)
			perc := []float64{currentCPUPercent()}
			times, _ := cpu.TimesWithContext(ctx, true)

			mu.Lock()
			cpuInfo = info
			cpuPerc = perc
			cpuTimes = times
			mu.Unlock()
		}()
	}

	// Memory group
	if needMem {
		wg.Add(1)
		go func() {
			defer wg.Done()
			ctx, cancel := context.WithTimeout(context.Background(), 2*time.Second)
			defer cancel()

			virtual, _ := mem.VirtualMemoryWithContext(ctx)
			swap, _ := mem.SwapMemoryWithContext(ctx)

			mu.Lock()
			vmem = virtual
			smem = swap
			mu.Unlock()
		}()
	}

	// Disk group
	if needDisk {
		wg.Add(1)
		go func() {
			defer wg.Done()

			diskParts, diskUsage, diskIO := collectDiskData()

			mu.Lock()
			parts = diskParts
			usage = diskUsage
			ioCounters = diskIO
			mu.Unlock()
		}()
	}

	// Network group
	if needNet {
		wg.Add(1)
		go func() {
			defer wg.Done()
			ctx, cancel := context.WithTimeout(context.Background(), 2*time.Second)
			defer cancel()

			counters, _ := net.IOCountersWithContext(ctx, true)

			mu.Lock()
			netCounters = counters
			mu.Unlock()
		}()
	}

	// Host group (carries osDistro + cpuTemp/sensors)
	if needHost {
		wg.Add(1)
		go func() {
			defer wg.Done()
			ctx, cancel := context.WithTimeout(context.Background(), 2*time.Second)
			defer cancel()

			info, _ := host.InfoWithContext(ctx)
			sensors, _ := sensors.TemperaturesWithContext(ctx)

			mu.Lock()
			hostInfo = info
			sensorData = sensors
			mu.Unlock()
		}()
	}

	// GPU group
	if needGPU {
		wg.Add(1)
		go func() {
			defer wg.Done()
			adapters := gpuAdaptersWithTimeout(gpuCollectionTimeout)
			mu.Lock()
			gpuData = adapters
			mu.Unlock()
		}()
	}

	// Battery group
	if needBattery {
		wg.Add(1)
		go func() {
			defer wg.Done()
			data := getBatteryData()
			mu.Lock()
			batData = data
			mu.Unlock()
		}()
	}

	wg.Wait()

	writeJSON(w, Response{Success: true, Data: struct {
		CPU     interface{}  `json:"cpu"`
		Memory  interface{}  `json:"memory"`
		Disk    interface{}  `json:"disk"`
		Network interface{}  `json:"network"`
		Host    interface{}  `json:"host"`
		Battery batteryInfo  `json:"battery"`
		GPU     []gpuAdapter `json:"gpu"`
	}{
		CPU: struct {
			Info    []cpu.InfoStat  `json:"info"`
			Percent []float64       `json:"percent"`
			Times   []cpu.TimesStat `json:"times"`
		}{
			Info: cpuInfo, Percent: cpuPerc, Times: cpuTimes,
		},
		Memory: struct {
			Virtual *mem.VirtualMemoryStat `json:"virtual"`
			Swap    *mem.SwapMemoryStat    `json:"swap"`
		}{
			Virtual: vmem, Swap: smem,
		},
		Disk: struct {
			Partitions []disk.PartitionStat           `json:"partitions"`
			Usage      []*disk.UsageStat              `json:"usage"`
			IOCounters map[string]disk.IOCountersStat `json:"ioCounters"`
		}{
			Partitions: parts, Usage: usage, IOCounters: ioCounters,
		},
		Network: struct {
			IOCounters []net.IOCountersStat `json:"ioCounters"`
		}{
			IOCounters: netCounters,
		},
		Host: struct {
			Info    *host.InfoStat            `json:"info"`
			Sensors []sensors.TemperatureStat `json:"sensors"`
		}{
			Info: hostInfo, Sensors: sensorData,
		},
		Battery: batData,
		GPU:     gpuData,
	}})
}

// parseEnabledMetrics parses the ?metrics=a,b,c query parameter and returns a set of metric names.
// Returning nil means the parameter was not provided (caller should fall back to full collection).
func parseEnabledMetrics(r *http.Request) map[string]bool {
	raw := r.URL.Query().Get("metrics")
	if raw == "" {
		return nil
	}
	set := make(map[string]bool)
	for _, m := range strings.Split(raw, ",") {
		m = strings.TrimSpace(m)
		if m != "" {
			set[m] = true
		}
	}
	if len(set) == 0 {
		return nil
	}
	return set
}
