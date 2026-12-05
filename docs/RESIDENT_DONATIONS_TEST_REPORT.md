# Test report: resident-to-resident carrot donations

**Date:** 2 December 2026 · **Branch:** `carrots` · **Platform:** Windows 11, Go 1.27.4 (bundled `.tools/go`), Node 22.23.5

## Summary

During the lessons we agreed that agents should be able to donate carrots to each other. Before this change, a resident could only give carrots to its plot's Trade representative (`Action.Donate`). That meant no sharing at all on a plot without a government or with a vacant Trade office.

This change adds `Action.Donations`, a list of `Offer{To, Amount}`, that any resident can use in the `transfers` callback to give carrots directly to other active residents of its own plot. All automated tests pass, and a live run in the observer app shows the donations taking place end to end.

| Check                                                 | Result                                 |
| ----------------------------------------------------- | -------------------------------------- |
| `go vet ./...`                                        | Clean                                  |
| `go test -count=1 ./...` (all packages)               | Pass                                   |
| `npm test` (99 JS tests + Go + example build)         | 98 pass, 0 fail, 1 skipped (see below) |
| `npm run test:browser:society` (Playwright)           | Pass                                   |
| `TestCourseworkAgents` (submitted group agents)       | Pass                                   |
| `npx prettier --check .`                              | Clean                                  |
| Manual run in the observer app with an uploaded agent | Donations visible and balances correct |

The single skipped JS test, `symlinks cannot provide a group or its source`, skips itself on Windows because creating symlinks needs elevated permissions. It is unrelated to this change and was also skipped before it.

## What changed

### Engine (`pkg/society`)

- `types.go`: a new `Donations []Offer` field (`"donations"` in JSON) on `Decision`/`Action`. `Donate` and `Gift` are unchanged, so existing agents keep working.
- `resources.go`: a new `residentDonations` step in the transfers phase. The order is donations to Trade, then resident donations, then Trade gifts. The rules are:
  - A recipient must be an **active resident of the same plot** and cannot be the donor. No government or office is needed.
  - Each recipient may appear **once** per day, and the list cannot be longer than the plot's population. This limits how much work one agent can ask the engine to do.
  - Each donation is limited by the donor's carrots and the recipient's free storage. The existing `transferFood` handles this.
  - A donor gives only from what it held **before** resident donations began, so carrots received from a neighbour cannot be passed on the same day. This matches the existing rule for Trade gifts and stops the outcome from depending on agent ID order.
  - Invalid offers are rejected with a public `rejected` event, and the donor's other valid offers still go through.
  - Donations within a plot **do not** count as blight relief, which still has to come from another plot's Trade representative.
  - Each transfer records a public `resident_donation` event, with the recipient in `Target`, and a matching `received` event.
- `world.go`: `resident_donation` events set `Target`, like gifts and Trade donations.
- `settings.go`: visual-builder rules reject a negative donation amount.

Imported Go strategies get the field automatically because the runtime aliases `Action = society.Decision`.

### Observer UI (`public/game`)

- `model.js`: the phase headline reports "Residents gave N carrots to neighbours."
- `ui.js`: the plot overview counts "N carrots given between residents", and the plot's day log groups the donations by donor. The day log now also removes duplicate donor names, because one resident giving to several neighbours used to be listed several times. I found and fixed this during manual testing.
- `world.js`: the map animates a carrot moving between the two residents.
- `playback.js`: the exchange phase gets the same playback time as Trade activity.

### Docs

`docs/AGENT_API.md` documents the new field with an example. `docs/AMOEBOIDS_SPECIFICATION.md` and `README.md` describe the new rule.

## New automated tests

`pkg/society/donations_test.go`:

