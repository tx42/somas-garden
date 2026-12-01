//go:build agent

package main

import (
	"encoding/json"
	"math"
	"sort"
	"strconv"
	"strings"
)

// ─────────────────────────────────────────────────────────────────────────────
// SECTION A — identity. Strategy side does not need to change it.
//
// 1) 4-digit marker, 2 days of agreement
//    mintMarker: FNV-1a over the team part of the roster name -> 1000..9999.
//    stamp: eating writes it into the last four decimals of Think.
//    readMarker: anyone reads it back from the public think events.
//    allyDays = 2: an id must show our marker on two different days.
//
// 2) Where it lives: v.Memory, the only thing the monthly reset keeps.
//    {"m":2229,"n":3,"p":{"12":{"d":3,"t":true},"57":{"d":0,"t":false}}}
//    m = own marker, n = folded up to absoluteDay, p = one row per id,
//    d = days our marker was seen, t = d >= allyDays. Strangers get rows too.
//
// 3) How Decide uses it
//    eating: a.Think = stamp(v, mintMarker(v.Self.Name))
//    close:  j := loadJournal(v); observe(v, &j); a.Memory = marshal(j)
//    any:    ally(loadJournal(v), target)
//    observe is close-only: decisions are collected before any of them execute.
// ─────────────────────────────────────────────────────────────────────────────

const (
	markerBase = 1000 // keep 0..999 free: 0 means "no marker"
	allyDays   = 2    // days of agreement before an id counts as a teammate
)

// mintMarker derives the tribe marker from the roster name "<team> <nn>".
func mintMarker(name string) int {
	if i := strings.LastIndexByte(name, ' '); i > 0 {
		name = name[:i]
	}
	h := uint32(2166136261)
	for i := 0; i < len(name); i++ {
		h ^= uint32(name[i])
		h *= 16777619
	}
	return markerBase + int(h%9000)
}

// availableOf mirrors the engine spend cap; pledges are frozen mind, not ours.
func availableOf(v View) float64 {
	x := v.Self.Mind
	for _, p := range v.Self.Pledges {
		x -= p
	}
	if x < 0 {
		return 0
	}
	return x
}

// stamp writes the marker into the four lowest decimal places of Think.
func stamp(v View, marker int) float64 {
	base := math.Floor(availableOf(v)*100-1) / 100
	if base < 1 {
		return 0
	}
	return base + float64(marker)/1e6
}

// readMarker recovers the four-digit payload from a think amount.
func readMarker(amount float64) int {
	if !(amount > 0) || math.IsInf(amount, 0) {
		return 0
	}
	return int(int64(math.Round(amount*1e6)) % 10000)
}

// peer is one journal row; Days is primary and Team is derived from it.
type peer struct {
	Days uint8 `json:"d"`
	Team bool  `json:"t"`
}

// journal is the whole memory payload; monthly reset keeps Memory only.
type journal struct {
	Marker int          `json:"m"`
	Day    int          `json:"n"`
	Peers  map[int]peer `json:"p"`
}

// loadJournal rebuilds the table; the marker is recomputed, never trusted from disk.
func loadJournal(v View) journal {
	j := journal{
		Marker: mintMarker(v.Self.Name),
		Day:    v.AbsoluteDay - 1, Peers: map[int]peer{},
	}
	if len(v.Memory) == 0 {
		return j
	}
	var old journal
	if json.Unmarshal(v.Memory, &old) != nil {
		return j
	}
	if old.Peers != nil {
		j.Peers = old.Peers
	}
	if old.Day > j.Day {
		j.Day = old.Day
	}
	return j
}

// observe folds one day of the public ledger into the table. Call it in close only.
func observe(v View, j *journal) {
	for _, e := range v.Actions {
		if e.AbsoluteDay <= j.Day || e.Actor < 0 {
			continue
		}
		p := j.Peers[e.Actor]
		if e.Kind == "think" && readMarker(e.Amount) == j.Marker {
			if p.Days < 255 {
				p.Days++
			}
			p.Team = p.Days >= allyDays
		}
		j.Peers[e.Actor] = p
	}
	if v.AbsoluteDay > j.Day {
		j.Day = v.AbsoluteDay
	}
}

// ally is the only identity question the strategy layer needs.
func ally(j journal, id int) bool {
	p, ok := j.Peers[id]
	return ok && p.Team
}

// ─────────────────────────────────────────────────────────────────────────────
// SECTION B — strategy. Spies (team index 1..spyCount) only.
//
// 1) Memory, spies only: top-level keys beside m, n, p.
//    {"profiles":{"57":{"v":{"2":{"nt":3,"ynt":2,"yt":5}},"p":{"lp":1},"s":{..}}},
//     "last":12,"supLast":12,"placeMonth":1,"months":0,"score":0}
//    v = votes per category, p = place, s = support per candidate.
//
// 2) Prediction: Yes/(Yes+No) > p/q  <=>  D = (q-p)·Yes - p·No > 0.
//    voteForecast builds P(D); PassWith(yes, no) is one lookup.
//
// 3) Roles: main plot = smallest. Spies 1..nA on plot A, rest on B.
//    The lowest-id teammate on a spy plot founds and runs for Trade.
//    No politics until identified(); spies still stamp every day.
// ─────────────────────────────────────────────────────────────────────────────

