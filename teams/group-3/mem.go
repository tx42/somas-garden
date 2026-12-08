package main

import (
	"encoding/json"
	"math"
	"slices"
)

// Private memory is {"c": core, "b": bank}. The bank is packed float32 binary
// (JSON encodes []byte as base64) and is decoded only by phases that use it.

const memVersion = 8

// AgentRec is what we know about one agent (including ourselves).
type AgentRec struct {
	Seen  bool    `json:"s,omitempty"`
	Plot  int     `json:"p"`
	Alive bool    `json:"a,omitempty"`
	Food  float64 `json:"f,omitempty"`
	Body  float64 `json:"b,omitempty"`
	Mind  float64 `json:"m,omitempty"`
	TUf   float64 `json:"tf,omitempty"` // this month: carrots eaten above need
	TUm   float64 `json:"tm,omitempty"` // this month: mind spent thinking
	D0f   float64 `json:"d0f,omitempty"`
	D0m   float64 `json:"d0m,omitempty"` // TU at the start of today
	ReqR  float64 `json:"rr,omitempty"`  // EMA(request / T) = ĝ_food
	Req   float64 `json:"rq,omitempty"`  // EMA(request)
	ReqV  float64 `json:"rv,omitempty"`  // EMA((request − EMA)²)
	Recv  float64 `json:"rc,omitempty"`  // EMA(received)
	ThkR  float64 `json:"th,omitempty"`  // EMA(think / available mind)
	EatR  float64 `json:"er,omitempty"`  // EMA(eaten / food held)
	DonR  float64 `json:"dr,omitempty"`  // EMA(given away / food held)
	Tok   float64 `json:"tk,omitempty"`  // EMA(tokens spent / grant)
	PolM  float64 `json:"pm,omitempty"`  // political mind spent today
	Out   float64 `json:"o,omitempty"`   // decayed carrots given away
	In    float64 `json:"i,omitempty"`   // decayed carrots kept
	Bal   float64 `json:"bl,omitempty"`  // ledger: > 0 means they owe us
	ToUs  float64 `json:"tu,omitempty"`
	FromU float64 `json:"fu,omitempty"`
	Late  float64 `json:"lt,omitempty"`
	GTd   float64 `json:"gt,omitempty"` // carrots we gave them today
	RTd   float64 `json:"rt,omitempty"` // carrots they gave us today
	Same  float64 `json:"sm,omitempty"`
	Shrd  float64 `json:"sh,omitempty"` // shared ballots
	Sanc  float64 `json:"sc,omitempty"` // decayed sanctions against them
	Brch  float64 `json:"br,omitempty"` // decayed quota breaches
	Pred  float64 `json:"pr,omitempty"` // predicted score gain today
	HasP  bool    `json:"hp,omitempty"`
	EAbs  float64 `json:"ea,omitempty"` // EMA |prediction error|
	ASz   float64 `json:"as,omitempty"` // EMA |actual gain|
	ESgn  float64 `json:"es,omitempty"` // EMA signed error (sympathy)
	TkD   float64 `json:"kd,omitempty"` // tokens spent today
	LEx   float64 `json:"lx,omitempty"` // excess of their last quota breach
	ReqD  float64 `json:"qd,omitempty"` // requested today
	RcvD  float64 `json:"cd,omitempty"` // received today
	EatD  float64 `json:"ed,omitempty"` // eaten today
	ThkD  float64 `json:"hd,omitempty"` // thought today
	DonD  float64 `json:"nd,omitempty"` // given away today
}

