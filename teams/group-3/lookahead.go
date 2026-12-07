package main

import (
	"math"
	"sort"
)

// Memory bank, similarity and lookahead (plan.md §4.4, §5, §6).

type zstat struct{ mu, sd []float64 }

// zFor standardises features over the memories of one phase (see changes.md).
func (s *State) zFor(ph int, cache map[int]zstat) zstat {
	if z, ok := cache[ph]; ok {
		return z
	}
	var z zstat
	n := 0.0
	for _, e := range s.bank() {
		if e.Ph != ph {
			continue
		}
		if z.mu == nil {
			z.mu, z.sd = make([]float64, len(e.X)), make([]float64, len(e.X))
		}
		if len(e.X) != len(z.mu) {
			continue
		}
		n++
		for k, x := range e.X {
			z.mu[k] += float64(x)
			z.sd[k] += float64(x) * float64(x)
		}
	}
	for k := range z.mu {
		z.mu[k] /= n
		z.sd[k] = math.Sqrt(math.Max(0, z.sd[k]/n-z.mu[k]*z.mu[k]))
		if z.sd[k] < 0.05 {
			z.sd[k] = 0.05
		}
	}
	cache[ph] = z
	return z
}

func (s *State) simState(x, y []float32, z zstat) float64 {
	if len(x) != len(y) || len(x) != len(z.mu) {
		return 0
	}
	var dot, nx, ny, d2 float64
	for k := range x {
		a := (float64(x[k]) - z.mu[k]) / z.sd[k]
		b := (float64(y[k]) - z.mu[k]) / z.sd[k]
		dot += a * b
		nx += a * a
		ny += b * b
		d2 += (a - b) * (a - b)
	}
	if s.Par.Kernel == "rbf" {
		return math.Exp(-d2 / (2 * s.Par.H * s.Par.H * float64(len(x))))
	}
	if nx == 0 || ny == 0 {
		return 0
	}
	return dot / math.Sqrt(nx*ny)
}

// simAction compares action vectors already scaled to about [0, 1].
func simAction(a, b []float32) float64 {
	if len(a) != len(b) || len(a) == 0 {
		return 0
	}
	d := 0.0
	for k := range a {
		x := float64(a[k] - b[k])
		d += x * x
	}
	return math.Max(0, 1-math.Sqrt(d/float64(len(a))))
}

type hit struct {
	i      int
	sim, p float64
}

type look struct {
	s     *State
	z     map[int]zstat
	cache map[int][]hit       // retrievals keyed by successor index
	vals  map[[2]int][4]float64 // value(i, depth)
	root  []hit               // state-only neighbours of the current state
	rootX []float32
	gamma int
	depth int
	force bool // compute f_mem even when its weight is 0 (to score predictions)
}

func (s *State) newLook() *look {
	return &look{s: s, z: map[int]zstat{}, cache: map[int][]hit{}, vals: map[[2]int][4]float64{},
		gamma: max(1, s.C.P.Gamma), depth: max(1, s.C.P.L)}
}

// retrieve returns the k memories of phase ph most similar in state to x,
// with branch probabilities from state similarity only (plan.md §5, changes.md).
func (l *look) retrieve(ph int, x []float32, k int) []hit {
	s, par := l.s, l.s.Par
	z := s.zFor(ph, l.z)
	// Only memories from about the same point in the month (changes.md): a
	// memory's return runs to month end, so day-3 and day-25 states are not
	// comparable however similar the rest of the state is.
	days := float64(max(1, s.V.Settings.Days))
	var hs []hit
	for i, e := range s.bank() {
		if e.Ph == ph && len(e.X) > 1 && len(x) > 1 && math.Abs(float64(e.X[1]-x[1]))*days <= par.DayWin+0.5 {
			hs = append(hs, hit{i: i, sim: s.simState(x, e.X, z)})
		}
	}
	sort.Slice(hs, func(i, j int) bool { return hs[i].sim > hs[j].sim })
	if len(hs) > k {
		hs = hs[:k]
	}
	tot := 0.0
	for k := range hs {
		w := float64(s.Bank[hs[k].i].W)
		if par.ProbMode == "normalised" {
			hs[k].p = w * math.Max(0, hs[k].sim)
		} else {
			hs[k].p = w * math.Exp(hs[k].sim/par.Tau)
		}
		tot += hs[k].p
	}
	for k := range hs {
		if tot > 0 {
			hs[k].p /= tot
		}
	}
	return hs
}

