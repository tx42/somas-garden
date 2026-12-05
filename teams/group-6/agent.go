//go:build agent

// somas:api=9
//
// Team strategy for the Amoeboids society game, version 0.
//
// Every copy of this file runs alone: no messages, no shared memory. The copies
// still act as one team because each derives its role from the same public
// record with the same deterministic rules. The priorities, in order:
//
//  1. Stay alive. Eat every day, keep two spare meals, never return an empty
//     decision in the eating phase.
//  2. Keep the relief network working. Found a government on day one, seat a
//     Trade representative on day two, fill its store, and when plots are
//     blighted split the representatives between them so none is left out.
//  3. Harvest what the field regrows and no more, including the regrowth that
//     other residents leave unclaimed.
//  4. Spend every remaining point of mind on thinking.
//
// Individuals that follow these rules are called planners. A planner ends its
// daily think amount in fixed digits (see familyMark), which costs under a
// hundredth of a point and lets planners of any team recognise each other.
// They elect one of themselves to Trade and divide relief by one shared plan;
// everyone else is assumed to behave like the built-in teams.
//
// Each individual also carries six traits between 0 and 1, drawn once around
// its team's profile. Collectivism, altruism and xenophobia set how much of
// the costly, voluntary part of the strategy it does; authority, progressive
// and decisive shape its votes and motions, starting from what the strategy
// above would do. A team whose profile sets Learn also remembers how it fared.
//
// The planner profile, quoted in the profile block, reproduces the strategy
// described above exactly. The default profile spreads every trait across the
// team's individuals.
package main

import (
	"encoding/json"
	"math"
	"sort"
)

// ---- somas:profile-begin ----------------------------------------------------
// The only block to edit per team. A team is a mix of archetypes; Share sets the
// proportion of the team's copies, and each individual draws its own traits from
// a normal distribution (standard deviation SD) around the archetype's Mean.
//
//	Authority     0 egalitarian   .. 1 authoritarian
//	Xenophobia    0 xenophile     .. 1 xenophobe
//	Decisive      0 hesitant      .. 1 decisive
//	Progressive   0 conservative  .. 1 progressive
//	Altruism      0 selfish       .. 1 altruistic
//	Collectivism  0 individualist .. 1 collectivist
//
// The default is a team of individuals who differ: with a wide SD each trait
// runs from near 0 in some members to 1 in others. The means lean to the
// cooperative side, because what the team earns for everyone comes from the
// members who fund a government and relieve other plots. The team acts on the
// public record of the last two days alone: it learns nothing (Learn 0; 1 is
// full weight).
//
// The planner is the strategy as it was before it had traits, every member
// alike. To play it, put this line in place of the one below:
//
//	{Name: "planner", Share: 1, SD: 0, Mean: Traits{Authority: 0.5, Xenophobia: 0, Decisive: 1, Progressive: 0.5, Altruism: 1, Collectivism: 1}},
func config() Config {
	return Config{
		CastNo: false,
		Learn:  0,
		Pop: []Archetype{
			{Name: "varied", Share: 1, SD: 0.3, Mean: Traits{Authority: 0.5, Xenophobia: 0.25, Decisive: 0.7, Progressive: 0.5, Altruism: 0.7, Collectivism: 0.75}},
		},
	}
}

// ---- somas:profile-end ------------------------------------------------------

func Decide(v View) Action { return decide(v, config()) }

type Traits struct {
	Authority    float64 `json:"authority"`
	Xenophobia   float64 `json:"xenophobia"`
	Decisive     float64 `json:"decisive"`
	Progressive  float64 `json:"progressive"`
	Altruism     float64 `json:"altruism"`
	Collectivism float64 `json:"collectivism"`
}

type Archetype struct {
	Name  string  `json:"name"`
	Share float64 `json:"share"`
	SD    float64 `json:"sd"`
	Mean  Traits  `json:"mean"`
}

type Config struct {
	CastNo bool        `json:"castNo"` // from the game this model was written for; a vote against is always cast here
	Learn  float64     `json:"learn"`  // weight of remembered experience against one unit of interest; 0 learns nothing
	Pop    []Archetype `json:"pop"`
}

const (
	slackShare    = 0.85   // share of the unclaimed sustainable harvest that we take
	repFillTarget = 0.9    // Trade store we help fill, as a fraction of its capacity
	defendHorizon = 5      // days until the field fails at or below which we stockpile
	overdraw      = 1.1    // demand, as a multiple of the full field's regrowth, that marks a field as lost
	reserveMeals  = 2      // meals a member keeps in store so it can stop harvesting while a field recovers
	seedingDays   = 4      // opening days in which members save for the Trade store
	contestDays   = 3      // last day on which we still try to replace another team's representative
	maxAttempts   = 3      // failed motions of one kind before we stop paying for more
	planLimit     = 200000 // relief plans tried exhaustively before a greedy plan is used
	golden        = 0.6180339887498949
	restraintA    = 0.6  // weight of altruism in how far a member gives way over the field
	restraintC    = 0.4  // weight of collectivism in the same
	pledgeFloor   = 0.2  // collectivism at or below which a member pledges nothing towards founding
	pledgeSpan    = 0.6  // collectivism above the floor at which it pledges its whole part
	wIdeology     = 0.7  // weight of a rule's fit with my leaning on authority, against my interest in it
	wNovelty      = 0.8  // pull of a change of rules on a progressive, and its drag on a conservative
	steep         = 5.0  // how surely a member of middling decisiveness votes its mind
	stakeFound    = 2.0  // weight of the planner's verdict on founding a government,
	stakeOffice   = 1.5  // on the Trade seat and on the government's survival,
	stakeJustice  = 1.0  // on the Justice seat,
	stakeQuota    = 0.5  // on a harvest quota,
	stakeRule     = 0.0  // and none on any other rule
	trialDays     = 4    // days a new state of the rules is lived under before it is judged
	deadZone      = 0.25 // change in a day's score below which a trial teaches nothing
	lessonKept    = 0.85 // share of what was learned that outlasts a month
	excluded      = 0.6  // what being excluded under a state takes off my support for it
	moveOdds      = 0.5  // chance that a member whose field ran out settles elsewhere next month
)

// A think amount, in millionths of mind, that ends in the family mark was
// written by this strategy. The two digits before it hold a type code, odd and
// below typeCodes, plus typeCodes times the mark of the writer's team. IDs are
// shuffled across teams, so that mark is how teammates know each other.
const (
	familyMark  = 37
	familyMod   = 100
	typePlanner = 1 // as a Trade representative, divides relief by the shared plan
	typeInward  = 3 // as a Trade representative, sends relief only where its own team lives
	typeCodes   = 8
	teamMarks   = 12
)

// Each switch turns one mechanism off, so an experiment can measure what that
// mechanism contributes. All but the last are on in the strategy as played.
const (
	planRelief    = true // divide relief between blighted plots by the shared plan
	takeSlack     = true // harvest the sustainable surplus that other residents leave
	drawDown      = true // use up the field and the stores in a month's last two days
	standForTrade = true // put a planner forward for Trade and challenge outsiders
	calmDefence   = true // stockpile only on two days of evidence that the field is beyond saving
	yieldToOthers = true // when others take more than their part, take only what they leave of the regrowth
	weighTokens   = true // where rules are carried by tokens, spend them in proportion to conviction
	voteRules     = true // vote on motions about the plot's rules; each vote costs mind
	// As Justice, sanction breaches of the quota, and stand for the seat. Off:
	// a sanction costs mind and returns nothing to the field.
	punish = false
)

type monthNote struct {
	Month    int     `json:"m"`
	Plot     int     `json:"p"`
	Score    float64 `json:"s"`
	Excluded bool    `json:"x,omitempty"`
}

