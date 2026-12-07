package main

import (
	"math"
	"slices"
)

// Rules model (plan.md §6 f_model, Phase 3): simulate the rest of today on our
// plot, then value each resident with V (plan.md §7).

// simOpts overrides parts of the simulated day.
type simOpts struct {
	queue     []int           // harvest order; nil uses the plot's
	myReq     float64         // our harvest request; < 0 uses the heuristic
	myEat     float64         // < 0 uses the heuristic
	myThink   float64         // < 0 uses the heuristic
	give      map[int]float64 // carrots we hand to residents today (donation, resident donation, gift)
	giveOut   float64         // carrots we send off the plot
	fine      map[int]float64 // fines we issue
	quota     float64         // < 0 means no quota
	enforced  bool            // a Justice holder exists
	tradeQ    float64         // chance our plot has a working Trade holder to receive blight relief
	insX      float64         // carrots each resident contributes to its Trade holder today (universalised rule)
	poolRate  float64         // carrots per day flowing into other plots' Trade reserves; < 0 = observed rate
	trust     float64         // carrots we hold in trust as Trade holder: gifts draw on them first, at no cost to us
	midQueue  bool            // random harvest order: assume the middle of the queue
	uniM      float64         // universalised harvest rule: everyone requests uniM × T (at least today's meal); < 0 = off
}

func (s *State) baseOpts() simOpts {
	pi := s.mp()
	o := simOpts{myReq: -1, myEat: -1, myThink: -1, quota: -1, uniM: -1, poolRate: -1}
	if pi < 0 {
		return o
	}
	p := s.V.Plots[pi]
	if q, ok := p.Rules["quota"]; ok && q.Mode == "limited" {
		o.quota = q.Amount
	}
	o.enforced = s.role(pi, "justice") >= 0
	if t := s.role(pi, "trade"); t >= 0 {
		o.tradeQ = s.tradeQual(t)
	}
	o.midQueue = p.Rules["harvestOrder"].Mode == "random"
	return o
}

// tradeQual is the chance a Trade holder passes relief on (from its credit score).
func (s *State) tradeQual(trade int) float64 {
	q := 0.5
	if trade != s.Self {
		q = s.cs(trade)
	}
	return clamp(2*q, 0, 1)
}

type simA struct {
	id                 int
	food, body, mind   float64
	tuf, tum, raw0     float64
	dead               bool
}

// simResult holds V and today's predicted raw score gain for each resident.
type simResult struct {
	ids  []int // ids[0] is us
	v    []float64
	gain []float64
	rel  float64 // relationship value included in v[0]
}

func (s *State) residents() []int {
	return append([]int{s.Self}, s.others()...)
}

func (s *State) heurEat(food float64) float64 {
	need := float64(s.V.Settings.DailyFood)
	if food <= need {
		return food
	}
	return need + math.Min(float64(s.Par.EMax), math.Max(0, food-need-float64(s.Par.BFood)))
}

