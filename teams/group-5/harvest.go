//go:build agent

package main

import (
	"cmp"
	"math"
	"slices"
)

const (
	selfTrust = 0.5 // Trust we give ourselves when ranking the harvest order.
)

func fieldStock(stock *int) int {
	if stock == nil {
		return 0
	}
	return *stock
}

// Every actor receipt includes the resulting balance, including a zero balance.
func publicBalances(v View) map[int]int {
	balances := map[int]int{}
	for _, e := range v.Actions {
		if e.Actor >= 0 {
			balances[e.Actor] = e.Food
		}
	}
	return balances
}

func (m *memory) ranking(v View) []int {
	p := v.Plots[v.Self.Plot]
	if p.Rules["harvestOrder"].Mode == "random" {
		return nil
	}
	order := slices.Clone(p.Residents)
	food := publicBalances(v)
	food[v.Self.ID] = v.Self.Food
	trust := func(id int) float64 {
		if id == v.Self.ID {
			return selfTrust
		}
		return m.trust(id)
	}
	slices.SortFunc(order, func(a, b int) int {
		if byTrust := cmp.Compare(trust(b), trust(a)); byTrust != 0 {
			return byTrust
		}
		if byFood := cmp.Compare(food[a], food[b]); byFood != 0 {
			return byFood
		}
		return cmp.Compare(a, b)
	})
	return order
}

func earlyHarvest(v View, k, n int) int {
	if n*v.Settings.CapacityPerAgent <= k {
		return v.Settings.DailyFood + 1
	}
	return v.Settings.DailyFood
}

// For a pre-harvest stock S, next stock is (S - harvest) * (1 + growth).
func needPerResident(v View) float64 {
	food := float64(v.Settings.DailyFood)
	if food == 0 {
		return 0
	}
	if v.Settings.DailyGrowthPercent == 0 {
		return math.Inf(1)
	}
	return food * (1 + 100/float64(v.Settings.DailyGrowthPercent))
}

// Use post-harvest stock, before any relief. At default settings the three
// thresholds are 7, 8 and 9 carrots per resident.
func nextQuota(v View, capacity, residents, stock, activeQuota, privateQuota int) int {
	need := v.Settings.DailyFood
	growth := 1 + float64(v.Settings.DailyGrowthPercent)/100
	forecast := min(float64(capacity), float64(stock)*growth)
	needLine := needPerResident(v)
	safeLine := needLine + float64(max(0, need-1))
	highLine := math.Ceil(float64(need+1) + safeLine/growth - 1e-9)
	if remaining(v) == 1 {
		if forecast >= float64((need+2)*residents) {
			return need + 2
		}
		if activeQuota >= 0 {
			return activeQuota
		}
		return privateQuota
	}
	if remaining(v) == 2 && forecast >= needLine*float64(residents) {
		return need + 2
	}
	if forecast < highLine*float64(residents) {
		return need
	}
	if activeQuota < 0 || forecast >= .95*float64(capacity) || activeQuota == need+1 {
		return need + 1
	}
	return need
}

func (m *memory) previousQuota(v View, plot int) int {
	if plot < len(m.Plots) {
		return m.Plots[plot].Private
	}
	return v.Settings.DailyFood
}