type memory struct {
	Version int         `json:"v"`
	Plot    int         `json:"plot"`
	Took    [2]int      `json:"took"`    // carrots non-planners took from my field on TookDay-1 and TookDay; -1 unknown
	TookDay int         `json:"tookDay"` // absolute day of the newer entry
	Months  []monthNote `json:"months,omitempty"`
	T       []float64   `json:"t,omitempty"`    // my traits, in the order of the Traits fields
	Arch    int         `json:"arch,omitempty"` // index of my archetype in the team's profile
	// Kept only by a team that learns. X, B, W and Bad outlast a month.
	X     map[string]*lesson `json:"x,omitempty"`   // what I have learned about each state of the rules
	B     map[string]int     `json:"b,omitempty"`   // ballots I have met on each rule
	W     map[string][]int   `json:"w,omitempty"`   // motions I have seen carried and lost, by rule and mode
	Bad   []int              `json:"bad,omitempty"` // plots whose field ran out on me
	Law   map[string]string  `json:"law,omitempty"` // the state of each rule at last nightfall
	Tr    []trial            `json:"tr,omitempty"`  // states that began lately and are still being judged
	Res   []float64          `json:"res,omitempty"` // what my last days gave beyond the weather
	Score float64            `json:"sc,omitempty"`  // my score at last nightfall
	Dry   bool               `json:"dry,omitempty"` // my field has been too bare to feed us this month
}

// lesson is what a member has learned about living under one state of the rules.
type lesson struct {
	V float64 `json:"v"` // added to its support for that state
	N int     `json:"n"` // times it has come to live under it
}

// trial is a state of the rules that began lately.
type trial struct {
	Key string  `json:"l"` // the rule
	K   string  `json:"k"` // its state
	Day int     `json:"d"` // the day it began
	Was float64 `json:"b"` // what my days gave before it
}

// home holds what the strategy reads about the plot it lives on.
type home struct {
	ID, Capacity int
	Government   bool
	Residents    []int
	Roles        map[string]int
	Rules        map[string]Rule
}

// world is one callback's working view of the observation.
type world struct {
	v      *View
	plot   *home
	need   int         // carrots a body uses each day
	index  int         // my place in the team, from my name
	team   int         // my team's mark
	mates  []int       // teammates living on my plot, ascending, me included
	n      int         // active residents on my plot
	stock  int         // carrots standing in my plot's field
	rate   float64     // overnight growth as a fraction of the standing crop
	signed map[int]int // what each individual signed with yesterday: type code and team mark
	mem    memory
	t      Traits
	r      rng     // this decision's random numbers
	learn  float64 // weight of remembered experience
}

func decide(v View, cfg Config) (a Action) {
	// A discarded eating decision means no meal and exclusion, so a failure
	// anywhere below still returns a plain survivable action.
	defer func() {
		if recover() != nil {
			a = fallback(&v)
		}
	}()
	w := newWorld(&v)
	fresh := w.born(cfg)
	a = w.act()
	if fresh && a.Memory == nil {
		// Traits drawn outside a phase that writes memory are saved at once.
		a.Memory = remember(w.mem)
	}
	return a
}

// born gives the individual its traits. On its first decision it takes the
// archetype its place in the team falls on and draws each trait around that
// mean; afterwards it reads them from memory. It reports whether they are new.
func (w *world) born(cfg Config) bool {
	m := &w.mem
	w.learn = cfg.Learn
	fresh := len(m.T) != 6
	if fresh {
		pop := cfg.Pop
		if len(pop) == 0 {
			pop = config().Pop
		}
		copies := max(1, w.v.Settings.Copies)
		u := (float64(w.index%copies) + 0.5) / float64(copies)
		total := 0.
		for _, a := range pop {
			total += math.Max(0, a.Share)
		}
		k, reach := len(pop)-1, 0.
		for i, a := range pop {
			if total > 0 {
				reach += math.Max(0, a.Share) / total
			}
			if u < reach {
				k = i
				break
			}
		}
		a := pop[k]
		r := rng{uint64(w.v.RandomSeed) ^ uint64(w.me()+1)*0x9e3779b97f4a7c15}
		m.T = make([]float64, 6)
		for i, mean := range []float64{a.Mean.Authority, a.Mean.Xenophobia, a.Mean.Decisive, a.Mean.Progressive, a.Mean.Altruism, a.Mean.Collectivism} {
			m.T[i] = math.Max(0, math.Min(1, mean+a.SD*r.gauss()))
		}
		m.Arch = k
	}
	w.t = Traits{m.T[0], m.T[1], m.T[2], m.T[3], m.T[4], m.T[5]}
	return fresh
}

// rng is a small deterministic generator (splitmix64) for the trait draw.
type rng struct{ s uint64 }

func (r *rng) next() uint64 {
	r.s += 0x9e3779b97f4a7c15
	z := r.s
	z = (z ^ (z >> 30)) * 0xbf58476d1ce4e5b9
	z = (z ^ (z >> 27)) * 0x94d049bb133111eb
	return z ^ (z >> 31)
}

func (r *rng) f() float64 { return float64(r.next()>>11) / (1 << 53) }

func (r *rng) gauss() float64 {
	return math.Sqrt(-2*math.Log(math.Max(r.f(), 1e-12))) * math.Cos(2*math.Pi*r.f())
}

func (w *world) act() Action {
	v := w.v
	if v.Phase == "placement" {
		return w.placement()
	}
	if v.Phase == "month_end" {
		return w.monthEnd()
	}
	if w.plot == nil || !v.Self.Alive {
		return Action{}
	}
	switch v.Phase {
	case "harvest_order":
		return w.ranking()
	case "harvest":
		return w.harvest()
	case "pledges":
		return w.pledge()
	case "proposals":
		return w.propose()
	case "voting":
		return w.vote()
	case "transfers":
		return w.transfer()
	case "eating":
		return w.eat()
	case "close":
		return w.closeDay()
	}
	return Action{}
}

func fallback(v *View) Action {
	need := v.Settings.DailyFood
	switch v.Phase {
	case "harvest":
		return Action{Harvest: max(0, 2*need-v.Self.Food)}
	case "eating":
		return Action{Eat: min(v.Self.Food, need), Think: v.Self.Mind}
	}
	return Action{}
}

func newWorld(v *View) *world {
	w := &world{v: v, need: max(0, v.Settings.DailyFood), r: rng{uint64(v.RandomSeed)}}
	if json.Unmarshal(v.Memory, &w.mem) != nil || w.mem.Version != 1 {
		w.mem = memory{Version: 1, Plot: -1, Took: [2]int{-1, -1}}
	}
	w.index, w.team = enrolment(v.Self.Name)
	w.rate = float64(v.Settings.DailyGrowthPercent) / 100
	if v.Self.Plot < 0 || v.Self.Plot >= len(v.Plots) {
		return w
	}
	p := &v.Plots[v.Self.Plot]
	w.plot = &home{ID: p.ID, Capacity: p.Capacity, Government: p.Government, Residents: p.Residents, Roles: p.Roles, Rules: p.Rules}
	w.n = len(p.Residents)
	if p.Stock != nil {
		w.stock = *p.Stock
	}
	for _, id := range w.plot.Residents {
		if w.mate(id) {
			w.mates = append(w.mates, id)
		}
	}
	sort.Ints(w.mates)
	// Worlds saved under the earlier growth law grow with the number of residents.
	if pc := v.Settings.ProductiveCapacity; pc > 0 && w.plot.Capacity > 0 {
		c := float64(w.plot.Capacity)
		w.rate = v.Settings.Growth * math.Min(float64(w.n), c/pc) / c
	}
	return w
}

// enrolment reads my name: "Team 07" is the seventh member of Team. The team's
// mark is made of the letters of its name.
func enrolment(name string) (index, team int) {
	i := len(name)
	for i > 0 && len(name)-i < 6 && name[i-1] >= '0' && name[i-1] <= '9' {
		i--
	}
	for _, c := range name[i:] {
		index = index*10 + int(c-'0')
	}
	for _, c := range []byte(name[:i]) {
		team += int(c)
	}
	return max(0, index-1), team % teamMarks
}

// mate reports a teammate: someone whose think amount yesterday carried my
// team's mark. On the first day of a month nobody has signed yet.
func (w *world) mate(id int) bool {
	return id == w.me() || w.typeOf(id) > 0 && w.signed[id]/typeCodes == w.team
}

// cohort counts the teammates our placement rule sent to my plot and reports
// whether I am the first of them. It is all a member knows of them on day one.
func (w *world) cohort() (n int, first bool) {
	first = true
	for i := 0; i < max(w.v.Settings.Copies, w.index+1); i++ {
		if w.berth(i, nil) == w.v.Self.Plot {
			n++
			first = first && i >= w.index
		}
	}
	return max(1, n), first
}

// signedBy reports that an individual's think amount yesterday carried this
// strategy's signature.
func (w *world) signedBy(id int) bool { return w.typeOf(id) > 0 }

