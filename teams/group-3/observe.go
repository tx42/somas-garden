package main

import (
	"math"
	"slices"
	"strconv"
	"strings"
)

// Observation layer (plan.md §8, Phase 1). Every public event since the start
// of yesterday is in v.Actions, so ingesting it on each call reads everything.

func (s *State) resetRun() {
	s.C = Core{Ver: memVersion, LastI: -1, LE: s.C.LE}
	s.C.P = drawPersonality(s.V.RandomSeed)
	s.Bank, s.bankOK, s.bankCh = nil, true, true
}

// resetMonth runs at placement on day 1: the meteor reset food, scores, roles and rules.
func (s *State) resetMonth() {
	st := s.V.Settings
	for i := range s.C.Ag {
		r := &s.C.Ag[i]
		r.TUf, r.TUm, r.D0f, r.D0m = 0, 0, 0, 0
		r.Food, r.Body, r.Mind = 0, st.BodyCapacity, st.StartingMind
		r.Plot, r.Alive, r.HasP = -1, true, false
		r.ReqD, r.RcvD, r.EatD, r.ThkD, r.DonD, r.TkD, r.PolM, r.GTd, r.RTd = 0, 0, 0, 0, 0, 0, 0, 0, 0
	}
	s.C.Pl = nil
	s.C.Done = nil
}

func (s *State) ingest() {
	v, st := s.V, s.V.Settings
	need := float64(st.DailyFood)
	lam := s.Par.LambdaS
	for _, e := range v.Actions {
		if e.ID <= s.C.LE {
			continue
		}
		s.C.LE = e.ID
		var r *AgentRec
		if e.Actor >= 0 {
			r = s.rec(e.Actor)
			r.Seen = true
			r.Food, r.Mind = float64(e.Food), e.Mind
			if e.Plot >= 0 && e.Kind != "gift" {
				r.Plot = e.Plot
			}
			if e.Kind != "excluded" {
				r.Alive = true
			}
		}
		switch e.Kind {
		case "harvest":
			got := e.Amount
			req := got
			if f := strings.Fields(e.Message); len(f) > 3 {
				if x, err := strconv.ParseFloat(f[3], 64); err == nil {
					req = x
				}
			}
			t := math.Max(1, s.plotRec(e.Plot).TH)
			r.ReqR = emaS(r.ReqR, req/t, lam)
			d := req - r.Req
			r.ReqV = ema(r.ReqV, d*d, lam)
			r.Req = emaS(r.Req, req, lam)
			r.Recv = emaS(r.Recv, got, lam)
			r.ReqD, r.RcvD = req, got
		case "eat":
			n := e.Amount
			r.TUf += st.OvereatingReward * math.Max(0, n-need)
			r.Body = math.Min(st.BodyCapacity, r.Body+n-need)
			r.EatR = emaS(r.EatR, n/math.Max(1, float64(e.Food)+n), lam)
			r.EatD = n
		case "think":
			r.TUm += st.ThinkingReward * e.Amount
			r.ThkR = emaS(r.ThkR, e.Amount/math.Max(1e-6, e.Mind+e.Amount), lam)
			r.ThkD = e.Amount
		case "donation", "gift", "resident_donation":
			if e.Target < 0 {
				break
			}
			n := e.Amount
			to := s.rec(e.Target)
			// Donations to us as Trade holder are held in trust; our gifts draw on it.
			if e.Kind == "donation" && e.Target == s.Self {
				s.C.Me.Pool += n
			}
			if e.Kind == "gift" && e.Actor == s.Self {
				s.C.Me.Pool = math.Max(0, s.C.Me.Pool-n)
			}
			r.Out += n
			to.In += n
			r.DonD += n
			if e.Kind == "gift" {
				r.In = math.Max(0, r.In-n)
				if to.Plot == e.Plot {
					s.plotRec(e.Plot).TDay += n
				} else if to.Plot >= 0 {
					s.plotRec(to.Plot).IDay += n
					s.plotRec(e.Plot).IDay -= n
				}
			} else {
				s.plotRec(e.Plot).DDay += n
				if e.Kind == "donation" {
					s.plotRec(e.Plot).TDon += n
				}
			}
			if e.Actor == s.Self {
				to.GTd += n
			}
			if e.Target == s.Self {
				r.RTd += n
			}
		case "ration_breach":
			r.Brch++
			r.LEx = e.Amount
			s.plotRec(e.Plot).BDay++
		case "sanction_applied":
			r.Sanc++
			if e.Actor == s.Self {
				s.C.Me.Sanc++
			}
			p := s.plotRec(e.Plot)
			p.SAll++
			if f := strings.Fields(e.Message); len(f) > 2 && f[2] != "warning" && r.LEx <= 1 {
				p.SFine++
			}
		case "excluded":
			r.Alive = false
		case "funding":
			r.PolM += e.Amount
		case "blight":
			s.plotRec(e.Plot).Blights++
		case "blight_rescued":
			s.plotRec(e.Plot).Relief++
		}
	}
}

