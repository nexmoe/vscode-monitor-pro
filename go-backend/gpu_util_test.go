package main

import (
	"encoding/json"
	"math"
	"reflect"
	"testing"
)

func testEngine(luid uint64, phys, eng uint32, engType string, utilization float64) gpuEngineSample {
	return gpuEngineSample{LUID: luid, Phys: phys, Eng: eng, EngType: engType, Utilization: utilization}
}

func testMemory(luid uint64, phys uint32, bytes float64) gpuMemorySample {
	return gpuMemorySample{LUID: luid, Phys: phys, Bytes: bytes}
}

func wantAdapter(name string, utilization, memUsed, memTotal float64) gpuAdapter {
	return gpuAdapter{Name: name, Utilization: utilization, MemUsed: memUsed, MemTotal: memTotal}
}

func testLUID(high, low uint32) uint64 {
	return uint64(high)<<32 | uint64(low)
}

func TestParseGPUCounterInstance(t *testing.T) {
	const luid = "luid_0x00000000_0x0000ABCD"

	tests := []struct {
		name string
		in   string
		want gpuEngineSample
		ok   bool
	}{
		{
			name: "3D engine",
			in:   "pid_1234_" + luid + "_phys_0_eng_0_engtype_3D",
			want: gpuEngineSample{LUID: 0xABCD, Phys: 0, Eng: 0, EngType: "3D"},
			ok:   true,
		},
		{
			name: "camel case engine type",
			in:   "pid_42_" + luid + "_phys_1_eng_2_engtype_VideoDecode",
			want: gpuEngineSample{LUID: 0xABCD, Phys: 1, Eng: 2, EngType: "VideoDecode"},
			ok:   true,
		},
		{
			name: "engine type containing underscores",
			in:   "pid_7_" + luid + "_phys_0_eng_1_engtype_My_Custom_Engine",
			want: gpuEngineSample{LUID: 0xABCD, Phys: 0, Eng: 1, EngType: "My_Custom_Engine"},
			ok:   true,
		},
		{
			name: "numeric suffix after the engine type is part of engtype",
			in:   "pid_7_" + luid + "_phys_0_eng_1_engtype_Compute_0",
			want: gpuEngineSample{LUID: 0xABCD, Phys: 0, Eng: 1, EngType: "Compute_0"},
			ok:   true,
		},
		{
			name: "non-zero LUID high part",
			in:   "pid_7_luid_0x00000012_0x34567890_phys_0_eng_0_engtype_Copy",
			want: gpuEngineSample{LUID: testLUID(0x12, 0x34567890), EngType: "Copy"},
			ok:   true,
		},
		{
			name: "missing pid",
			in:   luid + "_phys_0_eng_0_engtype_3D",
		},
		{
			name: "missing luid",
			in:   "pid_1_phys_0_eng_0_engtype_3D",
		},
		{
			name: "truncated luid",
			in:   "pid_1_luid_0x00000000_phys_0_eng_0_engtype_3D",
		},
		{
			name: "missing phys",
			in:   "pid_1_" + luid + "_eng_0_engtype_3D",
		},
		{
			name: "missing eng",
			in:   "pid_1_" + luid + "_phys_0_engtype_3D",
		},
		{
			name: "missing engtype",
			in:   "pid_1_" + luid + "_phys_0_eng_0",
		},
		{
			name: "empty engine type",
			in:   "pid_1_" + luid + "_phys_0_eng_0_engtype_",
		},
		{
			name: "non-numeric pid",
			in:   "pid_abc_" + luid + "_phys_0_eng_0_engtype_3D",
		},
		{
			name: "non-numeric phys",
			in:   "pid_1_" + luid + "_phys_x_eng_0_engtype_3D",
		},
		{
			name: "invalid luid hex",
			in:   "pid_1_luid_0x00000000_0xZZZZABCD_phys_0_eng_0_engtype_3D",
		},
		{
			name: "empty instance",
			in:   "",
		},
		{
			name: "garbage",
			in:   "something_else",
		},
	}

	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			got, ok := parseGPUCounterInstance(tc.in)
			if ok != tc.ok {
				t.Fatalf("ok = %v, want %v", ok, tc.ok)
			}
			if ok && !reflect.DeepEqual(got, tc.want) {
				t.Fatalf("sample = %+v, want %+v", got, tc.want)
			}
		})
	}
}

