//go:build agent

package main

import "math"

const (
	crowdingTie = 0.1
	avoidTrust  = -0.5
)

func (m *memory) placement(v View) int {
	type option struct {
		id, avoided    int
		load, crowding float64
		trust          float64
	}
	options := make([]option, 0, len(v.Plots))
	leastLoad := math.Inf(1)
	totalCapacity, placed := 0, 0
	for _, p := range v.Plots {
		totalCapacity += p.Capacity
		placed += len(p.Residents)
	}
	if totalCapacity <= 0 {
		return 0
	}
	perAgent := max(1, v.Settings.CapacityPerAgent)
	remainingAgents := max(0, totalCapacity/perAgent-placed)
	for _, p := range v.Plots {
		share := float64(p.Capacity) / float64(totalCapacity)
		if priorTotal := sumInts(m.LastPlotLoad); priorTotal > 0 && p.ID < len(m.LastPlotLoad) {
			share = float64(m.LastPlotLoad[p.ID]) / float64(priorTotal)
		}
		projectedResidents := float64(len(p.Residents)) + float64(remainingAgents)*share
		load := projectedResidents / sustainableResidents(v, p.Capacity)
		o := option{
			id:       p.ID,
			load:     load,
			crowding: float64(len(p.Residents)*perAgent) / float64(max(1, p.Capacity)),
		}
		for _, id := range p.Residents {
			trust := m.trust(id)
			o.trust += trust
			if trust <= avoidTrust {
				o.avoided++
			}
		}
		o.trust /= float64(max(1, len(p.Residents)))
		leastLoad = math.Min(leastLoad, load)
		options = append(options, o)
	}

	// Keep choices close to the lowest projected resource pressure. When
	// every plot is beyond sustainable load, avoid sending FRED into a plot
	// forecast to be materially worse just to obtain a marginal trust benefit.
	tolerance := math.Max(0.05, leastLoad*0.05)
	fewestAvoided := math.MaxInt
	leastCrowding := math.Inf(1)
	for _, o := range options {
		if o.load > leastLoad+tolerance {
			continue
		}
		fewestAvoided = min(fewestAvoided, o.avoided)
	}
	for _, o := range options {
		if o.load <= leastLoad+tolerance && o.avoided == fewestAvoided {
			leastCrowding = math.Min(leastCrowding, o.crowding)
		}
	}
	best, bestTrust := -1, math.Inf(-1)
	for _, o := range options {
		if o.load <= leastLoad+tolerance && o.avoided == fewestAvoided &&
			o.crowding <= leastCrowding+crowdingTie+1e-9 &&
			(o.trust > bestTrust || (o.trust == bestTrust && (best < 0 || o.id < best))) {
			best, bestTrust = o.id, o.trust
		}
	}
	return best
}

func sustainableResidents(v View, capacity int) float64 {
	if capacity <= 0 || v.Settings.DailyFood <= 0 {
		return math.Inf(1)
	}
	rate := float64(v.Settings.DailyGrowthPercent) / 100
	if v.Settings.ProductiveCapacity > 0 {
		// At full stock, legacy worlds cap growth by the number of productive
		// workers. Express the capacity in resident equivalents.
		workers := math.Min(float64(max(1, capacity/v.Settings.CapacityPerAgent)), float64(capacity)/v.Settings.ProductiveCapacity)
		productionPerResident := v.Settings.Growth * workers / float64(max(1, capacity/v.Settings.CapacityPerAgent))
		rate = productionPerResident
	}
	if rate <= 0 {
		return 0.000001
	}
	return float64(capacity) * rate / (1 + rate) / float64(v.Settings.DailyFood)
}

func sumInts(values []int) int {
	total := 0
	for _, value := range values {
		total += value
	}
	return total
}
