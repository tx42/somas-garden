package main

import (
	"math"
	"slices"
	"sort"
)

// Decision layer (plan.md §3, §9, Phase 6).

// evalRes holds f for each resident; ids[0] is us.
type evalRes struct {
	ids        []int
	f          []float64 // blended
	fm         []float64 // rules model only
	w          float64
	gMod, gMem float64 // our predicted weighted return to the meteor
}

// eval blends the rules model with the memory lookahead:
// f = w_root·f_mem + (1 − w_root)·f_model.
func (s *State) eval(l *look, o simOpts, x, a []float32) evalRes {
	m := s.simulate(o)
	me := s.rec(s.Self)
	tuNow := s.gFood(s.Self)*me.TUf + s.gMind(s.Self)*me.TUm
	e := evalRes{ids: m.ids, f: append([]float64(nil), m.v...), fm: m.v, gMod: m.v[0] - m.rel - tuNow}
	e.gMem = e.gMod
	ph := phaseCode(s.V.Phase)
	wa := s.wAcc(ph)
	if l == nil || x == nil || (wa == 0 && !l.force) || len(s.bank()) == 0 {
		return e
	}
	g, support := l.fmem(ph, x, a)
	w := support * wa
	e.w = w
	e.gMem = s.gFood(s.Self)*g[0] + s.gMind(s.Self)*g[1]
	for i, id := range m.ids {
		r := s.rec(id)
		gf, gm := s.gFood(id), s.gMind(id)
		fm := gf*r.TUf + gm*r.TUm
		if i == 0 {
			fm += gf*g[0] + gm*g[1] + m.rel
		} else {
			fm += gf*g[2] + gm*g[3]
		}
		e.f[i] = w*fm + (1-w)*m.v[i]
	}
	return e
}

// cAgent is the irrationality function. For now: k·x for us, identity for others.
func (s *State) cAgent(id int, x float64) float64 {
	if id == s.Self {
		return s.C.P.K * x
	}
	return x
}

// decision is Eq. 1 with an empathy weight (plan.md §3.2, changes.md):
// k·f_self + e·mean_B c_B(f_B). With e = 1 the other residents together count
// as much as we do, whatever the plot size.
func (s *State) decision(e evalRes) float64 {
	d := s.cAgent(e.ids[0], e.f[0])
	t := 0.0
	for i := 1; i < len(e.ids); i++ {
		t += s.cAgent(e.ids[i], e.f[i])
	}
	return d + s.C.P.Empathy*t/math.Max(1, float64(len(e.ids)-1))
}

// social is ΔC_self + e·mean ΔC_others for a vector of per-resident changes.
func (s *State) social(dc []float64) float64 {
	t := 0.0
	for _, x := range dc[1:] {
		t += x
	}
	return dc[0] + s.C.P.Empathy*t/math.Max(1, float64(len(dc)-1))
}

// perOther is the weight one other resident on our plot gets: e / (N − 1).
func (s *State) perOther() float64 {
	n := 1
	if pi := s.mp(); pi >= 0 {
		n = len(s.V.Plots[pi].Residents)
	}
	return s.C.P.Empathy / math.Max(1, float64(n-1))
}

// modelOnly is the same evaluation with memory switched off (instrumentation).
func modelOnly(e evalRes) evalRes {
	return evalRes{ids: e.ids, f: e.fm, fm: e.fm, gMod: e.gMod, gMem: e.gMod}
}

// note records one decision: its w_root and whether memory changed the choice.
func (s *State) note(w float64, changed bool) {
	ph := phaseCode(s.V.Phase)
	if ph < 0 {
		return
	}
	in := &s.C.Ins[ph]
	in[0]++
	in[1] += w
	in[2] += b2f(w > 0.05)
	in[3] += b2f(changed)
	mo := s.moRow()
	mo[0]++
	mo[1] += w
	mo[2] += b2f(changed)
}

// overrode reports whether memory's choice k is clearly worse under the rules
// model alone than the model's own best choice (ties don't count).
func overrode(k int, scoresM []float64) bool {
	best := scoresM[argmax(scoresM)]
	return scoresM[k] < best-1e-6*math.Max(1, math.Abs(best))
}

func argmax(xs []float64) int {
	k := 0
	for i, x := range xs {
		if x > xs[k] {
			k = i
		}
	}
	return k
}

// deltaC is c_B(f_B(with)) − c_B(f_B(without)) for each resident.
func (s *State) deltaC(with, without evalRes) []float64 {
	out := make([]float64, len(with.ids))
	for i, id := range with.ids {
		out[i] = s.cAgent(id, with.f[i]) - s.cAgent(id, without.f[i])
	}
	return out
}

