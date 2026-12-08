//go:build agent

package main

import (
	"math"
	"slices"
)

func (m *memory) closeDay(v View) {
	morning := m.morningRules(v)
	m.observeBreaches(v)
	if m.Trust == nil {
		m.Trust = map[int]float64{}
	}
	if m.Trade == nil {
		m.Trade = map[int]tradeRecord{}
	}
	if m.Sanctions == nil {
		m.Sanctions = map[int]int{}
	}
	if m.Body == nil {
		m.Body = map[int]float64{}
	}
	if len(m.PlotLoad) != len(v.Plots) {
		m.PlotLoad = make([]int, len(v.Plots))
	}
	for _, p := range v.Plots {
		m.PlotLoad[p.ID] = max(m.PlotLoad[p.ID], len(p.HarvestOrder))
	}
	m.reviewOwnBallots(v)
	day := m.readDailyActions(v, morning)
	recordVoteAgreement(v, day.trustChange)
	m.reviewOpenBreaches(v, morning, day.trustChange)
	m.closePlots(v, morning, day)

	for id, change := range day.trustChange {
		m.Trust[id] = min(1, max(-1, m.Trust[id]+change))
	}
	for id := range day.misusedDonations {
		m.Trust[id] = min(trustAfterDonationMisuse, m.Trust[id])
	}
}

// Offices and rules can disappear during transfers or eating. Start with
// yesterday's closing state and apply this morning's successful decisions.
func (m *memory) morningRules(v View) []plotMemory {
	today := slices.Clone(m.Plots)
	if len(today) != len(v.Plots) {
		today = make([]plotMemory, len(v.Plots))
		for i := range today {
			today[i] = plotMemory{Private: v.Settings.DailyFood, Quota: -1, Trade: -1, Justice: -1}
		}
	}
	for _, b := range v.Proposals {
		if b.Activate != v.AbsoluteDay || b.Status != "activated" {
			continue
		}
		p := &today[b.Plot]
		in := b.Input
		switch in.Kind {
		case "found", "dissolve":
			p.Quota, p.Trade, p.Justice = -1, -1, -1
		case "elect", "revoke":
			id := in.Target
			if in.Kind == "revoke" {
				id = -1
			}
			if in.Key == "trade" {
				p.Trade = id
			} else if in.Key == "justice" {
				p.Justice = id
			}
		case "policy", "repeal":
			if in.Key == "quota" {
				p.Quota = quota(in.Rule)
			}
		}
	}
	return today
}

func (m *memory) closePlots(v View, morning []plotMemory, day dailyEvidence) {
	m.Plots = make([]plotMemory, len(v.Plots))
	for _, p := range v.Plots {
		n := len(p.HarvestOrder)
		old := morning[p.ID]
		standard := old.Quota
		if v.Day <= 2 {
			standard = earlyHarvest(v, p.Capacity, n)
		} else if standard < 0 {
			standard = old.Private
		}
		if remaining(v) > 2 {
			for _, id := range p.HarvestOrder {
				switch {
				case day.breachedQuota[id]:
					day.trustChange[id] += trustForQuotaBreach
				case day.harvested[id] <= standard:
					day.trustChange[id] += trustForQuotaCompliance
				case old.Quota < 0:
					day.trustChange[id] += trustPerExtraCarrot * float64(day.harvested[id]-standard)
				}
			}
		}
		if old.Trade >= 0 && !day.sentGift[old.Trade] && day.foodBeforeGifts[old.Trade] > storeTarget {
			for target := range day.blighted {
				if target != p.ID && morning[target].Trade >= 0 {
					day.trustChange[old.Trade] += trustForSkippedRelief
					break
				}
			}
		}
		// No harvest occurs after proposals. Subtract only actual planting to
		// recover R. A failed field has no residents left to harvest tomorrow.
		postHarvest := max(0, fieldStock(p.Stock)-day.planted[p.ID])
		fieldHarvest, fieldShock := old.FieldHarvest, old.FieldShock
		fieldDeclineDays := old.FieldDeclineDays
		fieldFlowSeen := old.FieldFlowSeen
		if old.FieldStockSeen {
			observedHarvest := float64(day.harvestByPlot[p.ID])
			observedSupply := float64(postHarvest-old.FieldStock) + observedHarvest
			expectedSupply := expectedFieldGrowth(v, p.Capacity, old.FieldStock, n)
			shock := observedSupply - expectedSupply
			if fieldFlowSeen {
				fieldHarvest = 0.6*fieldHarvest + 0.4*observedHarvest
				fieldShock = math.Min(0, 0.6*fieldShock+0.4*shock)
			} else {
				fieldHarvest = observedHarvest
				fieldShock = math.Min(0, shock)
				fieldFlowSeen = true
			}
			if postHarvest < old.FieldStock && shock < -0.5 {
				fieldDeclineDays++
			} else {
				fieldDeclineDays = 0
			}
		}
		q := nextQuota(v, p.Capacity, n, postHarvest, old.Quota, old.Private)
		m.Plots[p.ID] = plotMemory{
			Private:          q,
			Quota:            quota(p.Rules["quota"]),
			Trade:            holder(p.Roles, "trade"),
			Justice:          holder(p.Roles, "justice"),
			FieldStock:       postHarvest,
			FieldHarvest:     fieldHarvest,
			FieldShock:       fieldShock,
			FieldDeclineDays: fieldDeclineDays,
			FieldStockSeen:   true,
			FieldFlowSeen:    fieldFlowSeen,
		}
	}
}