// typeOf returns the type code an individual signed with yesterday, or 0 when
// it did not sign.
func (w *world) typeOf(id int) int {
	if w.signed == nil {
		w.signed = map[int]int{}
		y := w.v.AbsoluteDay - 1
		for i := range w.v.Actions {
			e := &w.v.Actions[i]
			if e.AbsoluteDay > y || w.v.Day <= 1 {
				break
			}
			if code := readSignature(e.Amount); e.Kind == "think" && code > 0 {
				w.signed[e.Actor] = code
			}
		}
	}
	return w.signed[id] % typeCodes
}

// typeCode is what I announce in today's signature: only what another's plan
// depends on. The relief plan gives every representative in it a task, so it
// must know who is in. What I take and give the public record shows anyway.
func (w *world) typeCode() int {
	if w.t.Xenophobia > 0.5 {
		return typeInward
	}
	return typePlanner
}

// open reports that an individual, as a Trade representative, takes its line
// of the shared relief plan.
func (w *world) open(id int) bool {
	if id == w.me() {
		return w.typeCode() == typePlanner
	}
	return w.planner(id) && w.typeOf(id) != typeInward
}

// restraint is the part of the burden I carry when the field is overdrawn:
// 1 gives way completely, 0 not at all.
func (w *world) restraint() float64 {
	return math.Max(0, math.Min(1, restraintA*w.t.Altruism+restraintC*w.t.Collectivism))
}

// roll is this decision's private random number, from 0 up to 1.
func (w *world) roll() float64 { return float64(w.v.RandomSeed%10000) / 10000 }

// portion takes a share of a whole amount. A fraction is rounded up or down
// at random, so the amount expected over many decisions is exact.
func (w *world) portion(amount int, share float64) int {
	x := float64(amount) * math.Max(0, math.Min(1, share))
	whole := math.Floor(x)
	if w.roll() < x-whole {
		whole++
	}
	return int(whole)
}

func (w *world) me() int { return w.v.Self.ID }

func (w *world) tradeRep() (int, bool) {
	if !w.plot.Government {
		return -1, false
	}
	id, ok := w.plot.Roles["trade"]
	return id, ok
}

func (w *world) iAmRep() bool {
	id, ok := w.tradeRep()
	return ok && id == w.me()
}

func (w *world) capacity() int {
	if w.iAmRep() {
		return w.v.Settings.RepresentativeCapacity
	}
	return w.v.Settings.PersonalCapacity
}

func (w *world) lastDay() bool { return w.v.Day >= w.v.Settings.Days }

// closing reports the last day when the end-of-month drawdown is in use.
func (w *world) closing() bool { return drawDown && w.lastDay() }

// mind that is not reserved by a founding pledge.
func (w *world) freeMind() float64 {
	m := w.v.Self.Mind
	for _, p := range w.v.Self.Pledges {
		m -= p
	}
	return math.Max(0, m)
}

// meal is what I must eat tonight: the daily need, plus whatever restores a
// body that an earlier short meal left below full.
func (w *world) meal() int {
	gap := w.v.Settings.BodyCapacity - w.v.Self.Body
	if gap <= 0 {
		return w.need
	}
	return w.need + int(math.Ceil(gap-1e-9))
}

// planner reports whether an individual follows this strategy: a teammate, or
// anyone on another team whose think amount yesterday carried the signature.
func (w *world) planner(id int) bool { return w.mate(id) || w.signedBy(id) }

// friend reports someone I would put in office and keep there: any planner,
// or only a teammate when I am inward.
func (w *world) friend(id int) bool {
	if w.typeCode() == typeInward {
		return w.mate(id)
	}
	return w.planner(id)
}

// lead is the lowest-numbered friend on my plot. It files the motions the
// planners need and stands for Trade, so each motion is paid for once.
func (w *world) lead() int {
	for _, id := range w.plot.Residents {
		if w.friend(id) {
			return id
		}
	}
	return -1
}

// crew counts the planners on my plot. They share one harvest budget. On day
// one it is my cohort.
func (w *world) crew() int {
	count := 0
	for _, id := range w.plot.Residents {
		if w.planner(id) {
			count++
		}
	}
	if w.v.Day <= 1 {
		count, _ = w.cohort()
	}
	return max(1, count)
}

// founder files the founding motion. Nobody can be recognised before the
// first night, so on day one each team sends the first of its cohort.
func (w *world) founder() bool {
	if w.v.Day <= 1 {
		_, first := w.cohort()
		return first
	}
	return w.lead() == w.me()
}

// glutton reports that an individual ate well beyond a meal yesterday. A
// Trade representative who does that is eating the relief store.
func (w *world) glutton(id int) bool {
	eaten, ok := w.ate(id)
	return ok && eaten > w.need+1
}

// deadlocked reports that an election for Trade has already failed here and
// the seat is still empty: teams are backing different candidates.
func (w *world) deadlocked() bool {
	if _, seated := w.tradeRep(); seated {
		return false
	}
	for _, q := range w.v.Proposals {
		if q != nil && q.Plot == w.plot.ID && q.Input.Kind == "elect" && q.Input.Key == "trade" && (q.Status == "failed" || q.Status == "tied") {
			return true
		}
	}
	return false
}

// ---------------------------------------------------------------- public record

// publicFood reads each listed individual's store from the public record:
// its newest event carries its present balance.
func (w *world) publicFood(ids []int) map[int]int {
	want := make(map[int]bool, len(ids))
	for _, id := range ids {
		want[id] = true
	}
	out := make(map[int]int, len(ids))
	acts := w.v.Actions
	for i := len(acts) - 1; i >= 0 && len(want) > 0; i-- {
		if e := &acts[i]; want[e.Actor] {
			out[e.Actor] = e.Food
			delete(want, e.Actor)
		}
	}
	return out
}

// harvested sums what was taken from my field on one day: by residents who are
// not planners, and by everyone. The record holds today and yesterday only.
func (w *world) harvested(day int) (others, total int, known bool) {
	if day < 1 || day < w.v.AbsoluteDay-1 || w.v.Day-(w.v.AbsoluteDay-day) < 1 {
		return 0, 0, false
	}
	for i := range w.v.Actions {
		e := &w.v.Actions[i]
		if e.AbsoluteDay != day || e.Kind != "harvest" || e.Plot != w.plot.ID {
			continue
		}
		total += int(e.Amount)
		if !w.planner(e.Actor) {
			others += int(e.Amount)
		}
	}
	return others, total, true
}

// ate reports how many carrots an individual ate yesterday.
func (w *world) ate(id int) (int, bool) {
	y := w.v.AbsoluteDay - 1
	for i := range w.v.Actions {
		e := &w.v.Actions[i]
		if e.AbsoluteDay == y && e.Kind == "eat" && e.Actor == id {
			return int(e.Amount), true
		}
	}
	return 0, false
}

// ---------------------------------------------------------------- field outlook

// daysLeft counts the days of this month that still need a meal, today included.
func (w *world) daysLeft() int { return w.v.Settings.Days - w.v.Day + 1 }

// failsIn projects the field forward with a fixed daily harvest and returns
// how many days pass before it can no longer supply it. The second result is
// false when the field lasts the month.
func (w *world) failsIn(stock, demand float64, beforeHarvest bool) (int, bool) {
	c := float64(w.plot.Capacity)
	days := w.daysLeft()
	t := 0
	if !beforeHarvest {
		stock = math.Min(c, stock*(1+w.rate))
		t = 1
	}
	for ; t < days; t++ {
		stock -= demand
		if stock <= 0 {
			return t, true
		}
		stock = math.Min(c, stock*(1+w.rate))
	}
	return 0, false
}

