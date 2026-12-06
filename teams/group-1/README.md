# Self Organising Friends — group 1

**v3.** Describes only what `agent.go` does today (6th Dec).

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
up to six ballots; `whip` puts a member's whole stack on one ballot. Six of us therefore weigh 36
tokens on that ballot — more than thirty-five presets voting on it — and a tie fails.

The unit of ambition is a **line**, not a seat: one ballot with our stacks behind it, and one member
fills only one. What a plot can win is therefore `members / 3` lines — three six-token stacks is 18
tokens, more than any preset plot has mustered on a single ballot — and never more than two, because
only the banner contests both offices on one day. With 25 of us on the banner that is trade and justice
on the same day, the roster index splitting the tribe into two blocks; on an outpost of four to seven
it is one ballot, kept together, because 24 tokens halved lose both seats while 24 whole have held
every seat we have.

One office is also **one decision**. `resolveBallots` groups every ballot on the same plot and subject,
keeps the passed one with the most yes and marks the rest `superseded`. Our own `elect` therefore beats
every rival `elect` on that office by out-tallying them, and their whole majority is one stack deep.
That is the cheap way to keep a seat — not a `no` on each rival ballot, which spends a line per rival
and starves the ballot that actually decides it. Month 1 is the exception the formula already handles:
no marker exists yet, so `alliesOn` is 0, the banner fights one line, and the second seat rides on the
plot's spare yes.

Holding a seat needs a second habit. It changes hands on **recency**: the `elect` that closes today
carries the office tomorrow, however wide yesterday's majority was. So a seat we hold is re-stood, and
where we have nobody left to field, the rival `elect` is answered with a `no` on the day it closes.

That is the point of clustering at all: **we do not need to be the majority, we need to be the only
block that votes as a block.** Measured with 18 of us and 24 others on a 400-capacity plot: we hold
Justice, while a head-count majority on that same plot would have killed it.

**We claim one plot, not six.** Both offices are a standing requirement on the banner and nowhere else.
Elsewhere Trade is contested, because it is what plants the rescue the banner lives on; Justice is not
contested at all. Against five other tribes our outposts are a handful standing among politically
active residents of their own, and a department an outpost cannot use is not worth the ballot it takes.

### 1.3 `clusterShare` — how big the cluster is

How much we gather is one parameter:

$$quota = \min\big(\mathrm{round}(clusterShare \times Copies),\ lmax - expectedRivals,\ Copies - outpostCrew\big)$$

With `clusterShare = 0.50` and 50 agents this asks for 25 on the banner. The two other terms only ever
make it smaller, so **raising `clusterShare` past the plot's ceiling changes nothing, while lowering it
spreads the tribe over more plots.** Month 1 reads `clusterShareBlind` instead, because markers are
written after placement — nobody is recognisable yet — so the tribe stays spread for that one month and
`blind(j)` is the flag every rule consults.

`clusterShare` decides the banner alone. It buys nothing on the outposts, and this is the one place the
engine is blunt about it: a ballot's electorate is the plot's **residents** and a member casts **one**
vote a day, so the banner's 25 stacks cannot be lent to a plot where we stand four. An outpost is won
by how many of us placement puts there, or not at all.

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
re-derived from an empty roster every month. The banner is chosen once, at placement, and saved as
`Held`; every later phase of the month reads `Held` back, so nothing that changes mid-month (the
`Trades` count, the forecast) can move it off the plot we stand on. Who mans it is a **roster index** decision rather than
arrival: the first `outpostCrew` stay off it, the next `quota` man it, everyone else fills the `thinnest`
plot. Both halves of that matter — placement is shuffled, so a first-come rule would hand the banner to a
different set of agents every month, and month 1 has no recognition at all, so a head-count rule would
pile the whole tribe onto one field. `expectedRivals` never reads live occupancy, which keeps it
order independent: all 50 of us reach the same answer from the same view. It is fitted per agent from
memory: at each day-1 close every resident's plot is recorded, and from the next month an agent seen
before lands on a plot with probability `(times it chose that plot + 2·share) / (months seen + 2)`,
where `share` is the plot's capacity share. Unseen agents, and everyone in month 1, count at `share`,
so a tribe that keeps gathering on one plot (or two) makes those plots look full and we settle elsewhere.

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