// spread is the net social gain ΔC_self + e·mean ΔC_others, in units of our own
// cost |ΔC_self| (D8). Positive when the plot gains more than we give up.
func (s *State) spread(dc []float64) float64 {
	return s.social(dc) / math.Max(1e-9, math.Abs(dc[0]))
}

func (s *State) pick(scores []float64, tau float64) int {
	if len(scores) == 0 {
		return -1
	}
	best := scores[0]
	for _, x := range scores {
		best = math.Max(best, x)
	}
	tot := 0.0
	ws := make([]float64, len(scores))
	for i, x := range scores {
		ws[i] = math.Exp((x - best) / math.Max(1e-6, tau))
		tot += ws[i]
	}
	u := s.rnd() * tot
	for i, w := range ws {
		if u < w {
			return i
		}
		u -= w
	}
	return len(scores) - 1
}

func (s *State) noteW(w float64) {
	s.C.WSum += w
	s.C.WN++
}

// ---- D1: choose a plot (plan.md §9.1) ----

// Empathic placement (audit Round 20): each plot is scored by the Decision
// function, k·f_self + e·(the change our arrival makes to each resident's month),
// both from the month model gModel. A plot with room gives a change near 0; one
// we would tip past what its field can feed raises every resident's chance of
// exclusion, weighted by P_excl for others. Sun enters only through the
// expected mind regrowth over the month, which reverts quickly to the mean.
func (s *State) doPlacement() int {
	v, st, par := s.V, s.V.Settings, s.Par
	n := len(v.Plots)
	crowd := s.expectedCrowd()
	pop := 0.0
	for i := range v.Plots {
		pop += crowd[i]
	}
	drem := float64(st.Days - v.Day + 1)
	food, body := float64(v.Self.Food), v.Self.Body
	// No roles exist yet: a neutral prior on the Trade holder, and relief paid in
	// at the assumed rate by everyone on the other plots.
	tq := 0.5
	scores := make([]float64, n)
	for i, p := range v.Plots {
		m := crowd[i] // expected final crowd without us
		k := float64(len(p.Residents))
		gr := m - k // later arrivals, of unknown greed
		for _, id := range p.Residents {
			gr += s.gFood(id)
		}
		rate := s.C.P.Universal * par.InsPrior * math.Max(0, pop-m)
		regen := s.expRegen(p.Regeneration, drem)
		S, capf := s.stockOf(i), float64(p.Capacity)
		f := func(nn, greed, pe, gf, gm float64) float64 {
			cf, cm, short := s.gModel(S, capf, nn, drem, food, body, regen, tq, 0, rate, greed, -1, 0)
			return gf*cf + gm*cm - pe*short
		}
		with := (gr + 1) / (m + 1) // we take the fair share
		self := f(m+1, with, par.PExclSelf, s.gFood(s.Self), s.gMind(s.Self))
		harm := 0.0
		if m >= 0.5 {
			without := gr / m
			harm = f(m+1, with, par.PExclOthers, 1, 1) - f(m, without, par.PExclOthers, 1, 1)
		}
		scores[i] = s.cAgent(s.Self, self) + s.C.P.Empathy*harm
	}
	return s.pick(scores, par.TauPlace)
}

// expectedCrowd is each plot's expected final population, not counting us:
// those already there plus later arrivals. Arrivals go where plots of that
// weather have filled in past months (noteCrowd), by the room left below that
// level; with no history, in proportion to capacity.
func (s *State) expectedCrowd() []float64 {
	v, st := s.V, s.V.Settings
	totCap, placed := 0.0, 0.0
	for _, p := range v.Plots {
		totCap += float64(p.Capacity)
		placed += float64(len(p.Residents))
	}
	pop := totCap / math.Max(1, float64(st.CapacityPerAgent))
	rest := math.Max(0, pop-placed-1)
	room := make([]float64, len(v.Plots))
	sum := 0.0
	for i, p := range v.Plots {
		d := pop / math.Max(1, totCap)
		if w := p.Weather; w >= 0 && w < 3 && s.C.DensC[w] > 0 {
			d = s.C.Dens[w]
		}
		room[i] = math.Max(0, d*float64(p.Capacity)-float64(len(p.Residents)))
		sum += room[i]
	}
	out := make([]float64, len(v.Plots))
	for i, p := range v.Plots {
		share := float64(p.Capacity) / math.Max(1, totCap)
		if sum > 0 {
			share = room[i] / sum
		}
		out[i] = float64(len(p.Residents)) + rest*share
	}
	return out
}

