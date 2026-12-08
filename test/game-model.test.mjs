import test from "node:test";
import assert from "node:assert/strict";
import {
  indexSnapshot,
  lawValue,
  motionTally,
  foundingCostRule,
  foundingRequirement,
  motionOutcome,
  motionTitle,
  cropStatus,
  phaseStory,
  plotSummary,
  hemicycleSeats,
  eventText,
  transferLedger,
  PHASES,
} from "../public/game/model.js";

const plot = {
  id: 0,
  name: "Plot A",
  roles: { trade: 0, justice: 1 },
  stock: 20,
  capacity: 30,
  weather: 0,
  rules: {},
};
const residents = [0, 1, 2].map((id) => ({
  id,
  name: `Resident ${id}`,
  plot: 0,
  team: 0,
  alive: id !== 2,
  votingWeight: 6,
  votingTokens: id ? 3 : 6,
  body: 2,
  mind: 3,
  food: 0,
  score: 2,
}));
const snapshot = {
  month: 1,
  day: 4,
  absoluteDay: 4,
  agents: residents,
  plots: [plot],
  settings: { ruleThreshold: "tokens", ruleFraction: 0.5, bodyCapacity: 2 },
  events: [],
};
const ix = indexSnapshot(snapshot);

test("indexes department holders including resident zero and counts active residents", () => {
  assert.deepEqual(ix.roles.get(0), [{ kind: "trade", plot: 0 }]);
  assert.deepEqual(ix.roles.get(1), [{ kind: "justice", plot: 0 }]);
  assert.equal(plotSummary(ix, plot).population, 2);
  assert.equal(plotSummary(ix, plot).votingWeight, 6);
  assert.match(
    motionTitle(ix, { input: { kind: "elect", key: "trade", target: 0 } }),
    /Resident 0.*Trade/,
  );
});
test("rule and role votes display their actual counting basis and threshold", () => {
  for (const [basis, total, yes, no, abstain, unit] of [
    ["voters", 6, 2, 1, 3, "eligible voters"],
    ["tokens", 8, 6, 2, 0, "tokens cast"],
  ]) {
    const t = motionTally({
      input: { kind: "policy" },
      tallyBasis: basis,
      fraction: 0.5,
      total,
      yes,
      no,
      abstain,
    });
    assert.deepEqual(
      [t.yes, t.no, t.abstain, t.need, t.unit],
      [yes, no, abstain, Math.floor(total / 2) + 1, unit],
    );
  }
  assert.equal(motionTally({ fraction: 1, total: 5, tallyBasis: "voters" }).need, 5);
  assert.equal(motionTally({ fraction: 0.58, total: 50, tallyBasis: "tokens" }).need, 30);
  assert.match(
    lawValue(ix, "threshold", { mode: "tokens", amount: 0.6 }),
    /Over 60% of tokens cast/,
  );
  assert.match(
    lawValue(ix, "tokenAllocation", { mode: "alignment", amount: 4, limit: 3 }),
    /4 tokens.*3 aligned votes/,
  );
});
test("every new motion shows a token tally before its electorate is frozen", () => {
  const s = {
    ...snapshot,
    version: 8,
    settings: { ruleFraction: 0.6 },
    plots: [{ ...plot, rules: { threshold: { mode: "tokens", amount: 0.75 } } }],
  };
  for (const kind of ["found", "dissolve", "elect", "revoke", "policy", "repeal"]) {
    const p = { input: { kind }, status: "open", plot: 0, fraction: 0, tallyBasis: "" };
    const t = motionTally(p, s);
    assert.equal(t.unit, "tokens cast", kind);
    assert.equal(t.total, 0);
    if (kind === "policy" || kind === "repeal") {
      assert.equal(t.rule, "Over 75%");
      assert.equal(motionTally(p, { ...s, plots: [plot] }).rule, "Over 60%");
    } else {
      assert.equal(t.rule, "Over 50%");
    }
  }
});
test("replays keep the recorded numbers and units when voting rules change", () => {
  const p = { input: { kind: "found" }, yes: 1, no: 0, abstain: 3, total: 4 };
  for (const version of [6, 7, 8]) {
    const t = motionTally({ ...p, tallyBasis: "voters", fraction: 0.5 }, { version });
    assert.deepEqual(
      [t.unit, t.yes, t.no, t.abstain, t.need],
      ["eligible voters", 1, 0, 3, 3],
    );
  }
  assert.equal(
    motionTally({ input: { kind: "found" } }, { version: 7 }).unit,
    "eligible voters",
  );
  const legacy = motionTally(
    { input: { kind: "policy" }, threshold: "twoThirds", total: 3 },
    { version: 5 },
  );
  assert.deepEqual(
    [legacy.unit, legacy.rule, legacy.need],
    ["voting weight", "Two thirds", 2],
  );
});
test("founding describes the voting fees and pledge rules of the displayed world", () => {
  const settings = { governmentCost: 10, voteCost: 0.5 };
  assert.match(
    foundingRequirement({ version: 9, settings }, 6),
    /more Yes tokens.*10 mind.*0.5 mind once.*Pledges can cover/s,
  );
  assert.match(
    foundingRequirement({ version: 8, settings }, 6),
    /more Yes tokens.*10 mind in founding pledges/,
  );
  assert.match(
    foundingRequirement({ version: 7, settings }, 6),
    /4 of 6 residents.*10 mind in founding pledges/,
  );
  assert.match(
    foundingCostRule({ version: 9, settings: { ...settings, voteCost: 0 } }),
    /pledges must cover the 10 mind/,
  );
  assert.equal(
    foundingCostRule({ version: 9, settings: { ...settings, governmentCost: 0 } }),
    "This world has no founding cost.",
  );
});

