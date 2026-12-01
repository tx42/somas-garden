# Spy strategy design

Status: **Implemented and merged into the team's test agent `teams/group-1/test-agents/test-agent.go`, tested with `team/spytest` (section 16).** Values marked **(initial value)** are our starting settings and will be tuned after test runs. Items that still need agreement with teammates are in section 15.

Based on the team fork at commit `8ea726b` (API version 9).

---

## Part 1. The idea

1. **Main plot and spies.** Most of our team lives on one **main plot** (the smallest plot) and controls it. The other individuals are **spies** living on two other plots.
2. **Why spies exist.** A blighted plot is lost unless **other plots'** Trade representatives send one carrot per resident that same day. A spy's purpose is to **become Trade on its plot**, so that the main plot can always get relief when it is in trouble.
3. **Everything a spy does serves one goal:** become Trade, and then keep the office.
4. **This needs a good reputation.** Other teams decide whom to vote for, and whom to revoke, from what they have seen. So we guess which public behaviour they use to judge reputation, and spies behave well on exactly those points.
5. **Two modes.** While a spy is an ordinary resident it is in **civilian mode** and behaves as a good resident. Once elected it switches to **Trade mode** and behaves as a good representative.
6. **Two functions.** To keep our spies from competing with each other, each spy plot has one **candidate**, and all other spies there are **voters**. Ballots are listed in ascending order of their sponsor's ID, and many strategies vote down the list until their tokens or mind run out. So the candidate is the spy with the **lowest ID** on the plot. Only the candidate proposes itself for Trade. The voters only vote for the candidate when Trade is elected.
7. **Following supporters.** After each monthly reset, spies try to settle on the plots where the residents who supported them before are likely to be.

## Part 2. How each design point works

### 1. Roles

| Item | Rule |
| --- | --- |
| Who is a spy | **To be agreed with teammates** (section 15.2): which individuals and how many. Working assumption: team indices 1 to 10, read from `v.Self.Name`. Roles are **fixed** and never rotate. |
| Who is a teammate | The identification part's `ally(m.journal, id)`, called directly (section 12). |
| Spy or main member, seen by others | Main members always go to the main plot. So **any teammate living on a non-main plot is a spy**. |
| Candidate | On each spy plot, the confirmed teammate with the **lowest ID** among the current residents. Every spy computes the same answer. |
| Voters | All other spies on that plot. |
| Replacement | Automatic. If the candidate is excluded, the next lowest ID becomes the candidate. |
| Our Trade | The plot's Trade, if it is a confirmed teammate. Normally this is the candidate, but any teammate counts: spies never nominate against a teammate who holds Trade, and they defend it. |
| Before teammates are known | Day 1 and 2 of month 1: **no political activity at all**. No pledges, proposals or votes, not even on founding. Spies still settle, harvest, eat, donate and think with the identification marker. |

### 2. How Trade is elected and revoked

Any local resident can propose to elect someone, naming the office and the candidate's ID. The motion is proposed and voted on the same day and takes effect the next morning.

| Step | What happens | Source |
| --- | --- | --- |
| 1. Propose | In `proposals`, return `Proposal{Kind: "elect", Key: "trade", Target: candidateID, Plot: v.Self.Plot}`. Revocation uses `Kind: "revoke"` with the holder's ID. | `docs/AGENT_API.md` |
| 2. Check | The plot must have a government. `Key` must be `trade` or `justice`. The candidate must be an active local resident. Election cannot target current holder; revocation must target it. Proposer pays 1 unpledged mind. | `pkg/society/politics.go` |
| 3. Open | Identical motions merge into one ballot, every sponsor still pays. New ballots listed in ascending order of proposer's ID. | `pkg/society/politics.go` |
| 4. Vote | Electorate = every active resident including office holders. Ballot passes when Yes tokens > half of tokens cast. No tokens = fails. | `pkg/society/politics.go` |
| 5. Resolve | Passed ballots grouped by plot and office. Elections and revocations for the same office compete together. One ballot takes effect; most Yes tokens wins. Tie = none takes effect. | `pkg/society/politics.go` |
| 6. Take effect | Next morning. Election seats candidate if still active local resident, **replacing holder without revocation**. Revocation empties office if target still holds it. | `pkg/society/politics_operations.go` |

An office also ends when holder is excluded, government is dissolved, and at every monthly reset.

