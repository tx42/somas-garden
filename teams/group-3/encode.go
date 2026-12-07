package main

import (
	"math"
	"slices"
)

// Feature encoder (plan.md §4.1, §4.3, §4.5). Features are scaled by fixed
// constants here; standardisation happens at retrieval (see changes.md).

func f32(xs ...float64) []float32 {
	out := make([]float32, len(xs))
	for i, x := range xs {
		out[i] = float32(x)
	}
	return out
}

// mp is our plot index, or −1 before placement.
func (s *State) mp() int {
	if p := s.V.Self.Plot; p >= 0 && p < len(s.V.Plots) {
		return p
	}
	return -1
}

func (s *State) storageCap(id int) float64 {
	if s.role(s.mp(), "trade") == id {
		return float64(s.V.Settings.RepresentativeCapacity) - s.C.Me.Pool
	}
	return float64(s.V.Settings.PersonalCapacity)
}

// stateVec builds s = s_g ⊕ s_l and the raw values V needs at a leaf.
func (s *State) stateVec() ([]float32, [auxN]float32, [4]float32) {
	v, st := s.V, s.V.Settings
	p := s.V.Plots[s.mp()]
	others := s.others()
	n := float64(max(1, len(p.Residents)))
	no2 := math.Max(1, float64(len(others)))
	days := float64(max(1, st.Days))
	capf := math.Max(1, float64(p.Capacity))
	mcap := math.Max(1, st.MindCapacity)
	pcap := math.Max(1, float64(st.PersonalCapacity))
	need := math.Max(1, float64(st.DailyFood))
	g := math.Max(1e-9, float64(st.DailyGrowthPercent)/100)
	drem := days - float64(v.Day)
	S := s.stockOf(p.ID)
	tr0, ju0 := s.role(p.ID, "trade"), s.role(p.ID, "justice")
	// Compact, decision-relevant state (changes.md, v5). Index 0 and 1 must stay
	// the day and the days remaining: the lookahead rescales returns with x[1].
	steady := need * n * (1 + g) / g // stock that exactly feeds n residents indefinitely
	carry := g * S / ((1 + g) * need) // residents the current stock feeds indefinitely
	var ofood, ominFood, ogreed float64
	ominFood = math.Inf(1)
	for _, id := range others {
		r := s.rec(id)
		ofood += r.Food
		ominFood = math.Min(ominFood, r.Food)
		ogreed += s.gFood(id)
	}
	if len(others) == 0 {
		ominFood = 0
	}
	q, hasQ := p.Rules["quota"]
	quota := b2f(hasQ && q.Mode == "limited" && ju0 >= 0)
	x := []float64{
		float64(v.Day) / days,                          // 0 day of the month
		drem / days,                                    // 1 days remaining
		clamp(S/steady, 0, 3),                          // 2 stock relative to the steady-state level
		clamp(n/math.Max(0.5, carry), 0, 3),            // 3 residents relative to carrying capacity
		S / capf,                                       // 4 field fullness
		float64(v.Self.Food) / s.storageCap(s.Self),    // 5 our food
		v.Self.Body / st.BodyCapacity,                  // 6 our body
		v.Self.Mind / mcap,                             // 7 our mind
		ofood / no2 / pcap,                             // 8 others' mean food
		ominFood / pcap,                                // 9 hungriest other's food
		ogreed / no2 / 3,                               // 10 others' mean inferred greed
		clamp(s.reserveOther()/n, 0, 3),                // 11 relief pool coverage of a blight here
		b2f(tr0 >= 0),                                  // 12 our plot has a Trade holder
		b2f(tr0 == s.Self),                             // 13 we hold Trade
		quota,                                          // 14 an enforced quota
		b2f(p.CropEvent == "blight" || p.AidNeeded > 0), // 15 blight on our plot today
		p.Regeneration / mcap,                          // 16 sunlight
		s.queuePos(),                                   // 17 our place in the harvest queue
	}

	var aux [auxN]float32
	var fs, bs float64
	for _, id := range others {
		fs += s.rec(id).Food
		bs += s.rec(id).Body
	}
	aux[axS], aux[axCap], aux[axN], aux[axDrem] = float32(s.stockOf(p.ID)), float32(capf), float32(n), float32(drem)
	aux[axFood], aux[axBody], aux[axRegen] = float32(v.Self.Food), float32(v.Self.Body), float32(p.Regeneration)
	aux[axTrade] = float32(b2f(tr0 >= 0))
	aux[axAvgFood], aux[axAvgBody] = float32(fs/no2), float32(bs/no2)
	return f32(x...), aux, s.cum()
}