// PlotRec is what we track about a plot.
type PlotRec struct {
	S       float64 `json:"s,omitempty"`  // last stock seen
	Trend   float64 `json:"tr,omitempty"` // EMA(ΔS / Cap)
	AvgS    float64 `json:"av,omitempty"` // EMA(S / Cap)
	TH      float64 `json:"th,omitempty"` // harvest target T at harvest time
	Trade   int     `json:"t"`
	TSince  int     `json:"ts,omitempty"`
	Just    int     `json:"j"`
	JSince  int     `json:"js,omitempty"`
	TDel    float64 `json:"td,omitempty"` // EMA carrots/day Trade sent to residents, current holder
	TDelP   float64 `json:"tp,omitempty"` // the same, previous holders
	Relief  float64 `json:"rl,omitempty"` // blight relief received during this Trade term
	Mot     float64 `json:"mo,omitempty"` // EMA motions per resident per day
	Pass    float64 `json:"pa,omitempty"` // EMA pass rate
	Inter   float64 `json:"in,omitempty"` // EMA net carrots in from other plots
	Yes     float64 `json:"ye,omitempty"` // EMA Yes voters on founding ballots
	SFine   float64 `json:"sf,omitempty"` // Justice: sanctions harsher than a warning on breaches ≤ 1
	SAll    float64 `json:"sa,omitempty"` // Justice: all sanctions this term
	Breach  float64 `json:"bc,omitempty"` // EMA breaches per resident per day
	Blights float64 `json:"bg,omitempty"` // blights seen
	// Running totals for today, folded into the EMAs at close.
	TDay float64 `json:"tdy,omitempty"` // Trade carrots to residents
	IDay float64 `json:"idy,omitempty"` // net carrots in from other plots
	BDay float64 `json:"bdy,omitempty"` // breaches
	DDay float64 `json:"ddy,omitempty"` // carrots donated by residents
	TDon float64 `json:"tdn,omitempty"` // carrots donated to the Trade holder today
	DonE float64 `json:"dne,omitempty"` // EMA of daily donations to the Trade holder
}

// SelfRec holds facts about us that are not per-agent.
type SelfRec struct {
	QBot   float64 `json:"qb,omitempty"` // EMA: in the bottom 10% of the queue
	Sanc   float64 `json:"sc,omitempty"` // decayed sanctions against us
	Prop   float64 `json:"pp,omitempty"` // EMA proposals we sponsored
	Pass   float64 `json:"ps,omitempty"` // EMA pass rate of our proposals
	LastP  int     `json:"lp,omitempty"` // day we last proposed
	Gate   float64 `json:"gt,omitempty"`
	Found  float64 `json:"fd,omitempty"` // modelled value of founding today
	InsX   float64 `json:"ix,omitempty"` // carrots harvested today to pay into the relief pool
	Pool   float64 `json:"pl,omitempty"` // as Trade holder: donations held in trust for relief
}

// Core is the part of memory decoded on every call.
type Core struct {
	Ver   int          `json:"v"`
	P     Personality  `json:"p"`
	LE    int          `json:"le"` // last ingested event ID
	Ag    []AgentRec   `json:"-"`
	AgB   []byte       `json:"ag"` // Ag packed as float32 (see packAg)
	Pl    []PlotRec    `json:"pl"`
	Me    SelfRec      `json:"me"`
	Done  []string     `json:"dn,omitempty"` // ballots already ingested this month
	Pend  []byte       `json:"pe,omitempty"` // today's bank entries
	LastI int          `json:"li"`           // bank index of the last entry before today, or −1
	Day   int          `json:"dy"`           // absolute day of the last close
	Log   [][5]float32 `json:"lg,omitempty"` // daily: day, empathy, sympathy, w_root, mean CS
	WSum  float64      `json:"ws,omitempty"` // today's sum of w_root
	WN    float64      `json:"wn,omitempty"`
	// Crowd history for placement (audit Round 20): EMA of residents per unit of
	// capacity on plots of each weather, once everyone has settled.
	Dens  [3]float64 `json:"dns,omitempty"`
	DensC [3]float64 `json:"dnc,omitempty"` // months observed, per weather
	DensD int        `json:"dnd,omitempty"` // absolute day of the last observation
	// Instrumentation per phase code (0–6).
	Ins [7][4]float64 `json:"is"` // decisions, Σ w_root, decisions with w_root > 0.05, choices memory changed
	Acc [7][8]float64 `json:"ac"` // n, Σact, Σact², Σ(model−act)², Σ(mem−act)², Σ(naive−act)², Σ(blend−act)², Σ w
	// Month whose end last decayed Acc by AccDecay, and the undecayed count of
	// scored predictions per phase, which sets wAcc's n/(n+N0) confidence.
	AccMo int        `json:"am,omitempty"`
	AccN  [7]float64 `json:"an"`
	// Per month: decisions, Σ w_root, choices memory changed, scored predictions,
	// Σ(model−act)², Σ(mem−act)², Σact, Σact².
	Mo [][8]float64 `json:"mo,omitempty"`
}

func (s *State) moRow() *[8]float64 {
	m := max(1, s.V.Month)
	for len(s.C.Mo) < m {
		s.C.Mo = append(s.C.Mo, [8]float64{})
	}
	return &s.C.Mo[m-1]
}

