import test from "node:test";
import assert from "node:assert/strict";
import {
  absoluteDay,
  accuracySummary,
  actualReturn,
  decodeMemory,
  phaseName,
  retrieve,
  retrievalOptions,
  simAction,
  simState,
  zStats,
} from "../public/game/memory.js";

function pack(entries) {
  const numbers = [];
  for (const entry of entries) {
    numbers.push(
      entry.ph,
      entry.day,
      entry.mo,
      entry.w,
      entry.nx ?? -1,
      entry.hasG ? 1 : 0,
    );
    numbers.push(...(entry.g || [0, 0, 0, 0]));
    numbers.push(...(entry.cum || [0, 0, 0, 0]));
    numbers.push(...(entry.aux || new Array(10).fill(0)));
    numbers.push(...(entry.p || [0, 0, 0, 0]));
    for (const vector of [entry.x || [], entry.a || [], entry.o || []]) {
      numbers.push(vector.length, ...vector);
    }
  }
  const bytes = new Uint8Array(numbers.length * 4);
  const view = new DataView(bytes.buffer);
  numbers.forEach((value, index) => view.setFloat32(index * 4, value, true));
  return Buffer.from(bytes).toString("base64");
}

const bank = [
  {
    ph: 1,
    day: 3,
    mo: 1,
    w: 1,
    hasG: true,
    g: [2, 3, 4, 5],
    cum: [1, 1, 1, 1],
    aux: [1, 2, 3, 4, 5, 6, 7, 8, 9, 10],
    p: [0.1, 0.2, 0.3, 0.4],
    x: [1, 0, 0],
    a: [1, 1],
    o: [1, 0],
  },
  {
    ph: 1,
    day: 5,
    mo: -1,
    w: 7,
    hasG: false,
    x: [0, 1, 0],
    a: [0, 1],
    o: [0, 1],
  },
  {
    ph: 1,
    day: 4,
    mo: 1,
    w: 2,
    hasG: false,
    p: [0.5, 0.6, 0.7, 0.8],
    x: [1, 1, 0],
    a: [1, 0],
    o: [1, 1],
  },
];
const memory = { c: { v: 3, p: { gf: 1, gm: 1, ga: 3, l: 2, k: 1 } }, b: pack(bank) };

test("decodeMemory mirrors the packed bank layout", () => {
  const decoded = decodeMemory(memory);
  assert.equal(decoded.entries.length, 3);
  const [first, centre, second] = decoded.entries;
  assert.deepEqual(
    [first.index, first.ph, first.day, first.mo, first.w, first.nx, first.hasG],
    [0, 1, 3, 1, 1, -1, true],
  );
  assert.deepEqual([...first.g], [2, 3, 4, 5]);
  assert.deepEqual([...first.aux], [1, 2, 3, 4, 5, 6, 7, 8, 9, 10]);
  assert.deepEqual([...first.p], [0.1, 0.2, 0.3, 0.4].map(Math.fround));
  assert.deepEqual([...first.x], [1, 0, 0]);
  assert.equal(first.isCluster, false);
  assert.equal(centre.isCluster, true);
  assert.equal(centre.w, 7);
  assert.equal(second.day, 4);
});

test("decodeMemory rejects other shapes and survives truncation", () => {
  assert.equal(decodeMemory(null), null);
  assert.equal(decodeMemory({}), null);
  assert.equal(decodeMemory({ c: {} }), null);
  assert.deepEqual(decodeMemory({ c: { v: 1 }, b: "not base64 !!" }).entries, []);
  const truncated = pack([bank[0]]).slice(0, 24);
  assert.doesNotThrow(() => decodeMemory({ c: { v: 1 }, b: truncated }));
  assert.equal(decodeMemory({ c: { v: 1 }, b: truncated }).entries.length, 0);
});

test("absoluteDay reads the stored absolute day and ignores cluster centres", () => {
  const [, centre, second] = decodeMemory(memory).entries;
  assert.equal(absoluteDay(second), 4);
  assert.equal(absoluteDay({ ...second, mo: 2, day: 34 }), 34);
  assert.equal(absoluteDay(centre), null);
});

