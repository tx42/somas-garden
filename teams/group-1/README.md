# Self Organising Friends — group 1

**v1.** Describes only what `agent.go` does today (5th Dec).

## General idea

- **We rule one plot.** The tribe concentrates on a single *banner* plot, takes its offices and
  therefore dominates its politics.
- **Our members elsewhere become Trade.** Whoever does not fit on the banner settles on *outposts* and
  contests their Trade, so the banner can be rescued when it is blighted.

The two premises pull against each other — the banner is politically strong but biologically fragile —
and every rule below keeps both true at once.

---

## 1. Placement — how a tribe forms

Placement is one shuffled pass, re-run every month, and the reset has wiped every role: it is the one
**seat-blind** phase. Everyone calls the same `choosePlot`, and the seat follows from where the tribe
lands.

### 1.1 We cluster, and we cap the cluster ourselves

Growth is 40 % of the standing stock and does not depend on head-count, while residents eat
`DailyFood` = 2. So a plot holds its people only while `0.4·S ≥ 2n`, i.e. `S ≥ 5n`. Stock opens at
`0.8·Capacity`, which puts break-even at `n ≤ 0.16·Capacity`: below that line the field feeds everyone
standing on it, above it the field spirals to zero and zero growth is permanent. This file draws the
line slightly lower at `feedPerResident = 7`, so `budget(plot) = Capacity/7`.

The second ceiling is the one that actually kills plots: a blight bills `len(residents)` carrots and is
paid only by **another plot's** Trade, so our head-count is also capped by
`reliefBandwidth = Trades × 30`. `lmax` is the smaller of the two, and that is the number the cluster is
held under.

Put together: **we can gather on one plot as long as the gathering stays below `lmax`.** Below it the
plot feeds its residents and its blight is payable; above it the plot dies whether or not we win the
election, so crowding is never worth the extra votes.

### 1.2 A cluster smaller than the majority still rules

Staying under `lmax` means we are usually *not* the majority of the plot — and we do not need to be.
`tally` sums **tokens** and needs `yes/(yes+no) > 0.5`; everyone is granted 6 a day, and a ballot costs
one mind however many tokens ride on it. Presets spend one token per ballot, spreading their six across
up to six ballots; `whip` spends the whole stack on the one ballot that matters. Six of us therefore
weigh 36 tokens on that ballot — more than thirty-five presets voting on it — and a tie fails.

That is the point of clustering at all: **we do not need to be the majority, we need to be the only
block that votes as a block.** Measured with 18 of us and 24 others on a 400-capacity plot: we hold
Justice, while a head-count majority on that same plot would have killed it.

### 1.3 `clusterShare` — how big the cluster is

How much we gather is one parameter:

$$quota = \min\big(\mathrm{round}(clusterShare \times Copies),\ lmax - expectedRivals,\ Copies - outpostCrew\big)$$

With `clusterShare = 0.50` and 50 agents this asks for 25 on the banner. The two other terms only ever
make it smaller, so **raising `clusterShare` past the plot's ceiling changes nothing, while lowering it
spreads the tribe over more plots.** Month 1 reads `clusterShareBlind` instead, because markers are
written after placement — nobody is recognisable yet — so the tribe stays spread for that one month and
`blind(j)` is the flag every rule consults.

| knob | value | what it controls |
| --- | :-: | --- |
| `clusterShare` | 0.50 | the dial: the share of the tribe the banner should hold |
| `clusterShareBlind` | 0.25 | the same dial for month 1, before anyone is recognisable |
| `outpostCrew` | 10 | roster indices kept off the banner to contest outposts |
| `feedPerResident` | 7 | the starvation ceiling, `budget = Capacity/7` |
| `reliefPerTrade` | 30 | carrots one Trade is assumed to plant, feeding `reliefBandwidth` |
| `bannerMargin` | 6 | extra room a rival plot needs before the banner moves |

The rest is mechanical. `banner` is the plot with the most room once rivals arrive
(`lmax − expectedRivals`), ties to the bigger field, and last month's banner keeps the post unless
another plot offers `bannerMargin` more — that is what lets a banner survive the reset instead of being
re-derived from an empty roster every month. Who mans it is a **roster index** decision rather than
arrival: the first `outpostCrew` stay off it, the next `quota` man it, everyone else fills the `thinnest`
plot. Both halves of that matter — placement is shuffled, so a first-come rule would hand the banner to a
different set of agents every month, and month 1 has no recognition at all, so a head-count rule would
pile the whole tribe onto one field. `expectedRivals` is capacity share, never live occupancy, which
keeps it order independent: all 50 of us reach the same answer from the same view.

A worked example on the standard 6-plot, 300-agent world: a 600-capacity plot has
`budget ≈ 85` and `expectedRivals ≈ 50`, so its room is ≈ 35 and `clusterShare` is the binding dial at
25; a 400-capacity plot has `budget ≈ 57` and room ≈ 24, so there the ceiling binds and raising
`clusterShare` to 0.6 would change nothing.

### 1.4 Recognising a teammate