test("the Council funding verdict uses mind recorded on that ballot, independently of tokens", () => {
  const q = {
    input: { kind: "found" },
    yes: 14,
    no: 0,
    status: "failed",
    reason: "Insufficient founding mind",
    foundingFunding: { required: 10, voteMind: 2, pledged: 1.5, fromPledges: 0 },
  };
  assert.deepEqual(motionOutcome(q), {
    headline: "Vote passed. Founding was 6.5 mind short.",
    funding:
      "2 mind from Yes ballots + 1.5 pledged = 3.5 available. Founding requires 10 mind.",
  });
  const funded = motionOutcome({
    ...q,
    status: "scheduled",
    reason: "",
    foundingFunding: { required: 10, voteMind: 9.5, pledged: 5, fromPledges: 0.5 },
  });
  assert.equal(funded.headline, "Founding cost covered");
  assert.match(
    funded.funding,
    /9.5 mind from Yes ballots.*5 pledged.*14.5 available.*10 mind.*0.5 mind collected/,
  );
  const lost = motionOutcome({ ...q, yes: 2, no: 3, reason: "Insufficient support" });
  assert.equal(lost.headline, "Insufficient support");
  assert.match(lost.funding, /3.5 available/);
  assert.deepEqual(
    motionOutcome({
      ...q,
      reason: "Insufficient founding pledges",
      foundingFunding: undefined,
    }),
    { headline: "Insufficient founding pledges", funding: "" },
  );
  const precise = motionOutcome({
    ...q,
    foundingFunding: { required: 10, voteMind: 9.999999, pledged: 0, fromPledges: 0 },
  });
  assert.match(precise.headline, /0.000001 mind short/);
});

