//go:build windows

package main

import (
	"fmt"
	"log"
	"strings"
	"sync"
	"syscall"
	"time"
	"unsafe"
)

// The GPU counters are the documented Windows performance counters that Task
// Manager itself reads. PdhAddEnglishCounterW is mandatory here: the object and
// counter names are localized (a Chinese install has different names), and the
// English variant resolves them through the system's English counter metadata.
const (
	gpuEngineCounterPath             = `\GPU Engine(*)\Utilization Percentage`
	gpuAdapterMemoryCounterPath      = `\GPU Adapter Memory(*)\Dedicated Usage`
	gpuLocalAdapterMemoryCounterPath = `\GPU Local Adapter Memory(*)\Local Usage`

	pdhFmtNoCap100 = 0x00008000

	pdhStatusValidData  = 0
	pdhStatusNewData    = 1
	pdhStatusNoInstance = 0x800007D1
	pdhMoreData         = 0x800007D2
	pdhNoData           = 0x800007D5
	pdhInvalidData      = 0xC0000BC6

	perfDetailWizard = 400

	// A driver reset or a counter that only appears after the first GPU
	// activity must not disable the metric for the lifetime of the process, but
	// retrying on every request would spam the log and burn CPU.
	gpuCounterRetryInterval = 30 * time.Second

	// DXGI enumeration ends with DXGI_ERROR_NOT_FOUND; the cap only guards
	// against a driver that keeps handing out adapters.
	maxDXGIAdapters = 16

	// Engine instance names alone can number in the hundreds on a busy
	// machine, so the one-shot diagnostic keeps the log readable.
	gpuCounterDumpInstances = 20

	// PDH reports buffer sizes; a corrupted or hostile provider must not turn
	// them into a multi-gigabyte allocation.
	maxPDHCounterBuffer = 16 << 20
	maxPDHEnumChars     = 1 << 20

	// Adapter naming and dedicated capacity only change on hotplug or a driver
	// restart, so re-enumerating DXGI every second is wasted work. Thirty
	// seconds bounds how long a stale name or capacity can survive, while an
	// unknown LUID still triggers an immediate rebuild.
	dxgiAdapterCacheTTL = 30 * time.Second
)

type pdhFmtCounterValueItem struct {
	Name  *uint16
	Value pdhFmtCounterValueDouble
}

// This mirrors the MSVC layout of PDH_FMT_COUNTERVALUE_ITEM_W on the 64-bit
// targets the backend ships. The index expression fails the build if the shared
// value struct or a future architecture changes the size, because a mismatch
// would misalign every entry in the returned array.
var _ = [1]struct{}{}[unsafe.Sizeof(pdhFmtCounterValueItem{})-24]

type pdhCounterItem struct {
	Name   string
	Value  float64
	Status uint32
}

// The single-counter PDH entry points and pdhFmtCounterValueDouble already
// live in cpu_percent_windows.go; only the wildcard-instance API is new here.
var (
	_PdhGetFormattedCounterArrayW = modpdh.NewProc("PdhGetFormattedCounterArrayW")
	_PdhRemoveCounter             = modpdh.NewProc("PdhRemoveCounter")
	_PdhEnumObjectItemsW          = modpdh.NewProc("PdhEnumObjectItemsW")

	dxgiDLL                = syscall.NewLazyDLL("dxgi.dll")
	procCreateDXGIFactory1 = dxgiDLL.NewProc("CreateDXGIFactory1")
)

// callProc resolves the symbol before calling it: LazyProc.Call panics when a
// DLL or export is missing, and no GPU failure is allowed to take the backend
// down.
func callProc(proc *syscall.LazyProc, args ...uintptr) (uintptr, error) {
	if err := proc.Find(); err != nil {
		return 0, err
	}
	result, _, _ := proc.Call(args...)
	return result, nil
}

func pdhStatusError(operation string, status uintptr) error {
	return fmt.Errorf("%s failed: 0x%08X", operation, uint32(status))
}

