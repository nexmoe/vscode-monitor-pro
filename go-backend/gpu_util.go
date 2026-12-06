package main

import (
	"fmt"
	"log"
	"math"
	"sort"
	"strconv"
	"strings"
	"sync"
)

// gpuAdapter mirrors the fields the extension already consumes from
// nvidia-smi/mactop, so the display layer needs no new metric. Temperature is
// absent on purpose: the PDH sources carry no thermal reading.
//
// MemTotal is zero unless this frame also carried a dedicated-memory reading
// for the adapter. Reporting the DXGI capacity without a usage figure would
// render a permanent, plausible-looking 0/capacity chart when the memory
// counters are missing; zero keeps gpuMem hidden through its existing
// memTotal > 0 availability check.
type gpuAdapter struct {
	Name        string  `json:"model"`
	Utilization float64 `json:"utilization"`
	MemUsed     float64 `json:"memUsed"`
	MemTotal    float64 `json:"memTotal"`
}

// gpuEngineSample is one instance of \GPU Engine(*)\Utilization Percentage.
// Every instance belongs to a single process; the adapter total is assembled by
// aggregation below instead of being read from the counter.
type gpuEngineSample struct {
	LUID        uint64
	Phys        uint32
	Eng         uint32
	EngType     string
	Utilization float64
}

// gpuMemorySample is one instance of the per-adapter dedicated memory counter.
type gpuMemorySample struct {
	LUID  uint64
	Phys  uint32
	Bytes float64
}

// gpuAdapterInfo is the DXGI view of an adapter. It is only used to label the
// LUIDs found in the counters and to expose the dedicated VRAM capacity.
// Flags is kept verbatim so the first-sample diagnostic can show why an
// adapter was filtered or kept instead of decoding a derived boolean.
type gpuAdapterInfo struct {
	LUID     uint64
	Name     string
	VRAM     float64
	Flags    uint32
	Software bool
}

// parseGPUCounterInstance accepts the documented shape
//
//	pid_<pid>_luid_<high>_<low>_phys_<n>_eng_<n>_engtype_<type>
//
// Every field is required, but they are looked up by name so a future field
// insertion or a reordering cannot silently produce a wrong sample. engtype is
// the only value that may contain underscores and it is documented as the last
// field, so the remainder of the name belongs to it. Anything malformed is
// dropped instead of failing the whole GPU reading.
func parseGPUCounterInstance(name string) (gpuEngineSample, bool) {
	var sample gpuEngineSample
	fields := strings.Split(name, "_")
	var havePID, haveLUID, havePhys, haveEng, haveType bool

	for i := 0; i < len(fields); i++ {
		switch fields[i] {
		case "pid":
			if _, ok := parseDecimalField(fields, i); !ok {
				return sample, false
			}
			havePID = true
			i++
		case "luid":
			if i+2 >= len(fields) {
				return sample, false
			}
			luid, ok := parseLUID(fields[i+1], fields[i+2])
			if !ok {
				return sample, false
			}
			sample.LUID = luid
			haveLUID = true
			i += 2
		case "phys":
			value, ok := parseDecimalField(fields, i)
			if !ok {
				return sample, false
			}
			sample.Phys = value
			havePhys = true
			i++
		case "eng":
			value, ok := parseDecimalField(fields, i)
			if !ok {
				return sample, false
			}
			sample.Eng = value
			haveEng = true
			i++
		case "engtype":
			if i+1 >= len(fields) {
				return sample, false
			}
			sample.EngType = strings.Join(fields[i+1:], "_")
			haveType = true
			// engtype is the tail of the instance name; stop scanning so a
			// value such as "Video_Decode" is not split into further fields.
			i = len(fields)
		}
	}

	if !havePID || !haveLUID || !havePhys || !haveEng || !haveType || sample.EngType == "" {
		return gpuEngineSample{}, false
	}
	return sample, true
}

// parseGPUMemoryInstance accepts the documented memory counter shape
//
//	luid_<high>_<low>_phys_<n>
//
// The phys component is what makes the instance a per-adapter reading, so an
// instance without it is treated as malformed rather than guessed.
func parseGPUMemoryInstance(name string) (gpuMemorySample, bool) {
	var sample gpuMemorySample
	fields := strings.Split(name, "_")
	var haveLUID, havePhys bool

	for i := 0; i < len(fields); i++ {
		switch fields[i] {
		case "luid":
			if i+2 >= len(fields) {
				return sample, false
			}
			luid, ok := parseLUID(fields[i+1], fields[i+2])
			if !ok {
				return sample, false
			}
			sample.LUID = luid
			haveLUID = true
			i += 2
		case "phys":
			value, ok := parseDecimalField(fields, i)
			if !ok {
				return sample, false
			}
			sample.Phys = value
			havePhys = true
			i++
		}
	}

	if !haveLUID || !havePhys {
		return gpuMemorySample{}, false
	}
	return sample, true
}