// voteRec is one resident on one proposal category, counted in tokens since API 8.
type voteRec struct {
	N_Tok    int `json:"nt,omitempty"`  // times in the electorate
	YesN_Tok int `json:"ynt,omitempty"` // Yes votes
	NoN_Tok  int `json:"ont,omitempty"` // No votes
	Yes_Tok  int `json:"yt,omitempty"`  // tokens committed on Yes
	No_Tok   int `json:"ot,omitempty"`  // tokens committed on No
}

// placeRec is where an agent settled and how often it moves.
type placeRec struct {
	LastPlot int `json:"lp"`           // plot last month
	StayN    int `json:"sn,omitempty"` // months on the same plot as the month before
	MoveN    int `json:"mn,omitempty"` // months on a different plot
}

// supportRec is how one voter treated one of our Trade candidates.
type supportRec struct {
	ForN       int `json:"fn,omitempty"` // Yes on electing the candidate
	ForTok     int `json:"ft,omitempty"` // tokens on those votes
	AgainstN   int `json:"an,omitempty"` // No on its election, or Yes on revoking it
	AgainstTok int `json:"at,omitempty"` // tokens on those votes
	RivalN     int `json:"rn,omitempty"` // Yes for a rival, same day and office
}

// profile is one row per agent id; Place stays nil until its plot is seen.
type profile struct {
	Votes map[int]voteRec    `json:"v,omitempty"` // key = category 0 to 18
	Place *placeRec          `json:"p,omitempty"`
	Sup   map[int]supportRec `json:"s,omitempty"` // key = candidate ID
}

// spyMemory sits at the top level of v.Memory beside m, n, p; names never overlap.
type spyMemory struct {
	Profiles   map[int]*profile `json:"profiles"`   // key = agent ID
	Last       int              `json:"last"`       // watermark of Votes
	SupLast    int              `json:"supLast"`    // watermark of Sup
	PlaceMonth int              `json:"placeMonth"` // watermark of Place
	// journal from loadJournal, for ally; not saved here
	journal `json:"-"`
	// Kept from public/society-example.go.
	Months int     `json:"months"` // months completed
	Score  float64 `json:"score"`  // score at the last month end
}

// prof returns the profile of id, creating it if needed.
func (m *spyMemory) prof(id int) *profile {
	p := m.Profiles[id]
	if p == nil {
		p = &profile{}
		m.Profiles[id] = p
	}
	return p
}

// identified: no politics until Section A has confirmed at least one teammate.
func identified(m *spyMemory) bool {
	for _, p := range m.Peers {
		if p.Team {
			return true
		}
	}
	return false
}

// memCategory maps a proposal to category 0..18, or -1 if unknown.
func memCategory(in Proposal) int {
	switch in.Kind {
	case "found":
		// 0 found: Yes > No tokens and 10 mind from Yes voters plus pledges
		return 0
	case "dissolve":
		// 1 dissolve: rules and roles end with it
		return 1
	case "elect", "revoke":
		base := 2
		if in.Kind == "revoke" {
			base = 4
		}
		switch in.Key {
		case "trade":
			// 2 elect / 4 revoke Trade: 60-carrot store, local gifts, blight relief
			return base
		case "justice":
			// 3 elect / 5 revoke Justice: sanctions recorded quota breaches
			return base + 1
		}
	case "repeal":
		// repeal: back to the default
		switch in.Key {
		case "harvestOrder":
			// 6 harvestOrder
			return 6
		case "quota":
			// 7 quota
			return 7
		case "threshold":
			// 8 threshold (back to 0.5)
			return 8
		case "tokenAllocation":
			// 9 tokenAllocation (back to 6 a day)
			return 9
		}
	case "policy":
		switch in.Key + "/" + in.Rule.Mode {
		case "harvestOrder/ranked":
			// 10 Borda harvest order
			return 10
		case "harvestOrder/random":
			// 11 random harvest order
			return 11
		case "quota/limited":
			// 12 advisory per-harvest limit; breaches recorded
			return 12
		case "quota/unlimited":
			// 13 no limit
			return 13
		case "threshold/voters":
			// 14 retired in API 8; kept so numbers do not shift
			return 14
		case "threshold/tokens":
			// 15 token share for later rule changes; found/dissolve/elect/revoke stay 0.5
			return 15
		case "tokenAllocation/equal":
			// 16 same daily grant for everyone
			return 16
		case "tokenAllocation/restraint", "tokenAllocation/productivity":
			// 17 base + Limit/max(1, yesterday's harvest); "productivity" is the old name
			return 17
		case "tokenAllocation/participation", "tokenAllocation/alignment":
			// 18 base + yesterday's votes/Limit; "alignment" is the old name
			return 18
		}
	}
	return -1
}

// memLoad reads the spy keys (journal is tagged "-") and the journal via loadJournal.
func memLoad(v View) spyMemory {
	var m spyMemory
	if len(v.Memory) > 0 && json.Unmarshal(v.Memory, &m) != nil {
		m = spyMemory{}
	}
	if m.Profiles == nil {
		m.Profiles = map[int]*profile{}
	}
	m.journal = loadJournal(v)
	return m
}

// settled: closed in (watermark, today] and actually voted on. Do not test "passed":
// by close a winner is already "scheduled"; cancelled ballots have no electorate.
func settled(status string, electorate int, closes, watermark, today int) bool {
	return status != "open" && electorate > 0 && closes > watermark && closes <= today
}