// observePlots refreshes roles, tenure and (at harvest) the harvest target T.
func (s *State) observePlots() {
	v := s.V
	for _, p := range v.Plots {
		pr := s.plotRec(p.ID)
		pr.S = s.stockOf(p.ID)
		t := s.role(p.ID, "trade")
		if t != pr.Trade {
			pr.TDelP = ema(pr.TDelP, pr.TDel, 0.5)
			pr.Trade, pr.TSince, pr.TDel, pr.Relief = t, v.AbsoluteDay, 0, 0
		}
		j := s.role(p.ID, "justice")
		if j != pr.Just {
			pr.Just, pr.JSince, pr.SFine, pr.SAll = j, v.AbsoluteDay, 0, 0
		}
		if v.Phase == "harvest" {
			pr.TH = s.target(p.ID)
		}
	}
}

// fairShare is the stock-sustaining yield per head: harvesting g·S/(1+g) in
// total leaves a stock that regrows to S overnight (see changes.md).
func (s *State) fairShare(pi int) float64 {
	n := float64(max(1, len(s.V.Plots[pi].Residents)))
	g := float64(s.V.Settings.DailyGrowthPercent) / 100
	return g * s.stockOf(pi) / ((1 + g) * n)
}

// target is T from plan.md §9.3.
func (s *State) target(pi int) float64 {
	fs := s.fairShare(pi)
	if q, ok := s.V.Plots[pi].Rules["quota"]; ok && q.Mode == "limited" {
		return (1-s.Par.WQ)*fs + s.Par.WQ*q.Amount
	}
	return fs
}

func (s *State) stockOf(pi int) float64 {
	if pi < 0 || pi >= len(s.V.Plots) || s.V.Plots[pi].Stock == nil {
		return 0
	}
	return float64(*s.V.Plots[pi].Stock)
}

// role returns the holder of a role on a plot, or −1.
func (s *State) role(pi int, name string) int {
	if pi < 0 || pi >= len(s.V.Plots) {
		return -1
	}
	if id, ok := s.V.Plots[pi].Roles[name]; ok {
		return id
	}
	return -1
}