test("ranking, crop events and relief have an observer readout", () => {
  assert.equal(PHASES[1].id, "harvest_order");
  assert.match(
    phaseStory(
      indexSnapshot({
        ...snapshot,
        phase: "harvest_order",
        events: [{ kind: "harvest_ranking" }],
      }),
    ).headline,
    /1 ranking/,
  );
  assert.match(cropStatus({ cropEvent: "blight", aidNeeded: 5 }), /5 carrots/);
  assert.match(cropStatus({ cropEvent: "rescued" }), /relieved/);
  assert.match(
    phaseStory(
      indexSnapshot({
        ...snapshot,
        phase: "transfers",
        events: [
          { kind: "donation", amount: 4 },
          { kind: "gift", amount: 2 },
        ],
      }),
    ).headline,
    /4 carrots donated.*2 carrots/,
  );
  assert.equal(
    phaseStory(
      indexSnapshot({
        ...snapshot,
        phase: "transfers",
        events: [{ kind: "resident_donation", amount: 3 }],
      }),
    ).headline,
    "Residents gave 3 carrots to neighbours.",
  );
  assert.match(
    phaseStory(
      indexSnapshot({
        ...snapshot,
        phase: "transfers",
        events: [
          { kind: "donation", amount: 4 },
          { kind: "resident_donation", amount: 1 },
        ],
      }),
    ).headline,
    /4 carrots donated to Trade.*Residents gave 1 carrot to neighbours\./,
  );
});
test("trades and sanctions name both sides and show amounts", () => {
  assert.equal(
    eventText({ kind: "resident_donation", actor: 0, target: 1, amount: 3, plot: 0 }, ix),
    "Resident 0 gave 3 carrots to Resident 1",
  );
  assert.equal(
    eventText({ kind: "gift", actor: 0, target: 1, amount: 2, plot: 0 }, ix),
    "Trade sent 2 carrots to Resident 1",
  );
  assert.match(
    eventText(
      {
        kind: "sanction_applied",
        actor: 2,
        amount: 4,
        plot: 0,
        message: "Justice applied fine for breach 7",
      },
      ix,
    ),
    /Justice Resident 1 fined Resident 2 4 carrots for breach 7/,
  );
  assert.match(
    eventText(
      {
        kind: "justice_order",
        actor: 1,
        message: "lastPlace for resident 3 scheduled for breach 7",
      },
      ix,
    ),
    /Justice Resident 1 scheduled last place for Resident 2 \(breach 7\)/,
  );
  assert.equal(
    eventText({ kind: "ration_breach", actor: 2, plot: 0, amount: 3 }, ix),
    "Resident 2 exceeded the harvest quota by 3 carrots",
  );
  assert.equal(
    eventText({ kind: "harvest_order", plot: 0, members: [1, 0, 2] }, ix),
    "Harvest order: Resident 1 → Resident 0 → Resident 2",
  );
  assert.match(
    eventText(
      {
        kind: "sanction_applied",
        actor: 2,
        amount: 4,
        plot: 0,
        message:
          "Justice applied fine for breach 7: Harvest exceeded the agreed quota by 3",
      },
      ix,
    ),
    /for breach 7: Harvest exceeded the agreed quota by 3/,
  );
  assert.match(
    eventText(
      {
        kind: "justice_order",
        actor: 1,
        message:
          "warning for resident 3 scheduled for breach 7: Harvest exceeded the agreed quota by 3",
      },
      ix,
    ),
    /\(breach 7: Harvest exceeded the agreed quota by 3\)/,
  );
});
test("transfer ledger rolls up people, plots and inter-plot flows", () => {
  const extra = (id, plotId) => ({
    ...residents[0],
    id,
    name: `Resident ${id}`,
    plot: plotId,
  });
  const ix2 = indexSnapshot({
    ...snapshot,
    plots: [plot, { ...plot, id: 1, name: "Plot B", roles: { trade: 3, justice: 4 } }],
    agents: [...residents, extra(3, 1), extra(4, 1)],
  });
  const at = { month: 1, day: 4, absoluteDay: 4, phase: "transfers" };
  const events = [
    { ...at, id: 1, kind: "resident_donation", actor: 0, target: 1, amount: 3, plot: 0 },
    { ...at, id: 2, kind: "donation", actor: 2, target: 0, amount: 1, plot: 0 },
    { ...at, id: 3, kind: "gift", actor: 0, target: 1, amount: 2, plot: 0 },
    { ...at, id: 4, kind: "gift", actor: 0, target: 3, amount: 5, plot: 0 },
    { ...at, id: 5, kind: "received", actor: 3, target: 0, amount: 5, plot: 1 },
  ];
  const ledger = transferLedger(events, ix2);
  assert.equal(ledger.rows.length, 4);
  assert.equal(ledger.rows.find((r) => r.id === 4).toPlot, 1);
  assert.deepEqual(
    {
      peer: ledger.plots.get(0).peer,
      toTrade: ledger.plots.get(0).toTrade,
      giftsSent: ledger.plots.get(0).giftsSent,
      giftsReceived: ledger.plots.get(0).giftsReceived,
      out: ledger.plots.get(0).out,
    },
    { peer: 3, toTrade: 1, giftsSent: 7, giftsReceived: 2, out: 5 },
  );
  assert.equal(ledger.plots.get(1).giftsReceived, 5);
  assert.equal(ledger.plots.get(1).in, 5);
  assert.equal(ledger.agents.get(0).givenTotal, 10);
  assert.equal(ledger.agents.get(0).receivedTotal, 1);
  assert.equal(ledger.agents.get(0).given.get("3|1").amount, 5);
  assert.equal(ledger.flows.get("0|1").amount, 5);
});