// memUpdate folds every settled ballot on every plot into Votes. Close and month_end only.
func memUpdate(m *spyMemory, v View) {
	for _, q := range v.Proposals {
		if q == nil || !settled(q.Status, len(q.Electorate), q.Closes, m.Last, v.AbsoluteDay) {
			continue
		}
		c := memCategory(q.Input)
		if c < 0 {
			continue
		}
		// the ballot's own electorate; abstaining only raises nt
		for id := range q.Electorate {
			p := m.prof(id)
			if p.Votes == nil {
				p.Votes = map[int]voteRec{}
			}
			r := p.Votes[c]
			r.N_Tok++
			switch q.Votes[id] {
			case "yes":
				r.YesN_Tok++
				r.Yes_Tok += q.TokenSpends[id]
			case "no":
				r.NoN_Tok++
				r.No_Tok += q.TokenSpends[id]
			}
			p.Votes[c] = r
		}
	}
	if v.AbsoluteDay > m.Last {
		m.Last = v.AbsoluteDay
	}
}

// supUpdate records each voter's stance on our Trade candidates and Yes votes for rivals.
func supUpdate(m *spyMemory, v View) {
	type slot struct{ plot, day int }
	ours := map[slot][]int{} // teammate candidates per plot and day
	for _, q := range v.Proposals {
		if q == nil || q.Input.Key != "trade" || !settled(q.Status, len(q.Electorate), q.Closes, m.SupLast, v.AbsoluteDay) {
			continue
		}
		t := q.Input.Target
		if !ally(m.journal, t) {
			continue
		}
		if q.Input.Kind == "elect" {
			ours[slot{q.Plot, q.Closes}] = append(ours[slot{q.Plot, q.Closes}], t)
		}
		for id, choice := range q.Votes {
			p := m.prof(id)
			if p.Sup == nil {
				p.Sup = map[int]supportRec{}
			}
			r := p.Sup[t]
			tok := q.TokenSpends[id]
			switch {
			case q.Input.Kind == "elect" && choice == "yes":
				r.ForN++
				r.ForTok += tok
			case q.Input.Kind == "elect" && choice == "no", q.Input.Kind == "revoke" && choice == "yes":
				r.AgainstN++
				r.AgainstTok += tok
			default:
				continue
			}
			p.Sup[t] = r
		}
	}
	// rivals: a non-teammate for Trade, same plot and day
	for _, q := range v.Proposals {
		if q == nil || q.Input.Kind != "elect" || q.Input.Key != "trade" || ally(m.journal, q.Input.Target) ||
			!settled(q.Status, len(q.Electorate), q.Closes, m.SupLast, v.AbsoluteDay) {
			continue
		}
		for _, t := range ours[slot{q.Plot, q.Closes}] {
			for id, choice := range q.Votes {
				if choice != "yes" {
					continue
				}
				p := m.prof(id)
				if p.Sup == nil {
					p.Sup = map[int]supportRec{}
				}
				r := p.Sup[t]
				r.RivalN++
				p.Sup[t] = r
			}
		}
	}
	if v.AbsoluteDay > m.SupLast {
		m.SupLast = v.AbsoluteDay
	}
}

// placeUpdate records once a month, on day 1, where every agent settled.
func placeUpdate(m *spyMemory, v View) {
	if v.Day != 1 || v.Month <= m.PlaceMonth {
		return
	}
	for _, pl := range v.Plots {
		for _, id := range pl.Residents {
			p := m.prof(id)
			switch {
			case p.Place == nil:
				p.Place = &placeRec{LastPlot: pl.ID}
			case p.Place.LastPlot == pl.ID:
				p.Place.StayN++
			default:
				p.Place.MoveN++
				p.Place.LastPlot = pl.ID
			}
		}
	}
	m.PlaceMonth = v.Month
}

// memSave merges the journal (if j) and spy keys (if m) into the current memory,
// keeping every other key. Like Section A, nothing is written above the memory limit.
func memSave(v View, j *journal, m *spyMemory) json.RawMessage {
	all := map[string]json.RawMessage{}
	_ = json.Unmarshal(v.Memory, &all)
	merge := func(x any) {
		b, _ := json.Marshal(x)
		var keys map[string]json.RawMessage
		if json.Unmarshal(b, &keys) == nil {
			for k, val := range keys {
				all[k] = val
			}
		}
	}
	if j != nil {
		merge(j)
	}
	if m != nil {
		merge(m)
	}
	b, err := json.Marshal(all)
	limit := v.Settings.MemoryBytes
	if limit <= 0 {
		limit = 1 << 20
	}
	if err != nil || len(b) > limit {
		return nil
	}
	return b
}

// votePrior is the Laplace prior per outcome (Yes, No, no vote): a stranger starts at 1/3 each.
const votePrior = 1.0

// voterModel is our guess of how one resident votes on one ballot.
type voterModel struct {
	pYes, pNo float64 // chance it votes Yes, No; the rest is no vote
	tYes, tNo int     // tokens it commits when voting Yes, No
}

// ballotForecast is one ballot before our own vote; outside users need only ID, PPass, PassWith.
type ballotForecast struct {
	ID    string
	PPass float64 // chance it passes if we do not vote

	// for PassWith
	all          bool      // fraction is 1: every token must be Yes
	wYes, wNo    int       // D = wYes×Yes − wNo×No, that is wYes = q−p, wNo = p
	minD         int       // smallest possible D
	tail         []float64 // tail[i] = chance that D ≥ minD+i
	pNoneVotesNo float64   // fraction 1 only: chance nobody votes No
	pNobody      float64   // fraction 1 only: chance nobody votes at all
}