// expRegen is the mean mind regrowth per day over the next d days on a plot
// whose weather now gives r. Each day the weather stays with probability P,
// otherwise moves to one of the other two, so r reverts to the mean at rate
// rho = (3P − 1)/2 a day.
func (s *State) expRegen(r, d float64) float64 {
	st := s.V.Settings
	if len(st.WeatherRates) == 0 || d <= 0 {
		return r
	}
	mean := 0.0
	for _, x := range st.WeatherRates {
		mean += x
	}
	mean /= float64(len(st.WeatherRates))
	rho := (3*st.WeatherPersistence - 1) / 2
	if math.Abs(1-rho) < 1e-9 {
		return r
	}
	return mean + (r-mean)*rho*(1-math.Pow(rho, d))/((1-rho)*d)
}

// noteCrowd records, once a month after everyone has settled, how full plots
// of each weather ended up (residents per unit of capacity).
func (s *State) noteCrowd() {
	v := s.V
	if v.Day != 1 || v.Phase == "placement" || s.C.DensD == v.AbsoluteDay {
		return
	}
	s.C.DensD = v.AbsoluteDay
	var res, cap [3]float64
	for _, p := range v.Plots {
		if w := p.Weather; w >= 0 && w < 3 {
			res[w] += float64(len(p.Residents))
			cap[w] += float64(p.Capacity)
		}
	}
	for w := range 3 {
		if cap[w] == 0 {
			continue
		}
		d := res[w] / cap[w]
		if s.C.DensC[w] == 0 {
			s.C.Dens[w] = d
		} else {
			s.C.Dens[w] = ema(s.C.Dens[w], d, 0.5)
		}
		s.C.DensC[w]++
	}
}

// ---- D2: rank the harvest queue (plan.md §9.2) ----

func (s *State) actD2(i int) []float32 {
	return f32(s.cs(i), s.compat(i), s.gFood(i)/3, b2f(i == s.Self))
}

func (s *State) doRanking(l *look, x []float32) ([]int, int) {
	q := s.baseQueue()
	res := s.residents()
	// Empathy-based queue (changes.md): for each resident B, how much does B's
	// welfare depend on going early? Delta_B = f_B(first) - f_B(last), from the
	// rules model (understanding B's situation: food and body are observed).
	// The other residents are ranked by it, most in need first.
	//
	// Our own place is a decision, not "first when hungry" (audit Round 19):
	// the other residents are ordered by Delta_B, then we try our place at
	// several positions in that order and keep the one with the best Decision
	// k·f_self + e·mean c_B(f_B). Going earlier only wins when it secures us more
	// than it costs the residents we push back; among equally good places we
	// take the latest, leaving the earlier ones to others.
	ballot := append([]int(nil), q...)
	if s.contested() {
		pri := map[int]float64{}
		for _, b := range res {
			if b == s.Self {
				continue
			}
			oF, oL := s.baseOpts(), s.baseOpts()
			oF.queue, oL.queue = moveTo(q, b, 0), moveTo(q, b, len(q))
			mF, mL := s.simulate(oF), s.simulate(oL)
			for i, id := range mF.ids {
				if id == b {
					pri[b] = mF.v[i] - mL.v[i]
				}
			}
		}
		var others []int
		for _, id := range q {
			if id != s.Self {
				others = append(others, id)
			}
		}
		sort.SliceStable(others, func(a, b int) bool { return pri[others[a]] > pri[others[b]] })
		bestP, bestD := len(others), math.Inf(-1)
		for _, p := range rankPositions(len(others)) {
			o := s.baseOpts()
			o.queue = slices.Insert(append([]int(nil), others...), p, s.Self)
			m := s.simulate(o)
			d := s.decision(evalRes{ids: m.ids, f: m.v})
			// Later positions win ties (within a small tolerance).
			if d > bestD+1e-6*math.Max(1, math.Abs(bestD)) || (p > bestP && d >= bestD-1e-6*math.Max(1, math.Abs(bestD))) {
				bestP, bestD = p, d
			}
		}
		ballot = slices.Insert(others, bestP, s.Self)
	}
	s.noteW(0)
	s.note(0, false)
	// Today's predictions for the empathy measure (plan.md section 8.3).
	base := s.simulate(s.baseOpts())
	for i, id := range base.ids {
		r := s.rec(id)
		r.Pred, r.HasP = base.gain[i], true
	}
	return ballot, ballot[len(ballot)-1]
}

// rankPositions is where we try our own place among n other residents: every
// place for a small plot, otherwise the first few and then evenly spaced, at most
// 9 positions (bounds the decision time at class scale).
func rankPositions(n int) []int {
	if n <= 8 {
		ps := make([]int, n+1)
		for i := range ps {
			ps[i] = i
		}
		return ps
	}
	ps := []int{0, 1, 2, 3}
	for _, f := range []float64{0.2, 0.35, 0.5, 0.75, 1} {
		ps = append(ps, int(math.Round(f*float64(n))))
	}
	return ps
}