// closeDay folds today's observations into the running records (plan.md §8).
func (s *State) closeDay() {
	v, st, par := s.V, s.V.Settings, s.Par
	lam, lamS := par.Lambda, par.LambdaS
	me := s.rec(s.Self)
	myPlot := v.Self.Plot
	// Ballots closing today: political mind, tokens, agreement, pass rates.
	motToday := map[int]float64{}
	for _, p := range v.Proposals {
		if p.Status == "open" || slices.Contains(s.C.Done, p.ID) {
			continue
		}
		s.C.Done = append(s.C.Done, p.ID)
		pr := s.plotRec(p.Plot)
		passed := b2f(p.Status == "passed")
		motToday[p.Plot]++
		pr.Pass = ema(pr.Pass, passed, lamS)
		for _, id := range p.Sponsors {
			s.rec(id).PolM += st.ProposalCost
			if id == s.Self {
				s.C.Me.Pass = ema(s.C.Me.Pass, passed, lamS)
			}
		}
		mine := p.Votes[s.Self]
		yes := 0.0
		for id, c := range p.Votes {
			if c != "yes" && c != "no" {
				continue
			}
			r := s.rec(id)
			r.PolM += st.VoteCost
			r.TkD += float64(p.TokenSpends[id])
			if c == "yes" {
				yes++
			}
			if id != s.Self && (mine == "yes" || mine == "no") {
				r.Shrd++
				r.Same += b2f(c == mine)
			}
		}
		if p.Input.Kind == "found" {
			pr.Yes = ema(pr.Yes, yes, lamS)
		}
	}
	// Plots.
	for _, p := range v.Plots {
		pr := s.plotRec(p.ID)
		n := float64(max(1, len(p.Residents)))
		capf := math.Max(1, float64(p.Capacity))
		pr.Trend = ema(pr.Trend, (s.stockOf(p.ID)-pr.S)/capf, lamS)
		pr.S = s.stockOf(p.ID)
		pr.AvgS = ema(pr.AvgS, pr.S/capf, lamS)
		pr.TDel = ema(pr.TDel, pr.TDay, lamS)
		pr.Inter = ema(pr.Inter, pr.IDay/n, lamS)
		pr.Breach = ema(pr.Breach, pr.BDay/n, lamS)
		pr.DonE = ema(pr.DonE, pr.TDon, lamS)
		pr.TDon = 0
		pr.Mot = ema(pr.Mot, motToday[p.ID]/n, lamS)
		pr.TDay, pr.IDay, pr.BDay, pr.DDay = 0, 0, 0, 0
	}
	// Our queue position.
	if myPlot >= 0 && myPlot < len(v.Plots) {
		q := v.Plots[myPlot].HarvestOrder
		if i := slices.Index(q, s.Self); i >= 0 && len(q) > 1 {
			s.C.Me.QBot = ema(s.C.Me.QBot, b2f(float64(i) >= 0.9*float64(len(q)-1)), lamS)
		}
	}
	s.C.Me.Sanc *= lam
	// Agents: decay, ledger, empathy, mind regeneration.
	i := math.Pow(1+par.LendRate, 1/par.LendDays) - 1
	amTrade := s.role(myPlot, "trade") == s.Self
	lamE := 1 - 1/math.Max(1, par.WEmp)
	var emp, sym, cnt float64
	for id := range s.C.Ag {
		r := &s.C.Ag[id]
		if !r.Seen {
			continue
		}
		r.Out *= lam
		r.In *= lam
		r.Sanc *= lam
		r.Brch *= lam
		grant := math.Max(1, float64(st.VotingTokens))
		r.Tok = emaS(r.Tok, r.TkD/grant, lamS)
		if r.Food+r.DonD > 0 {
			r.DonR = emaS(r.DonR, r.DonD/(r.Food+r.DonD), lamS)
		}
		if id != s.Self && (r.GTd != 0 || r.RTd != 0 || r.Bal != 0) {
			open := 0.0
			if r.Plot == myPlot && myPlot >= 0 {
				open = 1
			} else if amTrade && s.role(r.Plot, "trade") == id {
				open = 1
			}
			r.Bal = r.Bal*math.Pow(1+i, open) + r.GTd - r.RTd
			r.FromU += r.GTd
			r.ToUs += r.RTd
			if r.RTd > 0 || r.Bal <= 0 {
				r.Late = 0
			} else {
				r.Late += open
			}
		}
		if r.HasP {
			actual := (r.TUf + r.TUm) - (r.D0f + r.D0m)
			e := r.Pred - actual
			r.EAbs = ema(r.EAbs, math.Abs(e), lamE)
			r.ASz = ema(r.ASz, math.Abs(actual), lamE)
			r.ESgn = ema(r.ESgn, e, lamE)
			r.HasP = false
			if r.Plot == myPlot && id != s.Self {
				emp += empathyOf(r)
				sym += r.ESgn
				cnt++
			}
		}
		r.D0f, r.D0m = r.TUf, r.TUm
		r.GTd, r.RTd, r.TkD, r.PolM, r.ReqD, r.RcvD, r.EatD, r.ThkD, r.DonD = 0, 0, 0, 0, 0, 0, 0, 0, 0
		if r.Alive && r.Plot >= 0 && r.Plot < len(v.Plots) {
			r.Mind = math.Min(st.MindCapacity, r.Mind+v.Plots[r.Plot].Regeneration)
		}
	}
	_ = me
	if cnt > 0 {
		emp, sym = emp/cnt, sym/cnt
	}
	w := 0.0
	if s.C.WN > 0 {
		w = s.C.WSum / s.C.WN
	}
	s.C.Log = append(s.C.Log, [5]float32{float32(v.AbsoluteDay), float32(emp), float32(sym), float32(w), float32(s.meanCS())})
	s.C.WSum, s.C.WN = 0, 0
	s.C.Day = v.AbsoluteDay
}

func empathyOf(r *AgentRec) float64 {
	return clamp(1-r.EAbs/(r.ASz+0.5), 0, 1)
}

// ---- Derived quantities (plan.md §8.1, §8.2) ----