// value is the expected future gain [self food, self mind, avg food, avg mind] from memory i.
func (l *look) value(i, d int) [4]float64 {
	if v, ok := l.vals[[2]int{i, d}]; ok {
		return v
	}
	s := l.s
	e := s.Bank[i]
	var out [4]float64
	switch {
	case d < l.depth && e.Nx >= 0 && e.Nx < len(s.Bank) && s.Bank[e.Nx].Mo == e.Mo:
		succ := s.Bank[e.Nx]
		kids, ok := l.cache[e.Nx]
		if !ok {
			kids = l.retrieve(succ.Ph, succ.X, l.gamma)
			l.cache[e.Nx] = kids
		}
		if len(kids) > 0 {
			for k := range out {
				out[k] = float64(succ.Cum[k] - e.Cum[k])
			}
			for _, h := range kids {
				c := l.value(h.i, d+1)
				for k := range out {
					out[k] += h.p * c[k]
				}
			}
			break
		}
		fallthrough
	default:
		if e.HasG {
			out = [4]float64{float64(e.G[0]), float64(e.G[1]), float64(e.G[2]), float64(e.G[3])}
		} else {
			a := e.Aux
			// No pool information is stored with a memory: assume half the relief
			// a plot needs is available (as before the relief-pool model).
			tq, nn := float64(a[axTrade]), float64(a[axN])
			f, m, _ := s.gModel(float64(a[axS]), float64(a[axCap]), nn, float64(a[axDrem]), float64(a[axFood]), float64(a[axBody]), float64(a[axRegen]), tq, 0.5*nn, 0, 1, -1, 0)
			af, am, _ := s.gModel(float64(a[axS]), float64(a[axCap]), nn, float64(a[axDrem]), float64(a[axAvgFood]), float64(a[axAvgBody]), float64(a[axRegen]), tq, 0.5*nn, 0, 1, -1, 0)
			out = [4]float64{f, m, af, am}
		}
	}
	l.vals[[2]int{i, d}] = out
	return out
}

// fmem is the memory estimate of future gains for state x and action a, and
// the support from similar memories. Every candidate action is judged against
// the same state neighbours; within them, memories whose action resembles a
// count more ("local" mode). In "level" mode the action is ignored.
func (l *look) fmem(ph int, x, a []float32) ([4]float64, float64) {
	par := l.s.Par
	if l.root == nil || &l.rootX[0] != &x[0] {
		l.root, l.rootX = l.retrieve(ph, x, max(l.gamma, par.KRoot)), x
	}
	var out [4]float64
	if len(l.root) == 0 {
		return out, 0
	}
	days := float64(max(1, l.s.V.Settings.Days))
	dNow := float64(x[1]) * days
	u := make([]float64, len(l.root))
	tot, ptot, mass, nA := 0.0, 0.0, 0.0, 0.0
	for k, h := range l.root {
		u[k] = h.p
		if par.MemMode == "local" && a != nil {
			d := 1 - simAction(a, l.s.Bank[h.i].A)
			kern := math.Exp(-d * d / (2 * par.HA * par.HA))
			u[k] *= kern
			nA += kern
		}
		tot += u[k]
		ptot += h.p
		if k < l.gamma {
			mass += math.Max(0, h.sim) * float64(l.s.Bank[h.i].W)
		}
	}
	if ptot <= 0 {
		return out, 0
	}
	// Shrinkage (changes.md): the action-local mean rests on the nA memories
	// that took a similar action; with few of them it is mostly noise, so it
	// is blended towards the state-only mean, which is the same for every
	// candidate action and cancels when candidates are compared.
	lam := 1.0
	if par.MemMode == "local" && a != nil {
		lam = nA / (nA + par.NA)
	}
	if tot <= 0 {
		lam = 0
	}
	for k, h := range l.root {
		c := l.value(h.i, 1)
		// Rescale the memory's return to our remaining days.
		dI := float64(l.s.Bank[h.i].X[1]) * days
		r := (dNow + 1) / (dI + 1)
		wk := (1 - lam) * h.p / ptot
		if lam > 0 {
			wk += lam * u[k] / tot
		}
		for j := range out {
			out[j] += wk * r * c[j]
		}
	}
	return out, mass / (mass + par.Kappa)
}