// contested reports whether the field can't satisfy every predicted request
// today, so harvest order matters.
func (s *State) contested() bool {
	pi := s.mp()
	if pi < 0 {
		return false
	}
	T := s.target(pi)
	want := 0.0
	for _, id := range s.residents() {
		want += math.Max(float64(s.V.Settings.DailyFood), math.Round(s.gFood(id)*T))
	}
	return s.stockOf(pi) < want
}

// ---- D3: request carrots (plan.md §9.3) ----

func (s *State) doHarvest(l *look, x []float32) (int, []float32) {
	v, par := s.V, s.Par
	T := s.target(s.mp())
	food := float64(v.Self.Food)
	free := math.Max(0, s.storageCap(s.Self)-food)
	need := float64(v.Settings.DailyFood)
	// Survival guard (changes.md): never request less than today's meal. Body
	// holds a single day, so one missed meal is exclusion, and an excluded
	// agent can help no one; this is a constraint, not a scored trade-off.
	floor := math.Min(free, math.Max(0, need-food))
	set := map[float64]bool{floor: true, math.Min(free, math.Max(0, need+float64(par.BFood)-food)): true}
	for _, m := range par.HMult {
		set[math.Min(free, math.Round(m*T))] = true
	}
	var cands []float64
	for c := range set {
		if c >= floor {
			cands = append(cands, c)
		}
	}
	sort.Float64s(cands)
	heur := math.Min(free, math.Round(T))
	if o := s.baseOpts(); o.quota >= 0 && o.enforced {
		heur = math.Min(heur, o.quota) // anchor at the quota when Justice can sanction
	}
	heur = math.Max(heur, floor)
	// Each candidate is a pair: the meal rule c, plus x carrots paid into the
	// relief pool through our Trade holder (only when the plot has one).
	trade := s.role(s.mp(), "trade")
	xs := []float64{0}
	if trade >= 0 {
		xs = append(xs, 1)
	}
	type pair struct{ c, x float64 }
	var ps, all []pair
	for _, c := range cands {
		for _, x := range xs {
			if x == 0 || c+x <= free {
				all = append(all, pair{c, x})
				// Collective survival guard (changes.md): only rules that, if
				// everyone followed them, still feed every resident to month end.
				if s.ruleFeasible(c/math.Max(T, 0.5), x) {
					ps = append(ps, pair{c, x})
				}
			}
		}
	}
	if len(ps) == 0 {
		ps = all // the field can't feed everyone whatever we do: judge on value
	}
	scores := make([]float64, len(ps))
	scoresM := make([]float64, len(ps))
	ws := make([]float64, len(ps))
	act := func(c float64) []float32 { return f32(c/12, c/math.Max(1, T)) }
	for i, p := range ps {
		o := s.baseOpts()
		o.myReq = p.c + p.x
		// Judge the request as a rule everyone on the plot follows (changes.md).
		o.uniM = p.c / math.Max(T, 0.5)
		o.insX = p.x
		if p.x > 0 && trade != s.Self {
			o.give = map[int]float64{trade: p.x}
		}
		e := s.eval(l, o, x, act(p.c+p.x))
		scores[i] = s.decision(e) - par.BetaH*(1-e.w)*math.Abs(p.c-heur)/12
		scoresM[i] = s.decision(modelOnly(e)) - par.BetaH*math.Abs(p.c-heur)/12
		ws[i] = e.w
	}
	k := s.pick(scores, par.TauAct)
	s.noteW(ws[k])
	s.note(ws[k], overrode(argmax(scores), scoresM))
	s.C.Me.InsX = ps[k].x
	return int(ps[k].c + ps[k].x), act(ps[k].c + ps[k].x)
}

// ---- D4: pledge, fixed rule (plan.md §9.4) ----

func (s *State) doPledge() float64 {
	v, st := s.V, s.V.Settings
	pi := s.mp()
	if pi < 0 || v.Plots[pi].Government {
		return 0
	}
	yes := s.plotRec(pi).Yes
	if yes <= 0 {
		yes = float64(len(v.Plots[pi].Residents)) / 2
	}
	// Pledge when founding is worth its cost under the Decision function
	// (changes.md), not by the relevance score.
	val, _, _ := s.motionValue(nil, nil, Proposal{Kind: "found", Plot: pi}, nil, nil)
	s.C.Me.Found = val
	if val <= s.C.P.Engagement*st.ProposalCost || yes >= st.GovernmentCost {
		return 0
	}
	avail := v.Self.Mind - st.VoteCost - st.ProposalCost
	return clamp((st.GovernmentCost-yes)/math.Max(1, yes), 0, math.Max(0, avail))
}