func parseDecimalField(fields []string, marker int) (uint32, bool) {
	if marker+1 >= len(fields) {
		return 0, false
	}
	value, err := strconv.ParseUint(fields[marker+1], 10, 32)
	if err != nil {
		return 0, false
	}
	return uint32(value), true
}

func parseLUID(high, low string) (uint64, bool) {
	highPart, ok := parseHex32(high)
	if !ok {
		return 0, false
	}
	lowPart, ok := parseHex32(low)
	if !ok {
		return 0, false
	}
	return uint64(highPart)<<32 | uint64(lowPart), true
}

func parseHex32(value string) (uint32, bool) {
	value = strings.TrimPrefix(strings.TrimPrefix(value, "0x"), "0X")
	parsed, err := strconv.ParseUint(value, 16, 32)
	if err != nil {
		return 0, false
	}
	return uint32(parsed), true
}

// aggregateGPUAdapters implements the Task Manager convention: utilization of
// an engine is the sum over the processes using it, and the busiest engine
// represents the whole adapter. Averaging engines or adapters would understate
// a card whose 3D engine is saturated while its copy engine idles.
//
// The key deliberately excludes EngType. The engine index already identifies
// the engine within an adapter, so the type text adds no grouping value; if a
// future instance name appends a field after engtype (e.g.
// "engtype_3D_session_1"), keying on the parsed text would split one engine
// into several groups and silently turn a cross-process sum into a per-process
// maximum.
//
// Memory counters are summed per LUID because they are per-phys (and, on the
// newer counter set, per-part) readings of the same adapter's allocation. The
// memoryValid flag distinguishes "read zero bytes" from "no memory reading at
// all": only a valid frame may expose capacity, and only adapters with an
// actual instance may claim a zero usage.
//
// Only LUIDs that DXGI enumerated become cards. The counter instance set also
// contains LUIDs that expose GPU counters without being DXGI adapters (a
// virtual display driver is one example); such a LUID has no name and no
// capacity, so publishing it would render a card that cannot be described or
// measured. Dropping those samples is also why a failed DXGI enumeration
// leaves the panel without GPU cards instead of numbered placeholders. An
// NVIDIA GPU in TCC mode is not enumerated by DXGI and therefore does not
// appear here either; that is the accepted cost of showing only adapters that
// can be named and measured, not an oversight.
func aggregateGPUAdapters(engines []gpuEngineSample, memory []gpuMemorySample, memoryValid bool, adapters []gpuAdapterInfo) []gpuAdapter {
	known := make(map[uint64]gpuAdapterInfo, len(adapters))
	software := make(map[uint64]bool, len(adapters))
	for _, adapter := range adapters {
		if adapter.Software {
			software[adapter.LUID] = true
			continue
		}
		if adapter.Name == "" {
			// Without a name the card cannot be rendered, so it is treated
			// like an adapter DXGI never reported.
			continue
		}
		known[adapter.LUID] = adapter
	}

	// unmatched counts the distinct counter LUIDs that DXGI did not report.
	// Software adapters are excluded by design, so they are not counted here.
	unmatched := make(map[uint64]bool)
	dropped := func(luid uint64) bool {
		if _, ok := known[luid]; ok {
			return false
		}
		if !software[luid] {
			unmatched[luid] = true
		}
		return true
	}

	engineTotals := make(map[gpuEngineKey]float64, len(engines))
	for _, engine := range engines {
		if dropped(engine.LUID) || !isFinite(engine.Utilization) {
			continue
		}
		engineTotals[gpuEngineKey{
			LUID: engine.LUID,
			Phys: engine.Phys,
			Eng:  engine.Eng,
		}] += engine.Utilization
	}

	busiest := make(map[uint64]float64, len(engineTotals))
	for key, total := range engineTotals {
		// The presence check matters for a legitimate 0% engine: storing only
		// strictly greater totals would drop an idle adapter when its memory
		// counters are unavailable.
		if current, seen := busiest[key.LUID]; !seen || total > current {
			busiest[key.LUID] = total
		}
	}

	memUsed := make(map[uint64]float64, len(memory))
	memSeen := make(map[uint64]bool, len(memory))
	for _, sample := range memory {
		// A negative byte count is not a reading at all; skipping it hides the
		// capacity instead of turning the garbage into a zero usage figure.
		if dropped(sample.LUID) || !isFinite(sample.Bytes) || sample.Bytes < 0 {
			continue
		}
		// An instance with zero bytes is a real "nothing allocated" reading and
		// keeps the capacity visible; a missing instance is not.
		memSeen[sample.LUID] = true
		if sample.Bytes > 0 {
			memUsed[sample.LUID] += sample.Bytes
		}
	}

	logGPUTopology(adapters, len(unmatched))

	// The union matters: an idle adapter may have no engine instances while its
	// memory instances still exist, and dropping it would make the card list
	// flicker between samples. Both sets already contain only DXGI adapters.
	present := make(map[uint64]bool, len(busiest)+len(memSeen))
	for luid := range busiest {
		present[luid] = true
	}
	if memoryValid {
		for luid := range memSeen {
			present[luid] = true
		}
	}
	if len(present) == 0 {
		return nil
	}

	luids := make([]uint64, 0, len(present))
	for luid := range present {
		luids = append(luids, luid)
	}
	// Stable order keeps the per-card array view from reshuffling between
	// samples.
	sort.Slice(luids, func(i, j int) bool { return luids[i] < luids[j] })

	result := make([]gpuAdapter, 0, len(luids))
	for _, luid := range luids {
		adapter := gpuAdapter{
			Name:        known[luid].Name,
			Utilization: clampPercent(busiest[luid]),
		}
		if memoryValid && memSeen[luid] {
			adapter.MemUsed = memUsed[luid]
			adapter.MemTotal = known[luid].VRAM
		}
		if adapter.MemUsed < 0 {
			adapter.MemUsed = 0
		}
		// The view renders used/total as a percentage, so driver accounting that
		// exceeds the DXGI capacity would draw above 100%. A mismatch between
		// the PDH usage counter and DXGI capacity is the only clue when an
		// integrated GPU's dedicated figures disagree, so report it once per
		// adapter instead of every frame.
		if adapter.MemTotal > 0 && adapter.MemUsed > adapter.MemTotal {
			if _, logged := gpuMemoryClampLogged.LoadOrStore(luid, struct{}{}); !logged {
				log.Printf("monitor: GPU memory usage %.0f exceeds the DXGI dedicated capacity %.0f on %q; reporting the capacity as used", adapter.MemUsed, adapter.MemTotal, adapter.Name)
			}
			adapter.MemUsed = adapter.MemTotal
		}
		result = append(result, adapter)
	}
	return result
}