| Rule | Use |
| --- | --- |
| Anyone can nominate any local resident | Candidate nominates itself with own ID as `Target`. |
| Identical motions merge but each sponsor pays | Voters do not propose. Duplicate nomination costs 1 mind, adds nothing. |
| Election replaces holder directly | Candidate needs no revocation first and can nominate daily until elected. |
| Most Yes tokens win within an office | Voters commit large share of tokens to candidate (section 5.1). |
| Revocations compete with elections | A revocation of our Trade is met with defence votes (section 5.1). |

### 3. Civilian mode: behaving as a good resident

Applies to every spy that is not Trade, including the candidate before it is elected.

| Indicator others may use | Where they see it | Spy behaviour |
| --- | --- | --- |
| Harvest amount | `harvest` events | From day 3, harvest only up to today's 2 carrots plus a small reserve (section 6). |
| Quota breach | `ration_breach` | Never exceed a quota. |
| Eating | `eat` events | From day 3, eat exactly 2 a day. |
| Hoarding | `Food` attached to every event | Keep 3 to 4 carrots and donate the surplus (section 6). |
| Donations | `donation` | Donate all surplus carrots, regularly (section 6). |
| Harvest ranking | `harvest_ranking`, `HarvestOrder` | **Abstain**: submit an empty ranking. It is allowed and free. A submitted ranking is public, and ranking anyone last could offend them, while spies have no preference on the order. |
| Founding a government | `pledge`, `funding`, Yes on founding | Pledge mind not needed for voting (section 6). Its vote is in section 5.1. |
| Voting stance | `Votes`, `TokenSpends` | See section 5. |
| Proposals | `proposal` events | Voters never propose. The candidate proposes only founding and its own election. |
| Sanctions received | `sanction_applied` | None, since it never breaches a quota. |

### 4. Trade mode: behaving as a good representative

Applies to the candidate once it holds Trade. Its own resident behaviour stays as in civilian mode. Trade can send **one gift a day**, so the gift follows this priority:

| Priority | Situation | Gift | Why it looks good |
| --- | --- | --- | --- |
| 1 | The main plot is blighted (`AidNeeded > 0`) | To the main plot's Trade, **everything except its own 2 carrots for today**, up to `AidNeeded`, even below the relief reserve | It is ordinary blight relief. The main plot always comes first. |
| 2 | Our other spy plot is blighted | To that plot's Trade, everything except its own 2 carrots for today, up to `AidNeeded`, **even below the relief reserve** | Otherwise every spy there is excluded with the plot. |
| 3 | A local resident is about to starve | To that resident, enough to reach 2 carrots: `2 − its Food`. It **may use the reserve**, since this costs only 1 or 2 carrots | Everyone sees the Trade save a starving resident. Cheap and very good for its name. |
| 4 | A stranger's plot is blighted | To the Trade of the blighted plot with the largest `AidNeeded`, only carrots **above the relief reserve** | Helping everyone makes help to the main plot one relief among many. The reserve stays for our own plots. |
| 5 | A local resident is short of food | To that resident, up to `2 − its Food`, only carrots above the reserve | A fair representative feeds those in need. |
| 6 | Otherwise | To the local resident with the highest support score (section 7), **2 carrots (initial value)**, only carrots above the reserve | Rewards supporters and keeps donated carrots moving. |

**Carrots above the reserve** are what is left after keeping the Trade's own 2 carrots for today and the 30-carrot relief reserve (section 6). Example: a Trade holding 45 carrots has 45 − 2 − 30 = **13** above the reserve. For a stranger's blight, a local short of food or a supporter, it gives at most those 13. For a blight on the main plot or on our other spy plot, it may give 45 − 2 = **43**. A starving resident may also be fed from the reserve. A gift to a local resident never exceeds the free space in that resident's store (12), judged from its latest `Food`.

**Daily check, in `transfers`.** There is no call for help in the engine, so the Trade looks itself every day. It scans every plot for `AidNeeded > 0` and sorts the blighted plots into the main plot (`mainPlot`), our other spy plot (`spyPlots`) and strangers' plots. It skips any plot without a Trade, because a gift to another plot can only go to that plot's Trade. It then sends its one gift to the Trade (`Roles["trade"]`) of the highest-priority plot left.