type gpuPDHState struct {
	mu           sync.Mutex
	query        uintptr
	engine       uintptr
	memory       uintptr
	ready        bool
	lastAttempt  time.Time
	lastError    error
	loggedError  bool
	memoryLogged bool

	memoryAttempt           time.Time
	memoryUnavailableLogged bool
	warmupPending           bool
}

var gpuPDH gpuPDHState

// gpuCounterSample is one frame of both GPU counters. engineValid stays false
// when the engine counter produced no interpretable reading; the sampler keeps
// the previous frame instead of publishing a fabricated zero.
type gpuCounterSample struct {
	engines     []gpuEngineSample
	memory      []gpuMemorySample
	engineValid bool
	// memoryValid reports whether the memory counter produced a real reading
	// this frame (including a valid empty instance set). Without it the
	// aggregation must not expose DXGI capacity as a fake 0/capacity usage.
	memoryValid bool
}

// queryGPUUtilizationPlatform is the platform entry point used by the sampler.
// ok is false when the reading failed, which tells the sampler to keep its
// previous frame rather than overwrite it with an empty list.
func queryGPUUtilizationPlatform() ([]gpuAdapter, bool) {
	sample, err := sampleGPUCounters()
	if err != nil || !sample.engineValid {
		return nil, false
	}
	if len(sample.engines) == 0 && len(sample.memory) == 0 {
		return nil, true
	}

	luids := make([]uint64, 0, len(sample.engines)+len(sample.memory))
	seen := make(map[uint64]bool, cap(luids))
	for _, engine := range sample.engines {
		if !seen[engine.LUID] {
			seen[engine.LUID] = true
			luids = append(luids, engine.LUID)
		}
	}
	for _, memory := range sample.memory {
		if !seen[memory.LUID] {
			seen[memory.LUID] = true
			luids = append(luids, memory.LUID)
		}
	}

	return aggregateGPUAdapters(sample.engines, sample.memory, sample.memoryValid, gpuAdaptersForLUIDs(luids)), true
}

func sampleGPUCounters() (gpuCounterSample, error) {
	var sample gpuCounterSample
	state := &gpuPDH
	state.mu.Lock()
	defer state.mu.Unlock()

	if err := state.ensureLocked(); err != nil {
		return sample, err
	}
	if state.warmupPending {
		// The baseline collection in ensureLocked and this frame are too close
		// together to measure a rate. Skipping one frame lets the next tick
		// cover a full interval instead of publishing a meaningless zero.
		state.warmupPending = false
		return sample, nil
	}

	status, err := callProc(_PdhCollectQueryData, state.query)
	if err != nil {
		return sample, state.failLocked(err)
	}
	if status == pdhNoData {
		// The counter set has no instances at all: a valid "no GPU activity"
		// reading, not a failure, and not a fabricated 0% either.
		sample.engineValid = true
		return sample, nil
	}
	if status != errorSuccess {
		return sample, state.failLocked(pdhStatusError("PdhCollectQueryData", status))
	}

	engineItems, engineValid, err := readFormattedCounterArray(state.engine, pdhFmtDouble|pdhFmtNoCap100)
	if err != nil {
		return sample, state.failLocked(err)
	}
	if !engineValid {
		return sample, nil
	}
	sample.engineValid = true

	validItems := 0
	firstValidName := ""
	for _, item := range engineItems {
		if item.Status != pdhStatusValidData && item.Status != pdhStatusNewData {
			continue
		}
		validItems++
		if firstValidName == "" {
			firstValidName = item.Name
		}
		parsed, ok := parseGPUCounterInstance(item.Name)
		if !ok {
			continue
		}
		parsed.Utilization = item.Value
		sample.engines = append(sample.engines, parsed)
	}
	if len(engineItems) > 0 && validItems == 0 {
		// PDH listed instances but marked every value invalid, which is what a
		// too-short rate interval looks like per item. Keep the previous frame
		// rather than clearing the cards or publishing zeros.
		sample.engineValid = false
		return sample, nil
	}
	if validItems > 0 && len(sample.engines) == 0 {
		// The counter values are valid but no name parsed: this is the format
		// drift the one-shot dump exists to diagnose.
		gpuInstanceFormatOnce.Do(func() {
			log.Printf("monitor: GPU Engine instance names no longer match the documented format, first value: %q", firstValidName)
			dumpGPUCountersOnce()
		})
		sample.engineValid = false
		return sample, nil
	}

	state.ensureMemoryLocked()
	if state.memory != 0 {
		items, memoryOK, readErr := readFormattedCounterArray(state.memory, pdhFmtDouble)
		switch {
		case readErr != nil:
			// Memory is an add-on: its failure must not hide utilization.
			if !state.memoryLogged {
				log.Printf("monitor: GPU memory counter read failed: %v", readErr)
				state.memoryLogged = true
			}
		case memoryOK:
			sample.memoryValid = true
			sample.memory = make([]gpuMemorySample, 0, len(items))
			for _, item := range items {
				if item.Status != pdhStatusValidData && item.Status != pdhStatusNewData {
					continue
				}
				parsed, ok := parseGPUMemoryInstance(item.Name)
				if !ok {
					continue
				}
				parsed.Bytes = item.Value
				sample.memory = append(sample.memory, parsed)
			}
		}
	}

	return sample, nil
}

