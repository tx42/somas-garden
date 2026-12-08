package main

import (
	"math"
	"sort"
)

// D6 motion relevance and the value of a motion (plan.md §9.5, §9.6).
// Features are in [0, 1] and centred at 0.5, so a neutral state scores 0.

type feats struct {
	decline, greed, expo, fundRisk, quality float64
}

func (s *State) common() feats {
	v, st := s.V, s.V.Settings
	pi := s.mp()
	pr := s.plotRec(pi)
	var f feats
	f.decline = clamp(-pr.Trend*20, 0, 1)
	others := s.others()
	for _, id := range others {
		f.greed += s.gFood(id) / 3
	}
	f.greed /= math.Max(1, float64(len(others)))
	f.expo = clamp(st.BlightChance*float64(st.Days-v.Day), 0, 1)
	yes := pr.Yes
	if yes <= 0 {
		yes = float64(len(v.Plots[pi].Residents)) / 2
	}
	f.fundRisk = 1 - math.Min(1, yes/math.Max(1, st.GovernmentCost))
	return f
}

// bestCandidate is the resident with the highest (CS + Compat)/2; we count as 0.5 + k/20.
func (s *State) bestCandidate() (int, float64) {
	best, bq := s.Self, clamp(0.5+s.C.P.K/20, 0, 1)
	for _, id := range s.others() {
		if q := (s.cs(id) + s.compat(id)) / 2; q > bq {
			best, bq = id, q
		}
	}
	return best, bq
}

func c5(x float64) float64 { return x - 0.5 }

// motionZ is the signed relevance score z_m.
func (s *State) motionZ(in Proposal) float64 {
	v, st := s.V, s.V.Settings
	pi := s.mp()
	if pi < 0 {
		return 0
	}
	p, pr, me := v.Plots[pi], s.plotRec(pi), s.C.Me
	f := s.common()
	days := math.Max(1, float64(st.Days))
	tr, ju := s.role(pi, "trade"), s.role(pi, "justice")
	need := float64(st.DailyFood)
	sancUs := clamp(me.Sanc/3, 0, 1)
	switch in.Kind {
	case "found":
		return c5(f.decline) + c5(f.greed) + c5(f.expo) - c5(f.fundRisk)
	case "dissolve":
		csT := 0.5
		if tr >= 0 && tr != s.Self {
			csT = s.cs(tr)
		}
		qf := 0.0
		if q, ok := p.Rules["quota"]; ok && q.Mode == "limited" {
			qf = clamp((need-q.Amount)/need, 0, 1)
		}
		return c5(me.QBot) + c5(sancUs) + c5(1-csT) - c5(b2f(tr == s.Self)) - c5(b2f(ju == s.Self)) + c5(qf) - c5(me.Pass)
	case "revoke":
		if in.Key == "trade" {
			h := s.rec(tr)
			short := clamp((pr.TDelP-pr.TDel)/2, 0, 1)
			ten := clamp(float64(v.AbsoluteDay-pr.TSince)/days, 0, 1)
			// Scaled down (EtaRevoke): four subtracted terms each add +0.5 when the
			// holder has had nothing to give, so the unscaled sum unseated Trade
			// holders who were idle rather than at fault.
			return s.Par.EtaRevoke * (c5(short) + c5(ten) + c5(clamp(h.ReqR/2, 0, 1)) - c5(clamp(h.ToUs/5, 0, 1)) - c5(s.gen(tr)) - c5(clamp(pr.Relief/2, 0, 1)) - c5(f.expo))
		}
		friends := 0.0
		for _, id := range s.others() {
			friends += s.cs(id) * s.rec(id).Sanc
		}
		friends = clamp(5*friends/math.Max(1, float64(len(s.others()))), 0, 1)
		unfair := pr.SFine / math.Max(1, pr.SAll)
		ten := clamp(float64(v.AbsoluteDay-pr.JSince)/days, 0, 1)
		return c5(sancUs) + c5(friends) + c5(unfair) + c5(ten)
	case "elect":
		_, q := s.bestCandidate()
		if in.Key == "trade" {
			return c5(b2f(tr < 0)) + c5(f.expo) + c5(q)
		}
		return c5(b2f(ju < 0)) + c5(clamp(pr.Breach*10, 0, 1)) - c5(clamp(s.rec(s.Self).Brch/3, 0, 1)) + c5(q)
	case "policy", "repeal":
		z := 0.0
		switch in.Key {
		case "harvestOrder":
			toUs := 0.0
			if tr >= 0 {
				toUs = s.rec(tr).ToUs
			}
			z = c5(1-s.meanCS()) + c5(me.QBot) + c5(1-clamp(toUs/5, 0, 1)) + c5(b2f(tr != s.Self))
		case "quota":
			capf := math.Max(1, float64(p.Capacity))
			z = c5(f.decline) - c5(s.stockOf(pi)/capf) - c5(pr.AvgS) + c5(f.greed)
		case "threshold":
			grant := math.Max(1, float64(st.VotingTokens))
			z = -c5(s.rec(s.Self).Tok) - c5(float64(v.Self.VotingWeight)/grant/2)
		case "tokenAllocation":
			z = s.tokenZ(in.Rule.Mode, f)
		}
		if in.Kind == "repeal" {
			return -z
		}
		return z
	}
	return 0
}