// ---- D7: vote (plan.md §9.6) ----

func (s *State) actVote(in Proposal, choice float64) []float32 {
	a := make([]float64, 20)
	a[2*motionType(in)] = choice
	a[2*motionType(in)+1] = math.Abs(choice)
	return f32(a...)
}

func (s *State) doVoting(l *look, x []float32) ([]VoteChoice, []float32) {
	v, st, par := s.V, s.V.Settings, s.Par
	type bal struct {
		id  string
		in  Proposal
		val float64
	}
	var bs []bal
	theta := s.C.P.Engagement * st.VoteCost
	for _, p := range v.Proposals {
		if p.Status != "open" || p.Plot != v.Self.Plot || p.Electorate[s.Self] == 0 || p.Votes[s.Self] != "" {
			continue
		}
		val, valM, w := s.motionValue(l, x, p.Input, s.actVote(p.Input, 1), s.actVote(p.Input, -1))
		s.note(w, (math.Abs(val) > theta) != (math.Abs(valM) > theta) || (val > 0) != (valM > 0))
		if math.Abs(val) > theta {
			bs = append(bs, bal{p.ID, p.Input, val})
		}
	}
	// Competing ballots on one subject tie if we back them all equally, and a
	// tie keeps the status quo. Back only the best Yes per subject (changes.md).
	best := map[string]int{}
	for i, b := range bs {
		k := subject(b.in)
		if j, ok := best[k]; b.val > 0 && (!ok || b.val > bs[j].val) {
			best[k] = i
		}
	}
	kept := bs[:0]
	for i, b := range bs {
		if b.val < 0 || best[subject(b.in)] == i {
			kept = append(kept, b)
		}
	}
	bs = kept
	sort.Slice(bs, func(i, j int) bool { return math.Abs(bs[i].val) > math.Abs(bs[j].val) })
	mind := v.Self.Mind - v.Self.Pledges["local"]
	tokens := v.Self.VotingTokens
	n := 0
	for n < len(bs) && n < tokens && mind+1e-9 >= st.VoteCost*float64(n+1) {
		n++
	}
	bs = bs[:n]
	if n == 0 {
		return nil, make([]float32, 20)
	}
	// Tokens in proportion to |Value_b|, largest remainder, at least one each.
	tot := 0.0
	for _, b := range bs {
		tot += math.Abs(b.val)
	}
	alloc := make([]int, n)
	rem := make([]float64, n)
	used := 0
	extra := tokens - n
	for i, b := range bs {
		x := float64(extra) * math.Abs(b.val) / tot
		alloc[i] = 1 + int(x)
		rem[i] = x - math.Floor(x)
		used += alloc[i]
	}
	order := make([]int, n)
	for i := range order {
		order[i] = i
	}
	sort.Slice(order, func(a, b int) bool { return rem[order[a]] > rem[order[b]] })
	for k := 0; used < tokens && k < n; k++ {
		alloc[order[k]]++
		used++
	}
	var out []VoteChoice
	act := make([]float64, 20)
	for i, b := range bs {
		c := "yes"
		sign := 1.0
		if b.val < 0 {
			c, sign = "no", -1
		}
		out = append(out, VoteChoice{Proposal: b.id, Choice: c, Tokens: alloc[i]})
		act[2*motionType(b.in)] += sign
		act[2*motionType(b.in)+1] += float64(alloc[i]) / math.Max(1, float64(tokens))
	}
	_ = par
	return out, f32(act...)
}

// subject groups ballots that conflict: the same office, or the same rule.
func subject(in Proposal) string {
	switch in.Kind {
	case "elect", "revoke":
		return "office:" + in.Key
	case "policy", "repeal":
		return "rule:" + in.Key
	}
	return in.Kind
}

// ---- D8, D13, D9, D10: transfers (plan.md §9.7, §9.11, §9.8, §9.10) ----

type transferOut struct {
	donate    int
	donations []Offer
	gift      *Offer
	orders    []Order
	act       []float32
}

