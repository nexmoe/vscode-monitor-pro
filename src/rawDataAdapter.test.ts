import { strict as assert } from "assert";
import { RawDataAdapter } from "./rawDataAdapter";
import type { GoAllResponse, GoDiskIOCountersStat } from "./rawDataTypes";

function emptyRaw(): GoAllResponse {
  return {
    cpu: {},
    memory: {},
    disk: {},
    network: {},
    host: {},
    battery: null,
  } as unknown as GoAllResponse;
}

function diskCounter(
  name: string,
  readBytes: number,
  writeBytes: number,
): GoDiskIOCountersStat {
  return { name, readBytes, writeBytes } as GoDiskIOCountersStat;
}

describe("RawDataAdapter GPU mapping", () => {
  it("maps Go adapters to GpuCards and leaves temperature at zero", () => {
    const raw = emptyRaw();
    raw.gpu = [
      { model: "Card A", utilization: 42.5, memUsed: 1024, memTotal: 2048 },
      { model: "Card B", utilization: 0, memUsed: 0, memTotal: 0 },
    ];

    const cards = new RawDataAdapter().toSnapshot(raw).gpu.cards;

    assert.deepEqual(cards, [
      {
        model: "Card A",
        utilization: 42.5,
        temperature: 0,
        memUsed: 1024,
        memTotal: 2048,
      },
      {
        model: "Card B",
        utilization: 0,
        temperature: 0,
        memUsed: 0,
        memTotal: 0,
      },
    ]);
  });

  it("keeps the card list empty when the backend has no GPU field", () => {
    const cards = new RawDataAdapter().toSnapshot(emptyRaw()).gpu.cards;
    assert.deepEqual(cards, []);
  });

  it("contains a malformed GPU payload to the GPU dimension", () => {
    const raw = emptyRaw();
    raw.gpu = "not-an-array" as unknown as GoAllResponse["gpu"];

    const snapshot = new RawDataAdapter().toSnapshot(raw);

    assert.deepEqual(snapshot.gpu.cards, []);
    assert.equal(snapshot.currentLoad, 0);
  });

  it("drops cards without a model name instead of inventing a placeholder", () => {
    const raw = emptyRaw();
    raw.gpu = [
      { model: "", utilization: 10, memUsed: 0, memTotal: 0 },
      { model: "   ", utilization: 20, memUsed: 0, memTotal: 0 },
      { model: "Card B", utilization: 30, memUsed: 0, memTotal: 0 },
    ];

    const cards = new RawDataAdapter().toSnapshot(raw).gpu.cards;

    assert.deepEqual(cards, [
      {
        model: "Card B",
        utilization: 30,
        temperature: 0,
        memUsed: 0,
        memTotal: 0,
      },
    ]);
  });

  it("sanitizes non-finite and out-of-range GPU numbers", () => {
    const raw = emptyRaw();
    raw.gpu = [
      {
        model: "Card A",
        utilization: -50,
        memUsed: -5,
        memTotal: Number.NaN,
      },
      {
        model: "Card B",
        utilization: 1e300,
        memUsed: Number.NaN,
        memTotal: Number.POSITIVE_INFINITY,
      },
    ];

    const cards = new RawDataAdapter().toSnapshot(raw).gpu.cards;

    assert.deepEqual(cards, [
      {
        model: "Card A",
        utilization: 0,
        temperature: 0,
        memUsed: 0,
        memTotal: 0,
      },
      {
        model: "Card B",
        utilization: 100,
        temperature: 0,
        memUsed: 0,
        memTotal: 0,
      },
    ]);
  });
});

describe("RawDataAdapter disk rates", () => {
  it("sums read and write rates across all non-loop devices", () => {
    const realNow = Date.now;
    let now = 1_000;
    Date.now = () => now;
    try {
      const adapter = new RawDataAdapter();
      const first = emptyRaw();
      first.disk = {
        usage: [],
        ioCounters: {
          sda: diskCounter("sda", 1_000, 200),
          sdb: diskCounter("sdb", 0, 500),
          loop0: diskCounter("loop0", 0, 0),
        },
      };
      adapter.toSnapshot(first);

      now = 3_000;
      const second = emptyRaw();
      second.disk = {
        usage: [],
        ioCounters: {
          sda: diskCounter("sda", 3_000, 1_200),
          sdb: diskCounter("sdb", 1_000, 1_500),
          loop0: diskCounter("loop0", 999_999, 999_999),
        },
      };

      const fs = adapter.toSnapshot(second).fsStats;

      // Two seconds elapsed: sda contributes 1000/500 B/s, sdb 500/500 B/s;
      // the loop device delta is ignored instead of adding ~500 kB/s.
      assert.equal(fs.rx_sec, 1_500);
      assert.equal(fs.wx_sec, 1_000);
      assert.equal(fs.rx, 4_000);
      assert.equal(fs.wx, 2_700);
    } finally {
      Date.now = realNow;
    }
  });
});