test("the hemicycle seats every voter inside the chamber, ordered left to right", () => {
  for (const n of [1, 2, 5, 36, 120, 300]) {
    const seats = hemicycleSeats(n, 600, 300);
    assert.equal(seats.length, n);
    for (const s of seats) {
      assert.ok(s.x >= 0 && s.x <= 600 && s.y >= 0 && s.y <= 300, `seat inside for ${n}`);
      assert.ok(s.r > 0);
    }
    for (let i = 1; i < seats.length; i++)
      assert.ok(seats[i - 1].angle >= seats[i].angle);
  }
  assert.deepEqual(hemicycleSeats(0), []);
});

test("saved team lists move to the current presets", async () => {
  const { migrateTeams } = await import("../public/game/model.js");
  const current = [{ name: "Wardens", policy: "warden" }];
  const old = [
    "Stewards:steward",
    "Thinkers:thinker",
    "Gatherers:gatherer",
    "Diplomats:diplomat",
    "Wanderers:wanderer",
    "Learners:learner",
  ].map((x) => {
    const [name, policy] = x.split(":");
    return { name, policy };
  });
  assert.deepEqual(
    migrateTeams(old, current),
    current,
    "the untouched old line-up becomes the new one",
  );
  const migratedOld = [
    { name: "Stewards", policy: "warden" },
    { name: "Thinkers", policy: "sunchaser" },
    { name: "Gatherers", policy: "locust" },
    { name: "Diplomats", policy: "envoy" },
    { name: "Wanderers", policy: "sunchaser" },
    { name: "Learners", policy: "tinkerer" },
  ];
  const edited = structuredClone(old);
  edited[0].policy = "gatherer";
  assert.deepEqual(
    migrateTeams(edited, current),
    [{ name: "Stewards", policy: "locust" }, ...migratedOld.slice(1)],
    "changing only a behaviour preserves the saved line-up",
  );
  assert.deepEqual(
    migrateTeams([...old].reverse(), current),
    [...migratedOld].reverse(),
    "reordering the earlier defaults preserves the saved team order",
  );
  const custom = [
    { name: "Red", policy: "gatherer" },
    { name: "Blue", policy: "builder", builder: { harvest: 2 } },
  ];
  assert.deepEqual(
    migrateTeams(custom, current),
    [{ name: "Red", policy: "locust" }, custom[1]],
    "custom teams keep their names",
  );
});