// voteFraction writes a fraction below 1 as p/q with q <= 100, exact when possible.
func voteFraction(frac float64) (p, q int) {
	best, bp, bq := 2.0, 1, 2 // best = distance to frac so far
	for q := 1; q <= 100; q++ {
		p := int(math.Round(frac * float64(q)))
		if p < 0 || p >= q {
			continue
		}
		if d := math.Abs(frac - float64(p)/float64(q)); d < best-1e-12 {
			best, bp, bq = d, p, q
		}
		if best < 1e-9 { // exact: stop at the smallest denominator
			break
		}
	}
	return bp, bq
}

// voteModel: pYes = (Yes+1)/(n+3), pNo = (No+1)/(n+3), tYes/tNo = mean tokens, at least 1.
// e.g. 3 Yes in 4 ballots with 6 tokens -> pYes 4/7, pNo 1/7, tYes 2.
func voteModel(m *spyMemory, resident, category int) voterModel {
	var r voteRec // a stranger has an empty record
	if p := m.Profiles[resident]; p != nil {
		r = p.Votes[category]
	}
	n := float64(r.N_Tok) + 3*votePrior
	vm := voterModel{
		pYes: (float64(r.YesN_Tok) + votePrior) / n,
		pNo:  (float64(r.NoN_Tok) + votePrior) / n,
		tYes: 1,
		tNo:  1,
	}
	if r.YesN_Tok > 0 {
		vm.tYes = max(1, int(math.Round(float64(r.Yes_Tok)/float64(r.YesN_Tok))))
	}
	if r.NoN_Tok > 0 {
		vm.tNo = max(1, int(math.Round(float64(r.No_Tok)/float64(r.NoN_Tok))))
	}
	return vm
}

// votePredict forecasts every ballot our plot closes today, leaving our own vote out.
func votePredict(v View, m *spyMemory) []ballotForecast {
	if v.Self.Plot < 0 || v.Self.Plot >= len(v.Plots) {
		return nil
	}
	residents := v.Plots[v.Self.Plot].Residents
	var out []ballotForecast
	for _, q := range v.Proposals {
		// open, our plot, closing today
		if q == nil || q.Status != "open" || q.Plot != v.Self.Plot || q.Closes != v.AbsoluteDay {
			continue
		}
		c := memCategory(q.Input)
		models := make([]voterModel, 0, len(residents))
		for _, id := range residents {
			if id != v.Self.ID {
				models = append(models, voteModel(m, id, c))
			}
		}
		out = append(out, voteForecast(q.ID, q.Fraction, models))
	}
	return out
}

// voteForecast builds the distribution of D by adding residents one by one;
// equal D values merge. Fraction 1 has a closed form instead.
func voteForecast(id string, fraction float64, models []voterModel) ballotForecast {
	fc := ballotForecast{ID: id}

	// fraction 1: P(nobody votes No) - P(nobody votes)
	if fraction >= 1 {
		fc.all, fc.pNoneVotesNo, fc.pNobody = true, 1, 1
		for _, vm := range models {
			fc.pNoneVotesNo *= 1 - vm.pNo
			fc.pNobody *= 1 - vm.pYes - vm.pNo
		}
		fc.PPass = fc.PassWith(0, 0)
		return fc
	}

	// D = (q-p)·Yes - p·No
	p, q := voteFraction(fraction)
	fc.wYes, fc.wNo = q-p, p

	// D ranges from all-No to all-Yes; index = D - lo
	lo, hi := 0, 0
	for _, vm := range models {
		lo -= fc.wNo * vm.tNo
		hi += fc.wYes * vm.tYes
	}
	fc.minD = lo

	// each resident moves D up (Yes), down (No) or not at all
	dist := make([]float64, hi-lo+1) // dist[i] = chance that D = lo+i
	next := make([]float64, len(dist))
	dist[-lo] = 1
	for _, vm := range models {
		up, down := fc.wYes*vm.tYes, fc.wNo*vm.tNo
		none := 1 - vm.pYes - vm.pNo
		for i := range next {
			next[i] = 0
		}
		for i, chance := range dist {
			if chance == 0 {
				continue
			}
			next[i] += chance * none // no vote: D unchanged
			if i+up < len(next) {
				next[i+up] += chance * vm.pYes // Yes: D goes up
			}
			if i-down >= 0 {
				next[i-down] += chance * vm.pNo // No: D goes down
			}
		}
		dist, next = next, dist
	}

	// tail[i] = P(D >= lo+i)
	fc.tail = make([]float64, len(dist)+1)
	for i := len(dist) - 1; i >= 0; i-- {
		fc.tail[i] = fc.tail[i+1] + dist[i]
	}
	fc.PPass = fc.PassWith(0, 0)
	return fc
}

// PassWith is the pass chance after our yes/no tokens: they shift D, so one lookup in tail.
// e.g. fraction 0.5: PassWith(3, 0) = P(D >= -2).
func (fc ballotForecast) PassWith(yes, no int) float64 {
	if fc.all {
		// fraction 1: our No fails it; our Yes guarantees someone voted Yes
		if no > 0 {
			return 0
		}
		if yes > 0 {
			return fc.pNoneVotesNo
		}
		return math.Max(0, fc.pNoneVotesNo-fc.pNobody)
	}
	// pass iff D + shift > 0
	shift := fc.wYes*yes - fc.wNo*no
	i := (1 - shift) - fc.minD // index into tail
	switch {
	case i <= 0: // even the lowest D passes
		return math.Min(1, fc.tail[0])
	case i >= len(fc.tail): // even the highest D fails
		return 0
	}
	return math.Min(1, fc.tail[i])
}

