import { strict as assert } from "assert";
import { RawDataAdapter } from "./rawDataAdapter";
import type { GoAllResponse } from "./rawDataTypes";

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

  it("sanitizes non-finite and out-of-range GPU numbers", () => {
    const raw = emptyRaw();
    raw.gpu = [
      {
        model: "",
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
        model: "GPU",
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