func (s *State) doTransfers(l *look, x []float32) transferOut {
	v, st, par := s.V, s.V.Settings, s.Par
	pi := s.mp()
	need := float64(st.DailyFood)
	food := float64(v.Self.Food)
	F := math.Max(0, food-need-float64(par.BFood))
	act := make([]float64, 15)
	var out transferOut
	give := map[int]float64{}
	opts := func() simOpts {
		o := s.baseOpts()
		o.give = map[int]float64{}
		for k, n := range give {
			o.give[k] = n
		}
		return o
	}
	ev := func(o simOpts, a []float64) evalRes {
		e := s.eval(l, o, x, f32(a...))
		return e
	}
	// D8a: pay into the relief pool what was set aside for it at harvest.
	if R := s.role(pi, "trade"); R >= 0 && R != s.Self {
		if c := math.Floor(math.Min(s.C.Me.InsX, math.Max(0, food-need))); c >= 1 {
			out.donate = int(c)
			give[R] += c
			F = math.Max(0, F-c)
			act[0], act[1] = c/12, 1
		}
	}
	s.C.Me.InsX = 0
	// D8b: donate further spare to our Trade holder.
	if R := s.role(pi, "trade"); R >= 0 && R != s.Self && F >= 1 {
		e0 := ev(opts(), act)
		o := opts()
		o.give[R] += F
		a1 := append([]float64(nil), act...)
		a1[0], a1[1] = F/12, 1
		e1 := ev(o, a1)
		phi := clamp(par.EtaDon*math.Pow(s.cs(R), par.Rho)*s.spread(s.deltaC(e1, e0)), 0, 1)
		phiM := clamp(par.EtaDon*math.Pow(s.cs(R), par.Rho)*s.spread(s.deltaC(modelOnly(e1), modelOnly(e0))), 0, 1)
		s.note(e1.w, math.Floor(phi*F) != math.Floor(phiM*F))
		if d := math.Floor(phi * F); d >= 1 {
			out.donate += int(d)
			give[R] += d
			act[0], act[1] = d/12, d/F
			s.noteW(e1.w)
		}
	}
	// Food bank (changes.md): as Trade holder, when our own residents can no
	// longer get a meal from the field, or on the last day (the meteor wipes
	// the pool), hand pool carrots to the residents short of a meal, by direct
	// donation (Trade can gift to only one resident a day).
	if bank := s.foodBank(); len(bank) > 0 {
		out.donations = bank
		out.act = f32(act...)
		if s.role(pi, "justice") == s.Self {
			out.orders = s.sanctions(l, x, ev, opts, act)
		}
		return out
	}
	// D13: donate directly to residents.
	F2 := F - float64(out.donate)
	others := s.others()
	// Only the KCand most deserving residents (credit × need) are evaluated (changes.md).
	needOf := func(j int) float64 { return s.cs(j) * (1 + math.Max(0, need-s.rec(j).Food)/need) }
	sort.SliceStable(others, func(a, b int) bool { return needOf(others[a]) > needOf(others[b]) })
	if len(others) > par.KCand {
		others = others[:par.KCand]
	}
	if F2 >= 1 && len(others) > 0 {
		e0 := ev(opts(), act)
		vals := make([]float64, len(others))
		for k, j := range others {
			o := opts()
			o.give[j] += F2
			a1 := append([]float64(nil), act...)
			a1[2], a1[3], a1[4], a1[5] = F2/12, 1, 1/float64(len(others)), s.cs(j)
			e1 := ev(o, a1)
			vals[k] = s.social(s.deltaC(e1, e0))
		}
		mx := 1e-9
		for _, x := range vals {
			mx = math.Max(mx, math.Abs(x))
		}
		xs := make([]float64, len(others))
		sum := 0.0
		for k, j := range others {
			xs[k] = clamp(par.EtaPeer*math.Pow(s.cs(j), par.Rho)*vals[k]/mx, 0, 1)
			sum += xs[k]
		}
		total, csum, nrec := 0.0, 0.0, 0.0
		for k, j := range others {
			n := math.Floor(F2 * xs[k] / math.Max(1, sum))
			if n >= 1 {
				out.donations = append(out.donations, Offer{To: j, Amount: int(n)})
				give[j] += n
				total += n
				csum += s.cs(j)
				nrec++
			}
		}
		if nrec > 0 {
			act[2], act[3], act[4], act[5] = total/12, total/F2, nrec/float64(len(others)), csum/nrec
		}
	}
	// D9: Trade gift, from what is left after today's donations.
	if s.role(pi, "trade") == s.Self {
		FT := F - float64(out.donate) + math.Floor(s.C.Me.Pool)
		for _, d := range out.donations {
			FT -= float64(d.Amount)
		}
		if FT >= 1 {
			out.gift = s.tradeGift(l, x, FT, ev, opts, act)
		}
	}
	// D10: sanctions.
	if s.role(pi, "justice") == s.Self {
		out.orders = s.sanctions(l, x, ev, opts, act)
	}
	out.act = f32(act...)
	return out
}