func TestParseGPUMemoryInstance(t *testing.T) {
	tests := []struct {
		name string
		in   string
		want gpuMemorySample
		ok   bool
	}{
		{
			name: "valid",
			in:   "luid_0x00000000_0x0000ABCD_phys_0",
			want: gpuMemorySample{LUID: 0xABCD, Phys: 0},
			ok:   true,
		},
		{
			name: "high LUID part",
			in:   "luid_0x00000012_0x34567890_phys_1",
			want: gpuMemorySample{LUID: testLUID(0x12, 0x34567890), Phys: 1},
			ok:   true,
		},
		{
			name: "newer counter set adds a part field",
			in:   "luid_0x00000000_0x0000ABCD_phys_0_part_0",
			want: gpuMemorySample{LUID: 0xABCD, Phys: 0},
			ok:   true,
		},
		{
			name: "missing phys",
			in:   "luid_0x00000000_0x0000ABCD",
		},
		{
			name: "missing luid",
			in:   "phys_0",
		},
		{
			name: "garbage",
			in:   "not_an_instance",
		},
	}

	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			got, ok := parseGPUMemoryInstance(tc.in)
			if ok != tc.ok {
				t.Fatalf("ok = %v, want %v", ok, tc.ok)
			}
			if ok && got != tc.want {
				t.Fatalf("sample = %+v, want %+v", got, tc.want)
			}
		})
	}
}