**Finding starving residents.** Other residents' body values are hidden, but two public facts reveal the risk. A resident's latest event in `v.Actions` (today or yesterday) carries its current `Food`, and yesterday's `eat` event shows how many carrots it ate. The body changes each day by carrots eaten minus 2, capped at 2, and a body at zero means exclusion.

| Case | Test | Priority |
| --- | --- | --- |
| About to starve | Holds fewer than 2 carrots, **and** ate fewer than 2 yesterday, so its body is already below full | 3 |
| Short of food | Holds fewer than 2 carrots, but ate 2 yesterday | 5 |

| Indicator others may use | Spy behaviour as Trade |
| --- | --- |
| Relief to blighted plots | Always relieve, as above. |
| Who receives local gifts | Those in need first, supporters second. |
| Store level | A 30-carrot relief reserve (section 6). Carrots above it keep flowing out on ordinary days. |
| Gifts to other plots | Only when a plot is blighted. Never on ordinary days, which would look like favouritism. |

### 5. Voting

Each vote costs 1 mind, whatever the tokens. Tokens are granted every morning and expire the next day, and a Yes or No needs at least one token. Votes fall into two groups. **Mandatory votes** keep or win the office and always come first. **Other votes** only build a good name and use what is left.

#### 5.1 Mandatory votes: electing, defending and founding

| Ballot | Who votes | Vote and tokens |
| --- | --- | --- |
| Elect the candidate as Trade, while we hold no Trade | Candidate and every voter | Yes, **50% to 75%** of today's tokens, chosen at random, rounded up |
| Found a government | Every spy | Yes, **50% to 75%** of today's tokens, at random. A government is needed before any election. |
| Elect anyone else, while our Trade holds office | Every spy, including the Trade | **Defence**: No, **100%** of today's tokens |
| Revoke our Trade | Every spy, including the Trade | **Defence**: No, 100% |
| Dissolve the government, while our Trade holds office | Every spy, including the Trade | **Defence**: No, 100%. Dissolving would also end the office. |
| Elect a non-teammate, while we hold no Trade | — | Abstain |

- **Mandatory means always.** No prediction is needed. A mandatory vote is cast even when the mind budget of section 5.3 is zero.
- **Election and founding use 50% to 75%**, not all tokens. Strangers who back every candidate cancel out, so the margin our spies add is usually enough.
- **Defence uses 100%.** In a challenge, strangers' Yes votes all fall on one side, so we need every token. Challenges are rare, and losing the office would end the spy's purpose.
- **Several threats on one day.** Each spy votes on **one** threat only, so it spends 1 mind and all its tokens there. Threats are ranked by danger: predicted chance of passing from `votePredict`; then, if within 10 percentage points **(initial value)**, more sponsors; then kind (challenger before dissolution before revocation); then earlier position in `v.Proposals`. Spies in ascending ID order are dealt one at a time to the threat with the highest predicted pass chance after the No tokens already dealt (`PassWith`).

#### 5.2 Other votes: voting with the majority

- Predicted majority comes from `votePredict` which gives each ballot's chance of passing (`PPass`).
- Vote Yes if `PPass` ≥ 0.7, No if `PPass` ≤ 0.3, abstain in between **(initial value)**.
- Each vote commits **1 or 2 tokens**, at random **(initial value)**.
- More ballots than budget allows → vote first on the most certain ones (furthest from 0.5).

#### 5.3 Daily budget

*How many ballots.* `V` = votable mind × **ρ**, rounded at random.
- Votable mind is unpledged mind. The candidate first subtracts the 1 mind of its nomination.
- **ρ = 25% (initial value).** With ρ = 25%, a spy always keeps at least 3 mind after voting.
- `V` cannot exceed today's tokens or ballots available. Mandatory votes count towards `V` but are always cast.

| Votable mind | × 25% | Ballots |
| --- | --- | --- |
| 12 | 3 | 3 |
| 10 | 2.5 | 2 or 3 |
| 8 | 2 | 2 |
| 6 | 1.5 | 1 or 2 |
| 4 | 1 | 1 |

*How the tokens are split.*
1. Mandatory ballot takes its share first: 50% to 75% for election/founding, 100% for defence.
2. Remaining tokens → majority ballots, 1 or 2 each, most certain first.
3. `OrderedVotes` lists mandatory first, so engine never rejects it for lack of tokens or mind.

*Why random.* Token spends are public once a ballot closes. Random shares and a varying number of ballots make spies look like ordinary active voters.