func (s *State) phi(id int) float64 {
	r := s.rec(id)
	return math.Min(1, (r.ToUs+s.Par.Alpha*s.Par.Phi0)/(r.FromU+s.Par.Alpha))
}

func (s *State) owed(id int) float64 { return math.Max(0, s.rec(id).Bal) }

func (s *State) gen(id int) float64 {
	r := s.rec(id)
	return (r.Out + s.Par.Alpha) / (r.Out + r.In + 2*s.Par.Alpha)
}

func (s *State) cs(id int) float64 {
	return s.Par.WRec*s.phi(id) + (1-s.Par.WRec)*s.gen(id)
}

func (s *State) agree(id int) float64 {
	r := s.rec(id)
	return (r.Same + s.Par.Alpha*0.5) / (r.Shrd + s.Par.Alpha)
}

func (s *State) behaveVec(id int) [4]float64 {
	r := s.rec(id)
	return [4]float64{clamp(r.ReqR/2, 0, 1), r.EatR, r.DonR, r.ThkR}
}

func (s *State) compat(id int) float64 {
	a, b := s.behaveVec(id), s.behaveVec(s.Self)
	d := 0.0
	for k := range a {
		d += (a[k] - b[k]) * (a[k] - b[k])
	}
	return s.Par.WV*s.agree(id) + (1-s.Par.WV)*(1-math.Sqrt(d)/2)
}

func (s *State) gFood(id int) float64 {
	r := s.rec(id)
	if id == s.Self {
		return s.C.P.Gluttony
	}
	if r.ReqR == 0 {
		return 1
	}
	return clamp(r.ReqR, 0, 3)
}

func (s *State) gMind(id int) float64 {
	if id == s.Self {
		return s.C.P.Engagement
	}
	r := s.rec(id)
	if r.ThkR == 0 {
		return 1
	}
	return clamp(2*r.ThkR, 0, 3)
}

func (s *State) relationship() float64 {
	t := 0.0
	for id := range s.C.Ag {
		if id != s.Self && s.C.Ag[id].Bal > 0 {
			t += s.phi(id) * s.C.Ag[id].Bal
		}
	}
	return s.Par.WRel * t
}

func (s *State) meanCS() float64 {
	rs := s.others()
	if len(rs) == 0 {
		return 0.5
	}
	t := 0.0
	for _, id := range rs {
		t += s.cs(id)
	}
	return t / float64(len(rs))
}

// others lists the other active residents of our plot.
func (s *State) others() []int {
	p := s.V.Self.Plot
	if p < 0 || p >= len(s.V.Plots) {
		return nil
	}
	var out []int
	for _, id := range s.V.Plots[p].Residents {
		if id != s.Self {
			out = append(out, id)
		}
	}
	return out
}

// ---- Relief pool (changes.md) ----

// reserveOther is the food held by other plots' Trade holders: the pool that
// could relieve a blight on our plot.
func (s *State) reserveOther() float64 {
	t := 0.0
	for _, p := range s.V.Plots {
		if h := s.role(p.ID, "trade"); p.ID != s.mp() && h >= 0 && h != s.Self {
			t += s.rec(h).Food
		}
	}
	return t
}

// poolRateObs is the observed daily flow of donations into other plots' Trade holders.
func (s *State) poolRateObs() float64 {
	t := 0.0
	for _, p := range s.V.Plots {
		if p.ID != s.mp() && p.ID < len(s.C.Pl) {
			t += s.C.Pl[p.ID].DonE
		}
	}
	return t
}

// assumedPoolRate is the pool's growth if residents elsewhere each paid InsPrior
// a day, as an institution would let them: used to value founding and Trade.
func (s *State) assumedPoolRate() float64 {
	return math.Max(s.poolRateObs(), s.C.P.Universal*s.Par.InsPrior*s.residentsElsewhere())
}

func (s *State) residentsElsewhere() float64 {
	t := 0
	for _, p := range s.V.Plots {
		if p.ID != s.mp() {
			t += len(p.Residents)
		}
	}
	return float64(t)
}

// holdTrust separates a Trade holder's relief pool from its own food
// (changes.md): every decision except the Trade gift sees only its own food,
// so it never eats or hands out carrots donated for relief.
func (s *State) holdTrust() {
	if s.role(s.mp(), "trade") != s.Self {
		s.C.Me.Pool = 0
		return
	}
	s.C.Me.Pool = math.Min(s.C.Me.Pool, float64(s.V.Self.Food))
	s.V.Self.Food -= int(s.C.Me.Pool)
}