func (s *State) tokenZ(mode string, f feats) float64 {
	if mode == "participation" {
		gm := 0.0
		for _, id := range s.others() {
			gm += s.gMind(id)
		}
		gm /= math.Max(1, float64(len(s.others())))
		return c5(clamp((s.C.P.Engagement-gm)/3+0.5, 0, 1))
	}
	return c5(f.decline) + c5(f.greed) - c5(s.C.P.Gluttony/3)
}

// motionCandidates lists the motions whose preconditions hold (plan.md §9.5).
func (s *State) motionCandidates() []Proposal {
	v, st := s.V, s.V.Settings
	pi := s.mp()
	p := v.Plots[pi]
	var out []Proposal
	if !p.Government {
		return []Proposal{{Kind: "found", Plot: pi}}
	}
	out = append(out, Proposal{Kind: "dissolve", Plot: pi})
	theta := s.Par.GateTheta
	for _, key := range []string{"trade", "justice"} {
		h := s.role(pi, key)
		rv := Proposal{Kind: "revoke", Key: key, Target: h, Plot: pi}
		if h >= 0 && h != s.Self {
			out = append(out, rv)
		}
		if h < 0 || (h != s.Self && sigmoid(s.motionZ(rv)) > theta) {
			if c, _ := s.bestCandidate(); c != h {
				out = append(out, Proposal{Kind: "elect", Key: key, Target: c, Plot: pi})
			}
		}
	}
	// Harvest order.
	random := p.Rules["harvestOrder"].Mode == "random"
	zr := s.motionZ(Proposal{Kind: "policy", Key: "harvestOrder"})
	if zr > 0 && !random {
		out = append(out, Proposal{Kind: "policy", Key: "harvestOrder", Rule: Rule{Mode: "random"}, Plot: pi})
	} else if zr < 0 && random {
		out = append(out, Proposal{Kind: "policy", Key: "harvestOrder", Rule: Rule{Mode: "ranked"}, Plot: pi})
	}
	// Quota.
	q, hasQ := p.Rules["quota"]
	hasQ = hasQ && q.Mode == "limited"
	zq := s.motionZ(Proposal{Kind: "policy", Key: "quota"})
	if zq > 0 {
		y := s.fairShare(pi)
		for _, a := range []float64{float64(st.DailyFood), math.Round(y), math.Round(y) + 1} {
			a = math.Max(a, float64(st.DailyFood))
			if !hasQ || a != q.Amount {
				out = append(out, Proposal{Kind: "policy", Key: "quota", Rule: Rule{Mode: "limited", Amount: a}, Plot: pi})
			}
		}
	} else if zq < 0 && hasQ {
		out = append(out, Proposal{Kind: "repeal", Key: "quota", Plot: pi})
	}
	// Threshold: step up or down the grid.
	frac := st.RuleFraction
	if t, ok := p.Rules["threshold"]; ok {
		frac = t.Amount
	}
	grid := []float64{0.5, 0.6, 0.67, 0.75}
	zt := s.motionZ(Proposal{Kind: "policy", Key: "threshold"})
	for i, g := range grid {
		if (zt > 0 && g > frac+1e-9 && (i == 0 || grid[i-1] <= frac+1e-9)) || (zt < 0 && g < frac-1e-9 && (i == len(grid)-1 || grid[i+1] >= frac-1e-9)) {
			out = append(out, Proposal{Kind: "policy", Key: "threshold", Rule: Rule{Mode: "tokens", Amount: g}, Plot: pi})
		}
	}
	// Token allocation.
	cur := p.Rules["tokenAllocation"].Mode
	f := s.common()
	zres, zpar := s.tokenZ("restraint", f), s.tokenZ("participation", f)
	base := float64(st.VotingTokens)
	if zres > 0 && zres >= zpar && cur != "restraint" {
		out = append(out, Proposal{Kind: "policy", Key: "tokenAllocation", Rule: Rule{Mode: "restraint", Amount: base, Limit: 6}, Plot: pi})
	} else if zpar > 0 && zpar > zres && cur != "participation" {
		out = append(out, Proposal{Kind: "policy", Key: "tokenAllocation", Rule: Rule{Mode: "participation", Amount: base, Limit: 1}, Plot: pi})
	} else if zres < 0 && zpar < 0 && cur != "" && cur != "equal" {
		out = append(out, Proposal{Kind: "repeal", Key: "tokenAllocation", Plot: pi})
	}
	return out
}