// ensureLocked opens the counter query on first use. The handles live for the
// process lifetime; a per-request open/close would add noticeable latency to
// an endpoint that is polled every second.
func (state *gpuPDHState) ensureLocked() error {
	if state.ready {
		return nil
	}
	if !state.lastAttempt.IsZero() && time.Since(state.lastAttempt) < gpuCounterRetryInterval {
		return state.lastError
	}
	state.lastAttempt = time.Now()

	var query uintptr
	status, err := callProc(_PdhOpenQuery, 0, 0, uintptr(unsafe.Pointer(&query)))
	if err != nil {
		return state.failLocked(err)
	}
	if status != errorSuccess || query == 0 {
		return state.failLocked(pdhStatusError("PdhOpenQuery", status))
	}
	state.query = query

	engine, err := addEnglishCounter(query, gpuEngineCounterPath)
	if err != nil {
		dumpGPUCountersOnce()
		return state.failLocked(err)
	}
	state.engine = engine

	// The first collection only establishes the baseline of the rate counter;
	// without it the first real sample would be PDH_INVALID_DATA.
	status, err = callProc(_PdhCollectQueryData, query)
	if err != nil {
		return state.failLocked(err)
	}
	if status != errorSuccess && status != pdhNoData {
		return state.failLocked(pdhStatusError("PdhCollectQueryData (baseline)", status))
	}

	state.ensureMemoryLocked()

	state.warmupPending = true
	state.ready = true
	state.lastError = nil
	state.loggedError = false
	return nil
}

// ensureMemoryLocked attempts the optional dedicated-memory counters. A failed
// attempt is retried on the same cooldown as the engine counter: a driver that
// registers the object a little later must not hide VRAM until the backend
// restarts, which is exactly the situation the file-level retry comment covers.
func (state *gpuPDHState) ensureMemoryLocked() {
	if state.memory != 0 {
		return
	}
	if !state.memoryAttempt.IsZero() && time.Since(state.memoryAttempt) < gpuCounterRetryInterval {
		return
	}
	state.memoryAttempt = time.Now()

	var lastErr error
	// Windows builds disagree on the memory counter set. The dedicated usage
	// lives in "GPU Adapter Memory" on older builds and in the local-memory set
	// on newer ones, where the dedicated figure is called "Local Usage".
	for _, candidate := range []struct {
		name string
		path string
	}{
		{"GPU Adapter Memory", gpuAdapterMemoryCounterPath},
		{"GPU Local Adapter Memory", gpuLocalAdapterMemoryCounterPath},
	} {
		counter, err := addEnglishCounter(state.query, candidate.path)
		if err != nil {
			lastErr = err
			continue
		}
		state.memory = counter
		log.Printf("monitor: GPU memory counters use %q", candidate.name)
		return
	}

	if !state.memoryUnavailableLogged {
		log.Printf("monitor: GPU memory counters unavailable: %v", lastErr)
		state.memoryUnavailableLogged = true
		dumpGPUCountersOnce()
	}
}