// Tunables, see docs/SPY_STRATEGY.md section 15.1.
const (
	spyCount       = 10   // team indices 1..spyCount are spies (to agree)
	satisfiedDays  = 2    // days 1..2 of the game play as ordinary residents
	voteShare      = 0.25 // ρ: share of votable mind spent on ballots
	majorityYes    = 0.7  // vote Yes at or above this PPass
	majorityNo     = 0.3  // vote No at or below this PPass
	threatClose    = 0.10 // threats this close in PPass are ranked by sponsors
	reserveLow     = 3    // keep at least this many carrots after eating
	reserveHigh    = 4    // harvest up to this many after eating
	tradeReserve   = 30   // Trade's relief reserve
	mindKeep       = 8    // keep this much mind; think only above it
	supporterGift  = 2    // carrots per gift to a supporter
	electShareLow  = 0.50 // election and founding token share range
	electShareHigh = 0.75
)

// myIndex reads the team index from the roster name "<team> <nn>", or -1.
func myIndex(v View) int {
	name := strings.TrimSpace(v.Self.Name)
	n, err := strconv.Atoi(name[strings.LastIndex(name, " ")+1:])
	if err != nil {
		return -1
	}
	return n
}

// isSpy: team indices 1..spyCount are spies.
func isSpy(v View) bool {
	i := myIndex(v)
	return i >= 1 && i <= spyCount
}

// mainPlot is the smallest plot, ties to the lower id.
func mainPlot(v View) int {
	best := 0
	for i, p := range v.Plots {
		if p.Capacity < v.Plots[best].Capacity {
			best = i
		}
	}
	return best
}

// spyPlots lists non-main plots with a confirmed teammate; a spy Trade finds the other spy plot here.
func spyPlots(v View, j journal) []int {
	var out []int
	main := mainPlot(v)
	for _, p := range v.Plots {
		if p.ID == main {
			continue
		}
		for _, id := range p.Residents {
			if ally(j, id) {
				out = append(out, p.ID)
				break
			}
		}
	}
	return out
}

// matesOn lists confirmed teammates on a plot, ascending id.
func matesOn(v View, m *spyMemory, plot int) []int {
	var out []int
	for _, id := range v.Plots[plot].Residents {
		if ally(m.journal, id) {
			out = append(out, id)
		}
	}
	sort.Ints(out)
	return out
}

// ourTrade returns the plot's Trade if it is a confirmed teammate.
func ourTrade(v View, m *spyMemory, plot int) (int, bool) {
	id, ok := v.Plots[plot].Roles["trade"]
	if !ok || !ally(m.journal, id) {
		return -1, false
	}
	return id, true
}

// candidate is the lowest-id confirmed teammate on a plot, or -1.
func candidate(v View, m *spyMemory, plot int) int {
	if ms := matesOn(v, m, plot); len(ms) > 0 {
		return ms[0]
	}
	return -1
}

// supportScore is ForTok - AgainstTok, the For part discounted for rival backers.
func supportScore(r supportRec) float64 {
	s := -float64(r.AgainstTok)
	if r.ForN > 0 {
		s += float64(r.ForTok) * float64(r.ForN) / float64(r.ForN+r.RivalN)
	}
	return s
}

// chanceOn estimates the chance an agent settles on plot from its stay/move record.
func chanceOn(p *profile, plot, plots int) float64 {
	if p.Place == nil || plots < 2 {
		return 1 / float64(max(1, plots))
	}
	stay := float64(p.Place.StayN+1) / float64(p.Place.StayN+p.Place.MoveN+2)
	if p.Place.LastPlot == plot {
		return stay
	}
	return (1 - stay) / float64(plots-1)
}

// spyPlotPair picks spy plots A and B from memory and capacities only, so every spy agrees.
// Fallback: the richest plots below the largest, ties to the lower id.
func spyPlotPair(v View, m *spyMemory) (int, int) {
	main := mainPlot(v)
	n := len(v.Plots)
	score := make([]float64, n)
	// fixed order: every spy gets bit-identical scores
	ids := make([]int, 0, len(m.Profiles))
	for id := range m.Profiles {
		ids = append(ids, id)
	}
	sort.Ints(ids)
	for _, id := range ids {
		p := m.Profiles[id]
		s := 0.0
		cands := make([]int, 0, len(p.Sup))
		for c := range p.Sup {
			cands = append(cands, c)
		}
		sort.Ints(cands)
		for _, c := range cands {
			s += supportScore(p.Sup[c])
		}
		if s == 0 {
			continue
		}
		for i := range v.Plots {
			score[i] += s * chanceOn(p, i, n)
		}
	}
	var picked []int
	order := make([]int, 0, n)
	for i := range v.Plots {
		if i != main && score[i] > 0 {
			order = append(order, i)
		}
	}
	sort.SliceStable(order, func(a, b int) bool { return score[order[a]] > score[order[b]] })
	picked = append(picked, order[:min(2, len(order))]...)
	// fallback: richest below the largest
	largest := 0
	for _, p := range v.Plots {
		largest = max(largest, p.Capacity)
	}
	rest := make([]int, 0, n)
	for i, p := range v.Plots {
		if i != main && p.Capacity < largest && !containsInt(picked, i) {
			rest = append(rest, i)
		}
	}
	sort.SliceStable(rest, func(a, b int) bool { return v.Plots[rest[a]].Capacity > v.Plots[rest[b]].Capacity })
	for _, i := range rest {
		if len(picked) >= 2 {
			break
		}
		picked = append(picked, i)
	}
	for i := range v.Plots { // tiny worlds: any other plot
		if len(picked) >= 2 {
			break
		}
		if i != main && !containsInt(picked, i) {
			picked = append(picked, i)
		}
	}
	for len(picked) < 2 {
		picked = append(picked, main)
	}
	return picked[0], picked[1]
}