| place | office | stand | fund | feed | rescue | judge | eat |
| --- | --- | :-: | :-: | :-: | :-: | :-: | :-: |
| main | none | ✓ | ✓ | — | — | — | 1 meal |
| main | trade | ✓ | — | ✓ | **never** | — | 1 meal |
| main | justice | ✓ | ✓ | — | — | ✓ | 1 meal |
| main | both | ✓ | — | ✓ | **never** | ✓ | 1 meal |
| outpost | none | ✓ | ✓ | — | — | — | 1 meal |
| outpost | trade | ✓ | — | — | **✓** | — | a rescue |
| outpost | justice | ✓ | ✓ | — | — | ✓ | 1 meal |
| outpost | both | ✓ | — | — | **✓** | ✓ | a rescue |
| away | any | — | — | — | — | — | 1 meal |

`stand` propose and vote · `fund` give the surplus to the local Trade · `feed` spend it on our own
residents · `rescue` spend it on another plot's blight · `judge` answer the plot's breach receipts
(§2.4) · `eat` how much stock the seat leaves in hand after eating (§2.3).

Only the banner's two seats are a standing claim (§1.2). `stand` on an outpost buys the Trade, and the
Justice beside it only where that Trade is already ours — a pair is worth holding, half a pair is not.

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
| `harvest_order` | `rankOf`: mates first, then everyone else by id | everyone |
| `pledges` | `Mind − (ProposalCost + 2·VoteCost)` while no government | everyone |
| `proposals` | `agenda`: `found`, then `elect` — trade always, justice on the banner — then `quota` | `stand` |
| `voting` | `whip`: one ballot per member — dissolve → a seat we hold → our seat → the cap | everyone |
| `transfers` | `judge`→`judgements` (Orders), then `rescue`→`relief` / `feed`→`feedLocal` / `fund`→`donation` | by duty |
| `harvest` | the meal (`fieldRoom`-capped) + rescue top-up | `rescue` tops up |
| `eating` | `Eat = rationOf`, `Think = stamp(marker)` | everyone |
| `close` / `month_end` | fold journal (day 1: record placements), record month | everyone |

- **`eating`** is the one phase where a seat's store is worth more eaten than carried. `resetMonth`
  rebuilds every member with an empty `Food` pile, so a carrot still held at the month end is
  satisfaction deleted, and the overeating reward is linear — one point per carrot over the meal. The
  `eat` column of the table is therefore a floor, not a target: every seat eats down to one meal and
  converts the pile into score, except the outpost Trade, which keeps a rescue's worth because its
  `relief` is planted out of the carrots it is carrying. On the last day of the month the floor is zero
  for everyone: the reset deletes the remainder that same night. The quota law caps what we *take from
  the field*, not what we eat, so eating the pile never puts us over the line we stand for.
- **`agenda`** gives trade to the lowest-id teammate and justice to the next, so one exclusion cannot
  take both, and re-stands a seat the plot is contesting — an office changes hands on recency, not on
  the size of the vote that won it, so a seat left alone is a seat lost. Justice is filed on the banner
  only, or on an outpost whose Trade is already ours (`tradeOurs`): an outpost's handful has one ballot
  in it, and Trade is the one that pays. The `quota` motion is filed only by the banner and only on a
  day the seats need no token of ours: a policy ballot needs half the plot's tokens, and one member
  casts one ballot per day.
- **`reliefTarget`** puts the **banner first, with no rotation**: its bill can exceed one Trade's
  60-carrot store, so every outpost offers the full shortfall and the engine rejects what does not fit,
  leaving the carrots with the donor. Other blights rotate by roster index, so two blights are covered
  by two donors. Nothing blighted ⇒ the hungriest neighbour gets it.
- **`quota = 2·DailyFood`, on the banner only.** A meal and a cushion — the aim our own harvest
  already sets, so the law strips no plot's crop and indicts none of us, while a rival that eats four
  times the meal is indicted every day. It is also wide enough to be honourable: a rival that reads the
  rule refuses only a cap below its own meal, so a tighter number would be a law in name only. A breach
  is `harvested > amount`, and we stop exactly on the line.
- **Outside the banner we keep the local law.** `quotaHere` reads `Rules["quota"]` off the plot we are
  standing on, and that is the number our harvest clamp and our Justice docket both use; we file no cap
  there and contest none, and `quotaStance` accepts a ballot only where it restates the number the plot
  already has. Six groups file six different quotas, so a plot we do not govern keeps whatever its
  residents agreed — writing our own number into it would either starve us under a law we never passed
  or put us permanently in breach of one we did.
- **`whip`** builds the day's lines in one order and each member's whole stack goes to one of them:
  a `dissolve` or `revoke` on us (no), one rival `elect` per seat we hold (no), the seat we are taking
  (yes), the cap. A rival on an office we answer with our own ballot gets **no line at all** — the
  bigger yes supersedes it, and a `no` apiece is a line per rival. A seat is lost to recency, so
  a rival `elect` has to be outvoted on the day it closes, not answered the day after.