// slots lists AgentRec's numeric fields in their packed order.
func (r *AgentRec) slots() []*float64 {
	return []*float64{&r.Food, &r.Body, &r.Mind, &r.TUf, &r.TUm, &r.D0f, &r.D0m, &r.ReqR, &r.Req, &r.ReqV,
		&r.Recv, &r.ThkR, &r.EatR, &r.DonR, &r.Tok, &r.PolM, &r.Out, &r.In, &r.Bal, &r.ToUs, &r.FromU,
		&r.Late, &r.GTd, &r.RTd, &r.Same, &r.Shrd, &r.Sanc, &r.Brch, &r.Pred, &r.EAbs, &r.ASz, &r.ESgn,
		&r.TkD, &r.LEx, &r.ReqD, &r.RcvD, &r.EatD, &r.ThkD, &r.DonD}
}

const agSlots = 39 + 2 // numeric fields, plot, flags

func packAg(ag []AgentRec) []byte {
	f := make([]float32, 0, len(ag)*agSlots)
	for i := range ag {
		r := &ag[i]
		flags := b2f(r.Seen) + 2*b2f(r.Alive) + 4*b2f(r.HasP)
		f = append(f, float32(r.Plot), float32(flags))
		for _, p := range r.slots() {
			f = append(f, float32(*p))
		}
	}
	return f32bytes(f)
}

func unpackAg(b []byte) []AgentRec {
	f := bytesf32(b)
	ag := make([]AgentRec, len(f)/agSlots)
	for i := range ag {
		row := f[i*agSlots : (i+1)*agSlots]
		r := &ag[i]
		r.Plot = int(row[0])
		fl := int(row[1])
		r.Seen, r.Alive, r.HasP = fl&1 != 0, fl&2 != 0, fl&4 != 0
		for k, p := range r.slots() {
			*p = float64(row[2+k])
		}
	}
	return ag
}

func f32bytes(f []float32) []byte {
	out := make([]byte, 4*len(f))
	for i, x := range f {
		u := math.Float32bits(x)
		out[4*i], out[4*i+1], out[4*i+2], out[4*i+3] = byte(u), byte(u>>8), byte(u>>16), byte(u>>24)
	}
	return out
}

func bytesf32(raw []byte) []float32 {
	n := len(raw) / 4
	f := make([]float32, n)
	for i := 0; i < n; i++ {
		f[i] = math.Float32frombits(uint32(raw[4*i]) | uint32(raw[4*i+1])<<8 | uint32(raw[4*i+2])<<16 | uint32(raw[4*i+3])<<24)
	}
	return f
}

type memJSON struct {
	C json.RawMessage `json:"c,omitempty"`
	B json.RawMessage `json:"b,omitempty"`
}

// Entry is one memory: the state, our action, and what followed.
type Entry struct {
	Ph, Day, Mo int
	W           float32
	Nx          int
	HasG        bool
	G, Cum      [4]float32 // self food, self mind, plot-average food, plot-average mind
	Aux         [auxN]float32
	P           [4]float32 // predicted weighted return to meteor: model, memory, naive, w_root
	X, A, O     []float32
}

// Aux holds raw values that V needs at a leaf.
const (
	axS = iota
	axCap
	axN
	axDrem
	axFood
	axBody
	axRegen
	axTrade
	axAvgFood
	axAvgBody
	auxN
)

func phaseCode(p string) int {
	switch p {
	case "placement":
		return 0
	case "harvest_order":
		return 1
	case "harvest":
		return 2
	case "proposals":
		return 3
	case "voting":
		return 4
	case "transfers":
		return 5
	case "eating":
		return 6
	}
	return -1
}

func encodeEntries(es []Entry) []byte {
	var f []float32
	b := func(x bool) float32 {
		if x {
			return 1
		}
		return 0
	}
	for _, e := range es {
		f = append(f, float32(e.Ph), float32(e.Day), float32(e.Mo), e.W, float32(e.Nx), b(e.HasG))
		f = append(f, e.G[:]...)
		f = append(f, e.Cum[:]...)
		f = append(f, e.Aux[:]...)
		f = append(f, e.P[:]...)
		for _, v := range [][]float32{e.X, e.A, e.O} {
			f = append(f, float32(len(v)))
			f = append(f, v...)
		}
	}
	return f32bytes(f)
}