// spyPlot: the first nA indices go to plot A, the rest to B; nA follows capacity (10 spies, equal plots: 1-5, 6-10).
func spyPlot(v View, m *spyMemory, index int) int {
	first, second := spyPlotPair(v, m)
	c1, c2 := v.Plots[first].Capacity, v.Plots[second].Capacity
	nA := spyCount / 2
	if c1+c2 > 0 {
		nA = int(math.Round(float64(spyCount) * float64(c1) / float64(c1+c2)))
	}
	nA = min(max(nA, 1), spyCount-1)
	if index <= nA {
		return first
	}
	return second
}

func containsInt(xs []int, x int) bool {
	for _, y := range xs {
		if y == x {
			return true
		}
	}
	return false
}

// stochasticRound rounds up with chance equal to the fraction: 2.4 -> 3 with chance 0.4.
func stochasticRound(x float64, rnd func() float64) int {
	whole := math.Floor(x)
	if rnd() < x-whole {
		return int(whole) + 1
	}
	return int(whole)
}

// spyVotes builds today's ordered votes (docs/SPY_STRATEGY.md section 5).
//
//	threats to our Trade: each spy on the plot takes one threat, all tokens on No;
//	otherwise found / our lowest-id nominee: Yes with 50..75% of tokens;
//	then follow the predicted majority, 1-2 tokens each, within mind × voteShare ballots.
//
// The mandatory vote comes first so the engine never rejects it for lack of tokens or mind.
func spyVotes(v View, m *spyMemory, rnd func() float64) []VoteChoice {
	plot := v.Plots[v.Self.Plot]
	tokens := v.Self.VotingTokens
	mind := v.Self.Mind - v.Self.Pledges["local"] // pledged mind cannot vote
	if tokens < 1 || mind+1e-7 < v.Settings.VoteCost {
		return nil
	}

	// 1) forecasts
	forecast := map[string]ballotForecast{}
	for _, fc := range votePredict(v, m) {
		forecast[fc.ID] = fc
	}
	tradeID, haveTrade := ourTrade(v, m, plot.ID)

	// 2) group today's ballots
	type threat struct {
		id       string
		pos      int // position in v.Proposals
		sponsors int // number of sponsors
		kind     int // 0 challenger, 1 dissolve, 2 revoke: lower is more dangerous
	}
	var mandatoryYes string // ballot we must vote Yes on, if any
	var threats []threat
	var others []string // ballots for majority voting
	lowestMateTarget := -1
	for pos, q := range v.Proposals {
		if q == nil || q.Status != "open" || q.Plot != plot.ID || q.Closes != v.AbsoluteDay {
			continue
		}
		in := q.Input
		switch {
		case in.Kind == "found":
			if !plot.Government {
				mandatoryYes = q.ID
			}
		case in.Kind == "elect" && in.Key == "trade" && haveTrade && in.Target != tradeID:
			threats = append(threats, threat{q.ID, pos, len(q.Sponsors), 0})
		case in.Kind == "dissolve" && haveTrade:
			threats = append(threats, threat{q.ID, pos, len(q.Sponsors), 1})
		case in.Kind == "revoke" && in.Key == "trade" && haveTrade && in.Target == tradeID:
			threats = append(threats, threat{q.ID, pos, len(q.Sponsors), 2})
		case in.Kind == "elect" && in.Key == "trade" && !haveTrade:
			// only the lowest-id teammate nominee, so we never split our tokens
			if ally(m.journal, in.Target) && (lowestMateTarget < 0 || in.Target < lowestMateTarget) {
				lowestMateTarget = in.Target
				mandatoryYes = q.ID
			}
		default:
			others = append(others, q.ID)
		}
	}

	var votes []VoteChoice
	tokensUsed := 0

	// 3) mandatory vote
	if len(threats) > 0 {
		// unforecast threats count as certain
		passChance := func(t threat, noTokens int) float64 {
			if fc, ok := forecast[t.id]; ok {
				return fc.PassWith(0, noTokens)
			}
			return 1
		}
		// danger: pass chance, then sponsors (within threatClose), kind, position
		sort.SliceStable(threats, func(i, j int) bool {
			a, b := threats[i], threats[j]
			pa, pb := passChance(a, 0), passChance(b, 0)
			if math.Abs(pa-pb) > threatClose {
				return pa > pb
			}
			if a.sponsors != b.sponsors {
				return a.sponsors > b.sponsors
			}
			if a.kind != b.kind {
				return a.kind < b.kind
			}
			return a.pos < b.pos
		})
		// every spy deals the same ascending-id round on public data and stops at itself
		noDealt := make([]int, len(threats)) // No tokens dealt to each threat
		myThreat := 0
		for _, id := range matesOn(v, m, plot.ID) {
			best := 0
			for t := range threats {
				if passChance(threats[t], noDealt[t]) > passChance(threats[best], noDealt[best]) {
					best = t
				}
			}
			noDealt[best] += tokens
			if id == v.Self.ID {
				myThreat = best
				break
			}
		}
		votes = append(votes, VoteChoice{Proposal: threats[myThreat].id, Choice: "no", Tokens: tokens})
		tokensUsed = tokens
	} else if mandatoryYes != "" {
		// random share so spies' spends differ
		share := electShareLow + (electShareHigh-electShareLow)*rnd()
		n := min(tokens, max(1, int(math.Ceil(share*float64(tokens)))))
		votes = append(votes, VoteChoice{Proposal: mandatoryYes, Choice: "yes", Tokens: n})
		tokensUsed = n
	}

	// 4) majority votes; the mandatory vote counts towards the budget
	budget := stochasticRound(mind*voteShare, rnd) - len(votes)
	type pick struct {
		id   string
		yes  bool
		sure float64 // distance of PPass from 0.5
	}
	var picks []pick
	for _, id := range others {
		fc, ok := forecast[id]
		if !ok {
			continue
		}
		switch {
		case fc.PPass >= majorityYes: // majority expected Yes
			picks = append(picks, pick{id, true, fc.PPass - 0.5})
		case fc.PPass <= majorityNo: // majority expected No
			picks = append(picks, pick{id, false, 0.5 - fc.PPass})
		}
		// unclear: abstain
	}
	sort.SliceStable(picks, func(i, j int) bool { return picks[i].sure > picks[j].sure })
	mindSpent := float64(len(votes)) * v.Settings.VoteCost
	for _, pk := range picks {
		if budget <= 0 || tokensUsed >= tokens || mind-mindSpent+1e-7 < v.Settings.VoteCost {
			break
		}
		n := min(tokens-tokensUsed, 1+int(rnd()*2)) // 1 or 2 tokens
		choice := "no"
		if pk.yes {
			choice = "yes"
		}
		votes = append(votes, VoteChoice{Proposal: pk.id, Choice: choice, Tokens: n})
		tokensUsed += n
		mindSpent += v.Settings.VoteCost
		budget--
	}
	return votes
}