- **Outpost versus banner.** `stacksPerLine = 3` turns the head-count into a line budget: the banner
  fights `min(2, members/3)` lines, an outpost one. An outpost also fights only for what is ours — a
  rival office there is not ours to win or lose, and a law on a plot we do not govern cannot be carried
  by four heads, so `whip` casts nothing rather than one mind a day on a lost ballot. Other teams'
  offices we leave alone everywhere: a blocked Trade cannot plant relief, the blight takes the plot, and
  our members standing there die with it.

### 2.4 The bench — enforcement, and no corruption

`judgements` is the whole of what a Justice *does*. It is deliberately the one department with no dial
on it.

- **The docket is the engine's, not ours.** Every order has to name a `SanctionCase` from
  `v.SanctionCases`, i.e. a `ration_breach` receipt the harvest actually issued on this plot. Nothing
  else can be prosecuted, so enforcement can never be turned into a weapon against a resident who broke
  no law — and a resident who did break one cannot be spared for being ours.
- **The remedy is scaled to the breach, and the measure is the plot's own quota.** `excess ≤ quota` is a
  slip inside one allowance: `fine` of exactly the excess, which the engine caps at what the target still
  holds, so it cannot overdraw. `excess > quota` is a whole allowance over, and that earns `lastPlace`:
  a fine only reclaims carrots already eaten, while last place defers the target's *entire* harvest that
  day (`rankHarvest`), which is the one sanction that reaches a rival that sweeps the field late in the
  month. No `warning` — a reprimand spends a one-shot receipt and buys nothing.
- **One resident, one case a day, biggest first.** A repeat offender's older receipts stay open; spending
  the day's docket on distinct residents reaches more of the plot.
- **Mind is the price.** Each order costs `JusticeCost` (0.2) of unpledged mind and is charged in
  `transfers`, after voting and proposals have had theirs. One thought's worth is held back, because
  `eating` still has to write the marker with what is left — a Justice that enforces itself silent has
  broken §1.4 to no purpose.
- **No corruption branch exists, and it is not an oversight.** `judgements` reads no journal and no ally
  list: a teammate that broke the law takes the same remedy as a stranger. The story we tell the tribe
  is that the plot is governed by law, and a bench that spares its own makes its own docket worthless as
  evidence — which is exactly what a rival Justice would need to convict us. The corruption dial in §3
  is deliberately scoped to `donation`, `relief` and `rankOf`, never to this.
- **It is cheap when there is nothing to answer.** No receipt on this plot ⇒ no orders, no mind spent,
  and `SanctionCases` has already dropped anything sanctioned or pending. The replay this replaced had
  Justice held on all six plots for two months with 20 open receipts and not one order cast; the bench
  was a seat we won and left empty.

---

## 3. Next steps

1. **The docket has never been run.** `judgements` is validated but unmeasured: the open question is
   whether `lastPlace` or `fine` pays at all, and whether one order a day is the right rate — the
   quantity to compare is resident-days over a quota, before and against a rival that sweeps the field.
2. **Whether an outpost Justice should fund.** Allowing it `fund` gives our surplus to an outpost's
   Trade; the surplus could instead stay at `PersonalCapacity` 12, which resists blight far better than
   a 60-carrot store does.
3. **Policy proposals, the rest of them.** `agenda` files the cap and nothing else, so
   `harvestOrder = "ranked"` is the obvious next cheap one — `rankOf` already builds that order, and a
   ranking we wrote ourselves is the second thing a Justice could enforce.
4. **Eat deeper.** Our own `quota = 2·DailyFood` is also our harvest aim, so eating down to one meal
   settles at four carrots a day and no more. Widening the aim — a third meal in the field target, or a
   `rationSlack` of 3 — is what would let the eating rule pay out further; it costs nothing politically
   only while we are the ones who read the law we wrote.
5. **Parameterisable corruption.** One dial making `donation`, `relief` and `rankOf` favour chosen
   residents. A parameter rather than a branch, so its collective effect is measurable.
6. **More learning.** Placement history already steers the banner; a transition count (where an agent
   goes after a given plot) would also catch tribes that alternate between plots.

Ambition that is deliberately **not** on this list: taking both offices on every plot. Against five
tribes the outposts are contested by residents who live to vote, our members there are a handful, and
the votes that decide an outpost are its own residents' — the banner's stacks cannot be lent to it.
Trade on an outpost is still worth the ballot; a second office there is not.