func (s *State) simulate(o simOpts) simResult {
	v, st, par := s.V, s.V.Settings, s.Par
	pi := s.mp()
	ids := s.residents()
	need := float64(st.DailyFood)
	ag := make([]simA, len(ids))
	idx := map[int]int{}
	for i, id := range ids {
		r := s.rec(id)
		a := simA{id: id, food: r.Food, body: r.Body, mind: r.Mind, tuf: r.TUf, tum: r.TUm}
		if id == s.Self {
			a.food, a.body, a.mind = float64(v.Self.Food), v.Self.Body, v.Self.Mind-v.Self.Pledges["local"]
		}
		a.raw0 = a.tuf + a.tum
		ag[i], idx[id] = a, i
	}
	ph := phaseCode(v.Phase)
	S := s.stockOf(pi)
	capOf := func(id int) float64 {
		if s.role(pi, "trade") == id {
			return float64(st.RepresentativeCapacity)
		}
		return float64(st.PersonalCapacity)
	}
	if ph <= 2 {
		T := s.target(pi)
		q := o.queue
		if q == nil {
			q = s.baseQueue()
		}
		if o.midQueue {
			q = moveTo(q, s.Self, len(q)/2)
		}
		for _, id := range q {
			i, ok := idx[id]
			if !ok {
				continue
			}
			a := &ag[i]
			req := o.myReq
			if id != s.Self || req < 0 {
				req = math.Round(s.gFood(id) * T)
				if id == s.Self {
					req = math.Round(T)
				}
				if o.quota >= 0 && id != s.Self {
					if o.enforced {
						req = math.Min(req, o.quota)
					} else {
						req = (req + math.Min(req, o.quota)) / 2
					}
				}
				// Universalisation (changes.md): with weight u, each other resident
				// follows the rule we are evaluating, at least covering today's meal.
				if o.uniM >= 0 && id != s.Self {
					uni := math.Max(math.Round(o.uniM*T), math.Max(0, need-a.food)) + o.insX
					if o.quota >= 0 && o.enforced {
						uni = math.Min(uni, math.Max(o.quota, need-a.food))
					}
					u := s.C.P.Universal
					req = u*uni + (1-u)*req
				}
			}
			got := math.Max(0, math.Min(req, math.Min(S, capOf(id)-a.food)))
			a.food += got
			S -= got
			// Expected sanction on our own breach: a fine of up to the excess,
			// issued with probability SancP when someone holds Justice.
			if id == s.Self && o.quota >= 0 && o.enforced && got > o.quota {
				a.food -= math.Min(a.food, par.SancP*(got-o.quota))
			}
		}
	}
	if ph <= 5 {
		me := &ag[0]
		trust := o.trust
		// spend takes n carrots from the trust first, then from our own food.
		spend := func(n float64) float64 {
			t := math.Min(n, trust)
			trust -= t
			own := math.Min(n-t, me.food)
			me.food -= own
			return t + own
		}
		trade := s.role(pi, "trade")
		for _, id := range sortedKeys(o.give) {
			n := spend(o.give[id])
			// A payment to the Trade holder joins the relief pool (changes.md):
			// held in trust, it is nobody's food.
			if i, ok := idx[id]; ok && id != trade {
				ag[i].food += n
			}
		}
		spend(o.giveOut)
		// Under the universalised rule the other residents also pay insX into
		// our plot's Trade holder (changes.md).
		if t := s.role(pi, "trade"); o.insX > 0 && t >= 0 {
			if ti, ok := idx[t]; ok {
				for i := 1; i < len(ag); i++ {
					if i == ti {
						continue
					}
					n := math.Min(s.C.P.Universal*o.insX, math.Max(0, ag[i].food-need))
					ag[i].food -= n // into the relief pool, not the holder's food
				}
			}
		}
		for _, id := range sortedKeys(o.fine) {
			if i, ok := idx[id]; ok {
				ag[i].food -= math.Min(o.fine[id], ag[i].food)
			}
		}
		// Others repay what they owe us (plan.md §8.1).
		for i := 1; i < len(ag); i++ {
			rep := s.phi(ag[i].id) * s.owed(ag[i].id) / par.LendDays
			rep = math.Min(rep, math.Max(0, ag[i].food-need))
			ag[i].food -= rep
			me.food += rep
		}
	}
	if ph <= 6 {
		for i := range ag {
			a := &ag[i]
			eat, think := s.heurEat(a.food), math.Max(0, a.mind)
			if i == 0 {
				if o.myEat >= 0 {
					eat = math.Min(o.myEat, a.food)
				}
				if o.myThink >= 0 {
					think = math.Min(o.myThink, think)
				}
			}
			a.food -= eat
			a.tuf += st.OvereatingReward * math.Max(0, eat-need)
			a.body = math.Min(st.BodyCapacity, a.body+eat-need)
			a.dead = a.body <= 0
			if a.dead {
				continue // the engine excludes before thinking
			}
			a.tum += st.ThinkingReward * think
			a.mind -= think
		}
	}
	g := float64(st.DailyGrowthPercent) / 100
	capf := 0.0
	if pi >= 0 {
		capf = float64(v.Plots[pi].Capacity)
	}
	S2 := math.Min(capf, S*(1+g))
	drem := float64(st.Days - v.Day)
	regen := 0.0
	if pi >= 0 {
		regen = v.Plots[pi].Regeneration
	}
	n := float64(len(ids))
	// Future harvests: residents keep requesting their observed multiple of the
	// fair share (we request the fair share), so the field's decline is modelled.
	greed := 1.0
	for _, id := range ids[1:] {
		greed += s.gFood(id)
	}
	greed /= n
	if o.uniM >= 0 {
		// Under the universalised rule the field is harvested at uniM × the fair
		// share from now on, by the share u of residents assumed to follow it.
		u := s.C.P.Universal
		greed = u*o.uniM + (1-u)*greed
	}
	// Relief pool (changes.md): what other plots' Trade holders hold now, and
	// what flows in each day (observed, plus our rule if everyone followed it).
	pool := s.reserveOther()
	rate := o.poolRate
	if rate < 0 {
		rate = s.poolRateObs()
	}
	rate += s.C.P.Universal * o.insX * s.residentsElsewhere()
	q := -1.0
	if o.enforced {
		q = o.quota
	}
	res := simResult{ids: ids, v: make([]float64, len(ids)), gain: make([]float64, len(ids))}
	for i, a := range ag {
		gf, gm := s.gFood(a.id), s.gMind(a.id)
		tu := gf*a.tuf + gm*a.tum
		// Survival values (changes.md): our own, and each other resident's.
		pe := par.PExclOthers
		if i == 0 {
			pe = par.PExclSelf
		}
		res.gain[i] = a.tuf + a.tum - a.raw0
		if a.dead {
			res.v[i] = tu - pe
			continue
		}
		cf, cm, short := s.gModel(S2, capf, n, drem, a.food, a.body, regen, o.tradeQ, pool, rate, greed, q, s.C.P.Universal*o.insX)
		res.v[i] = tu + gf*cf + gm*cm - pe*short
	}
	// Relationship value (plan.md §7): what we are owed after today's gifts.
	rel := s.relationship()
	for _, id := range sortedKeys(o.give) {
		rel += par.WRel * s.phi(id) * o.give[id]
	}
	res.v[0] += rel
	res.rel = rel
	return res
}