// localNeed reads each local resident's latest Food and yesterday's meal from public events.
func localNeed(v View) (food map[int]int, ate map[int]int) {
	food, ate = map[int]int{}, map[int]int{}
	for _, e := range v.Actions {
		if e.Actor < 0 {
			continue
		}
		food[e.Actor] = e.Food
		if e.Kind == "eat" && e.AbsoluteDay == v.AbsoluteDay-1 {
			ate[e.Actor] = int(e.Amount)
		}
	}
	return food, ate
}

// tradeGift picks the Trade's single gift of the day, first match wins:
//
//	main plot blight > other spy plot blight > local starving   (may use the reserve)
//	stranger plot blight > local short > best supporter          (above the reserve only)
func tradeGift(v View, m *spyMemory) *Offer {
	daily := v.Settings.DailyFood
	all := v.Self.Food - daily  // may use the reserve
	above := all - tradeReserve // only above the reserve
	main := mainPlot(v)
	mine := v.Self.Plot
	spies := spyPlots(v, m.journal)
	gift := func(to, n int) *Offer {
		if n < 1 || to == v.Self.ID {
			return nil
		}
		return &Offer{To: to, Amount: n}
	}
	// blighted other plots that have a Trade to receive relief
	blighted := func(keep func(int) bool) (int, int) {
		best, need := -1, 0
		for _, p := range v.Plots {
			to, ok := p.Roles["trade"]
			if p.ID == mine || p.AidNeeded <= 0 || !ok || !keep(p.ID) {
				continue
			}
			if p.AidNeeded > need {
				best, need = to, p.AidNeeded
			}
		}
		return best, need
	}
	// 1) main plot blight
	if to, need := blighted(func(id int) bool { return id == main }); to >= 0 {
		if g := gift(to, min(need, all)); g != nil {
			return g
		}
	}
	// 2) other spy plot blight
	if to, need := blighted(func(id int) bool { return id != main && containsInt(spies, id) }); to >= 0 {
		if g := gift(to, min(need, all)); g != nil {
			return g
		}
	}
	food, ate := localNeed(v)
	// local gifts fit the recipient's free space
	local := func(to, n int) *Offer {
		if f, known := food[to]; known {
			n = min(n, v.Settings.PersonalCapacity-f)
		}
		return gift(to, n)
	}
	hungry := func(starving bool) (int, int) {
		best, least := -1, daily
		for _, id := range v.Plots[mine].Residents {
			f, known := food[id]
			if id == v.Self.ID || !known || f >= daily {
				continue
			}
			yesterday, seen := ate[id]
			if starving != (seen && yesterday < daily) {
				continue
			}
			if f < least {
				best, least = id, f
			}
		}
		return best, daily - least
	}
	// 3) local resident starving
	if id, n := hungry(true); id >= 0 {
		if g := local(id, min(n, all)); g != nil {
			return g
		}
	}
	// 4) stranger plot blight
	if to, need := blighted(func(id int) bool { return id != main && !containsInt(spies, id) }); to >= 0 {
		if g := gift(to, min(need, above)); g != nil {
			return g
		}
	}
	// 5) local resident short
	if id, n := hungry(false); id >= 0 {
		if g := local(id, min(n, above)); g != nil {
			return g
		}
	}
	// 6) best local supporter
	best, bestScore := -1, 0.0
	for _, id := range v.Plots[mine].Residents {
		p := m.Profiles[id]
		if id == v.Self.ID || p == nil {
			continue
		}
		s := 0.0
		for _, r := range p.Sup {
			s += supportScore(r)
		}
		if s > bestScore {
			best, bestScore = id, s
		}
	}
	if best >= 0 {
		return local(best, min(supporterGift, above))
	}
	return nil
}