func addEnglishCounter(query uintptr, path string) (uintptr, error) {
	pathPtr, err := syscall.UTF16PtrFromString(path)
	if err != nil {
		return 0, err
	}
	var counter uintptr
	status, err := callProc(_PdhAddEnglishCounter, query,
		uintptr(unsafe.Pointer(pathPtr)), 0, uintptr(unsafe.Pointer(&counter)))
	if err != nil {
		return 0, err
	}
	if status != errorSuccess || counter == 0 {
		return 0, pdhStatusError(fmt.Sprintf("PdhAddEnglishCounterW(%q)", path), status)
	}
	return counter, nil
}

// failLocked drops the handles so the next attempt rebuilds the query from
// scratch; keeping a handle that PDH rejected would fail forever.
func (state *gpuPDHState) failLocked(err error) error {
	state.closeLocked()
	state.lastError = err
	if !state.loggedError {
		log.Printf("monitor: GPU counters unavailable: %v", err)
		state.loggedError = true
	}
	return err
}

func (state *gpuPDHState) closeLocked() {
	if state.memory != 0 {
		_, _ = callProc(_PdhRemoveCounter, state.memory)
		state.memory = 0
	}
	if state.engine != 0 {
		_, _ = callProc(_PdhRemoveCounter, state.engine)
		state.engine = 0
	}
	if state.query != 0 {
		_, _ = callProc(_PdhCloseQuery, state.query)
		state.query = 0
	}
	state.ready = false
}

// readFormattedCounterArray reads one wildcard counter. valid is false when
// PDH could not compute the value yet (typically the first sample of a rate
// counter, or a too-short interval); that must not be mistaken for a real zero.
func readFormattedCounterArray(counter uintptr, format uintptr) (items []pdhCounterItem, valid bool, err error) {
	if counter == 0 {
		return nil, false, nil
	}

	var size, count uint32
	status, err := callProc(_PdhGetFormattedCounterArrayW, counter, format,
		uintptr(unsafe.Pointer(&size)), uintptr(unsafe.Pointer(&count)), 0)
	if err != nil {
		return nil, false, err
	}
	switch status {
	case pdhNoData, pdhStatusNoInstance:
		return nil, true, nil
	case pdhInvalidData:
		return nil, false, nil
	case errorSuccess, pdhMoreData:
	default:
		return nil, false, pdhStatusError("PdhGetFormattedCounterArrayW", status)
	}

	// The instance set can grow between the sizing call and the read; one retry
	// with the updated size is the documented pattern.
	for attempt := 0; attempt < 2; attempt++ {
		if size == 0 || count == 0 {
			return nil, true, nil
		}
		if size > maxPDHCounterBuffer {
			return nil, false, fmt.Errorf("PdhGetFormattedCounterArrayW: buffer size %d exceeds %d bytes", size, maxPDHCounterBuffer)
		}
		buffer := make([]byte, size)
		status, err = callProc(_PdhGetFormattedCounterArrayW, counter, format,
			uintptr(unsafe.Pointer(&size)), uintptr(unsafe.Pointer(&count)),
			uintptr(unsafe.Pointer(&buffer[0])))
		if err != nil {
			return nil, false, err
		}
		switch status {
		case pdhMoreData:
			continue
		case pdhInvalidData:
			return nil, false, nil
		case pdhNoData, pdhStatusNoInstance:
			return nil, true, nil
		case errorSuccess:
			return convertCounterItems(buffer, count), true, nil
		default:
			return nil, false, pdhStatusError("PdhGetFormattedCounterArrayW", status)
		}
	}
	return nil, false, fmt.Errorf("PdhGetFormattedCounterArrayW: instance set kept changing")
}