// defending reports that the field is lost and stockpiling is the only way to
// outlast it: the others took, on each of the last two days, more than it can
// regrow even when full and it will be empty within days, or it cannot cover
// the coming day. A field that is merely low is not lost: the planners live on
// their reserve so it can recover, and stockpiling then is what would empty it.
func (w *world) defending(beforeHarvest bool) bool {
	day := w.v.AbsoluteDay
	var recent, earlier int
	if beforeHarvest {
		m := w.recall()
		if m.TookDay != day-1 || (calmDefence && w.v.Day <= 2) {
			return false
		}
		earlier, recent = m.Took[0], m.Took[1]
	} else {
		var known, knownEarlier bool
		recent, _, known = w.harvested(day)
		earlier, _, knownEarlier = w.harvested(day - 1)
		if !known || !knownEarlier {
			return false
		}
	}
	if !calmDefence {
		// The hasty rule this replaced: believe yesterday alone and stockpile
		// whenever the projection runs out, whatever the field could regrow.
		earlier = recent
	}
	if recent < 0 || earlier < 0 {
		return false
	}
	demand := float64(min(recent, earlier) + w.crew()*w.need)
	t, fails := w.failsIn(float64(w.stock), demand, beforeHarvest)
	if !fails || t >= w.daysLeft()-1 {
		return false
	}
	imminent := t == 0 || (!beforeHarvest && t == 1)
	sustainable := float64(w.plot.Capacity) * w.rate / (1 + w.rate)
	return imminent || ((!calmDefence || demand > overdraw*sustainable) && t <= defendHorizon)
}

// closeDay notes what the other residents took today, so tomorrow's harvest
// can tell a lasting drain on the field from a single heavy day.
func (w *world) closeDay() Action {
	m := w.recall()
	day := w.v.AbsoluteDay
	today, _, known := w.harvested(day)
	if !known {
		today = -1
	}
	earlier := -1
	if m.TookDay == day-1 && w.v.Day > 1 {
		earlier = m.Took[1]
	}
	m.Took, m.TookDay = [2]int{earlier, today}, day
	if w.learn > 0 {
		w.nightfall(&m)
	}
	return Action{Memory: remember(m)}
}

// ---------------------------------------------------------------- learning

// state names a rule as lived under, with the game's default as "key=".
func (w *world) state(key string, r Rule) string {
	if r.Mode == w.unruled(key).Mode {
		return key + "="
	}
	return key + "=" + r.Mode
}

// regime is the state of everything the plot decides, as I live under it tonight.
func (w *world) regime() map[string]string {
	p := w.plot
	sig := map[string]string{"gov": "gov=", "trade": "trade=", "justice": "justice="}
	if p.Government {
		sig["gov"] = "gov=on"
		if rep, ok := p.Roles["trade"]; ok {
			sig["trade"] = "trade=theirs"
			if w.friend(rep) {
				sig["trade"] = "trade=ours"
			}
		}
		if _, ok := p.Roles["justice"]; ok {
			sig["justice"] = "justice=on"
		}
	}
	for _, key := range []string{"quota", "harvestOrder", "tokenAllocation", "threshold"} {
		sig[key] = w.state(key, w.standing(key))
	}
	return sig
}

// worth is what experience adds to my support for a state of the rules.
func (w *world) worth(k string) float64 {
	if e := w.mem.X[k]; e != nil {
		return e.V
	}
	return 0
}

// dread is how much I have learned to fear a state, in the units of a vote.
func (w *world) dread(k string) float64 { return w.learn * math.Max(0, -w.worth(k)) }

func (m *memory) teach(k string, d float64) {
	if m.X == nil {
		m.X = map[string]*lesson{}
	}
	if m.X[k] == nil {
		m.X[k] = &lesson{}
	}
	m.X[k].V = math.Max(-3, math.Min(3, m.X[k].V+d))
}

func mean(x []float64) float64 {
	sum := 0.
	for _, v := range x {
		sum += v
	}
	return sum / float64(max(1, len(x)))
}

func last(x []float64, n int) []float64 { return x[max(0, len(x)-n):] }

// nightfall keeps the books of a member that learns. What the day added to my
// score beyond the mind the weather gave is what a rule could have moved. A
// state that began is judged after trialDays against the days before it; the
// day's motions add to the record of what this plot carries.
func (w *world) nightfall(m *memory) {
	v := w.v
	gain := v.Self.Score - m.Score - v.Settings.StartingMind
	if v.Day > 1 {
		gain = v.Self.Score - m.Score - v.Plots[v.Self.Plot].Regeneration
	}
	m.Score = v.Self.Score
	m.Dry = m.Dry || w.stock < w.n*w.need // the field cannot feed its residents
	sig, before := w.regime(), last(m.Res, trialDays)
	for _, key := range []string{"gov", "trade", "justice", "quota", "harvestOrder", "tokenAllocation", "threshold"} {
		k := sig[key]
		if m.Law[key] == k {
			continue
		}
		m.teach(k, 0)
		m.X[k].N++
		if m.Law != nil && len(before) >= 2 && k[len(k)-1] != '=' {
			m.Tr = append(m.Tr, trial{key, k, v.Day, mean(before)})
		}
	}
	m.Law, m.Res = sig, last(append(m.Res, gain), 8)
	kept := m.Tr[:0]
	for _, t := range m.Tr {
		switch {
		case sig[t.Key] != t.K: // undone before it could be judged
		case v.Day-t.Day+1 < trialDays:
			kept = append(kept, t)
		default:
			if d := mean(last(m.Res, trialDays)) - t.Was; math.Abs(d) >= deadZone {
				m.teach(t.K, math.Max(-1.5, math.Min(1.5, d)))
			}
		}
	}
	m.Tr = kept
	for _, q := range v.Proposals {
		if q == nil || q.Plot != w.plot.ID || q.Closes != v.AbsoluteDay || q.Input.Kind != "policy" {
			continue
		}
		if m.W == nil {
			m.W = map[string][]int{}
		}
		tag := q.Input.Key + "=" + q.Input.Rule.Mode
		c := m.W[tag]
		if len(c) != 2 {
			c = []int{0, 0}
		}
		if q.Status == "failed" || q.Status == "tied" {
			// A rout teaches more than a near miss.
			c[1] += 1 + int(4*math.Max(0, 0.5-float64(q.Yes)/float64(max(1, q.Total))))
		} else {
			c[0]++
		}
		m.W[tag] = c
	}
}

// ---------------------------------------------------------------- placement and memory

// recall returns a copy of my memory as it stood when this decision began.
func (w *world) recall() memory { return w.mem }

func remember(m memory) json.RawMessage {
	b, err := json.Marshal(m)
	if err != nil {
		return nil
	}
	return b
}

// placement spreads the team over every plot in proportion to field capacity.
func (w *world) placement() Action {
	plots := w.v.Plots
	if len(plots) == 0 {
		return Action{}
	}
	m := w.recall()
	// A member that learns passes over the plots whose field ran out on it,
	// until that leaves it nowhere to go.
	bad := map[int]bool{}
	if w.learn > 0 {
		for _, id := range m.Bad {
			bad[id] = true
		}
		if len(bad) >= len(plots) {
			bad, m.Bad = map[int]bool{}, nil
		}
	}
	choice := w.berth(w.index, bad)
	m.Plot = choice
	return Action{PlotChoice: &choice, Memory: remember(m)}
}

// berth is the plot our placement rule gives the member with an index, leaving
// out the plots marked bad. A golden-ratio sequence over the index spreads a
// team of any size without the members needing to know how many they are.
func (w *world) berth(index int, bad map[int]bool) int {
	plots := w.v.Plots
	total := 0
	for i := range plots {
		if !bad[i] {
			total += max(0, plots[i].Capacity)
		}
	}
	choice := index % max(1, len(plots))
	if total > 0 {
		_, u := math.Modf((float64(index) + 0.5) * golden)
		x, sum := u*float64(total), 0.
		for i := range plots {
			if bad[i] {
				continue
			}
			sum += float64(max(0, plots[i].Capacity))
			if x < sum {
				choice = i
				break
			}
		}
	}
	return choice
}

func (w *world) monthEnd() Action {
	m := w.recall()
	m.Months = append(m.Months, monthNote{Month: w.v.Month, Plot: m.Plot, Score: math.Round(w.v.Self.Score*100) / 100, Excluded: w.v.Self.Exclusions > 0})
	if len(m.Months) > 48 {
		m.Months = m.Months[len(m.Months)-48:]
	}
	if w.learn > 0 {
		if w.v.Self.Exclusions > 0 {
			// Being excluded teaches the most. A field that ran out is a plot to
			// avoid, but only some leave: all at once would crowd out the fields
			// that still feed their residents. Otherwise blight took the plot, and
			// it cannot be relieved without a government and a representative.
			switch {
			case m.Dry:
				if w.r.f() < moveOdds && !bad(m.Bad, m.Plot) {
					m.Bad = append(m.Bad, m.Plot)
				}
			case m.Law["gov"] == "gov=":
				m.teach("gov=", -excluded)
			case m.Law["trade"] == "trade=":
				m.teach("trade=", -excluded)
			}
		}
		for _, e := range m.X {
			e.V = math.Round(e.V*lessonKept*1000) / 1000
		}
		for tag, c := range m.W { // what a plot carries is worth testing again in time
			m.W[tag] = []int{c[0] / 2, c[1] / 2}
		}
	}
	// The meteor resets every field, law and larder.
	m.Law, m.Tr, m.Res, m.Score, m.Dry = nil, nil, nil, 0, false
	return Action{Memory: remember(m)}
}