// motionOpts is the rules model with the motion in force.
func (s *State) motionOpts(in Proposal) simOpts {
	o := s.baseOpts()
	switch in.Kind {
	case "found":
		o.tradeQ = math.Max(o.tradeQ, 0.5)
		o.poolRate = s.assumedPoolRate()
	case "dissolve":
		o.tradeQ, o.quota, o.enforced = 0, -1, false
	case "elect":
		if in.Key == "trade" {
			o.tradeQ = s.tradeQual(in.Target)
			o.poolRate = s.assumedPoolRate()
		} else {
			o.enforced = true
		}
	case "revoke":
		if in.Key == "trade" {
			o.tradeQ = 0
		} else {
			o.enforced = false
		}
	case "policy":
		switch in.Key {
		case "quota":
			o.quota = -1
			if in.Rule.Mode == "limited" {
				o.quota = in.Rule.Amount
			}
		case "harvestOrder":
			o.midQueue = in.Rule.Mode == "random"
		}
	case "repeal":
		switch in.Key {
		case "quota":
			o.quota = -1
		case "harvestOrder":
			o.midQueue = false
		}
	}
	return o
}

// motionValue is Decision(pass) − Decision(status quo) plus a relevance prior
// (changes.md). It also returns the rules-model-only value and w_root.
func (s *State) motionValue(l *look, x []float32, in Proposal, aPass, aFail []float32) (float64, float64, float64) {
	e1 := s.eval(l, s.motionOpts(in), x, aPass)
	e0 := s.eval(l, s.baseOpts(), x, aFail)
	s.noteW(e1.w)
	prior := s.Par.EtaRel * s.motionZ(in)
	return s.decision(e1) - s.decision(e0) + prior, s.decision(modelOnly(e1)) - s.decision(modelOnly(e0)) + prior, e1.w
}

func (s *State) actPropose(ins []Proposal) []float32 {
	a := make([]float64, 11)
	for _, in := range ins {
		a[motionType(in)]++
		a[10] += s.ruleValue(in) / float64(len(ins))
	}
	return f32(a...)
}

// doProposals is D6 (plan.md §9.5).
func (s *State) doProposals(l *look, x []float32) ([]Proposal, []float32) {
	v, st, par := s.V, s.V.Settings, s.Par
	pi := s.mp()
	none := s.actPropose(nil)
	if pi < 0 {
		return nil, none
	}
	others := s.others()
	mo := 0.0
	for _, id := range others {
		mo += s.rec(id).Mind / math.Max(1, st.MindCapacity)
	}
	mo /= math.Max(1, float64(len(others)))
	avail := v.Self.Mind - v.Self.Pledges["local"]
	lookback := clamp(s.plotRec(pi).Mot*float64(len(v.Plots[pi].Residents))/3, 0, 1)
	gate := sigmoid(par.GateB + par.GateA*c5(mo) + par.GateBm*c5(avail/math.Max(1, st.MindCapacity)) - par.GateC*lookback)
	s.C.Me.Gate = gate
	// Founding is never gated: without a government the plot can't receive relief.
	if (gate < par.GateTheta && v.Plots[pi].Government) || avail < st.ProposalCost+st.VoteCost {
		return nil, none
	}
	type mc struct {
		in       Proposal
		rel, val float64
	}
	var ms []mc
	for _, in := range s.motionCandidates() {
		ms = append(ms, mc{in: in, rel: sigmoid(s.motionZ(in))})
	}
	sort.SliceStable(ms, func(i, j int) bool { return ms[i].rel > ms[j].rel })
	if len(ms) > par.NSim {
		ms = ms[:par.NSim]
	}
	theta := s.C.P.Engagement * st.ProposalCost
	var good []mc
	for _, m := range ms {
		val, valM, w := s.motionValue(l, x, m.in, s.actPropose([]Proposal{m.in}), none)
		m.val = val
		s.note(w, (val > theta) != (valM > theta))
		if m.val > theta {
			good = append(good, m)
		}
	}
	sort.SliceStable(good, func(i, j int) bool { return good[i].val > good[j].val })
	var out []Proposal
	for _, m := range good {
		if len(out) >= par.MMax || avail < float64(len(out)+1)*st.ProposalCost+st.VoteCost {
			break
		}
		out = append(out, m.in)
	}
	if len(out) > 0 {
		s.C.Me.LastP = v.AbsoluteDay
	}
	return out, s.actPropose(out)
}
