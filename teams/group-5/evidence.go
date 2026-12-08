//go:build agent

package main

import (
	"math"
	"strconv"
	"strings"
)

// dailyEvidence holds public observations used to settle trust at close.
type dailyEvidence struct {
	trustChange      map[int]float64
	harvested        map[int]int
	breachedQuota    map[int]bool
	misusedDonations map[int]bool
	sentGift         map[int]bool
	blighted         map[int]bool
	foodBeforeGifts  map[int]int
	planted          []int
	harvestByPlot    []int
}

func (m *memory) readDailyActions(v View, morning []plotMemory) dailyEvidence {
	day := dailyEvidence{
		trustChange:      make(map[int]float64),
		harvested:        make(map[int]int),
		breachedQuota:    make(map[int]bool),
		misusedDonations: make(map[int]bool),
		sentGift:         make(map[int]bool),
		blighted:         make(map[int]bool),
		foodBeforeGifts:  make(map[int]int),
		planted:          make([]int, len(v.Plots)),
		harvestByPlot:    make([]int, len(v.Plots)),
	}
	latestGiftFrom, latestGiftTo := -1, -1
	for _, e := range v.Actions {
		if e.AbsoluteDay == v.AbsoluteDay-1 && e.Actor >= 0 {
			day.foodBeforeGifts[e.Actor] = e.Food
		}
		if e.AbsoluteDay != v.AbsoluteDay || e.Plot < 0 || e.Plot >= len(morning) {
			continue
		}
		p := morning[e.Plot]
		id := e.Actor
		// Local donations arrive before gifts. Keep the Trade holder's last
		// balance even if it loses office later today.
		if e.Phase == "environment" || e.Phase == "harvest_order" || e.Phase == "harvest" ||
			e.Phase == "proposals" || e.Phase == "voting" || e.Kind == "donation" {
			if id >= 0 {
				day.foodBeforeGifts[id] = e.Food
			}
		}
		switch e.Kind {
		case "blight":
			day.blighted[e.Plot] = true
		case "harvest":
			day.harvested[id] = int(e.Amount)
			day.harvestByPlot[e.Plot] += int(e.Amount)
		case "ration_breach":
			day.breachedQuota[id] = true
		case "pledge":
			if e.Amount > 0 {
				day.trustChange[id] += trustForPledge
			}
		case "donation":
			r := m.Trade[e.Target]
			r.Pool += int(e.Amount)
			m.Trade[e.Target] = r
		case "gift":
			day.sentGift[id] = true
			latestGiftFrom, latestGiftTo = id, e.Target
			r := m.Trade[id]
			r.Pool = max(0, r.Pool-int(e.Amount))
			m.Trade[id] = r
		case "received":
			if !day.sentGift[e.Target] {
				day.foodBeforeGifts[id] = e.Food
			}
		case "relief_planted", "relief_used":
			if e.Kind == "relief_planted" {
				day.planted[e.Plot] += int(e.Amount)
			}
			if latestGiftFrom >= 0 && latestGiftTo == id {
				r := m.Trade[latestGiftFrom]
				r.SentRelief = true
				m.Trade[latestGiftFrom] = r
				day.trustChange[latestGiftFrom] += trustForRelief
				latestGiftFrom = -1 // One gift can be both planted and used.
			}
		case "eat":
			if m.recordMeal(v, id, int(e.Amount), e.Food, p.Trade == id) {
				day.misusedDonations[id] = true
			}
		case "excluded":
			delete(m.Body, id)
			if r, ok := m.Trade[id]; ok {
				r.Pool = 0
				m.Trade[id] = r
			}
		case "sanction_applied":
			m.recordSanction(e.Message, id, p.Justice, day.trustChange)
		}
	}
	return day
}

// recordMeal updates the observed body and pool. It reports excess eating by
// a Trade holder who still held donated carrots.
func (m *memory) recordMeal(v View, id, meal, balance int, heldTrade bool) bool {
	body, ok := m.Body[id]
	if !ok {
		body = v.Settings.BodyCapacity
	}

	repair := int(math.Ceil(v.Settings.BodyCapacity - body))
	r := m.Trade[id]
	misused := heldTrade && remaining(v) > 2 && r.Pool > 0 && meal > v.Settings.DailyFood+repair
	if misused {
		r.AteDonations = true
	}
	if r.Pool > 0 {
		r.Pool = min(r.Pool, balance)
		m.Trade[id] = r
	}
	body = min(v.Settings.BodyCapacity, body+float64(meal-v.Settings.DailyFood))
	if body < v.Settings.BodyCapacity {
		m.Body[id] = body
	} else {
		delete(m.Body, id)
	}

	return misused
}

func (m *memory) recordSanction(message string, id, justice int, trustChange map[int]float64) {
	// The receipt names the offender as its actor. Its message contains the
	// sanction in word three and the evidence ID in word six.
	parts := strings.Fields(message)
	if len(parts) != 6 {
		return
	}
	evidence, err := strconv.Atoi(parts[5])
	b, known := m.Breaches[evidence]
	if err != nil || !known {
		return
	}
	if justice >= 0 {
		if parts[2] == sanctionFor(b, m.Sanctions[id]) {
			trustChange[justice] += trustForProperSanction
		}
		if parts[2] == "fine" && b.Empty {
			trustChange[justice] += trustForFiningEmptyStore
		}
	}
	m.Sanctions[id]++
	delete(m.Breaches, evidence)
}
