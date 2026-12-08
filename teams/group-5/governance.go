//go:build agent

package main

import (
	"math"
)

const (
	// Residents cannot tell who is on their team, so each one sponsors with a
	// probability that gives about clerksPerPlot FRED sponsors per plot. When
	// a ballot we back fails, the expected number of FRED voters on that plot
	// rises by 2 per step of escalation.
	clerksPerPlot = 1.0
	maxEscalation = 5
)

// duty draws whether we act on our plot today, with a probability that gives
// about target FRED residents acting per plot.
func duty(v View, target float64) bool {
	n := len(v.Plots[v.Self.Plot].Residents)
	population := 0
	for _, p := range v.Plots {
		population += len(p.Residents)
	}
	expected := float64(n*max(1, v.Settings.Copies)) / float64(max(1, population))
	return NewRandom(v.RandomSeed).Float64() < target/max(1, expected)
}

// clerk reports whether we sponsor and fully vote on today's motions.
func (m *memory) clerk(v View) bool { return duty(v, clerksPerPlot) }

// voter reports whether we join the vote on key ballots after failures.
func (m *memory) voter(v View) bool {
	e := m.Escalate[v.Self.Plot]
	return e > 0 && duty(v, clerksPerPlot+2*float64(e))
}

func quota(rule Rule) int {
	if rule.Mode == "limited" {
		return int(rule.Amount)
	}
	return -1
}

func holder(roles map[string]int, role string) int {
	if id, ok := roles[role]; ok {
		return id
	}
	return -1
}

func freeMind(v View) float64 {
	mind := v.Self.Mind
	for _, pledged := range v.Self.Pledges {
		mind -= pledged
	}
	return max(0, mind)
}

func pledge(v View) float64 {
	if remaining(v) < 2 {
		return 0
	}
	n := len(v.Plots[v.Self.Plot].Residents)
	share := math.Ceil(v.Settings.GovernmentCost / float64(max(1, n)))
	return max(0, min(v.Self.Mind-v.Settings.ProposalCost-v.Settings.VoteCost, max(2, share)))
}

func (m *memory) nominate(v View, role string) int {
	p := v.Plots[v.Self.Plot]
	current := holder(p.Roles, role)
	if current >= 0 {
		if role == "trade" && !m.misusedTradeOffice(current) {
			return -1
		}
		if role == "justice" && m.trust(current) >= 0 {
			return -1
		}
	}
	best, backup := -1, -1
	for _, id := range p.Residents {
		if id == v.Self.ID || id == current {
			continue
		}
		if (role == "justice" || current >= 0) && m.trust(id) < 0 {
			continue
		}
		if current >= 0 && m.trust(id) <= m.trust(current) {
			continue
		}
		if role == "justice" && id == holder(p.Roles, "trade") {
			backup = id
			continue
		}
		if m.moreTrusted(id, best) {
			best = id
		}
	}
	if best < 0 {
		return backup
	}
	return best
}

// Compare only the fields used by FRED. The engine removes Plot from the
// canonical input and puts it on the ballot itself.
func sameMotion(a, b Proposal) bool {
	return a.Kind == b.Kind && a.Key == b.Key && a.Target == b.Target &&
		a.Rule.Mode == b.Rule.Mode && a.Rule.Amount == b.Rule.Amount
}

// Only the clerk sponsors, so each motion costs FRED one mind. A motion
// another resident already scheduled for tomorrow is skipped in wantedProposals.
func (m *memory) sponsor(v View, in Proposal) bool { return m.clerk(v) }

// Evaluate the same post-harvest forecast when proposing and voting.
func (m *memory) localQuota(v View) int {
	p := v.Plots[v.Self.Plot]
	return nextQuota(v, p.Capacity, len(p.Residents), fieldStock(p.Stock),
		quota(p.Rules["quota"]), m.previousQuota(v, p.ID))
}

func (m *memory) wantedProposals(v View) []Proposal {
	days := remaining(v)
	if days <= 0 {
		return nil
	}
	p := v.Plots[v.Self.Plot]
	var wanted []Proposal
	add := func(in Proposal) {
		in.Plot = p.ID
		for _, pending := range v.Pending {
			if pending.Plot == p.ID && pending.At == v.AbsoluteDay+1 && sameMotion(in, pending.Input) {
				return
			}
		}
		wanted = append(wanted, in)
	}
	if !p.Government {
		if days >= 2 {
			add(Proposal{Kind: "found"})
		}
		return wanted
	}

	if id := m.nominate(v, "trade"); id >= 0 {
		add(Proposal{Kind: "elect", Key: "trade", Target: id})
	}
	q := m.localQuota(v)
	if q != quota(p.Rules["quota"]) && (days > 1 || q == v.Settings.DailyFood+2) {
		add(Proposal{Kind: "policy", Key: "quota", Rule: Rule{Mode: "limited", Amount: float64(q)}})
	}
	if days >= 2 {
		if id := m.nominate(v, "justice"); id >= 0 {
			add(Proposal{Kind: "elect", Key: "justice", Target: id})
		}
	}
	if p.Rules["harvestOrder"].Mode == "random" {
		add(Proposal{Kind: "policy", Key: "harvestOrder", Rule: Rule{Mode: "ranked"}})
	}
	// API 8 counts tokens on every ballot. Restore the default share of
	// tokens cast if the plot raised it, since a high threshold lets a few No
	// tokens block every quota change.
	if threshold, ok := p.Rules["threshold"]; ok && threshold.Amount != v.Settings.RuleFraction {
		add(Proposal{Kind: "policy", Key: "threshold", Rule: Rule{Mode: "tokens", Amount: v.Settings.RuleFraction}})
	}
	// Token allocation is left alone. Grants only matter on contested ballots,
	// and restoring equal grants against a sponsor who re-proposes each day
	// would cost two mind a day.
	return wanted
}

func (m *memory) propose(v View) Action {
	wanted := m.wantedProposals(v)
	var proposals []Proposal
	budget := freeMind(v)
	for i, in := range wanted {
		reserve := float64(min(i+1, v.Self.VotingTokens)) * v.Settings.VoteCost
		if budget+1e-7 < reserve+v.Settings.ProposalCost {
			break
		}
		if m.sponsor(v, in) {
			proposals = append(proposals, in)
			budget -= v.Settings.ProposalCost
		}
	}
	return m.withMemory(Action{Proposals: proposals})
}