func (s *State) tradeGift(l *look, x []float32, FT float64, ev func(simOpts, []float64) evalRes, ownOpts func() simOpts, act []float64) *Offer {
	// Blight relief is a duty shared out deterministically (changes.md).
	if to, amt := s.reliefDuty(FT); amt >= 1 {
		act[6], act[7], act[8] = amt/60, 1, s.cs(to)
		return &Offer{To: to, Amount: int(amt)}
	}
	// Otherwise only local gifts, from our own surplus (never the trust), and
	// only when clearly worth it: values near zero must not turn into gifts.
	local := FT - math.Floor(s.C.Me.Pool)
	if local < 1 {
		return nil
	}
	e0 := ev(ownOpts(), act)
	best, bv := -1, s.C.P.Engagement*0.5
	for _, j := range s.others() {
		o := ownOpts()
		o.give[j] += local
		a1 := append([]float64(nil), act...)
		a1[6], a1[8], a1[9] = local/60, s.cs(j), s.rec(j).Food/12
		val := s.social(s.deltaC(ev(o, a1), e0)) * s.Par.EtaGift * math.Pow(s.cs(j), s.Par.Rho)
		if val > bv {
			best, bv = j, val
		}
	}
	if best < 0 {
		return nil
	}
	act[6], act[7], act[8] = local/60, 0, s.cs(best)
	return &Offer{To: best, Amount: int(local)}
}

// reliefDuty assigns this Trade holder to one blighted plot and returns the
// recipient and amount. Helpers are the other plots' Trade holders with a
// store, sorted by ID; helper i serves blighted plot i mod B, and sends
// ceil(ReliefMargin × need ÷ helpers serving that plot). Every holder
// computes the same assignment from public roles and observed stores.
func (s *State) reliefDuty(FT float64) (int, float64) {
	v := s.V
	var blighted []int
	for _, p := range v.Plots {
		if p.ID != s.mp() && p.AidNeeded > 0 && s.role(p.ID, "trade") >= 0 {
			blighted = append(blighted, p.ID)
		}
	}
	if len(blighted) == 0 {
		return -1, 0
	}
	isB := func(pid int) bool { return slices.Contains(blighted, pid) }
	var helpers []int
	for _, p := range v.Plots {
		if h := s.role(p.ID, "trade"); h >= 0 && !isB(p.ID) && (h == s.Self || s.rec(h).Food >= 1) {
			helpers = append(helpers, h)
		}
	}
	slices.Sort(helpers)
	me := slices.Index(helpers, s.Self)
	if me < 0 {
		return -1, 0
	}
	b := len(blighted)
	target := blighted[me%b]
	serving := 0
	for i := range helpers {
		if i%b == me%b {
			serving++
		}
	}
	need := float64(v.Plots[target].AidNeeded)
	share := math.Ceil(s.Par.ReliefMargin * need / float64(max(1, serving)))
	return s.role(target, "trade"), math.Floor(math.Min(FT, share))
}

func (s *State) sanctions(l *look, x []float32, ev func(simOpts, []float64) evalRes, opts func() simOpts, act []float64) []Order {
	v, st, par := s.V, s.V.Settings, s.Par
	mind := v.Self.Mind - v.Self.Pledges["local"]
	var out []Order
	e0 := ev(opts(), act)
	for _, c := range v.SanctionCases {
		if mind < st.JusticeCost {
			break
		}
		ex := float64(c.Amount)
		best, bv := "", 0.0
		for _, opt := range []string{"warning", "fine", "lastPlace"} {
			harm, sev := 0.0, 0.25
			switch opt {
			case "fine":
				o := opts()
				o.fine = map[int]float64{c.Target: ex}
				e1 := ev(o, act)
				for i, id := range e1.ids {
					if id == c.Target {
						harm = s.cAgent(id, e1.f[i]) - s.cAgent(id, e0.f[i])
					}
				}
				sev = 1
			case "lastPlace":
				harm = -0.5 * s.gFood(c.Target) * s.rec(c.Target).Recv
				sev = 0.6
			}
			val := s.perOther()*harm + par.EtaDet*sev*ex*(1-s.cs(c.Target)) - s.C.P.Engagement*st.JusticeCost
			if val > bv {
				best, bv = opt, val
			}
		}
		if best == "" {
			continue
		}
		o := Order{Kind: "sanction", Plot: s.mp(), Target: c.Target, Evidence: c.Evidence, Sanction: best}
		if best == "fine" {
			o.Amount = c.Amount
		}
		out = append(out, o)
		mind -= st.JusticeCost
		switch best {
		case "warning":
			act[10] = 1
		case "fine":
			act[11], act[14] = 1, 1
		case "lastPlace":
			act[12] = 1
		}
	}
	if len(out) == 0 && len(v.SanctionCases) > 0 {
		act[13] = 1
	}
	return out
}

// ---- D11 + D12: eat and think (plan.md §9.9) ----