func (m *memory) harvest(v View) int {
	p := v.Plots[v.Self.Plot]
	need := v.Settings.DailyFood
	baseMeal := need
	if v.Self.Body < v.Settings.BodyCapacity {
		baseMeal++
	}
	room := v.Settings.PersonalCapacity
	if holder(p.Roles, "trade") == v.Self.ID {
		room = v.Settings.RepresentativeCapacity
	}
	riskDays := m.reserveDays(v)
	reserve := storeTarget + riskDays*max(0, need)
	target := baseMeal + reserve
	request := max(0, target-v.Self.Food)
	if remaining(v) == 0 {
		// Unused food has no carry-over value after the last eating phase.
		// Every extra carrot eaten earns satisfaction, so use free storage.
		request = max(0, room-v.Self.Food)
	}
	privateLimit := m.previousQuota(v, p.ID)
	if v.Day <= 2 {
		privateLimit = earlyHarvest(v, p.Capacity, len(p.Residents))
	}
	if privateLimit >= 0 && remaining(v) > 0 {
		// A private target is a normal-day restraint, not a hard barrier to
		// building the small reserve indicated by the field-flow estimate.
		allowance := privateLimit
		if riskDays > 0 {
			allowance = max(allowance, need+riskDays)
		}
		request = min(request, allowance)
	}
	activeLimit := quota(p.Rules["quota"])
	if activeLimit >= 0 {
		quotaRoom := max(0, activeLimit-v.Self.Harvested)
		if riskDays < 2 {
			request = min(request, quotaRoom)
		} else {
			// A severe, observed shortage justifies a limited advisory-quota
			// breach to protect one or two meals for the agent itself.
			request = min(request, max(quotaRoom, need+riskDays))
		}
	}
	// Keep today's meal and body recovery ahead of discretionary storage,
	// even when a private estimate or advisory quota is too restrictive.
	request = max(request, max(0, baseMeal-v.Self.Food))
	return max(0, min(request, room-v.Self.Food, fieldStock(p.Stock)))
}

// reserveDays converts observed plot depletion into a small, temporary
// personal safety buffer. A low stock level alone is not enough: recent
// harvest pressure and realized field production also have to imply a short
// runway. This lets FRED cooperate while replenishment covers demand and
// protect its own meals when the field is being drawn down.
func (m *memory) reserveDays(v View) int {
	if v.Self.Plot < 0 || v.Self.Plot >= len(v.Plots) || v.Settings.DailyFood <= 0 {
		return 0
	}
	p := v.Plots[v.Self.Plot]
	n := len(p.Residents)
	stock := float64(fieldStock(p.Stock))
	if n == 0 || stock <= 0 {
		return 2
	}
	need := float64(v.Settings.DailyFood * n)
	demand := need
	var prior plotMemory
	if p.ID >= 0 && p.ID < len(m.Plots) {
		prior = m.Plots[p.ID]
		if prior.FieldFlowSeen {
			demand = math.Max(demand, prior.FieldHarvest)
		}
	}
	production := expectedFieldGrowth(v, p.Capacity, int(stock), n)
	if prior.FieldFlowSeen {
		production += math.Min(0, prior.FieldShock)
	}
	// Count blight as expected lost production. Ignore bumper gains so a lucky
	// event does not justify drawing down a reserve.
	production -= v.Settings.BlightChance * math.Min(need, stock)
	production = math.Max(0, production)
	netDraw := demand - production
	if netDraw <= 0 {
		if stock < demand*1.1 && p.CropEvent == "blight" {
			return 1
		}
		return 0
	}
	if stock <= demand*1.1 {
		return 2
	}
	runway := (stock - demand) / netDraw
	if runway <= 2 {
		return 2
	}
	rate := production / math.Max(1, stock)
	sustainableStock := math.Inf(1)
	if rate > 0 {
		sustainableStock = demand / rate
	}
	if runway <= 5 && stock < sustainableStock*1.25 {
		return 1
	}
	if prior.FieldDeclineDays >= 3 && stock < sustainableStock {
		return 1
	}
	return 0
}

func (m *memory) reserveFood(v View) int {
	return storeTarget + m.reserveDays(v)*max(0, v.Settings.DailyFood)
}

// expectedFieldGrowth mirrors both current and legacy world growth rules.
func expectedFieldGrowth(v View, capacity, stock, residents int) float64 {
	if stock <= 0 || capacity <= 0 || residents <= 0 {
		return 0
	}
	settings := v.Settings
	room := float64(max(0, capacity-stock))
	if room == 0 {
		return 0
	}
	if settings.ProductiveCapacity > 0 {
		workers := math.Min(float64(residents), float64(capacity)/settings.ProductiveCapacity)
		return math.Min(room, math.Max(0, settings.Growth*workers*float64(stock)/float64(capacity)))
	}
	return math.Min(room, float64(stock)*float64(settings.DailyGrowthPercent)/100)
}