func convertCounterItems(buffer []byte, count uint32) []pdhCounterItem {
	itemSize := unsafe.Sizeof(pdhFmtCounterValueItem{})
	maxCount := uint64(len(buffer)) / uint64(itemSize)
	if uint64(count) > maxCount {
		count = uint32(maxCount)
	}
	if count == 0 {
		return nil
	}

	start := uintptr(unsafe.Pointer(&buffer[0]))
	end := start + uintptr(len(buffer))
	items := unsafe.Slice((*pdhFmtCounterValueItem)(unsafe.Pointer(&buffer[0])), int(count))
	result := make([]pdhCounterItem, 0, len(items))
	for _, item := range items {
		// The name lives inside the same PDH buffer. Checking the range before
		// dereferencing keeps a bad provider pointer from reading arbitrary
		// process memory, and the remaining length bounds the NUL scan.
		name := ""
		if item.Name != nil {
			address := uintptr(unsafe.Pointer(item.Name))
			if address >= start && address < end {
				name = utf16PtrToString(item.Name, int((end-address)/2))
			}
		}
		result = append(result, pdhCounterItem{
			Name:   name,
			Value:  item.Value.DoubleValue,
			Status: item.Value.CStatus,
		})
	}
	return result
}

func utf16PtrToString(ptr *uint16, maxChars int) string {
	if ptr == nil || maxChars <= 0 {
		return ""
	}
	length := 0
	for length < maxChars {
		char := *(*uint16)(unsafe.Add(unsafe.Pointer(ptr), uintptr(length)*unsafe.Sizeof(*ptr)))
		if char == 0 {
			break
		}
		length++
	}
	return syscall.UTF16ToString(unsafe.Slice(ptr, length))
}

var (
	gpuCounterDumpOnce    sync.Once
	gpuInstanceFormatOnce sync.Once
)

// dumpGPUCountersOnce records what the local Windows actually exposes. The
// counter names in this file come from documentation and other monitoring
// tools, so on the first failing machine the scraped object contents are the
// only trustworthy diagnosis.
func dumpGPUCountersOnce() {
	gpuCounterDumpOnce.Do(func() {
		for _, object := range []string{"GPU Engine", "GPU Adapter Memory", "GPU Local Adapter Memory"} {
			counters, instances, err := enumerateCounterObject(object)
			if err != nil {
				log.Printf("monitor: GPU counter diagnostic for %q failed: %v", object, err)
				continue
			}
			shown := instances
			if len(shown) > gpuCounterDumpInstances {
				shown = append(append([]string{}, shown[:gpuCounterDumpInstances]...),
					fmt.Sprintf("... (%d more)", len(instances)-gpuCounterDumpInstances))
			}
			log.Printf("monitor: GPU counter diagnostic %q: counters=%v instances=%v", object, counters, shown)
		}
	})
}

func enumerateCounterObject(object string) ([]string, []string, error) {
	objectPtr, err := syscall.UTF16PtrFromString(object)
	if err != nil {
		return nil, nil, err
	}

	var counterChars, instanceChars uint32
	status, err := callProc(_PdhEnumObjectItemsW, 0, 0,
		uintptr(unsafe.Pointer(objectPtr)), 0, uintptr(unsafe.Pointer(&counterChars)),
		0, uintptr(unsafe.Pointer(&instanceChars)), perfDetailWizard, 0)
	if err != nil {
		return nil, nil, err
	}
	if status != errorSuccess && status != pdhMoreData {
		return nil, nil, pdhStatusError(fmt.Sprintf("PdhEnumObjectItemsW(%q)", object), status)
	}
	if counterChars > maxPDHEnumChars || instanceChars > maxPDHEnumChars {
		return nil, nil, fmt.Errorf("PdhEnumObjectItemsW(%q): buffer sizes %d/%d exceed %d UTF-16 units", object, counterChars, instanceChars, maxPDHEnumChars)
	}

	counters := make([]uint16, counterChars)
	instances := make([]uint16, instanceChars)
	status, err = callProc(_PdhEnumObjectItemsW, 0, 0,
		uintptr(unsafe.Pointer(objectPtr)),
		utf16BufferPtr(counters), uintptr(unsafe.Pointer(&counterChars)),
		utf16BufferPtr(instances), uintptr(unsafe.Pointer(&instanceChars)),
		perfDetailWizard, 0)
	if err != nil {
		return nil, nil, err
	}
	// A more-data status only means an instance appeared while enumerating;
	// whatever fit in the buffer is still useful for the diagnostic.
	if status != errorSuccess && status != pdhMoreData {
		return nil, nil, pdhStatusError(fmt.Sprintf("PdhEnumObjectItemsW(%q)", object), status)
	}
	return decodeMultiSZ(counters), decodeMultiSZ(instances), nil
}

