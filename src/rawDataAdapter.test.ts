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
});