// wAcc is the accuracy weight for memory in phase ph (plan.md fix 2, changes.md):
// MSE_model / (MSE_model + MSE_memory) from this run's scored predictions,
// shrunk towards 0 until N0 predictions have been scored.
func (s *State) wAcc(ph int) float64 {
	if ph < 0 || ph > 6 {
		return 0
	}
	a := s.C.Acc[ph]
	if a[0] == 0 {
		return 0
	}
	// The error ratio uses the decayed sums (recent months count most); the
	// confidence term uses every prediction scored so far, which decay must not shrink.
	n := s.C.AccN[ph]
	return a[3] / math.Max(1e-9, a[3]+a[4]) * n / (n + s.Par.N0)
}

// ---- Bank maintenance ----

// record queues today's memory for this phase; it joins the bank at close.
func (s *State) record(x []float32, aux [auxN]float32, cum [4]float32, a []float32, pred [4]float32) {
	ph := phaseCode(s.V.Phase)
	if ph < 1 {
		return
	}
	pend := decodeEntries(s.C.Pend)
	pend = append(pend, Entry{Ph: ph, Day: s.V.AbsoluteDay, Mo: s.V.Month, W: 1, Nx: -1, Cum: cum, Aux: aux, P: pred, X: x, A: a})
	s.C.Pend = encodeEntries(pend)
}

// commitDay moves today's memories into the bank, links successors and prunes.
func (s *State) commitDay() {
	pend := decodeEntries(s.C.Pend)
	s.C.Pend = nil
	if len(pend) == 0 {
		return
	}
	bank := s.bank()
	base := len(bank)
	if s.C.LastI >= 0 && s.C.LastI < base && bank[s.C.LastI].Mo == s.V.Month {
		bank[s.C.LastI].Nx = base
	}
	for k := range pend {
		pend[k].O = s.othersSummary(pend[k].Ph)
		if k+1 < len(pend) {
			pend[k].Nx = base + k + 1
		}
	}
	s.Bank = append(bank, pend...)
	s.C.LastI = len(s.Bank) - 1
	s.bankCh = true
	if len(s.Bank) > s.Par.CM {
		s.prune()
	}
}

// predict is what we expect our weighted return to the meteor to be now:
// from the rules model, from memory, and a naive extrapolation (instrumentation).
func (s *State) predict(l *look, x, a []float32) [4]float32 {
	l.force = true
	e := s.eval(l, s.baseOpts(), x, a)
	l.force = false
	me := s.rec(s.Self)
	tu := s.gFood(s.Self)*me.TUf + s.gMind(s.Self)*me.TUm
	days := float64(s.V.Settings.Days - s.V.Day + 1)
	naive := tu / float64(max(1, s.V.Day-1)) * days
	return [4]float32{float32(e.gMod), float32(e.gMem), float32(naive), float32(e.w)}
}

// fillReturns sets G = (cumulative at month end) − Cum for this month's
// memories and scores the predictions made at the time against it.
func (s *State) fillReturns() {
	// Fade earlier months before scoring this one, once per month, so wAcc
	// follows memory's recent accuracy rather than the whole run's.
	if s.C.AccMo != s.V.Month {
		for ph := range s.C.Acc {
			for k := range s.C.Acc[ph] {
				s.C.Acc[ph][k] *= s.Par.AccDecay
			}
		}
		s.C.AccMo = s.V.Month
	}
	end := s.cum()
	gf, gm := s.gFood(s.Self), s.gMind(s.Self)
	for i := range s.bank() {
		e := &s.Bank[i]
		if e.Mo == s.V.Month && !e.HasG && e.W == 1 {
			for k := range e.G {
				e.G[k] = end[k] - e.Cum[k]
			}
			e.HasG = true
			if e.Ph < 0 || e.Ph > 6 {
				continue
			}
			act := gf*float64(e.G[0]) + gm*float64(e.G[1])
			mod, mem, nv, w := float64(e.P[0]), float64(e.P[1]), float64(e.P[2]), float64(e.P[3])
			bl := w*mem + (1-w)*mod
			a := &s.C.Acc[e.Ph]
			a[0]++
			s.C.AccN[e.Ph]++
			a[1] += act
			a[2] += act * act
			a[3] += (mod - act) * (mod - act)
			a[4] += (mem - act) * (mem - act)
			a[5] += (nv - act) * (nv - act)
			a[6] += (bl - act) * (bl - act)
			a[7] += w
			mo := s.moRow()
			mo[3]++
			mo[4] += (mod - act) * (mod - act)
			mo[5] += (mem - act) * (mem - act)
			mo[6] += act
			mo[7] += act * act
		}
	}
	s.C.LastI = -1
	s.bankCh = true
}