func bad(plots []int, id int) bool {
	for _, p := range plots {
		if p == id {
			return true
		}
	}
	return false
}

// ---------------------------------------------------------------- harvest

// ranking abstains while the field can serve everyone. When it cannot, the
// hungriest go first and residents with a recorded quota breach last. A
// selfish member counts its own store as emptier than it is, by up to a full
// store; a xenophobic one does so for its teammates; an authoritarian one for
// office holders, and an egalitarian one counts theirs as fuller.
func (w *world) ranking() Action {
	if w.plot.Rules["harvestOrder"].Mode == "random" || w.n == 0 {
		return Action{}
	}
	if w.stock >= w.n*(w.need+1) {
		return Action{}
	}
	residents := append([]int(nil), w.plot.Residents...)
	food := w.publicFood(residents)
	breached := map[int]bool{}
	for i := range w.v.Actions {
		if e := &w.v.Actions[i]; e.Kind == "ration_breach" && e.Plot == w.plot.ID {
			breached[e.Actor] = true
		}
	}
	full := float64(w.v.Settings.PersonalCapacity)
	hunger := make(map[int]float64, len(residents))
	for _, id := range residents {
		hunger[id] = float64(food[id])
		if id == w.me() {
			hunger[id] -= (1 - w.t.Altruism) * full
		}
		if w.mate(id) {
			hunger[id] -= w.t.Xenophobia * full
		}
	}
	if w.plot.Government {
		for _, holder := range w.plot.Roles {
			hunger[holder] -= (2*w.t.Authority - 1) * full
		}
	}
	sort.SliceStable(residents, func(i, j int) bool {
		a, b := residents[i], residents[j]
		if breached[a] != breached[b] {
			return !breached[a]
		}
		return hunger[a] < hunger[b]
	})
	return Action{HarvestRanking: residents}
}

// harvest asks for my part of what the field can give today without shrinking
// tomorrow's crop: it regrows by a fixed fraction of what is left, up to its
// capacity, so everything above capacity/(1+rate) is free to take. The
// planners take their equal part of that plus most of what the others left
// untouched yesterday. When the others took more than their part, a planner
// takes only what is left of the regrowth, down to its meals; a member with
// less restraint moves from that towards its equal part.
func (w *world) harvest() Action {
	v := w.v
	food := v.Self.Food
	room := max(0, w.capacity()-food)
	survive := max(0, w.meal()-food)
	if w.plot.Capacity <= 0 || w.n == 0 {
		return Action{Harvest: min(survive, room)}
	}
	c, s := float64(w.plot.Capacity), float64(w.stock)
	n, k := float64(w.n), float64(w.crew())
	others, _, known := w.harvested(v.AbsoluteDay - 1)
	expected := (n - k) * float64(w.need+1)
	if known {
		expected = math.Max(float64(others), (n-k)*float64(w.need))
	}

	surplus := math.Max(0, s-c/(1+w.rate))
	budget := surplus * k / n // the planners' equal part of what the field regrows
	if left := surplus - float64(others); known && left > budget {
		if takeSlack {
			budget = math.Max(budget, slackShare*left)
		}
	} else if known && yieldToOthers {
		// The others took more than their part yesterday. Insisting on ours as
		// well would take more than the field regrows, and it would not recover.
		// The shortfall falls on the planners in equal parts, and each carries
		// as much of its part as it has restraint.
		r := w.restraint()
		budget = (1-r)*budget + r*math.Max(0, left)
	}
	switch {
	case !drawDown:
	case w.lastDay():
		// Nothing carries over the meteor: take what the others will not need today.
		budget = s - 1.2*expected
	case v.Day == v.Settings.Days-1:
		// Leave tomorrow's field enough for every resident's last meals.
		floor := math.Min(c, n*float64(w.need+2)) / (1 + w.rate)
		budget = math.Max(budget, slackShare*(s-floor-expected))
	}
	share := math.Max(0, budget) / k
	request := int(share)
	// Round the fraction up for some members and down for others so the team total is right.
	if w.roll() < share-math.Floor(share) {
		request++
	}
	request = max(request, survive)

	defending := !w.lastDay() && w.defending(true)
	if defending {
		request = room
	} else if q, ok := w.plot.Rules["quota"]; ok && w.plot.Government && q.Mode == "limited" && int(q.Amount) >= w.need && w.r.f() < 0.15+0.85*w.t.Collectivism+1e-9 {
		// An enacted quota is advisory. A collectivist honours it as long as
		// it allows a full meal; others do on some days and not on others.
		request = min(request, int(q.Amount))
	}
	return Action{Harvest: max(0, min(request, room))}
}

// ---------------------------------------------------------------- government

func (w *world) failedMotions(kind, key string, mineOnly bool) int {
	count := 0
	for _, q := range w.v.Proposals {
		if q == nil || q.Plot != w.plot.ID || q.Input.Kind != kind || q.Input.Key != key {
			continue
		}
		if mineOnly && q.Author != w.me() {
			continue
		}
		switch q.Status {
		case "failed", "tied", "superseded", "cancelled":
			count++
		}
	}
	return count
}

// fairQuota is the advisory limit we stand for: four times the per-resident
// sustainable harvest. Twice capped our own take of what the others leave.
func (w *world) fairQuota() int {
	per := 0.
	if w.n > 0 {
		per = float64(w.plot.Capacity) * w.rate / (1 + w.rate) / float64(w.n)
	}
	q := 4 * int(math.Ceil(per))
	return max(w.need+1, min(q, max(w.need+1, w.v.Settings.PersonalCapacity)))
}

func (w *world) quotaAcceptable(r Rule) bool {
	return r.Mode == "limited" && int(r.Amount) >= w.fairQuota()
}

// pledge reserves enough mind across our residents to pay for founding alone,
// when each pledges its whole part. How much of it a member pledges rises with
// its collectivism, and with what it has learned to fear from having no
// government. The cost is charged in proportion to the pledges.
func (w *world) pledge() Action {
	cost := w.v.Settings.GovernmentCost
	if w.plot.Government || cost <= 0 || w.failedMotions("found", "", false) >= maxAttempts {
		return Action{}
	}
	// Pledged mind cannot pay for the founding vote or for filing its motion.
	budget, mates := w.v.Self.Mind-w.v.Settings.VoteCost, len(w.mates)
	if w.founder() {
		budget -= w.v.Settings.ProposalCost
	}
	if w.v.Day <= 1 {
		mates, _ = w.cohort()
	}
	willing := math.Max(0, math.Min(1, (w.t.Collectivism-pledgeFloor)/pledgeSpan+w.dread("gov=")))
	amount := math.Min(budget, willing*math.Ceil(100*cost/float64(max(1, mates)))/100)
	if amount <= 0 {
		return Action{}
	}
	return Action{Pledge: map[string]float64{"local": amount}}
}

