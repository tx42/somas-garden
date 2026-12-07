//go:build agent

package main

import (
	"slices"
)

const (
	storeTarget         = 3
	alternateSunnyMeals = true
)

func remaining(v View) int { return v.Settings.Days - v.Day }

// The base meal is reserved before transfers. Any personal surplus that was
// not donated is available at eating. Trade can still send relief on day 30.
func baseMeal(v View, trade bool) int {
	need := v.Settings.DailyFood
	if v.Self.Body < v.Settings.BodyCapacity {
		return need + 1
	}
	if !alternateSunnyMeals || trade || remaining(v) <= 2 || need < 1 ||
		v.Self.Body <= 1 || v.Self.Food-(need-1) < need {
		return need
	}
	p := v.Plots[v.Self.Plot]
	if p.Weather != 0 {
		return need
	}
	stock := fieldStock(p.Stock)
	for _, e := range v.Actions {
		if e.AbsoluteDay != v.AbsoluteDay || e.Plot != p.ID {
			continue
		}
		switch e.Kind {
		case "harvest":
			stock += int(e.Amount)
		case "relief_planted":
			stock -= int(e.Amount)
		}
	}
	if stock*5 >= 4*p.Capacity {
		return need - 1
	}
	return need
}

func (m *memory) eat(v View) int {
	trade := holder(v.Plots[v.Self.Plot].Roles, "trade") == v.Self.ID
	food := v.Self.Food
	meal := baseMeal(v, trade)
	switch {
	case remaining(v) == 0:
		return food
	default:
		// Convert food above the risk-adjusted reserve into score, while
		// retaining enough inventory for forecast scarcity.
		meal = max(meal, food-m.reserveFood(v))
	}
	return min(food, meal)
}

func (m *memory) misusedTradeOffice(id int) bool {
	record := m.Trade[id]
	return record.AteDonations && !record.SentRelief
}

func (m *memory) tradeTransfers(v View) Action {
	representative := holder(v.Plots[v.Self.Plot].Roles, "trade")
	if representative < 0 {
		return Action{}
	}
	holdsTrade := representative == v.Self.ID
	spare := v.Self.Food - baseMeal(v, holdsTrade) - m.reserveFood(v)
	if spare <= 0 {
		return Action{}
	}
	if holdsTrade {
		return Action{Gift: m.tradeGift(v, spare)}
	}
	if v.Day < 3 || remaining(v) <= 2 || m.misusedTradeOffice(representative) {
		return Action{}
	}
	return Action{Donate: min(spare, m.donationRoom(v, representative))}
}

func (m *memory) donationRoom(v View, representative int) int {
	p := v.Plots[v.Self.Plot]
	balances := publicBalances(v)
	room := v.Settings.RepresentativeCapacity - balances[representative]
	// The engine accepts simultaneous donations in ID order. Reserve space
	// for the surplus earlier donors can send before us.
	minMeal := v.Settings.DailyFood
	if alternateSunnyMeals && p.Weather == 0 {
		minMeal = max(0, minMeal-1)
	}
	for _, id := range p.Residents {
		if id < v.Self.ID && id != representative {
			room -= max(0, balances[id]-m.reserveFood(v)-minMeal)
		}
	}
	return max(0, room)
}

func (m *memory) tradeGift(v View, spare int) *Offer {
	var helpers, targets []int
	blight := false
	for _, other := range v.Plots {
		h := holder(other.Roles, "trade")
		if h >= 0 {
			helpers = append(helpers, other.ID)
		}
		if other.CropEvent == "blight" && other.AidNeeded > 0 {
			blight = true
			if h >= 0 {
				targets = append(targets, other.ID)
			}
		}
	}
	if blight {
		if len(targets) == 0 {
			return nil
		}
		slices.Sort(helpers)
		slices.Sort(targets)
		i := slices.Index(helpers, v.Self.Plot) % len(targets)
		if targets[i] == v.Self.Plot {
			i = (i + 1) % len(targets)
		}
		if targets[i] != v.Self.Plot {
			dest := v.Plots[targets[i]]
			return &Offer{To: holder(dest.Roles, "trade"), Amount: min(spare, dest.AidNeeded)}
		}
		return nil
	}
	return m.localGift(v, spare)
}

func (m *memory) localGift(v View, spare int) *Offer {
	if spare < 2 {
		return nil
	}
	balances := publicBalances(v)
	lastMeal := map[int]int{}
	for _, e := range v.Actions {
		if e.Kind == "eat" && e.AbsoluteDay == v.AbsoluteDay-1 {
			lastMeal[e.Actor] = int(e.Amount)
		}
	}
	best := -1
	for _, id := range v.Plots[v.Self.Plot].Residents {
		meal, known := lastMeal[id]
		if id != v.Self.ID && known && meal < v.Settings.DailyFood && balances[id] == 0 && m.moreTrusted(id, best) {
			best = id
		}
	}
	if best >= 0 {
		return &Offer{To: best, Amount: 2}
	}
	return nil
}