// gModel is Ĝ_model split into food and mind parts (plan.md §7), plus a 0/1
// flag for predicted starvation before the meteor. It rolls the field forward
// day by day to the meteor: each day every resident requests greed × the
// fair share of the current stock (capped at an enforced quota q ≥ 0), then
// the field regrows. With greed = 1 the stock is stationary. Days short of
// need draw on stored food, then body; running out means exclusion. It
// includes the value of leftover stored food and the risk of an unrelieved
// blight, and discounts day t by DiscD^t (see changes.md).
func (s *State) gModel(S, capf, n, drem, food, body, regen, tradeQ, pool, rate, greed, q, extra float64) (float64, float64, float64) {
	st, par := s.V.Settings, s.Par
	if drem <= 0 {
		return 0, 0, 0
	}
	need := float64(st.DailyFood)
	g := float64(st.DailyGrowthPercent) / 100
	n = math.Max(1, n)
	ecap := need + float64(par.ECapExtra)
	stock, left, bod := S, food, body
	var eat, mind, w float64
	short := 0.0
	w = 1
	days := int(math.Round(drem))
	for t := 1; t <= days; t++ {
		// A blight here is relieved only if our plot has a Trade holder to receive
		// relief and other plots' Trade holders hold enough to cover it (one carrot
		// per resident).
		relief := tradeQ * par.ReliefProb * clamp((pool+rate*float64(t))/n, 0, 1)
		b := st.BlightChance * (1 - relief)
		// Residents ask for at least their meal (changes.md): when the fair share
		// falls below it the field runs down, so stripping it is visible.
		y := math.Max(need, greed*g*stock/((1+g)*n))
		if q >= 0 {
			y = math.Min(y, math.Max(q, need))
		}
		// extra: carrots per head paid into the relief pool each day, taken from
		// the field but not eaten (changes.md).
		// Payments stop once the pools could cover a blight here (changes.md).
		pay := extra
		if pool+rate*float64(t-1) >= n {
			pay = 0
		}
		take := math.Min(y+pay, stock/n)
		y = math.Min(y, take)
		// A relieved blight still costs the field: it destroys a day's meals
		// (need per resident) and relief replants one carrot per resident.
		stock = math.Max(0, math.Min(capf, (stock-take*n)*(1+g))-st.BlightChance*relief*(need-1)*n)
		if y < need {
			d := need - y
			use := math.Min(d, left)
			left -= use
			bod -= d - use
			if bod <= 0 {
				short = 1
				break
			}
		}
		w *= (1 - b) * par.DiscD
		eat += w * math.Max(0, math.Min(y, ecap)-need)
		mind += w * regen
	}
	// Stress test (changes.md): the expected path hides the real risk, a blight
	// that knocks a plot near carrying capacity into decline. Replay the same
	// plan with one relieved blight's damage, (need − 1) per resident, now; the
	// starvation flag is the mix of both paths, weighted by the chance of at
	// least one blight before the meteor. A plan that leaves less stock to
	// absorb the shock is now riskier, so P_excl can tell plans apart.
	starves := func(stock0 float64) bool {
		stock, left, bod := stock0, food, body
		for t := 1; t <= days; t++ {
			relief := tradeQ * par.ReliefProb * clamp((pool+rate*float64(t))/n, 0, 1)
			y := math.Max(need, greed*g*stock/((1+g)*n))
			if q >= 0 {
				y = math.Min(y, math.Max(q, need))
			}
			pay := extra
			if pool+rate*float64(t-1) >= n {
				pay = 0
			}
			take := math.Min(y+pay, stock/n)
			y = math.Min(y, take)
			stock = math.Max(0, math.Min(capf, (stock-take*n)*(1+g))-st.BlightChance*relief*(need-1)*n)
			if y < need {
				d := need - y
				use := math.Min(d, left)
				left -= use
				bod -= d - use
				if bod <= 0 {
					return true
				}
			}
		}
		return false
	}
	pB := 1 - math.Pow(1-st.BlightChance, float64(days))
	short = (1-pB)*short + pB*b2f(starves(math.Max(0, S-(need-1)*n)))
	foodPart := st.OvereatingReward * (eat + math.Min(math.Max(0, left-float64(par.BFood)), float64(par.EMax)*drem))
	mindPart := st.ThinkingReward * mind
	// Survival factor: a reserve (body plus stored food) below a full body plus
	// the food buffer risks exclusion before the meteor (changes.md).
	full := st.BodyCapacity + float64(par.BFood)
	def := math.Max(0, full-body-food) / math.Max(1e-9, full)
	surv := math.Max(0, 1-par.BodyRisk*def*def)
	return foodPart * surv, mindPart * surv, short
}

func sortedKeys(m map[int]float64) []int {
	ks := make([]int, 0, len(m))
	for k := range m {
		ks = append(ks, k)
	}
	slices.Sort(ks)
	return ks
}

// baseQueue is the plot's last resolved order, restricted to current residents.
func (s *State) baseQueue() []int {
	pi := s.mp()
	if pi < 0 {
		return nil
	}
	res := s.V.Plots[pi].Residents
	var q []int
	for _, id := range s.V.Plots[pi].HarvestOrder {
		if slices.Contains(res, id) {
			q = append(q, id)
		}
	}
	for _, id := range res {
		if !slices.Contains(q, id) {
			q = append(q, id)
		}
	}
	return q
}

func moveTo(q []int, id, pos int) []int {
	out := make([]int, 0, len(q))
	for _, x := range q {
		if x != id {
			out = append(out, x)
		}
	}
	if !slices.Contains(q, id) {
		return out
	}
	pos = min(max(pos, 0), len(out))
	return slices.Insert(out, pos, id)
}