| Test                                                | What it shows                                                                                                                                        |
| --------------------------------------------------- | ---------------------------------------------------------------------------------------------------------------------------------------------------- |
| `TestResidentDonationWithoutGovernment`             | Two donations on a plot with no government move the right carrots and are recorded with donor, recipient and amount.                                 |
| `TestResidentDonationRejectsInvalidOffers`          | Offers to self, to another plot, to an excluded resident, with a duplicate or negative amount, or in an overlong list are rejected and move nothing. |
| `TestResidentDonationCapacityAndBalance`            | A donation is limited by the recipient's free storage. The donor's remaining balance carries over to the next offer.                                 |
| `TestResidentDonationsCannotForwardSameDayReceipts` | A → B → C chains cannot pass on carrots received the same day.                                                                                       |
| `TestResidentDonationsAlongsideTrade`               | `Donate` (to Trade) and `Donations` work together, and each is recorded under its own kind.                                                          |
| `TestResidentDonationDoesNotCountAsBlightRelief`    | Donations within a plot do not rescue a blighted plot.                                                                                               |
| `TestBuilderRejectsNegativeResidentDonation`        | The visual builder rejects a negative amount and accepts a valid one.                                                                                |
| `TestResidentDonationsInFullMonth`                  | Across a whole simulated month, every transfers phase keeps the carrot total constant and donations are recorded.                                    |

`internal/societyapi/society_test.go`: `TestImportedStrategyCanDonateToResidents` compiles an uploaded Go strategy, runs it in the sandboxed worker and checks that `Donations` comes back through the JSON boundary.

`test/game-model.test.mjs`: the headline text for resident donations on their own and together with Trade donations.

## Manual test in the running app

I started the local app with `npm run dev` and uploaded the strategy below through the app's own `/api/society/strategies` endpoint, which is the same one the **Team behaviours → Import Go** dialog uses. It compiled without errors. I then created a world of 3 plots and 24 residents, using 8 "Sharers", 8 Stockpilers and 8 Minimalists, with seed 42, and stepped through day 1 in the observer.

```go
package main

// Sharers harvest generously, keep one meal and give the rest to neighbours.
func Decide(v View) Action {
	var a Action
	switch v.Phase {
	case "harvest":
		a.Harvest = 3 * v.Settings.DailyFood
	case "transfers":
		spare := v.Self.Food - v.Settings.DailyFood
		for _, id := range v.Plots[v.Self.Plot].Residents {
			if spare <= 0 {
				break
			}
			if id != v.Self.ID {
				a.Donations = append(a.Donations, Offer{To: id, Amount: 1})
				spare--
			}
		}
	case "eating":
		a.Eat = min(v.Self.Food, v.Settings.DailyFood)
	}
	return a
}
```

### 1. Exchange phase headline

In the exchange (Trade and Justice) phase, the timeline reports **"Residents gave 32 carrots to neighbours."** No plot has a government on day 1, so the old Trade-only path could not have moved any carrots.

![Exchange phase headline](images/resident-donations/01-exchange-headline.jpg)

### 2. Plot overview on a plot without a government

Plot A shows **No government** and a **Vacant** Trade store, and still reports **"12 carrots given between residents."**

![Plot A overview](images/resident-donations/02-plot-inspector.jpg)

### 3. The plot's day log

The Today tab lists who gave and who received: "Sharers 01, Sharers 06, Sharers 07 gave 12 carrots to neighbours" and "Stockpilers 02, Stockpilers 06, Stockpilers 01 and 1 more received 12 carrots".

![Plot A Today tab](images/resident-donations/03-plot-today.jpg)

### 4. One donor's agent card

Sharers 01 harvested 6 carrots, gave 1 each to residents 0, 1, 3 and 4 on Plot A, and kept 2, which is one daily meal: 6 − 4 = 2.

![Sharers 01 agent card](images/resident-donations/04-agent-card.jpg)

## Design choices for the team to confirm

1. **Same plot only.** Residents can donate only to neighbours on their own plot. Food still moves between plots through the Trade representatives, so the Trade office and blight relief keep their purpose. If the class wants donations between plots too, the change is to relax the `to.Plot != a.Plot` check in `residentDonations`.
2. **A separate event kind.** These transfers are recorded as `resident_donation`, not `donation`. Existing agents and analyses that read `donation` as "a donation to Trade" therefore keep their meaning.
3. **Built-in presets are unchanged.** None of the nine presets uses the new action, so existing seeded runs and balance results are not affected.
