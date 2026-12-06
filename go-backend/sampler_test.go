package main

import (
	"os"
	"reflect"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/distatus/battery"
)

// The handlers only read the sampler cache, so every test needs it warm.
// The background ticker is deliberately left off: the GPU tests swap the
// injectable query and need no concurrent sampler reads while doing so.
func TestMain(m *testing.M) {
	seedSamples()
	os.Exit(m.Run())
}

// waitForGPUSampleIdle waits until no GPU query is in flight. It also gives the
// tests a happens-before edge with the sampling goroutine, so swapping
// queryGPUUtilization afterwards is race-free.
func waitForGPUSampleIdle(t *testing.T) {
	t.Helper()
	deadline := time.Now().Add(2 * time.Second)
	for time.Now().Before(deadline) {
		gpuSampleMu.Lock()
		idle := gpuSampleStarted.IsZero()
		gpuSampleMu.Unlock()
		if idle {
			return
		}
		time.Sleep(time.Millisecond)
	}
	t.Fatal("GPU sampler did not return to idle")
}

func TestSamplerPublishesCPURange(t *testing.T) {
	got := currentCPUPercent()
	if got < 0 || got > 100 {
		t.Fatalf("sampled cpu percent out of range: %f", got)
	}
}

func TestSamplerWithoutBatteryPublishesZero(t *testing.T) {
	batteries, err := battery.GetAll()
	if err == nil && len(batteries) > 0 {
		t.Skip("machine has a battery; the sign depends on its state")
	}

	setBatteryWatts(-1)
	// Battery-only assertion: do not start a GPU goroutine that a later test
	// would have to wait for.
	setGPUEnabled(false)
	refreshSamples()
	if got := currentBatteryWatts(); got != 0 {
		t.Fatalf("expected 0 without a battery, got %f", got)
	}
}

// The cache is read by every request while the sampler keeps writing it.
func TestSamplerCacheIsSafeForConcurrentReaders(t *testing.T) {
	var wg sync.WaitGroup
	for i := 0; i < 8; i++ {
		wg.Add(1)
		go func() {
			defer wg.Done()
			for j := 0; j < 200; j++ {
				if v := currentCPUPercent(); v < 0 || v > 100 {
					t.Errorf("cpu percent out of range: %f", v)
					return
				}
			}
		}()
	}
	wg.Wait()
}

func TestGPUCacheRoundTrip(t *testing.T) {
	want := []gpuAdapter{{Name: "Card A", Utilization: 12.5, MemUsed: 1024, MemTotal: 2048}}
	setGPUAdapters(want)
	if got := currentGPUAdapters(); !reflect.DeepEqual(got, want) {
		t.Fatalf("gpu adapters = %+v, want %+v", got, want)
	}

	setGPUAdapters(nil)
	if got := currentGPUAdapters(); got != nil {
		t.Fatalf("gpu adapters = %+v, want nil", got)
	}
}

func TestFailedGPUSampleKeepsPreviousAdapters(t *testing.T) {
	want := []gpuAdapter{{Name: "Card A", Utilization: 12}}
	setGPUAdapters(want)
	t.Cleanup(func() { setGPUAdapters(nil) })

	applyGPUSample(nil, false)
	if got := currentGPUAdapters(); !reflect.DeepEqual(got, want) {
		t.Fatalf("failed sample cleared the cache: %+v", got)
	}

	applyGPUSample(nil, true)
	if got := currentGPUAdapters(); got != nil {
		t.Fatalf("successful empty sample should clear the cache, got %+v", got)
	}
}

// A machine with every GPU metric disabled must not pay for PDH/DXGI work, and
// a skipped sample must keep the last published list instead of clearing it.
func TestGPUSamplingIsGated(t *testing.T) {
	waitForGPUSampleIdle(t)
	previousQuery := queryGPUUtilization
	t.Cleanup(func() {
		queryGPUUtilization = previousQuery
		setGPUEnabled(false)
		setGPUAdapters(nil)
	})

	var calls atomic.Int32
	queryGPUUtilization = func() ([]gpuAdapter, bool) {
		calls.Add(1)
		return []gpuAdapter{{Name: "Injected", Utilization: 1}}, true
	}

	setGPUEnabled(false)
	want := []gpuAdapter{{Name: "Card A", Utilization: 33}}
	setGPUAdapters(want)

	refreshGPUAdapters()
	// Give a wrongly started goroutine a chance to run before asserting.
	time.Sleep(20 * time.Millisecond)

	if got := calls.Load(); got != 0 {
		t.Fatalf("GPU query ran %d times while sampling was disabled", got)
	}
	if got := currentGPUAdapters(); !reflect.DeepEqual(got, want) {
		t.Fatalf("disabled GPU sampling changed the cache: %+v", got)
	}
}

