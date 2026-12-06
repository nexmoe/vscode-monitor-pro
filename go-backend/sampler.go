package main

import (
	"log"
	"sync"
	"time"

	"github.com/distatus/battery"
)

// One backend process serves every VS Code window, so metrics that are derived
// from the request pattern must not be computed inside a request: CPU usage and
// GPU engine utilization are deltas between two observations, and battery power
// is a rolling window, so interleaved requests from N windows would each
// measure a shorter interval and disagree with each other. The sampler refreshes
// them on a fixed cadence and the handlers only read the cached values.
const (
	samplerInterval = time.Second
	// The CPU sources establish their baseline on the first call, so a second
	// call after a short warm-up is needed to publish a real delta instead of 0.
	samplerWarmup = 250 * time.Millisecond
	// Rolling window over battery charge-rate samples, kept from the previous
	// per-request behaviour (5 samples, now one per sampler tick).
	sampleWindow = 5
	// Consecutive skipped ticks after which the cached cards are dropped. One
	// slow sample is tolerable, but three missed ticks at the one-second
	// cadence means the panel has shown stale numbers for roughly three
	// seconds; hiding the cards is safer than freezing a plausible-looking
	// curve.
	gpuStaleSkipTicks = 3
)

// gpuSampleTimeout is a variable so tests can shorten the window instead of
// sleeping for the production value.
var gpuSampleTimeout = 800 * time.Millisecond

var (
	metricsMu    sync.RWMutex
	cpuPercent   float64
	batteryWatts float64
	gpuAdapters  []gpuAdapter
	gpuEnabled   bool

	powerHistory     []float64
	powerHistoryMu   sync.Mutex
	lastBatteryState string

	gpuSampleMu           sync.Mutex
	gpuSampleStarted      time.Time
	gpuSampleTimeoutShown bool
	gpuSampleMisses       int
	gpuStaleNotified      bool
	gpuPanicOnce          sync.Once
)

// queryGPUUtilization is the platform sampler seam. Tests substitute it to
// exercise gating, panic recovery and the timeout path without PDH/DXGI.
var queryGPUUtilization = queryGPUUtilizationPlatform

// seedSamples warms the caches synchronously, so the first request after
// startup already gets a real value.
func seedSamples() {
	refreshSamples()
	time.Sleep(samplerWarmup)
	refreshSamples()
}

func startSampler() {
	seedSamples()

	go func() {
		for range time.NewTicker(samplerInterval).C {
			refreshSamples()
		}
	}()
}

func refreshSamples() {
	// A failed sample keeps the previous value rather than publishing a zero.
	if perc, err := getCPUPercent(0, false); err == nil && len(perc) > 0 {
		setCPUPercent(perc[0])
	}
	setBatteryWatts(sampleBatteryWatts())
	refreshGPUAdapters()
}

// refreshGPUAdapters samples GPU data on the same cadence as CPU and battery.
// The rate counter behind GPU utilization needs two observations, and every
// VS Code window polls the shared backend independently; deriving that interval
// inside a request would make it follow the request pattern and produce short,
// invalid intervals. A request arms the sampler only when its metric list needs
// GPU data; a request without ?metrics asks for the full payload and therefore
// arms it too.
func refreshGPUAdapters() {
	if !currentGPUEnabled() {
		return
	}

	clearStaleCache := false
	gpuSampleMu.Lock()
	if !gpuSampleStarted.IsZero() {
		if time.Since(gpuSampleStarted) >= gpuSampleTimeout {
			gpuSampleMisses++
			if !gpuSampleTimeoutShown {
				log.Printf("monitor: GPU sampling has not returned within %s; skipping samples until it does", gpuSampleTimeout)
				gpuSampleTimeoutShown = true
			}
			if gpuSampleMisses >= gpuStaleSkipTicks && !gpuStaleNotified {
				gpuStaleNotified = true
				clearStaleCache = true
				log.Printf("monitor: GPU readings have not updated for %d consecutive samples; hiding the cached cards", gpuSampleMisses)
			}
		}
		gpuSampleMu.Unlock()
		if clearStaleCache {
			// Clearing outside gpuSampleMu avoids taking the two locks in
			// opposite orders from the sampling goroutine.
			setGPUAdapters(nil)
		}
		return
	}
	gpuSampleStarted = time.Now()
	gpuSampleMu.Unlock()

	// The query runs on its own goroutine so a stalled PDH call cannot stop
	// CPU/battery sampling. The single in-flight guard above bounds it to one
	// goroutine no matter how often it hangs.
	go func() {
		defer func() {
			gpuSampleMu.Lock()
			gpuSampleStarted = time.Time{}
			gpuSampleTimeoutShown = false
			gpuSampleMisses = 0
			gpuStaleNotified = false
			gpuSampleMu.Unlock()
		}()

		applyGPUSample(sampleGPUAdaptersSafely())
	}()
}