// logGPUTopology records what DXGI reported on the first usable sample.
// Counter LUIDs without a DXGI adapter used to become numbered cards; now they
// are dropped silently, so this line keeps the evidence (which adapters DXGI
// reported, and how many counter LUIDs it did not cover) needed to explain a
// surprising card list later without guessing.
func logGPUTopology(adapters []gpuAdapterInfo, unmatched int) {
	if len(adapters) == 0 && unmatched == 0 {
		return
	}
	gpuTopologyLogged.Do(func() {
		if len(adapters) == 0 {
			// The enumeration itself already logged why it produced nothing;
			// only the dropped count is new information here.
			if unmatched > 0 {
				log.Printf("monitor: dropped %d counter LUID(s) whose adapter DXGI did not enumerate", unmatched)
			}
			return
		}
		var line strings.Builder
		fmt.Fprintf(&line, "monitor: DXGI enumerated %d adapter(s)", len(adapters))
		if unmatched > 0 {
			fmt.Fprintf(&line, "; dropped %d counter LUID(s) absent from DXGI", unmatched)
		}
		line.WriteString(":")
		for _, adapter := range adapters {
			fmt.Fprintf(&line, "\nmonitor:   %q luid=0x%08X:0x%08X flags=0x%X dedicatedVRAMMiB=%.0f",
				adapter.Name,
				uint32(adapter.LUID>>32),
				uint32(adapter.LUID),
				adapter.Flags,
				adapter.VRAM/(1024*1024))
		}
		log.Print(line.String())
	})
}

type gpuEngineKey struct {
	LUID uint64
	Phys uint32
	Eng  uint32
}

var (
	gpuMemoryClampLogged sync.Map
	gpuTopologyLogged    sync.Once
)

func clampPercent(value float64) float64 {
	if value < 0 {
		return 0
	}
	if value > 100 {
		return 100
	}
	return value
}

func isFinite(value float64) bool {
	return !math.IsNaN(value) && !math.IsInf(value, 0)
}
