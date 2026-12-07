# Team F.R.E.D.: risk-sensitive candidate

This branch is a complete alternative to the `main` strategy. Its primary objective is the game's individual satisfaction score, with survival treated as the condition that allows an agent to keep earning score. It preserves cooperation when the field can replenish the plot's observed demand, increases personal food protection as the field's estimated runway shortens, and uses otherwise wasted final-day harvest capacity for score.

This is a strategy hypothesis, not a claim that the candidate outperforms `main`. Compare it against `main` on identical settings, opponent populations, and seeds before adopting it.

## Policy

### Placement

Each agent estimates final plot load from residents already placed and the agents still to place. It compares projected demand with a plot's sustainable yield, using the previous month's peak distribution as a placement prior when available. It chooses among plots near the lowest projected pressure, then considers residents' learned trust and crowding. The prior is advisory: it can lag when opponents change their placement policy.

### Harvest and personal reserves

On ordinary days, an agent targets its meal, one carrot to restore body condition when needed, and a three-carrot personal store. It increases that store by one or two meal units only when observed plot-wide harvest, realized production, and current stock imply a short field runway. Recent negative production surprises tighten the estimate and fade over time; positive crop events are not treated as dependable production.

The field-flow estimate is learned at day close from public harvest receipts and the change in standing stock. It estimates field production as the stock change plus harvested carrots, after removing relief planting. This lets the agent distinguish a field that is being replenished from one being drawn down by total plot demand. Growth prediction uses the current growth rule or the legacy worker-limited rule.

Private harvest targets and active quotas limit discretionary harvesting. An immediate meal and body recovery can still exceed a lower limit, matching the game's survival incentives. On the final day, the agent uses available storage and standing crop, subject to an active quota, because uneaten field stock has no carry-over value and extra food eaten adds satisfaction.

### Eating and transfers

Before the final day, the agent eats food above its current reserve and protects the rest against forecast scarcity. At month end it eats its full store. Donations and Trade gifts use only food above today's meal and the risk-adjusted reserve. The agent does not give away its remaining food when it is near exclusion: that food retains direct survival and score value to the donor.

Trade still prioritises blight relief and can make local gifts. Justice continues to use public evidence and graduated sanctions. This candidate changes the amount of food FRED protects for itself; it does not remove the institutions or their procedures.

### Governance and trust

The proposal, voting, and enforcement procedures are retained from `main` to keep the comparison focused on resource strategy and placement. The strategy uses the game's public receipts to update trust and plot-flow memory. Trust remains a heuristic for ranking, placement, nominations, and gifts, not an objective measure of character.

## Course connections and limits

The crop is a common-pool resource: one resident's harvest reduces what remains for others. Game theory explains why individual incentives can conflict with group sustainability. Ostrom's institutional analysis motivates locally adapted rules, monitoring, and graduated sanctions. FRED implements only parts of that design: it does not know team membership, cannot privately coordinate with its copies, and cannot ensure that other residents comply with a quota.

The candidate's reserve rule expresses a repeated-game trade-off. Restraint is valuable while expected field production can meet plot demand; food stored personally becomes more valuable when observed demand is drawing down the shared field. The forecast is deliberately local and short-horizon, so it can still be wrong after abrupt opponent changes or crop events.

## Evaluation

Use the same seed range, settings, opponent mix, and copy counts for this branch and `main`. Include cooperative opponents, aggressive harvesters, and FRED self-play as separate scenarios. Record mean satisfaction together with alive-days, exclusions, extra food eaten, mind spent thinking, ending stores, and field stock. Do not infer an improvement from a small set of seeds or from a forced-placement blight study alone.

The experiment runner's `opponent-copies` value is applied to every selected opponent. Keep tested-agent and opponent copy counts equal while comparing the current coordination lottery; its population estimate assumes equal team sizes.