// cum is cumulative utility this month: self food, self mind, plot-average food, plot-average mind.
func (s *State) cum() [4]float32 {
	me := s.rec(s.Self)
	var f, m float64
	others := s.others()
	for _, id := range others {
		f += s.rec(id).TUf
		m += s.rec(id).TUm
	}
	k := math.Max(1, float64(len(others)))
	return [4]float32{float32(me.TUf), float32(me.TUm), float32(f / k), float32(m / k)}
}

// othersSummary is block 3 of §4.3 for one phase, filled at close.
func (s *State) othersSummary(ph int) []float32 {
	others := s.others()
	col := func(f func(r *AgentRec) float64, scale float64) []float64 {
		var vs []float64
		for _, id := range others {
			vs = append(vs, f(s.rec(id))/scale)
		}
		return stats7(vs)
	}
	pc := math.Max(1, float64(s.V.Settings.PersonalCapacity))
	switch ph {
	case 1:
		return f32(s.queuePos())
	case 2:
		return f32(append(col(func(r *AgentRec) float64 { return r.ReqD }, pc), col(func(r *AgentRec) float64 { return r.RcvD }, pc)...)...)
	case 3, 4:
		return s.motionBlock()
	case 5:
		got := 0.0
		for i := range s.C.Ag {
			got += s.C.Ag[i].RTd
		}
		return f32(append(col(func(r *AgentRec) float64 { return r.DonD }, pc), got/pc)...)
	case 6:
		mc := math.Max(1, s.V.Settings.MindCapacity)
		return f32(append(col(func(r *AgentRec) float64 { return r.EatD }, pc), col(func(r *AgentRec) float64 { return r.ThkD }, mc)...)...)
	}
	return nil
}

func motionType(in Proposal) int {
	switch in.Kind {
	case "found":
		return 0
	case "dissolve":
		return 1
	case "policy":
		switch in.Key {
		case "harvestOrder":
			return 2
		case "quota":
			return 3
		case "threshold":
			return 4
		}
		return 5
	case "repeal":
		return 6
	case "elect":
		if in.Key == "trade" {
			return 7
		}
		return 8
	}
	return 9
}

const motionFeats = 13

// motionBlock summarises today's ballots on our plot (plan.md §4.3 item 4).
func (s *State) motionBlock() []float32 {
	v := s.V
	out := make([]float64, 10*motionFeats)
	grant := math.Max(1, float64(v.Settings.VotingTokens))
	for _, p := range v.Proposals {
		if p.Plot != v.Self.Plot || p.Closes != v.AbsoluteDay {
			continue
		}
		b := out[motionType(p.Input)*motionFeats:]
		b[0]++
		b[1] += float64(len(p.Sponsors))
		b[2] += float64(p.Yes) / grant
		b[3] += float64(p.No) / grant
		for id, c := range p.Votes {
			b[4] += b2f(c == "yes")
			b[5] += b2f(c == "no")
			if id == s.Self {
				b[9] += b2f(c == "yes") - b2f(c == "no")
				b[10] += float64(p.TokenSpends[id]) / grant
			}
		}
		b[6] += b2f(p.Status == "passed")
		b[7] += s.ruleValue(p.Input)
		b[8] += b2f(slices.Contains(p.Sponsors, s.Self))
		b[11] += b2f(p.Input.Target == s.Self && (p.Input.Kind == "elect" || p.Input.Kind == "revoke"))
		if p.FoundingFunding != nil {
			b[12] += p.FoundingFunding.Pledged / math.Max(1, v.Settings.GovernmentCost)
		}
	}
	return f32(out...)
}

// queuePos is our place in the resolved harvest queue, 0 first and 1 last.
func (s *State) queuePos() float64 {
	if s.mp() < 0 {
		return 0.5
	}
	q := s.V.Plots[s.mp()].HarvestOrder
	if i := slices.Index(q, s.Self); i >= 0 && len(q) > 1 {
		return float64(i) / float64(len(q)-1)
	}
	return 0.5
}

func (s *State) ruleValue(in Proposal) float64 {
	switch in.Key {
	case "quota":
		return in.Rule.Amount / math.Max(1, float64(s.V.Settings.PersonalCapacity))
	case "threshold":
		return in.Rule.Amount
	case "tokenAllocation":
		return float64(in.Rule.Limit) / 12
	}
	return 0
}