func (s *State) doEating(l *look, x []float32) (int, float64, []float32) {
	v, st, par := s.V, s.V.Settings, s.Par
	food := float64(v.Self.Food)
	need := float64(st.DailyFood)
	avail := math.Max(0, v.Self.Mind-v.Self.Pledges["local"])
	regen := 0.0
	if pi := s.mp(); pi >= 0 {
		regen = v.Plots[pi].Regeneration
	}
	if v.Day >= st.Days {
		return int(food), avail, f32(food/12, 1, avail/12, 1)
	}
	tmin := math.Max(0, avail+regen-st.MindCapacity)
	ps := []float64{0, .25, .5, .75, 1}
	he, ht := s.heurEat(food), avail
	type cand struct{ eat, think, pe, pt float64 }
	var cs []cand
	for _, pe := range ps {
		eat := need + pe*math.Max(0, food-need)
		if food <= need {
			eat = food
		}
		for _, pt := range ps {
			cs = append(cs, cand{math.Floor(eat), tmin + pt*(avail-tmin), pe, pt})
		}
	}
	scores := make([]float64, len(cs))
	scoresM := make([]float64, len(cs))
	ws := make([]float64, len(cs))
	act := func(c cand) []float32 { return f32(c.eat/12, c.pe, c.think/12, c.pt) }
	for i, c := range cs {
		o := s.baseOpts()
		o.myEat, o.myThink = c.eat, c.think
		e := s.eval(l, o, x, act(c))
		d := (math.Abs(c.eat-he) + math.Abs(c.think-ht)) / 12
		scores[i] = s.decision(e) - par.BetaH*(1-e.w)*d
		scoresM[i] = s.decision(modelOnly(e)) - par.BetaH*d
		ws[i] = e.w
	}
	k := s.pick(scores, par.TauAct)
	s.noteW(ws[k])
	s.note(ws[k], overrode(argmax(scores), scoresM))
	return int(cs[k].eat), cs[k].think, act(cs[k])
}

// foodBank lists pool donations to residents short of today's meal, when we
// hold Trade and either the field can't feed the plot or this is the last day.
func (s *State) foodBank() []Offer {
	v, st := s.V, s.V.Settings
	pi := s.mp()
	pool := math.Floor(s.C.Me.Pool)
	if pi < 0 || s.role(pi, "trade") != s.Self || pool < 1 {
		return nil
	}
	need := float64(st.DailyFood)
	n := float64(len(v.Plots[pi].Residents))
	if v.Day < st.Days && s.stockOf(pi) >= need*n {
		return nil
	}
	others := s.others()
	sort.SliceStable(others, func(a, b int) bool { return s.rec(others[a]).Food < s.rec(others[b]).Food })
	var out []Offer
	for _, j := range others {
		short := math.Ceil(need - s.rec(j).Food)
		if v.Day >= st.Days {
			short = math.Max(short, math.Floor(pool/math.Max(1, float64(len(others))))) // last day: share it out
		}
		if short < 1 || pool < 1 {
			continue
		}
		g := math.Min(short, pool)
		out = append(out, Offer{To: j, Amount: int(g)})
		pool -= g
	}
	return out
}

// ruleFeasible projects the harvest rule "take m × the fair share (at least
// the meal), and pay x into the pool today" to the meteor, followed by the
// share u of residents assumed to follow it (the rest keep their observed
// greed). It is feasible if the field plus the residents' stores cover every
// resident's meal, with a margin, on every remaining day.
func (s *State) ruleFeasible(m, x float64) bool {
	v, st, par := s.V, s.V.Settings, s.Par
	pi := s.mp()
	if pi < 0 {
		return true
	}
	need := float64(st.DailyFood) * (1 + par.FeasMargin)
	g := float64(st.DailyGrowthPercent) / 100
	capf := float64(v.Plots[pi].Capacity)
	ids := s.residents()
	n := float64(len(ids))
	obs := 0.0
	stores := float64(v.Self.Food)
	for _, id := range ids[1:] {
		obs += s.gFood(id)
		stores += s.rec(id).Food
	}
	obs /= math.Max(1, n-1)
	u := s.C.P.Universal
	greed := (m + (n-1)*(u*m+(1-u)*obs)) / n
	S := s.stockOf(pi)
	days := st.Days - v.Day + 1
	for t := 0; t < days; t++ {
		y := math.Max(need, greed*g*S/((1+g)*n))
		pay := 0.0
		if t == 0 {
			pay = x
		}
		take := math.Min((y+pay)*n, S)
		eaten := math.Min(take, y*n)
		stores += eaten - need*n
		if stores < 0 {
			return false
		}
		// Expected stock lost to relieved blights (changes.md).
		S = math.Max(0, math.Min(capf, (S-take)*(1+g))-st.BlightChance*(float64(st.DailyFood)-1)*n)
	}
	return true
}