func TestAggregateGPUAdapters(t *testing.T) {
	const luidA = uint64(0x1000)
	const luidB = uint64(0x2000)

	adapterA := gpuAdapterInfo{LUID: luidA, Name: "Card A", VRAM: 8 * 1024 * 1024 * 1024}
	adapterB := gpuAdapterInfo{LUID: luidB, Name: "Card B", VRAM: 4 * 1024 * 1024 * 1024}

	tests := []struct {
		name        string
		engines     []gpuEngineSample
		memory      []gpuMemorySample
		memoryValid bool
		adapters    []gpuAdapterInfo
		want        []gpuAdapter
	}{
		{
			name: "empty input",
		},
		{
			name: "busiest engine represents the adapter instead of the sum",
			engines: []gpuEngineSample{
				testEngine(luidA, 0, 0, "3D", 60),
				testEngine(luidA, 0, 1, "Copy", 30),
			},
			adapters: []gpuAdapterInfo{adapterA},
			want:     []gpuAdapter{wantAdapter("Card A", 60, 0, 0)},
		},
		{
			name: "same engine across processes is summed",
			engines: []gpuEngineSample{
				testEngine(luidA, 0, 0, "3D", 30),
				testEngine(luidA, 0, 0, "3D", 25),
				testEngine(luidA, 0, 1, "Copy", 10),
			},
			adapters: []gpuAdapterInfo{adapterA},
			want:     []gpuAdapter{wantAdapter("Card A", 55, 0, 0)},
		},
		{
			name: "fields appended after engtype do not split one engine",
			engines: []gpuEngineSample{
				testEngine(luidA, 0, 0, "3D", 40),
				testEngine(luidA, 0, 0, "3D_session_1", 40),
			},
			adapters: []gpuAdapterInfo{adapterA},
			want:     []gpuAdapter{wantAdapter("Card A", 80, 0, 0)},
		},
		{
			name: "values above 100 are clamped",
			engines: []gpuEngineSample{
				testEngine(luidA, 0, 0, "3D", 70),
				testEngine(luidA, 0, 0, "3D", 60),
			},
			adapters: []gpuAdapterInfo{adapterA},
			want:     []gpuAdapter{wantAdapter("Card A", 100, 0, 0)},
		},
		{
			name: "negative values are clamped",
			engines: []gpuEngineSample{
				testEngine(luidA, 0, 0, "3D", -5),
			},
			adapters: []gpuAdapterInfo{adapterA},
			want:     []gpuAdapter{wantAdapter("Card A", 0, 0, 0)},
		},
		{
			name: "adapters are sorted by LUID and labelled from DXGI",
			engines: []gpuEngineSample{
				testEngine(luidB, 0, 0, "3D", 40),
				testEngine(luidA, 0, 0, "3D", 20),
			},
			adapters: []gpuAdapterInfo{adapterB, adapterA},
			want: []gpuAdapter{
				wantAdapter("Card A", 20, 0, 0),
				wantAdapter("Card B", 40, 0, 0),
			},
		},
		{
			// A LUID with engine and memory counters but no DXGI adapter has no
			// name and no capacity. Publishing it would recreate the numbered
			// ghost card this backend must not render.
			name: "LUID absent from DXGI is dropped",
			engines: []gpuEngineSample{
				testEngine(luidB, 0, 0, "3D", 10),
				testEngine(luidA, 0, 0, "3D", 30),
			},
			memory: []gpuMemorySample{
				testMemory(luidB, 0, 512),
			},
			memoryValid: true,
			adapters:    []gpuAdapterInfo{adapterA},
			want:        []gpuAdapter{wantAdapter("Card A", 30, 0, 0)},
		},
		{
			name: "no DXGI adapters means no cards",
			engines: []gpuEngineSample{
				testEngine(luidA, 0, 0, "3D", 30),
			},
			memory: []gpuMemorySample{
				testMemory(luidB, 0, 512),
			},
			memoryValid: true,
			want:        nil,
		},
		{
			name: "nameless DXGI adapter is not rendered",
			engines: []gpuEngineSample{
				testEngine(luidA, 0, 0, "3D", 30),
			},
			adapters: []gpuAdapterInfo{{LUID: luidA}},
			want:     nil,
		},
		{
			// The engine half of the GPU feature is healthy but the memory
			// counters are missing; the DXGI capacity must not turn into a
			// permanent 0/capacity reading.
			name: "engine readings without memory must not claim capacity",
			engines: []gpuEngineSample{
				testEngine(luidA, 0, 0, "3D", 50),
			},
			adapters: []gpuAdapterInfo{adapterA},
			want:     []gpuAdapter{wantAdapter("Card A", 50, 0, 0)},
		},
		{
			name: "software adapters are excluded",
			engines: []gpuEngineSample{
				testEngine(luidA, 0, 0, "3D", 50),
				testEngine(0, 0, 0, "3D", 90),
			},
			memory: []gpuMemorySample{
				testMemory(luidA, 0, 1024),
				testMemory(0, 0, 2048),
			},
			memoryValid: true,
			adapters: []gpuAdapterInfo{
				adapterA,
				{LUID: 0, Name: "Microsoft Basic Render Driver", Software: true},
			},
			want: []gpuAdapter{wantAdapter("Card A", 50, 1024, adapterA.VRAM)},
		},
		{
			name: "memory is summed per adapter and capped at DXGI capacity",
			memory: []gpuMemorySample{
				testMemory(luidA, 0, 3000),
				testMemory(luidA, 1, 500),
			},
			memoryValid: true,
			adapters:    []gpuAdapterInfo{{LUID: luidA, Name: "Card A", VRAM: 3200}},
			want:        []gpuAdapter{wantAdapter("Card A", 0, 3200, 3200)},
		},
		{
			name: "memory-only adapter is kept as idle",
			memory: []gpuMemorySample{
				testMemory(luidA, 0, 128),
			},
			memoryValid: true,
			adapters:    []gpuAdapterInfo{{LUID: luidA, Name: "Card A", VRAM: 1024}},
			want:        []gpuAdapter{wantAdapter("Card A", 0, 128, 1024)},
		},
		{
			// A zero-byte instance is a real reading, unlike a missing one, so
			// the capacity stays and the chart legitimately shows 0/total.
			name: "explicit zero-byte memory instance keeps the capacity",
			memory: []gpuMemorySample{
				testMemory(luidA, 0, 0),
			},
			memoryValid: true,
			adapters:    []gpuAdapterInfo{{LUID: luidA, Name: "Card A", VRAM: 1024}},
			want:        []gpuAdapter{wantAdapter("Card A", 0, 0, 1024)},
		},
		{
			// Negative bytes are not a reading; exposing the capacity would
			// produce the same fabricated 0/capacity this feature avoids.
			name: "negative memory reading is ignored",
			engines: []gpuEngineSample{
				testEngine(luidA, 0, 0, "3D", 25),
			},
			memory: []gpuMemorySample{
				testMemory(luidB, 0, -1),
			},
			memoryValid: true,
			adapters:    []gpuAdapterInfo{adapterA, adapterB},
			want:        []gpuAdapter{wantAdapter("Card A", 25, 0, 0)},
		},
		{
			name: "non-finite samples are dropped",
			engines: []gpuEngineSample{
				testEngine(luidA, 0, 0, "3D", 40),
				testEngine(luidA, 0, 1, "Copy", math.NaN()),
			},
			memory: []gpuMemorySample{
				testMemory(luidA, 0, 1024),
			},
			memoryValid: true,
			adapters:    []gpuAdapterInfo{adapterA},
			want:        []gpuAdapter{wantAdapter("Card A", 40, 1024, adapterA.VRAM)},
		},
	}

	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			got := aggregateGPUAdapters(tc.engines, tc.memory, tc.memoryValid, tc.adapters)
			if !reflect.DeepEqual(got, tc.want) {
				t.Fatalf("adapters = %+v, want %+v", got, tc.want)
			}
		})
	}
}

func TestGPUAdapterJSONShape(t *testing.T) {
	payload, err := json.Marshal(gpuAdapter{Name: "Card A", Utilization: 12.5, MemUsed: 1024, MemTotal: 2048})
	if err != nil {
		t.Fatalf("marshal: %v", err)
	}
	want := `{"model":"Card A","utilization":12.5,"memUsed":1024,"memTotal":2048}`
	if string(payload) != want {
		t.Fatalf("json = %s, want %s", payload, want)
	}
}