// propose files at most one motion a day. The lead files what the plot needs,
// in order: a government, a Trade representative, then a quota that protects
// the field. Anyone else, or the lead on a day with nothing to file, may table
// a rule of its own liking when it is the day's speaker. Whoever has the floor
// uses it more readily the more collectivist it is.
func (w *world) propose() Action {
	p := w.plot
	// What a member has learned to fear loosens its tongue: no government, or
	// a government with nobody in the Trade seat.
	urge := 0.
	if !p.Government {
		urge = w.dread("gov=")
	} else if _, seated := w.tradeRep(); !seated {
		urge = w.dread("trade=")
	}
	if w.freeMind() < w.v.Settings.ProposalCost || w.r.f() >= 0.3+0.7*w.t.Collectivism+1e-9+urge {
		return Action{}
	}
	if !p.Government {
		if !w.founder() || w.failedMotions("found", "", false) >= maxAttempts {
			return Action{}
		}
		return Action{Proposals: []Proposal{{Kind: "found", Plot: p.ID}}}
	}
	if w.lead() == w.me() {
		rep, seated := w.tradeRep()
		// A representative who is not a friend is challenged in the opening days,
		// before it holds a store, and at any time once it is seen eating the store.
		challenge := seated && !w.friend(rep) && (w.v.Day <= contestDays || w.glutton(rep))
		if standForTrade && (!seated || challenge) {
			if w.failedMotions("elect", "trade", true) >= maxAttempts {
				return Action{}
			}
			target := w.me()
			if w.deadlocked() && len(p.Residents) > 0 {
				// Stand behind the one candidate every team can agree on without talking.
				target = p.Residents[0]
			}
			return Action{Proposals: []Proposal{{Kind: "elect", Plot: p.ID, Key: "trade", Target: target}}}
		}
		if !w.quotaAcceptable(p.Rules["quota"]) && w.quotaMotions() < 2 {
			in := Proposal{Kind: "policy", Plot: p.ID, Key: "quota", Rule: Rule{Mode: "limited", Amount: float64(w.fairQuota())}}
			if u, _, _ := w.weigh(in, slate{quota: in.Rule.Amount}); u > w.bar() {
				return Action{Proposals: []Proposal{in}}
			}
		}
	}
	if punish && p.Rules["quota"].Mode == "limited" {
		// Once there is a quota to keep, the last of my friends on the plot
		// stands for Justice, unless a friend holds the seat.
		last := -1
		for _, id := range p.Residents {
			if w.friend(id) {
				last = id
			}
		}
		holder, held := p.Roles["justice"]
		if last == w.me() && (!held || !w.friend(holder)) && w.failedMotions("elect", "justice", true) < maxAttempts {
			return Action{Proposals: []Proposal{{Kind: "elect", Plot: p.ID, Key: "justice", Target: last}}}
		}
	}
	return w.table()
}

// bar is how much a motion must be worth to me before I pay to table it. A
// reformer needs less reason to act.
func (w *world) bar() float64 { return 0.6 - 0.5*w.t.Progressive }

// table is the day's speaker putting forward the rule about power that it
// wants most, if it wants it more than its bar. The floor passes round my
// friends on the plot, one a day. A planner wants none of these enough. The
// share of tokens a rule needs is left alone: nobody's leanings reach the bar.
func (w *world) table() Action {
	var floor []int
	for _, id := range w.plot.Residents {
		if w.friend(id) {
			floor = append(floor, id)
		}
	}
	if len(floor) == 0 || floor[(w.v.AbsoluteDay+w.plot.ID)%len(floor)] != w.me() {
		return Action{}
	}
	grant := w.standing("tokenAllocation").Amount
	best, most := Proposal{}, w.bar()
	for _, in := range []Proposal{
		{Key: "harvestOrder", Rule: Rule{Mode: "ranked"}},
		{Key: "harvestOrder", Rule: Rule{Mode: "random"}},
		{Key: "tokenAllocation", Rule: Rule{Mode: "equal", Amount: grant}},
		{Key: "tokenAllocation", Rule: Rule{Mode: "restraint", Amount: grant, Limit: max(1, w.need)}},
		{Key: "tokenAllocation", Rule: Rule{Mode: "participation", Amount: grant, Limit: 1}},
	} {
		in.Kind, in.Plot = "policy", w.plot.ID
		u, _, _ := w.weigh(in, slate{quota: -1})
		if c := w.mem.W[in.Key+"="+in.Rule.Mode]; len(c) == 2 {
			// Desire is discounted steeply by how such motions have fared here.
			chance := float64(c[0]+1) / float64(c[0]+c[1]+2)
			u *= math.Min(1, 4*chance*chance)
		}
		if u > most && !w.moot(in) {
			best, most = in, u
		}
	}
	if best.Kind == "" {
		return Action{}
	}
	return Action{Proposals: []Proposal{best}}
}

// unruled is how the game runs a plot that has no rule under a key.
func (w *world) unruled(key string) Rule {
	s := w.v.Settings
	switch key {
	case "harvestOrder":
		return Rule{Mode: "ranked"}
	case "tokenAllocation":
		return Rule{Mode: "equal", Amount: float64(s.VotingTokens)}
	case "threshold":
		return Rule{Mode: s.RuleThreshold, Amount: s.RuleFraction}
	}
	return Rule{Mode: "unlimited"}
}

// standing is the rule in force under a key.
func (w *world) standing(key string) Rule {
	if r, ok := w.plot.Rules[key]; ok {
		return r
	}
	return w.unruled(key)
}

// moot reports a rule that is in force already or has been turned down here
// twice this month, and any rule on a question that is before the plot or was
// carried this month: every ballot costs each voter mind, so what the plot
// has settled is not reopened before the meteor.
func (w *world) moot(in Proposal) bool {
	if w.standing(in.Key).Mode == in.Rule.Mode {
		return true
	}
	lost := 0
	for _, q := range w.v.Proposals {
		if q == nil || q.Plot != w.plot.ID || q.Input.Kind != in.Kind || q.Input.Key != in.Key {
			continue
		}
		switch q.Status {
		case "failed", "tied", "superseded", "cancelled":
			if q.Input.Rule.Mode == in.Rule.Mode {
				lost++
			}
		default:
			return true
		}
	}
	return lost >= 2
}

func (w *world) quotaMotions() int {
	count := 0
	for _, q := range w.v.Proposals {
		if q != nil && q.Plot == w.plot.ID && q.Author == w.me() && q.Input.Kind == "policy" && q.Input.Key == "quota" {
			count++
		}
	}
	return count
}

type ballot struct {
	id, choice string
	k          float64
	rule       bool // a rule is being changed, so the plot's threshold says how it is counted
}

// slate is where the strategy stands on today's contested decisions.
type slate struct {
	backed   map[string]int // the candidate to support for each office, -1 for none
	quota    float64        // the limit of the quota motion to support, -1 for none
	tooTight bool           // the quota in force allows less than the fair one
}

// weigh returns what carrying a motion is worth to me, and the stake the
// strategy has in it. The strategy's own verdict is my interest: for or
// against, by the stake. A rule about power is then judged by my leaning on
// authority, and a change of rules by how progressive I am. The last result
// is false for a motion I have no view on.
func (w *world) weigh(in Proposal, s slate) (float64, float64, bool) {
	yes, stake, power, change := false, stakeRule, 0., 0.
	switch in.Kind {
	case "found":
		yes, stake = true, stakeFound
		change = w.learn * (w.worth("gov=on") - w.worth("gov="))
	case "dissolve":
		stake = stakeOffice
		change = w.learn * (w.worth("gov=") - w.worth("gov=on"))
	case "elect":
		stake = stakeOffice
		if in.Key == "justice" {
			stake = stakeJustice
		}
		yes = s.backed[in.Key] >= 0 && in.Target == s.backed[in.Key]
	case "revoke":
		stake = stakeOffice
		if !w.friend(in.Target) {
			return 0, 0, false // no view on a stranger's office yet
		}
	case "policy", "repeal":
		r, enact := in.Rule, in.Kind == "policy"
		if !enact {
			r = w.unruled(in.Key)
		}
		// The pull of novelty and the weight of habit both fade as the same
		// question keeps coming back. Experience of the two states counts, and
		// a state never lived under gets the benefit of the doubt.
		fade := 1.
		if from, to := w.state(in.Key, w.standing(in.Key)), w.state(in.Key, r); w.learn > 0 && to != from {
			fade = 1 / (1 + float64(w.mem.B[in.Key])/4)
			change = w.learn * (w.worth(to) - w.worth(from))
			if e := w.mem.X[to]; e == nil || e.N == 0 {
				change += 0.2 * fade
			}
		}
		change += wNovelty * (w.t.Progressive - 0.5) * fade
		switch in.Key {
		case "quota":
			// Back the acceptable limit closest to our own; lift one that is too tight.
			power = -0.4
			if r.Mode == "limited" {
				yes, power = r.Amount == s.quota, 0.4
			} else {
				yes = s.tooTight && (!enact || s.quota < 0)
			}
			if enact || yes {
				stake = stakeQuota
			}
		case "harvestOrder":
			power = -0.3
			if r.Mode == "ranked" {
				yes, power = enact, 0.3
			}
		case "tokenAllocation":
			// Votes that grow with restraint at harvest or with turning out are unequal votes.
			power = 1
			if r.Mode == "equal" {
				yes, power = enact, -1
			}
		case "threshold":
			// Every ballot counts tokens. A higher bar keeps the rules as they are.
			change += (1 - 2*w.t.Progressive) * (r.Amount - w.standing(in.Key).Amount)
		}
	default:
		return 0, 0, false
	}
	u := -stake
	if yes {
		u = stake
	}
	return u + wIdeology*power*(2*w.t.Authority-1) + change, stake, true
}