func decodeEntries(raw []byte) []Entry {
	f := bytesf32(raw)
	n := len(f)
	var es []Entry
	i := 0
	take := func(k int) []float32 {
		if i+k > n {
			i = n
			return nil
		}
		s := f[i : i+k : i+k]
		i += k
		return s
	}
	for i < n {
		h := take(6)
		if h == nil {
			break
		}
		e := Entry{Ph: int(h[0]), Day: int(h[1]), Mo: int(h[2]), W: h[3], Nx: int(h[4]), HasG: h[5] != 0}
		copy(e.G[:], take(4))
		copy(e.Cum[:], take(4))
		copy(e.Aux[:], take(auxN))
		copy(e.P[:], take(4))
		vs := make([][]float32, 3)
		for k := range vs {
			l := take(1)
			if l == nil {
				break
			}
			vs[k] = append([]float32(nil), take(int(l[0]))...)
		}
		e.X, e.A, e.O = vs[0], vs[1], vs[2]
		es = append(es, e)
	}
	return es
}

// State is everything one call works with.
type State struct {
	V      View
	C      Core
	Bank   []Entry
	bankOK bool   // bank decoded
	bankCh bool            // bank changed
	rawB   json.RawMessage // bank JSON exactly as loaded
	Par    Params
	Self   int
	rnd    func() float64
}

func loadState(v View) *State {
	s := &State{V: v, Par: defaultParams(), Self: v.Self.ID}
	var m memJSON
	if len(v.Memory) > 0 && json.Unmarshal(v.Memory, &m) == nil {
		if len(m.C) > 0 && json.Unmarshal(m.C, &s.C) == nil && s.C.Ver == memVersion {
			s.C.Ag, s.C.AgB = unpackAg(s.C.AgB), nil
			s.rawB = m.B
			return s
		}
	}
	s.C = Core{Ver: memVersion, LastI: -1}
	return s
}

func (s *State) bank() []Entry {
	if !s.bankOK {
		var raw []byte
		if len(s.rawB) > 0 {
			_ = json.Unmarshal(s.rawB, &raw)
		}
		s.Bank, s.bankOK = decodeEntries(raw), true
	}
	return s.Bank
}

func (s *State) save() json.RawMessage {
	s.C.AgB = packAg(s.C.Ag)
	c, _ := json.Marshal(s.C)
	s.C.AgB = nil
	bj := s.rawB
	if s.bankCh {
		bj, _ = json.Marshal(encodeEntries(s.Bank))
	}
	out, _ := json.Marshal(memJSON{C: c, B: bj})
	return out
}

// rec returns the record for agent id, growing the table as needed.
func (s *State) rec(id int) *AgentRec {
	for id >= len(s.C.Ag) {
		// Until observed, an agent is assumed alive with a full body.
		s.C.Ag = append(s.C.Ag, AgentRec{Plot: -1, Alive: true, Body: s.V.Settings.BodyCapacity, Mind: s.V.Settings.StartingMind})
	}
	return &s.C.Ag[id]
}

func (s *State) plotRec(id int) *PlotRec {
	for id >= len(s.C.Pl) {
		s.C.Pl = append(s.C.Pl, PlotRec{Trade: -1, Just: -1})
	}
	return &s.C.Pl[id]
}

func clamp(x, lo, hi float64) float64 { return math.Max(lo, math.Min(hi, x)) }
func sigmoid(x float64) float64       { return 1 / (1 + math.Exp(-x)) }
func ema(old, x, lam float64) float64 { return lam*old + (1-lam)*x }

// emaS is an EMA seeded with its first observation (an unset value is 0).
func emaS(old, x, lam float64) float64 {
	if old == 0 {
		return x
	}
	return ema(old, x, lam)
}
func b2f(b bool) float64 {
	if b {
		return 1
	}
	return 0
}

// stats7 returns mean, sd, min, q25, median, q75, max.
func stats7(xs []float64) []float64 {
	if len(xs) == 0 {
		return make([]float64, 7)
	}
	s := append([]float64(nil), xs...)
	slices.Sort(s)
	mean := 0.0
	for _, x := range s {
		mean += x
	}
	mean /= float64(len(s))
	vr := 0.0
	for _, x := range s {
		vr += (x - mean) * (x - mean)
	}
	q := func(p float64) float64 { return s[int(p*float64(len(s)-1)+0.5)] }
	return []float64{mean, math.Sqrt(vr / float64(len(s))), s[0], q(.25), q(.5), q(.75), s[len(s)-1]}
}