func TestGPUPanicKeepsSamplerAlive(t *testing.T) {
	waitForGPUSampleIdle(t)
	previousQuery := queryGPUUtilization
	t.Cleanup(func() {
		waitForGPUSampleIdle(t)
		queryGPUUtilization = previousQuery
		setGPUEnabled(false)
		setGPUAdapters(nil)
	})

	want := []gpuAdapter{{Name: "Card A", Utilization: 12}}
	setGPUAdapters(want)
	setGPUEnabled(true)

	queryGPUUtilization = func() ([]gpuAdapter, bool) {
		panic("controlled GPU panic")
	}
	refreshGPUAdapters()
	waitForGPUSampleIdle(t)

	// Recovering must leave the previous reading untouched.
	if got := currentGPUAdapters(); !reflect.DeepEqual(got, want) {
		t.Fatalf("panic changed the cache: %+v", got)
	}

	// The in-flight sentinel must have been reset, so the next tick samples.
	queryGPUUtilization = func() ([]gpuAdapter, bool) {
		return []gpuAdapter{{Name: "Card B", Utilization: 21}}, true
	}
	refreshGPUAdapters()
	waitForGPUSampleIdle(t)
	if got := currentGPUAdapters(); len(got) != 1 || got[0].Name != "Card B" {
		t.Fatalf("sampler did not recover after a panic: %+v", got)
	}
}

func TestGPUSamplingTimeoutClearsStaleCache(t *testing.T) {
	waitForGPUSampleIdle(t)
	previousQuery := queryGPUUtilization
	previousTimeout := gpuSampleTimeout
	t.Cleanup(func() {
		waitForGPUSampleIdle(t)
		queryGPUUtilization = previousQuery
		gpuSampleTimeout = previousTimeout
		setGPUEnabled(false)
		setGPUAdapters(nil)
	})

	entered := make(chan struct{})
	release := make(chan struct{})
	var enteredOnce, releaseOnce sync.Once
	releaseQuery := func() { releaseOnce.Do(func() { close(release) }) }
	// Unblock the query even when an assertion fails before the explicit
	// release, so the cleanup never waits on a goroutine the test abandoned.
	defer releaseQuery()
	var calls atomic.Int32
	queryGPUUtilization = func() ([]gpuAdapter, bool) {
		calls.Add(1)
		enteredOnce.Do(func() { close(entered) })
		<-release
		return []gpuAdapter{{Name: "Card A", Utilization: 77}}, true
	}

	gpuSampleTimeout = 10 * time.Millisecond
	setGPUAdapters([]gpuAdapter{{Name: "Card A", Utilization: 10}})
	setGPUEnabled(true)

	refreshGPUAdapters()
	<-entered

	// Each call after the timeout counts one skipped tick; the cache must stay
	// until the stale limit is reached.
	for i := 0; i < gpuStaleSkipTicks-1; i++ {
		time.Sleep(30 * time.Millisecond)
		refreshGPUAdapters()
	}
	if got := currentGPUAdapters(); len(got) != 1 {
		t.Fatalf("cache cleared before the stale limit: %+v", got)
	}

	time.Sleep(30 * time.Millisecond)
	refreshGPUAdapters()

	if got := calls.Load(); got != 1 {
		t.Fatalf("blocked GPU query started %d concurrent calls, want 1", got)
	}
	if got := currentGPUAdapters(); got != nil {
		t.Fatalf("stale cache was not cleared: %+v", got)
	}

	// Let the blocked query finish; the sentinel must reset and a new sample
	// must be allowed.
	releaseQuery()
	waitForGPUSampleIdle(t)

	nextEntered := make(chan struct{})
	queryGPUUtilization = func() ([]gpuAdapter, bool) {
		close(nextEntered)
		return nil, true
	}
	refreshGPUAdapters()
	<-nextEntered
	waitForGPUSampleIdle(t)
}