*Example, 6 tokens a day.*

| Day | Votes |
| --- | --- |
| Election day, candidate not yet Trade | Candidate: 3 to 5 tokens on itself, then 1 or 2 majority ballots with the rest |
| Challenge day | All 6 tokens on the threat dealt to this spy. No majority ballots |
| Ordinary day | 2 or 3 majority ballots, 1 or 2 tokens each |

#### 5.4 How the prediction works

`votePredict` forecasts every ballot; `PassWith(yes, no)` gives pass chance if we add tokens.

*Step 1: one model per resident.* `voteModel` reads voting record for each category:

| Quantity | Formula | Meaning |
| --- | --- | --- |
| `pYes` | (Yes votes + 1) / (times in electorate + 3) | Chance it votes Yes |
| `pNo` | (No votes + 1) / (times in electorate + 3) | Chance it votes No |
| no vote | 1 − `pYes` − `pNo` | Abstains |
| `tYes`, `tNo` | Avg tokens per Yes/No, rounded, at least 1 | Tokens committed |

The "+1 and +3" (Laplace smoothing) start an unknown resident at 1/3 each.

*Step 2: one number decides the ballot.* For threshold fraction `f = p/q` (e.g. 0.5 = 1/2), engine's `Yes/(Yes+No) > f` is equivalent to `D = (q−p)×Yes − p×No > 0`.

*Step 3: distribution of D.* Start with D=0 at probability 1. Add residents one by one. Each moves D up or down or leaves it. Merge equal values: about 600 values × 50 residents, well under a millisecond.

*Step 4: answering PassWith.* Sum from top gives P(D ≥ d). Adding our own tokens shifts D, so pass chance is one lookup.

### 6. Mind and carrots each day

| Period | Aim |
| --- | --- |
| **Days 1 and 2 of month 1** **(initial value)** | Play as ordinary resident: think with all available mind (identification signal), eat as usual. |
| **From day 3** | Satisfaction is no longer a goal. Only two things: **stay alive**, and **keep mind for politics**. |

*Mind, from day 3:*

| Phase | Use |
| --- | --- |
| `pledges` | Work out voting budget first. If plot has no government, pledge mind voting won't need. |
| `proposals` | Candidate nominates itself: 1 mind. |
| `voting` | Mandatory votes, then majority votes (section 5). |
| `eating` | **Keep 8 mind and think with the rest.** Mind regenerates ≥4/day, capped at 12. 8 left in evening always becomes full 12 next morning. |

*Carrots, from day 3:*

| Use | Rule |
| --- | --- |
| Eat | **Exactly 2 a day.** Keeps body full. Body at zero = exclusion. |
| Reserve | Keep **3 to 4 carrots** **(initial value)** in store. |
| Harvest | Only up to today's 2 plus reserve. Never above a quota. |
| Surplus | Donate **100%** **(initial value)**: to our Trade if plot has one; otherwise to local Trade. |

*Carrots as Trade:* Eat 2, keep **relief reserve of 30 carrots** **(initial value)**, give out the rest per section 4. Only blight on main/spy plots and feeding starving residents may use reserve.

*Main-plot blight day:* Trade sends whole reserve, up to `AidNeeded`. Every non-Trade spy first donates everything except today's 2 carrots to our Trade.

### 7. Recording supporters

The voting memory counts votes by category, so spies keep a separate **supporter table** per spy candidate, built from public ballots.

| Field | Meaning |
| --- | --- |
| Where | In voter's record `m.Profiles[voterID].Sup`, keyed by candidate ID (section 9) |
| `ForN`, `ForTok` | Times voter voted Yes on electing candidate, and tokens committed |
| `AgainstN`, `AgainstTok` | Times voter voted No on election, or Yes on revocation |
| `RivalN` | Times voter voted Yes for a rival on same day and office |

- **Update:** In `close`, for each settled election/revocation whose target is a teammate, add each voter's vote. Ballots already counted skipped by `SupLast` watermark.
- **Support score:** `ForTok × ForN / (ForN + RivalN) − AgainstTok`, summed over our candidates. Yes part discounted when `RivalN` is high (supports every candidate = not real).
- **Everyone can compute it.** Votes are public, so every teammate builds the same tables.

### 8. Choosing plots

Placement is sequential in random order. Spies decide separately, using only shared information **before** placement starts.