func utf16BufferPtr(buffer []uint16) uintptr {
	if len(buffer) == 0 {
		return 0
	}
	return uintptr(unsafe.Pointer(&buffer[0]))
}

func decodeMultiSZ(buffer []uint16) []string {
	var result []string
	start := 0
	for index, char := range buffer {
		if char != 0 {
			continue
		}
		if index > start {
			result = append(result, syscall.UTF16ToString(buffer[start:index]))
		}
		start = index + 1
	}
	return result
}

type dxgiGUID struct {
	Data1 uint32
	Data2 uint16
	Data3 uint16
	Data4 [8]byte
}

type dxgiLUID struct {
	LowPart  uint32
	HighPart int32
}

type dxgiAdapterDesc1 struct {
	Description           [128]uint16
	VendorID              uint32
	DeviceID              uint32
	SubSysID              uint32
	Revision              uint32
	DedicatedVideoMemory  uintptr
	DedicatedSystemMemory uintptr
	SharedSystemMemory    uintptr
	AdapterLuid           dxgiLUID
	Flags                 uint32
}

const (
	iunknownRelease           = 2
	idxgiFactoryEnumAdapters1 = 12
	idxgiAdapterGetDesc1      = 10
	dxgiAdapterFlagSoftware   = 0x2
)

// IID_IDXGIFactory1 from dxgi.h.
var iidIDXGIFactory1 = dxgiGUID{
	Data1: 0x770aae78,
	Data2: 0xf26f,
	Data3: 0x4dba,
	Data4: [8]byte{0xa8, 0x29, 0x25, 0x3c, 0x83, 0xd1, 0xb3, 0x87},
}

var (
	dxgiFailureLogged sync.Once
	dxgiEmptyLogged   sync.Once
)

// noteDXGIFailure keeps a permanently broken DXGI from writing a line on every
// re-enumeration. The consequence is part of the message because a failed
// enumeration now hides every GPU card instead of falling back to numbered
// names.
func noteDXGIFailure(format string, args ...interface{}) {
	dxgiFailureLogged.Do(func() {
		log.Printf(format+"; GPU cards stay hidden until DXGI enumeration succeeds", args...)
	})
}

// noteDXGIEmpty covers the other empty result: enumeration worked but reported
// no adapter. Cards are built only from named DXGI adapters, so the panel keeps
// hiding the GPU metrics until an adapter appears.
func noteDXGIEmpty() {
	dxgiEmptyLogged.Do(func() {
		log.Printf("monitor: DXGI enumerated no adapters; GPU cards stay hidden")
	})
}

type gpuAdapterCache struct {
	mu        sync.Mutex
	fetchedAt time.Time
	adapters  []gpuAdapterInfo
	indexed   map[uint64]bool
}

var dxgiAdapters gpuAdapterCache