test("decodeMemory reads today's queued entries from core.pe", () => {
  const queued = { ...bank[0], ph: 2, day: 6, hasG: false };
  const decoded = decodeMemory({
    c: { v: 3, pe: pack([queued]) },
    b: pack(bank),
  });
  assert.equal(decoded.entries.length, 3);
  assert.equal(decoded.pending.length, 1);
  assert.equal(decoded.pending[0].index, 3);
  assert.equal(decoded.pending[0].pending, true);
  assert.equal(decoded.pending[0].ph, 2);
  assert.equal(decoded.pending[0].day, 6);
  assert.deepEqual(decodeMemory(memory).pending, []);
});

test("zStats standardises one phase and floors the deviation", () => {
  const { entries } = decodeMemory(memory);
  const z = zStats(entries, 1);
  assert.equal(z.mu.length, 3);
  assert.ok(Math.abs(z.mu[0] - 2 / 3) < 1e-6);
  assert.ok(Math.abs(z.mu[1] - 2 / 3) < 1e-6);
  assert.equal(z.sd[2], 0.05);
  assert.equal(zStats(entries, 6), null);
});

test("similarity helpers compare states and actions", () => {
  const z = { mu: [0, 0], sd: [1, 1] };
  assert.equal(simState([1, 1], [1, 1], z), 1);
  assert.equal(simState([1, 0], [0, 1], z), 0);
  assert.equal(simState([1, 0, 0], [1, 0], z), 0);
  assert.ok(simState([1, 0], [2, 0], z, "rbf") > 0);
  assert.equal(simAction([1, 1], [1, 1]), 1);
  assert.equal(simAction([0, 0], [1, 1]), 0);
  assert.equal(simAction([1], [1, 2]), 0);
});

test("retrieve excludes the entry itself and weights local actions", () => {
  const target = {
    index: 2,
    ph: 1,
    x: new Float32Array([1, 0, 0]),
    a: new Float32Array([1, 1]),
    w: 1,
  };
  const exact = {
    index: 0,
    ph: 1,
    x: new Float32Array([1, 0, 0]),
    a: new Float32Array([1, 1]),
    w: 1,
  };
  const opposite = {
    index: 1,
    ph: 1,
    x: new Float32Array([-1, 0, 0]),
    a: new Float32Array([0, 0]),
    w: 3,
  };
  const hits = retrieve([target, exact, opposite], target, {
    kRoot: 1,
    gamma: 1,
    probMode: "normalised",
    memMode: "local",
    ha: 0.15,
  });
  assert.equal(hits.length, 1);
  assert.equal(hits[0].entry.index, 0);
  assert.ok(hits[0].sim > 0.999);
  assert.equal(hits[0].p, 1);
  assert.ok(hits[0].actionSim > 0.999);
  assert.equal(hits[0].local, 1);
  assert.equal(
    retrieve([target, exact, opposite], target, { kRoot: 1, gamma: 2 }).length,
    2,
  );
  assert.deepEqual(retrieve([], target), []);
});

test("retrievalOptions uses the agent personality with safe defaults", () => {
  assert.equal(retrievalOptions(memory.c).gamma, 3);
  assert.equal(retrievalOptions(memory.c).depth, 2);
  assert.equal(retrievalOptions({ p: { ga: 0, l: 0 } }).gamma, 1);
  assert.equal(retrievalOptions({ p: { ga: "x", l: null } }).depth, 2);
  assert.equal(phaseName(6), "Supper");
  assert.equal(phaseName(99), "Phase 99");
});

test("accuracySummary divides the stored error sums by scored count", () => {
  const rows = accuracySummary({
    ac: [
      [10, 0, 0, 20, 5, 0, 0, 0],
      [0, 0, 0, 0, 0, 0, 0, 0],
    ],
  });
  assert.equal(rows.length, 2);
  assert.deepEqual(rows[0], {
    ph: 0,
    n: 10,
    mod: 2,
    mem: 0.5,
    acc: (2 / 2.5) * (10 / 60),
  });
  assert.equal(rows[1].acc, 0);
  assert.deepEqual(accuracySummary({}), []);
});

test("actualReturn only exists for scored memories", () => {
  const [first, centre] = decodeMemory(memory).entries;
  assert.equal(actualReturn(first, { gf: 2, gm: 0.5 }), 5.5);
  assert.equal(actualReturn(first), 5);
  assert.equal(actualReturn(centre, { gf: 1, gm: 1 }), null);
});