// vote backs exactly one outcome per contested decision. Two different motions
// that pass with equal support cancel each other, so supporting every candidate
// can leave a plot with no representative at all. What each motion is worth to
// me then becomes a ballot the way my traits have it: I may stay away from a
// small matter, be in two minds, or vote against my balance of reasons.
func (w *world) vote() Action {
	p := w.plot
	open := w.v.Proposals[:0:0]
	for _, q := range w.v.Proposals {
		if q != nil && q.Status == "open" && q.Plot == p.ID {
			open = append(open, q)
		}
	}
	if len(open) == 0 || w.v.Self.VotingTokens <= 0 {
		return Action{}
	}
	// Pick the candidate we back for each office before marking any ballot:
	// the lowest-numbered friend standing, or with no friend standing and the
	// seat empty, the lowest-numbered candidate.
	s := slate{backed: map[string]int{}, quota: -1}
	for _, role := range []string{"trade", "justice"} {
		s.backed[role] = -1
		holder, held := p.Roles[role]
		held = held && p.Government
		if held && w.friend(holder) {
			continue // keep a friend in office
		}
		focal := role == "trade" && w.deadlocked()
		best, bestFriend := -1, false
		for _, q := range open {
			if q.Input.Kind != "elect" || q.Input.Key != role {
				continue
			}
			t := q.Input.Target
			m := standForTrade && !focal && w.friend(t)
			if held && !m {
				continue // do not swap one stranger for another
			}
			if best < 0 || (m && !bestFriend) || (m == bestFriend && t < best) {
				best, bestFriend = t, m
			}
		}
		s.backed[role] = best
	}
	// Among quota motions back the acceptable one closest to our own.
	for _, q := range open {
		if q.Input.Kind == "policy" && q.Input.Key == "quota" && w.quotaAcceptable(q.Input.Rule) {
			if s.quota < 0 || q.Input.Rule.Amount < s.quota {
				s.quota = q.Input.Rule.Amount
			}
		}
	}
	current := p.Rules["quota"]
	s.tooTight = current.Mode == "limited" && !w.quotaAcceptable(current)

	t, met := w.t, false
	var ballots []ballot
	for _, q := range open {
		u, stake, ok := w.weigh(q.Input, s)
		if in := q.Input; w.learn > 0 && (in.Kind == "policy" || in.Kind == "repeal") {
			if w.mem.B == nil {
				w.mem.B = map[string]int{}
			}
			w.mem.B[in.Key]++
			met = true
		}
		k, rule := math.Abs(u), q.Input.Kind == "policy" || q.Input.Kind == "repeal"
		if !ok || k < 0.08 || rule && !voteRules {
			continue
		}
		// Civic habit brings a member to a vote and conviction more surely;
		// nobody sits out a vote on its own fate.
		turnout := 0.3 + 0.6*t.Collectivism + 0.8*k
		if stake >= 0.5 {
			turnout = 1
		}
		if w.r.f() >= turnout || w.r.f() < (1-t.Decisive)*math.Exp(-k/0.35) {
			continue
		}
		b := ballot{q.ID, "no", k, rule}
		if w.r.f() < 1/(1+math.Exp(-u*steep/(2*math.Max(1-t.Decisive, 1e-9)))) {
			b.choice = "yes"
		}
		ballots = append(ballots, b)
	}
	// The matters I care most about come first, in case the tokens run out.
	sort.SliceStable(ballots, func(i, j int) bool { return ballots[i].k > ballots[j].k })
	a := Action{}
	spare, weight := w.v.Self.VotingTokens, 0.
	for _, b := range ballots {
		if spare <= 0 {
			break
		}
		a.OrderedVotes = append(a.OrderedVotes, VoteChoice{Proposal: b.id, Choice: b.choice, Tokens: 1})
		spare--
		if b.rule {
			weight += b.k
		}
	}
	// Ballots are counted in tokens, so the tokens left over go to the rule
	// ballots in proportion to conviction. A decisive member commits all of
	// them, a hesitant one half.
	if weighTokens && weight > 0 {
		commit := float64(spare) * (0.5 + 0.5*t.Decisive)
		for i, b := range ballots[:len(a.OrderedVotes)] {
			if n := min(spare, int(commit*b.k/weight+0.5)); b.rule {
				a.OrderedVotes[i].Tokens += n
				spare -= n
			}
		}
	}
	if met {
		a.Memory = remember(w.mem)
	}
	return a
}

// ---------------------------------------------------------------- transfers

// reserve is what a member keeps back from donating and from extra eating.
func (w *world) reserve() int {
	if w.closing() {
		return 0
	}
	if w.defending(false) {
		return w.v.Settings.PersonalCapacity
	}
	// Before a representative is seated, save so its store can be filled at once.
	if _, seated := w.tradeRep(); !seated && w.v.Day <= seedingDays {
		return w.v.Settings.PersonalCapacity
	}
	return reserveMeals * w.need
}

func (w *world) repTarget() int {
	return int(repFillTarget * float64(w.v.Settings.RepresentativeCapacity))
}

func (w *world) transfer() Action {
	a := w.carrots()
	a.Orders = w.rulings(punish)
	return a
}

// rulings are my orders as Justice on the open breaches of the quota. How far
// I go is a matter of zeal, which grows with collectivism, altruism and
// authority: a warning, a fine of the excess, or last place in tomorrow's
// harvest order. An inward member does not sanction its teammates.
func (w *world) rulings(on bool) []Order {
	if id, ok := w.plot.Roles["justice"]; !on || !ok || id != w.me() || !w.plot.Government {
		return nil
	}
	rung := min(2, int(4*(0.5*w.t.Collectivism+0.4*w.t.Altruism+0.2*w.t.Authority-0.15))-1)
	cases := append(w.v.SanctionCases[:0:0], w.v.SanctionCases...)
	sort.Slice(cases, func(i, j int) bool { return cases[i].Evidence < cases[j].Evidence })
	var out []Order
	for _, c := range cases {
		if rung < 0 || len(out) >= 8 || float64(len(out)+1)*w.v.Settings.JusticeCost > w.freeMind() {
			break
		}
		if w.typeCode() == typeInward && w.mate(c.Target) {
			continue
		}
		o := Order{Kind: "sanction", Plot: w.plot.ID, Target: c.Target, Evidence: c.Evidence, Sanction: []string{"warning", "fine", "lastPlace"}[rung]}
		if rung == 1 {
			o.Amount = c.Amount
		}
		out = append(out, o)
	}
	return out
}

// carrots is what I hand over today: relief or care as the Trade
// representative, a donation to its store otherwise.
func (w *world) carrots() Action {
	rep, seated := w.tradeRep()
	if !seated {
		return Action{}
	}
	if rep == w.me() {
		if gift := w.relief(); gift != nil {
			return Action{Gift: gift}
		}
		if gift := w.care(); gift != nil {
			return Action{Gift: gift}
		}
		return Action{}
	}
	if w.lastDay() || w.defending(false) {
		return Action{}
	}
	// A representative who eats the store is not one to fill.
	if !w.planner(rep) && w.glutton(rep) {
		return Action{}
	}
	held := w.publicFood([]int{rep})[rep]
	deficit := w.repTarget() - held
	// The shared store comes before the second meal of my own reserve.
	spare := w.v.Self.Food - w.meal() - min(w.reserve(), w.need)
	if deficit <= 0 || spare <= 0 {
		return Action{}
	}
	donors := 0
	for _, id := range w.plot.Residents {
		if id != rep && w.planner(id) {
			donors++
		}
	}
	// Each donor's part of what the store lacks; how much of it I give is my collectivism.
	part := w.portion((deficit+max(1, donors)-1)/max(1, donors), w.t.Collectivism)
	return Action{Donate: min(spare, part)}
}