// gpuAdaptersForLUIDs caches the DXGI adapter list between samples and rebuilds
// it when the TTL expires or a LUID appears that the cache does not know yet.
// A failed enumeration keeps the empty cache for one TTL instead of running
// once per sample.
func gpuAdaptersForLUIDs(luids []uint64) []gpuAdapterInfo {
	cache := &dxgiAdapters
	cache.mu.Lock()
	defer cache.mu.Unlock()

	stale := cache.fetchedAt.IsZero() || time.Since(cache.fetchedAt) >= dxgiAdapterCacheTTL
	unknown := false
	for _, luid := range luids {
		if !cache.indexed[luid] {
			unknown = true
			break
		}
	}
	if !stale && !(unknown && len(cache.adapters) > 0) {
		return cache.adapters
	}

	cache.adapters = enumerateGPUAdapters()
	cache.fetchedAt = time.Now()
	cache.indexed = make(map[uint64]bool, len(cache.adapters))
	for _, adapter := range cache.adapters {
		cache.indexed[adapter.LUID] = true
	}
	return cache.adapters
}

// enumerateGPUAdapters supplies names and dedicated VRAM for the LUIDs in the
// counter instance names. Any failure is non-fatal: the caller publishes no GPU
// cards, and counter sampling keeps running in case DXGI recovers.
func enumerateGPUAdapters() (adapters []gpuAdapterInfo) {
	defer func() {
		// Raw COM calls cannot return errors for a corrupted vtable; a panic
		// here must not escape into the backend's request path.
		if recovered := recover(); recovered != nil {
			noteDXGIFailure("monitor: DXGI adapter enumeration panicked: %v", recovered)
			adapters = nil
		}
	}()

	if err := procCreateDXGIFactory1.Find(); err != nil {
		noteDXGIFailure("monitor: DXGI unavailable: %v", err)
		return nil
	}

	var factory unsafe.Pointer
	hr, _, _ := procCreateDXGIFactory1.Call(
		uintptr(unsafe.Pointer(&iidIDXGIFactory1)), uintptr(unsafe.Pointer(&factory)))
	if int32(uint32(hr)) != 0 || factory == nil {
		noteDXGIFailure("monitor: CreateDXGIFactory1 failed: 0x%08X", uint32(hr))
		return nil
	}
	defer comCall(factory, iunknownRelease)

	for index := uint32(0); index < maxDXGIAdapters; index++ {
		var adapter unsafe.Pointer
		hr = comCall(factory, idxgiFactoryEnumAdapters1,
			uintptr(index), uintptr(unsafe.Pointer(&adapter)))
		if int32(uint32(hr)) != 0 || adapter == nil {
			// DXGI_ERROR_NOT_FOUND terminates the enumeration.
			break
		}

		var desc dxgiAdapterDesc1
		hr = comCall(adapter, idxgiAdapterGetDesc1, uintptr(unsafe.Pointer(&desc)))
		comCall(adapter, iunknownRelease)
		if int32(uint32(hr)) != 0 {
			continue
		}

		name := strings.TrimSpace(syscall.UTF16ToString(desc.Description[:]))
		// The software flag is not set for the Basic Render Driver on every
		// Windows edition, so the description is checked as well.
		software := desc.Flags&dxgiAdapterFlagSoftware != 0 ||
			strings.Contains(strings.ToLower(name), "microsoft basic render")
		adapters = append(adapters, gpuAdapterInfo{
			LUID:     uint64(uint32(desc.AdapterLuid.HighPart))<<32 | uint64(desc.AdapterLuid.LowPart),
			Name:     name,
			VRAM:     float64(desc.DedicatedVideoMemory),
			Flags:    desc.Flags,
			Software: software,
		})
	}
	// Only the normal end of the loop is reached when enumeration succeeded;
	// the failure paths return earlier with their own one-time notice.
	if len(adapters) == 0 {
		noteDXGIEmpty()
	}
	return adapters
}

func comCall(object unsafe.Pointer, index int, args ...uintptr) uintptr {
	vtable := *(*unsafe.Pointer)(object)
	method := *(*uintptr)(unsafe.Add(vtable, uintptr(index)*unsafe.Sizeof(uintptr(0))))
	callArgs := make([]uintptr, 0, len(args)+1)
	callArgs = append(callArgs, uintptr(object))
	callArgs = append(callArgs, args...)
	result, _, _ := syscall.SyscallN(method, callArgs...)
	return result
}