// spyDonation is what a non-Trade spy gives the local Trade; everything but today's meal on main-plot blight.
func spyDonation(v View, m *spyMemory) int {
	rep, ok := v.Plots[v.Self.Plot].Roles["trade"]
	if !ok {
		return 0
	}
	daily := v.Settings.DailyFood
	n := max(0, v.Self.Food-daily-reserveHigh)
	if _, ours := ourTrade(v, m, v.Self.Plot); ours && v.Plots[mainPlot(v)].AidNeeded > 0 {
		n = max(0, v.Self.Food-daily) // main-plot blight: all but today's meal
	}
	// only what fits in the Trade's store
	if food, _ := localNeed(v); n > 0 {
		if f, known := food[rep]; known {
			n = min(n, max(0, v.Settings.RepresentativeCapacity-f))
		}
	}
	return n
}

// Decide routes spies to spyDecide. Everyone else keeps the pre-spy behaviour,
// except placement goes to the main plot: spy code treats teammates elsewhere as spies.
func Decide(v View) Action {
	if isSpy(v) {
		return spyDecide(v)
	}
	a := Action{}
	switch v.Phase {
	case "placement":
		p := mainPlot(v) // was: the least crowded plot
		a.PlotChoice = &p
	case "harvest":
		a.Harvest = max(0, 2*v.Settings.DailyFood-v.Self.Food)
	case "eating":
		a.Eat = min(v.Self.Food, v.Settings.DailyFood)
		a.Think = stamp(v, mintMarker(v.Self.Name)) // MUST: stamp the marker
	case "close":
		// MUST: fold Section A's journal; no spy memory
		j := loadJournal(v)
		observe(v, &j)
		a.Memory = memSave(v, &j, nil)
	}
	return a
}

// spyCloseMemory runs Section A's observe first, then the spy updates, and saves both.
func spyCloseMemory(v View) json.RawMessage {
	j := loadJournal(v)
	observe(v, &j)
	m := memLoad(v)
	m.journal = j
	memUpdate(&m, v)
	supUpdate(&m, v)
	placeUpdate(&m, v)
	return memSave(v, &j, &m)
}

// spyMonthEndMemory recounts before the reset (watermarks stop double counting) and records the month.
func spyMonthEndMemory(v View) json.RawMessage {
	m := memLoad(v)
	memUpdate(&m, v)
	supUpdate(&m, v)
	m.Months++
	m.Score = v.Self.Score
	return memSave(v, nil, &m)
}

// spyDecide is docs/SPY_STRATEGY.md phase by phase.
func spyDecide(v View) Action {
	a := Action{}
	early := v.AbsoluteDay <= satisfiedDays
	switch v.Phase {
	case "placement":
		m := memLoad(v)
		p := spyPlot(v, &m, myIndex(v))
		a.PlotChoice = &p
	case "harvest_order":
		// abstain: empty ranking
	case "harvest":
		if early {
			a.Harvest = max(0, 2*v.Settings.DailyFood-v.Self.Food)
			break
		}
		daily := v.Settings.DailyFood
		if v.Self.Food < daily+reserveLow {
			a.Harvest = daily + reserveHigh - v.Self.Food
		}
		if q := v.Plots[v.Self.Plot].Rules["quota"]; q.Mode == "limited" {
			a.Harvest = min(a.Harvest, max(0, int(q.Amount)-v.Self.Harvested))
		}
	case "pledges":
		if m := memLoad(v); !identified(&m) || v.Plots[v.Self.Plot].Government {
			break // no politics before teammates are known
		}
		// keep mind for a proposal and today's votes
		need := v.Settings.ProposalCost + v.Settings.VoteCost*math.Ceil(v.Self.Mind*voteShare+1)
		a.Pledge = map[string]float64{"local": max(0, v.Self.Mind-need)}
	case "proposals":
		plot := v.Plots[v.Self.Plot]
		m := memLoad(v)
		if !identified(&m) || plot.ID == mainPlot(v) || candidate(v, &m, plot.ID) != v.Self.ID {
			break // no politics before teammates are known
		}
		if !plot.Government {
			a.Proposals = []Proposal{{Kind: "found", Plot: plot.ID}}
		} else if _, ours := ourTrade(v, &m, plot.ID); !ours {
			a.Proposals = []Proposal{{Kind: "elect", Key: "trade", Target: v.Self.ID, Plot: plot.ID}}
		}
	case "voting":
		m := memLoad(v)
		if !identified(&m) {
			break // no politics before teammates are known
		}
		a.OrderedVotes = spyVotes(v, &m, NewRandom(v.RandomSeed).Float64)
	case "transfers":
		m := memLoad(v)
		if rep, ok := v.Plots[v.Self.Plot].Roles["trade"]; ok && rep == v.Self.ID {
			a.Gift = tradeGift(v, &m)
		} else {
			a.Donate = spyDonation(v, &m)
		}
	case "eating":
		a.Eat = min(v.Self.Food, v.Settings.DailyFood)
		if early {
			a.Think = stamp(v, mintMarker(v.Self.Name)) // MUST: stamp the marker
		} else {
			// think only above mindKeep: stamp a copy with it set aside
			rest := v
			rest.Self.Mind -= mindKeep
			a.Think = stamp(rest, mintMarker(v.Self.Name))
		}
	case "close":
		a.Memory = spyCloseMemory(v)
	case "month_end":
		a.Memory = spyMonthEndMemory(v)
	}
	return a
}
