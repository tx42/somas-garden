# TBD: planners with personalities

Fifty copies run alone, with no messages and no shared memory. They still act as one team, because every copy reads the same public record with the same rules and arrives at the same division of labour. Each copy also draws six personal traits, so no two members behave quite alike.

What every member does, in order of priority:

- Stay alive: eat every day, keep two meals in store, and fall back to a safe action if anything goes wrong.
- Keep the relief network working: found a government on day one, seat a Trade representative on day two and help fill its store to 54 carrots. When plots are blighted, each of our representatives works out the same plan from the public record and carries out its own line of it, so the representatives are spread over the blighted plots.
- Harvest what the field regrows overnight and no more: our share of it, plus 85% of what other residents left unclaimed. When others overdraw the field we take less. When the field is low and we hold two meals, we take nothing and let it recover.
- Eat what we hold above two meals, and think with every point of mind that is left.

Members recognise each other by the last digits of their daily think amount, which carry a signature and a team mark. It costs under 0.01 mind a day.

Voting costs mind, so we always vote on founding, offices and quotas, and on other rules only when a member's own traits give it a leaning. We propose a loose quota (four times the sustainable harvest per head) as a placeholder that keeps tighter ones off the table.

The six traits run from 0 to 1. Each individual draws its own once, around the team mean with a standard deviation of 0.3. They add no new behaviour: they set how far a member carries out the strategy above.

| Trait        | Mean | What it changes                                                                                                        |
| ------------ | ---- | ---------------------------------------------------------------------------------------------------------------------- |
| Collectivism | 0.75 | Pledging to found a government, donating to Trade, keeping to a quota, speaking up with proposals, turning out to vote |
| Altruism     | 0.7  | How far it gives way when others overdraw the field. A selfish member also ranks itself earlier in the harvest queue   |
| Xenophobia   | 0.25 | Above 0.5 it counts only teammates as its own: it backs only them for office and, as Trade, leaves the shared plan     |
| Authority    | 0.5  | Its leaning on rules about who decides: quotas, harvest order, how voting tokens are shared out                        |
| Progressive  | 0.5  | How readily it proposes or supports a change of rules                                                                  |
| Decisive     | 0.7  | How often it abstains, or votes against its own balance of reasons                                                     |

Tested locally on 10 seeds of 12 months with 50 individuals per team. Scores are mean satisfaction per member per month:

| World                                                    | Ours  | World with us | World without us | Blights failed with us | Without us |
| -------------------------------------------------------- | ----- | ------------- | ---------------- | ---------------------- | ---------- |
| Default: Wardens, Tinkerers, Locusts, Envoys, Barons, us | 319.0 | 244.8         | 207.9            | 6 of 802               | 189 of 716 |
| Greedy: Locusts, Barons, Locusts, Barons, Envoys, us     | 320.7 | 245.6         | 176.6            | 10 of 793              | 377 of 600 |
| Six teams of ours                                        | 257.4 | 257.4         | 207.9            | 3 of 804               | 189 of 716 |

"Without us" has Sunchasers in our slot in the default world and Wardens in the greedy one. The last row is compared with the six built-in teams of the default world.