// applyGPUSample publishes a successful reading and ignores a failed one, so a
// transient PDH error never erases the last known cards.
func applyGPUSample(adapters []gpuAdapter, ok bool) {
	if ok {
		setGPUAdapters(adapters)
	}
}

// sampleGPUAdaptersSafely keeps a panic in the platform GPU code from killing
// the process: the Go runtime does not unwind a panicking goroutine through
// the HTTP server, so an unrecovered panic would stop every metric at once.
func sampleGPUAdaptersSafely() (adapters []gpuAdapter, ok bool) {
	defer func() {
		if recovered := recover(); recovered != nil {
			gpuPanicOnce.Do(func() {
				log.Printf("monitor: GPU collection panicked: %v", recovered)
			})
			adapters, ok = nil, false
		}
	}()
	return queryGPUUtilization()
}

// sampleBatteryWatts advances the rolling window and returns signed net power:
// positive while charging, negative while discharging, 0 otherwise.
func sampleBatteryWatts() float64 {
	batteries, err := battery.GetAll()
	if err != nil || len(batteries) == 0 {
		return 0
	}

	bat := batteries[0]
	avg := averagePowerRate(bat)

	switch bat.State.String() {
	case "Charging":
		return avg
	case "Discharging":
		return -avg
	default:
		return 0
	}
}

// averagePowerRate appends the battery's current charge rate to the rolling
// window and returns the average of the window. The window is reset when the
// battery switches between charging and discharging, so the average never
// mixes the two states.
func averagePowerRate(bat *battery.Battery) float64 {
	powerHistoryMu.Lock()
	defer powerHistoryMu.Unlock()

	currentState := bat.State.String()
	if currentState != lastBatteryState && (currentState == "Charging" || currentState == "Discharging") {
		powerHistory = nil
		lastBatteryState = currentState
	}

	rate := bat.ChargeRate / 1000
	powerHistory = append(powerHistory, rate)
	if len(powerHistory) > sampleWindow {
		powerHistory = powerHistory[1:]
	}

	var sum float64
	for _, r := range powerHistory {
		sum += r
	}
	if len(powerHistory) == 0 {
		return 0
	}
	return sum / float64(len(powerHistory))
}

func setCPUPercent(v float64) {
	metricsMu.Lock()
	cpuPercent = v
	metricsMu.Unlock()
}

func setBatteryWatts(v float64) {
	metricsMu.Lock()
	batteryWatts = v
	metricsMu.Unlock()
}

func setGPUEnabled(enabled bool) {
	metricsMu.Lock()
	gpuEnabled = enabled
	metricsMu.Unlock()
}

func currentGPUEnabled() bool {
	metricsMu.RLock()
	defer metricsMu.RUnlock()
	return gpuEnabled
}

// setGPUAdapters replaces the cached slice; it never mutates the slice it
// receives, so currentGPUAdapters may hand the same slice to concurrent
// readers after releasing the lock.
func setGPUAdapters(adapters []gpuAdapter) {
	metricsMu.Lock()
	gpuAdapters = adapters
	metricsMu.Unlock()
}

func currentGPUAdapters() []gpuAdapter {
	metricsMu.RLock()
	defer metricsMu.RUnlock()
	return gpuAdapters
}

// currentCPUPercent returns the last sampled overall CPU usage.
func currentCPUPercent() float64 {
	metricsMu.RLock()
	defer metricsMu.RUnlock()
	return cpuPercent
}

// currentBatteryWatts returns the last sampled battery net power.
func currentBatteryWatts() float64 {
	metricsMu.RLock()
	defer metricsMu.RUnlock()
	return batteryWatts
}
