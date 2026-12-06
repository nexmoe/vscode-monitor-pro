import { strict as assert } from "assert";
import type { GpuCard } from "./gpuUtil";
import type { SystemSnapshot } from "./systemData";

// systemData imports vscode for l10n. A minimal stub lets the availability map
// load in plain mocha without an extension host; the test only reads that map.
const nodeModule = require("module") as {
  _load(request: string, parent: unknown, isMain: boolean): unknown;
};
const originalLoad = nodeModule._load;
nodeModule._load = function (
  request: string,
  parent: unknown,
  isMain: boolean,
) {
  if (request === "vscode") {
    return {
      l10n: { t: (message: string) => message },
      window: {
        createOutputChannel: () => ({ appendLine() {}, dispose() {} }),
      },
    };
  }
  return originalLoad.call(this, request, parent, isMain);
};

type SystemDataModule = typeof import("./systemData");
const { UNAVAILABLE_CHECKERS } = require("./systemData") as SystemDataModule;

function snapshotWithCards(cards: GpuCard[]): SystemSnapshot {
  return { gpu: { cards } } as unknown as SystemSnapshot;
}

function card(overrides: Partial<GpuCard> = {}): GpuCard {
  return {
    model: "Card",
    utilization: 10,
    temperature: 0,
    memUsed: 0,
    memTotal: 0,
    ...overrides,
  };
}

describe("GPU metric availability", () => {
  it("hides every GPU metric when there are no cards", () => {
    const snapshot = snapshotWithCards([]);
    assert.equal(UNAVAILABLE_CHECKERS.gpu(snapshot), true);
    assert.equal(UNAVAILABLE_CHECKERS.gpuTemp(snapshot), true);
    assert.equal(UNAVAILABLE_CHECKERS.gpuMem(snapshot), true);
  });

  // The Windows backend has no temperature source, so every card reports 0.
  // A card-presence check alone would leave a permanent N/A chart behind.
  it("hides gpuTemp when every card reports zero temperature", () => {
    assert.equal(
      UNAVAILABLE_CHECKERS.gpuTemp(snapshotWithCards([card(), card()])),
      true,
    );
  });

  it("keeps gpuTemp available when any card reports a temperature", () => {
    assert.equal(
      UNAVAILABLE_CHECKERS.gpuTemp(
        snapshotWithCards([card(), card({ temperature: 52 })]),
      ),
      false,
    );
  });

  it("gates gpuMem on at least one card exposing capacity", () => {
    assert.equal(
      UNAVAILABLE_CHECKERS.gpuMem(snapshotWithCards([card()])),
      true,
    );
    assert.equal(
      UNAVAILABLE_CHECKERS.gpuMem(
        snapshotWithCards([card(), card({ memTotal: 1024, memUsed: 512 })]),
      ),
      false,
    );
  });
});