Everyone writes an FNV-1a hash of its team name into the low four decimals of its `Think` amount during
`eating`, and reads it back from the public `think` events. Two days of agreement (`allyDays = 2`) make
an id a teammate. No private channel — this is the only reason `Think` is non-zero here.

---

## 2. Division of labour

### 2.1 The seat

`place = main | outpost | away`, `office = none | trade | justice | both`. Both are derived from public
facts and nothing is stored, so the monthly reset needs no hand-over. `placeOf` asks, in order: is this
the banner → `main`; do we hold an office here → `outpost`; is this a plot we contest → `outpost`; does
no teammate stand here → `away`; else `outpost`.

### 2.2 The duty table

`dutyOf` is `table[place][office]`: every phase looks up its own row instead of re-deriving the rule.

| place | office | stand | fund | feed | rescue |
| --- | --- | :-: | :-: | :-: | :-: |
| main | none / justice | ✓ | ✓ | — | — |
| main | trade / both | ✓ | — | ✓ | **never** |
| outpost | none / justice | ✓ | ✓ | — | — |
| outpost | trade / both | ✓ | — | — | **✓** |
| away | any | — | — | — | — |

`stand` propose and vote · `fund` give the surplus to the local Trade · `feed` spend it on our own
residents · `rescue` spend it on another plot's blight.

**Why the banner's Trade feeds but never rescues:** `transferFood` turns a gift into relief only when
`from.Plot != to.Plot`, so no plot's own Trade can treat its own blight. The banner's field is the body
reserve that keeps its voters alive, so nothing leaves it — every rescue is grown on an outpost. That
one engine fact is what makes the two halves different jobs rather than two copies of one.

`rescue` also owns the harvest top-up: an outpost Trade stocks up *before* the same day's `transfers`, so
it can pay a bill it is about to be handed. `fieldBudget` caps it at what the field can give without
sinking below tomorrow's crop floor, and the top-up is exempt from `fieldRoom` because those carrots are
somebody else's crop.

### 2.3 Phase by phase

| phase | runs | who |
| --- | --- | --- |
| `placement` | `choosePlot`, record `Held` | everyone |
| `harvest_order` | `rankOf`: mates → supporters → strangers → rivals | everyone |
| `pledges` | `Mind − (ProposalCost + 2·VoteCost)` while no government | everyone |
| `proposals` | `agenda`: `found`, then `elect` trade and justice | `stand` |
| `voting` | `whip`: all tokens on one ballot, ours first then hostile | everyone |
| `transfers` | `rescue`→`relief` / `feed`→`feedLocal` / `fund`→`donation` | by duty |
| `harvest` | the meal (`fieldRoom`-capped) + rescue top-up | `rescue` tops up |
| `eating` | `Eat = min(Food, DailyFood)`, `Think = stamp(marker)` | everyone |
| `close` / `month_end` | fold journal and support table, record month | everyone |

- **`agenda`** gives trade to the lowest-id teammate and justice to the next, so one exclusion cannot
  take both.
- **`reliefTarget`** puts the **banner first, with no rotation**: its bill can exceed one Trade's
  60-carrot store, so every outpost offers the full shortfall and the engine rejects what does not fit,
  leaving the carrots with the donor. Other blights rotate by roster index, so two blights are covered
  by two donors. Nothing blighted ⇒ the hungriest neighbour gets it.
- **`whip`** leaves other teams' offices alone: a blocked Trade cannot plant relief, the blight takes the
  plot, and our members standing there die with it.

---

## 3. Next steps

1. **Justice behaviour.** `officeJustice` earns `stand` + `fund` and nothing else — `v.SanctionCases`,
   `Orders` and `JusticeCost` are never touched. We win the department and leave it empty. Also settle
   whether a non-Trade member on the banner should still `fund`: that surplus is locked in a store that
   can never treat the banner, while `PersonalCapacity` 12 resists blight far better than 60.
2. **Policy proposals.** `agenda` emits only `found`/`elect`, yet `whip` already treats `tokenAllocation`
   as hostile and `harvest` already honours a `limited` `quota` — both read, never proposed.
   `harvestOrder = "ranked"` is cheapest, since `rankOf` already builds it. Watch `quota`: it clamps
   *after* the rescue top-up, so a bad quota disarms our own rescues.
3. **Eat a little more.** `Eat` is exactly `DailyFood`, so `Body` never grows (`+= Eat − DailyFood`) and
   any missed meal drains it. One or two carrots over the line buys a body cushion plus
   `OvereatingReward`. Gate it on `fieldRoom`: satisfaction eaten out of the plot's floor is paid for by
   the next harvest.
4. **Parameterisable corruption.** One dial making `donation`, `relief` and `rankOf` favour supporters —
   `rankOf` already orders by `backedBy`. A parameter rather than a branch, so its collective effect is
   measurable.
5. **Simple learning.** `supportRec`/`backedBy` already record how every agent treated our candidates,
   but only order a ballot. Let them steer placement (which plot rewards us) and relief targeting
   instead of a fixed rotation.