type giver struct {
	id, plot, spare int
	planner         bool // takes its line of the shared plan
}

type blighted struct {
	plot, need, rep int
	dear            bool // a plot I send relief to even when I am inward
}

// relief decides where this representative sends carrots today. Each may send
// one gift a day and a blighted plot is lost unless its whole requirement
// arrives, so the senders are divided between the blighted plots: every
// planner representative computes the same division from the public record
// and takes its own line of it. An inward one stays out and the planners
// count nothing from it; to it an outsider is worth 1-xenophobia of a teammate
// and it relieves plots whose residents are worth half a teammate or more.
func (w *world) relief() *Offer {
	v := w.v
	var targets []blighted
	var givers []giver
	var reps []int
	for i := range v.Plots {
		p := &v.Plots[i]
		if rep, ok := p.Roles["trade"]; ok && p.Government {
			reps = append(reps, rep)
		}
	}
	food := w.publicFood(reps)
	for i := range v.Plots {
		p := &v.Plots[i]
		rep, ok := p.Roles["trade"]
		if !ok || !p.Government {
			continue
		}
		g := giver{id: rep, plot: p.ID, spare: max(0, food[rep]-w.need), planner: w.open(rep)}
		if !g.planner && w.typeOf(rep) == typeInward {
			g.spare = 0
		}
		givers = append(givers, g)
		if p.CropEvent == "blight" && p.AidNeeded > 0 {
			strangers := 0
			for _, id := range p.Residents {
				if !w.mate(id) {
					strangers++
				}
			}
			dear := w.t.Xenophobia*float64(strangers) <= 0.5*float64(len(p.Residents))
			targets = append(targets, blighted{plot: p.ID, need: p.AidNeeded, rep: rep, dear: dear})
		}
	}
	if len(targets) == 0 {
		return nil
	}
	if !planRelief || !w.open(w.me()) {
		// What the built-in representatives do: give to the first blighted plot
		// that is not their own. An inward one passes over plots it does not hold dear.
		for _, t := range targets {
			if amount := min(v.Self.Food-w.need, t.need); t.plot != w.plot.ID && t.dear && amount > 0 {
				return &Offer{To: t.rep, Amount: amount}
			}
		}
		return nil
	}
	sort.Slice(givers, func(i, j int) bool { return givers[i].id < givers[j].id })
	choice := reliefPlan(givers, targets)
	mine := -1
	for i, g := range givers {
		if g.id == w.me() {
			mine = i
		}
	}
	if mine < 0 || choice[mine] < 0 {
		return nil
	}
	t := targets[choice[mine]]
	left := t.need
	for i := 0; i < mine; i++ {
		if givers[i].planner && choice[i] == choice[mine] {
			left -= min(givers[i].spare, left)
		}
	}
	amount := min(left, givers[mine].spare, v.Self.Food-w.need)
	if amount <= 0 {
		return nil
	}
	return &Offer{To: t.rep, Amount: amount}
}

// reliefPlan assigns each planner representative to one blighted plot, or to
// none. The other representatives are assumed to do what the built-in ones
// do: all give to the first blighted plot that is not their own. The plan
// saves as many residents as possible on that assumption, then as many as
// possible without it, then sends as little as possible.
func reliefPlan(givers []giver, targets []blighted) []int {
	choice := make([]int, len(givers))
	foreign := make([]int, len(targets))
	var ours []int
	for i, g := range givers {
		choice[i] = -1
		if g.planner {
			if g.spare > 0 {
				ours = append(ours, i)
			}
			continue
		}
		for j, t := range targets {
			if t.plot != g.plot {
				foreign[j] += min(g.spare, t.need)
				break
			}
		}
	}
	if len(ours) == 0 {
		return choice
	}
	score := func(pick []int) (model, robust, sent int) {
		sum := make([]int, len(targets))
		for n, i := range ours {
			if pick[n] >= 0 {
				sum[pick[n]] += givers[i].spare
			}
		}
		for j, t := range targets {
			delivered := min(sum[j], t.need)
			sent += delivered
			if delivered+foreign[j] >= t.need {
				model += t.need
			}
			if delivered >= t.need {
				robust += t.need
			}
		}
		return
	}
	plans := 1
	for range ours {
		plans *= len(targets) + 1
		if plans > planLimit {
			break
		}
	}
	best := make([]int, len(ours))
	for n := range best {
		best[n] = -1
	}
	if plans <= planLimit {
		pick := append([]int(nil), best...)
		bm, br, bs := score(pick)
		for {
			// Step to the next plan like an odometer, skipping a representative's own plot.
			n := 0
			for n < len(pick) {
				pick[n]++
				if pick[n] < len(targets) && targets[pick[n]].plot == givers[ours[n]].plot {
					pick[n]++
				}
				if pick[n] < len(targets) {
					break
				}
				pick[n] = -1
				n++
			}
			if n == len(pick) {
				break
			}
			m, r, s := score(pick)
			if m > bm || (m == bm && r > br) || (m == bm && r == br && s < bs) {
				bm, br, bs = m, r, s
				copy(best, pick)
			}
		}
	} else {
		// Too many plots to try every plan: cover the cheapest plots first with the fullest stores.
		order := make([]int, len(targets))
		for j := range order {
			order[j] = j
		}
		sort.SliceStable(order, func(a, b int) bool { return targets[order[a]].need < targets[order[b]].need })
		for _, j := range order {
			left := targets[j].need - foreign[j]
			var taken []int
			free := make([]int, 0, len(ours))
			for n := range ours {
				if best[n] < 0 && givers[ours[n]].plot != targets[j].plot {
					free = append(free, n)
				}
			}
			sort.SliceStable(free, func(a, b int) bool { return givers[ours[free[a]]].spare > givers[ours[free[b]]].spare })
			for _, n := range free {
				if left <= 0 {
					break
				}
				left -= givers[ours[n]].spare
				taken = append(taken, n)
			}
			if left <= 0 {
				for _, n := range taken {
					best[n] = j
				}
			}
		}
	}
	for n, i := range ours {
		choice[i] = best[n]
	}
	return choice
}

// care feeds a teammate on my plot who cannot cover tonight's meal. On a
// failing field it also tops up the teammate with the smallest store.
func (w *world) care() *Offer {
	spare := w.v.Self.Food - w.need
	if spare <= 0 {
		return nil
	}
	threshold, fill := w.need, 2*w.need
	if w.defending(false) {
		threshold, fill = w.v.Settings.PersonalCapacity/2, w.v.Settings.PersonalCapacity
	}
	food := w.publicFood(w.mates)
	best := -1
	for _, id := range w.mates {
		f, ok := food[id]
		if id == w.me() || !ok || f >= threshold {
			continue
		}
		if best < 0 || f < food[best] {
			best = id
		}
	}
	if best < 0 {
		return nil
	}
	return &Offer{To: best, Amount: min(spare, fill-food[best])}
}

// ---------------------------------------------------------------- eating

// eat takes tonight's meal, then eats what is spare: every extra carrot
// scores a point whenever it is eaten, so nothing is kept beyond the reserve.
// A representative eats only above its store's target. All free mind is thought.
func (w *world) eat() Action {
	food := w.v.Self.Food
	meal := min(food, w.meal())
	keep := w.reserve()
	if w.iAmRep() && !w.closing() {
		keep = max(keep, w.repTarget())
	}
	extra := max(0, food-meal-keep)
	return Action{Eat: meal + extra, Think: signedThink(w.freeMind(), w.typeCode()+typeCodes*w.team)}
}

// signedThink spends all free mind except the sliver needed to end the
// amount, counted in millionths, with a code and the family mark.
func signedThink(free float64, code int) float64 {
	const span = familyMod * 100
	tail := int64(code*familyMod + familyMark)
	units := int64(math.Round(free * 1e6))
	marked := (units-tail)/span*span + tail
	if units < tail || marked <= 0 {
		return free
	}
	return float64(marked) / 1e6
}

// readSignature returns the code a think amount was signed with, type and
// team mark together, or 0 when it carries no valid signature.
func readSignature(amount float64) int {
	units := int64(math.Round(amount * 1e6))
	code := int(units / familyMod % 100)
	if units%familyMod != familyMark || code%2 == 0 || code >= typeCodes*teamMarks {
		return 0
	}
	return code
}
