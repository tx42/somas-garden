# The Organisation: Dialists (v7)

One strategy with tuned dials:

- Entrepreneurial 0.1 / VoteYes 0.3: found a government, elect a Dialist as Trade rep, and switch to ranked harvest. Each of us proposes 10% of the time (saving mind for thinking) and votes Yes 30% of the time so motions pass reliably against opposition.
- Power: nominate ourselves (`v.Self.ID`) for Trade so our relief-fund and insured-appetite logic always runs.
- Generosity 0.6: give 60% of any food above today's need to Trade. Trade sends the exact blight shortfall (`min(need, spare)`) to the plot that needs it most, without oversending.
- Restraint 0.4: once the field is at or below 85%, push for a quota of daily need + 2. Vote against both tighter and looser quotas.

Harvest is today's need plus our share of overnight regrowth (even if we already hold more than today's need), never above the quota.

Eating:

- Normally, eat today's need.
- Insured appetite (0.8): once our Trade rep holds enough carrots to rescue a blighted plot (half the residents of the largest other plot), eat 80% of what we hold above one day's reserve. Trade never eats extra, because its store is the relief fund.
- On the last day of the month, eat everything left, since stores are cleared at the reset.

## Version history

- **v5**: Added insured appetite (`0.5`) and last-day feast.
- **v6**: Nominate a Dialist for Trade, keep harvesting `share` when `Food > need`, raise `appetite` to `0.8`, and separate `voteYes` (`0.3`) from `entrepreneurial` (`0.1`).
- **v7** *(on top of v6)*: Send exact blight aid (`min(need, spare)`), trigger the quota proposal earlier at `85%` stock, and vote `no` on overly loose quotas.

### Summary of changes: v6 vs v7

| Version | Function / Constant | What changed (from previous version) | Why it helps |
| :--- | :--- | :--- | :--- |
| **v6** | `nextMotion` | Nominate `v.Self.ID` instead of `p.Residents[0]` for `"trade"` | Ensures a Dialist runs Trade and sends blight relief |
| **v6** | `harvest` | Remove `else if v.Self.Food <= need` so agents still harvest `share` | Stops leaving regrowth for Locusts/Barons when `Food > need` |
| **v6** | `appetite` | Raise `appetite` from `0.5` to `0.8` | Converts more surplus carrots into satisfaction once `fundReady` |
| **v6** | `votes` / `voteYes` | Split `voteYes = 0.3` from `entrepreneurial = 0.1` | Passes founding, elections, and quotas faster against opposition |
| **v7** *(on top of v6)* | `give` | Send `min(need, spare)` instead of `max(share, min(need, spare))` | Prevents oversending past `AidNeeded`, preserving the relief fund |
| **v7** *(on top of v6)* | `nextMotion` | Propose `quota` at `<= 85%` stock instead of `70%` | Protects fields earlier (starting stock is `80%`) |
| **v7** *(on top of v6)* | `votes` | Vote `"no"` on overly loose quotas (`> level + 1`) instead of abstaining | Blocks opponents from loosening the plot's quota |

## Smaller test-case validation (fast benchmark)

Before running the full 20-seed benchmark, v6 and v7 were validated on a scaled-down world (`16` copies per team, `2` plots, `15` days, `3` months, seeds `42`–`43`) against Wardens, Locusts, Envoys, Barons, and Sunchasers (our team's `mean_score` / everyone's `alive_fraction`):

| Version | Seed 42 | Seed 43 | 2-Seed Mean / Survival |
| ------- | ------- | ------- | ---------------------- |
| **v5**  | `122.8` | `113.4` | `118.1` / `100%`       |
| **v6**  | `122.7` | `115.0` | `118.9` / `100%`       |
| **v7**  | `124.3` | `117.1` | `120.7` / `100%`       |

## Full 20-seed results

Tested locally on 20 seeds (`42`–`61`, `6` plots, `30` days, `12` months) against Wardens, Locusts, Envoys, Barons, and Sunchasers (our team's mean satisfaction per month / everyone's survival):

### v7 (`10` copies per team, `decisionMs = 5000`)

| World   | v7            | Notes |
| ------- | ------------- | ----- |
| Default | **238.4 / 90.8%** | **1st overall** (ahead of Locusts `233.5`, Barons `231.6`); Dialists survival `92.0%`; `0` wasted `stored_food` across all 20 seeds. On Seed 42 (`10` copies), v7 scored `240.6` (`3` exclusions) vs v5's `232.3` (`6` exclusions). |

### v5 vs v4 (`50` copies per team)

| World                         | v5          | v4          |
| ----------------------------- | ----------- | ----------- |
| Default                       | 240.8 / 94% | 229.4 / 94% |
| Harsh (growth 35%, blight 5%) | 229.6 / 89% | 222.9 / 89% |