*Placement record* in each agent's `profile.Place` (section 9):

| Field | Meaning |
| --- | --- |
| `LastPlot` | Plot lived on last month |
| `StayN`, `MoveN` | Months stayed same plot, months moved |

Stay chance = `(StayN + 1) / (StayN + MoveN + 2)`. No data → 1/2. Rest spread evenly.

*Steps, before placement each month:*

| Step | Rule |
| --- | --- |
| 1. Score each non-main plot | Sum over every voter with `Sup` entry for any teammate: support score × chance voter on that plot. Opponents count negatively. |
| 2. Pick spy plots | **Two** highest-scoring plots become spy plots A and B. |
| 3. No supporter data | Month 1 fallback: two medium plots (1 and 4 with default capacities). Ties → lower ID. |
| 4. Deal spies | First indices to A, rest to B, proportional to capacities, at least one each **(initial value)**. Indices 1-5 to A, 6-10 to B. |
| 5. Record | At `close` day 1, record where every agent settled. |

*Example.* Plot capacities 400, 500, 600, 400, 500, 600 for plots 0-5. Main plot = plot 0 (smallest, lowest ID). Month 1: spy plots = 1 and 4. Indices 1-5 → plot 1, 6-10 → plot 4.

### 9. Spy memory

Every individual has private `Memory` ≤ 1 MB, kept across monthly reset. Spy code keeps **one profile per agent ID** in struct `profile`. **Separate from identification part's journal.** Spy code never writes into journal; it asks whether someone is a teammate via `ally`.

```go
type profile struct {
    Votes map[int]voteRec    `json:"v,omitempty"` // voting tendency, key = proposal category 0 to 18
    Place *placeRec          `json:"p,omitempty"` // where agent lives, nil until first seen
    Sup   map[int]supportRec `json:"s,omitempty"` // this agent as voter, key = candidate ID
}

type voteRec struct {
    N_Tok    int `json:"nt,omitempty"`  // times in electorate
    YesN_Tok int `json:"ynt,omitempty"` // Yes votes
    NoN_Tok  int `json:"ont,omitempty"` // No votes
    Yes_Tok  int `json:"yt,omitempty"`  // tokens on Yes
    No_Tok   int `json:"ot,omitempty"`  // tokens on No
}

type placeRec struct {
    LastPlot int `json:"lp"`           // plot last month
    StayN    int `json:"sn,omitempty"` // months on same plot as month before
    MoveN    int `json:"mn,omitempty"` // months on different plot
}

type supportRec struct {
    ForN       int `json:"fn,omitempty"` // Yes on electing candidate
    ForTok     int `json:"ft,omitempty"` // tokens on those votes
    AgainstN   int `json:"an,omitempty"` // No on its election, Yes on revoking it
    AgainstTok int `json:"at,omitempty"` // tokens on those votes
    RivalN     int `json:"rn,omitempty"` // Yes for rival, same day and office
}

type spyMemory struct {
    Profiles   map[int]*profile `json:"profiles"`
    Last       int              `json:"last"`
    SupLast    int              `json:"supLast"`
    PlaceMonth int              `json:"placeMonth"`
    Months     int              `json:"months"`
    Score      float64          `json:"score"`
    journal `json:"-"` // identification journal, read with loadJournal; not part of spy JSON
}
```

| Field | Updated | Used for |
| --- | --- | --- |
| `Votes` | Every `close`, new settled ballots | `votePredict`: defence ranking, majority voting |
| `Place` | Monthly at `close` day 1, every agent | Each agent's chance of staying |
| `Sup` | Every `close`, new settled elections/revocations | Plot scores; local gifts to supporters |
| Teammates | Not stored here; read from journal with `ally` | Candidate, voters, defence deal |

The spy keys sit at the top level of the memory JSON, next to the journal keys `m`, `n`, `p`; the names do not overlap. The top-level fields have no `omitempty`, so every save rewrites every spy key and no stale value survives. Own watermarks, no lossy handling.

| Part | Size |
| --- | --- |
| `Votes` | ~47 KB typical; < 380 KB worst case |
| `Place` | ~9 KB (299 agents) |
| `Sup` | ~8 KB typical; ~190 KB worst case |
| **Spy total, worst case** | **~580 KB**, 57% of 1 MB limit + identification journal (~6 KB) |