// prune runs K-means within each phase and replaces the share of memories
// closest to each centroid with one weighted centroid memory (plan.md §4.4).
func (s *State) prune() {
	bank := s.Bank
	byPh := map[int][]int{}
	for i, e := range bank {
		byPh[e.Ph] = append(byPh[e.Ph], i)
	}
	drop := make([]bool, len(bank))
	var added []Entry
	zc := map[int]zstat{}
	for ph, idx := range byPh {
		k := max(1, s.Par.KM*len(idx)/len(bank))
		z := s.zFor(ph, zc)
		dist := func(a, b []float32) float64 {
			if len(a) != len(b) || len(a) != len(z.mu) {
				return math.Inf(1)
			}
			d := 0.0
			for j := range a {
				x := float64(a[j]-b[j]) / z.sd[j]
				d += x * x
			}
			return d
		}
		cent := make([][]float32, k)
		for c := range cent {
			cent[c] = append([]float32(nil), bank[idx[c*len(idx)/k]].X...)
		}
		assign := make([]int, len(idx))
		for it := 0; it < 6; it++ {
			for j, i := range idx {
				best := math.Inf(1)
				for c := range cent {
					if d := dist(bank[i].X, cent[c]); d < best {
						best, assign[j] = d, c
					}
				}
			}
			for c := range cent {
				var sum []float64
				cnt := 0.0
				for j, i := range idx {
					if assign[j] != c || len(bank[i].X) != len(cent[c]) {
						continue
					}
					if sum == nil {
						sum = make([]float64, len(bank[i].X))
					}
					for t, x := range bank[i].X {
						sum[t] += float64(x)
					}
					cnt++
				}
				for t := range sum {
					cent[c][t] = float32(sum[t] / cnt)
				}
			}
		}
		for c := range cent {
			var mem []int
			for j, i := range idx {
				if assign[j] == c {
					mem = append(mem, i)
				}
			}
			sort.Slice(mem, func(a, b int) bool { return dist(bank[mem[a]].X, cent[c]) < dist(bank[mem[b]].X, cent[c]) })
			nd := int(s.Par.RhoPrun * float64(len(mem)))
			if nd < 2 {
				continue
			}
			added = append(added, mergeEntries(bank, mem[:nd]))
			for _, i := range mem[:nd] {
				drop[i] = true
			}
		}
	}
	remap := make([]int, len(bank))
	var out []Entry
	for i, e := range bank {
		if drop[i] {
			remap[i] = -1
			continue
		}
		remap[i] = len(out)
		out = append(out, e)
	}
	for i := range out {
		if out[i].Nx >= 0 {
			out[i].Nx = remap[out[i].Nx]
		}
	}
	if s.C.LastI >= 0 {
		s.C.LastI = remap[s.C.LastI]
	}
	s.Bank = append(out, added...)
	s.bankCh = true
}

func mergeEntries(bank []Entry, idx []int) Entry {
	first := bank[idx[0]]
	e := Entry{Ph: first.Ph, Mo: -1, Nx: -1, HasG: true}
	mean := func(get func(Entry) []float32) []float32 {
		ref := get(first)
		out := make([]float32, len(ref))
		var w float32
		for _, i := range idx {
			v := get(bank[i])
			if len(v) != len(ref) {
				continue
			}
			for t := range v {
				out[t] += bank[i].W * v[t]
			}
			w += bank[i].W
		}
		for t := range out {
			out[t] /= w
		}
		return out
	}
	e.X = mean(func(x Entry) []float32 { return x.X })
	e.A = mean(func(x Entry) []float32 { return x.A })
	e.O = mean(func(x Entry) []float32 { return x.O })
	copy(e.Cum[:], mean(func(x Entry) []float32 { return x.Cum[:] }))
	copy(e.Aux[:], mean(func(x Entry) []float32 { return x.Aux[:] }))
	copy(e.G[:], mean(func(x Entry) []float32 { return x.G[:] }))
	day := 0
	for _, i := range idx {
		e.W += bank[i].W
		e.HasG = e.HasG && bank[i].HasG
		day += bank[i].Day
	}
	e.Day = day / len(idx)
	return e
}
