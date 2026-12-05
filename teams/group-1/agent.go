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
	// Held is last month's banner plot plus one, 0 before the first month. The
	// plot reset every month wipes every other trace of where we stood, so this
	// is the only thing that lets a banner survive it.
	Held int `json:"h,omitempty"`
	// Trades is how many plots other than Held held a Trade at the last close.
	// Roles are wiped with the plots and only filled by the day-3 elections, so
	// at placement time no plot has an office yet and the only readable estimate
	// of the relief we can raise is what was true last month.
	Trades int `json:"t,omitempty"`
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
	j.Held = old.Held
	j.Trades = old.Trades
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
// SECTION B — memory. Every member keeps the same table; nothing in it is a
// spy secret any more, because there is no spy branch left to keep it for.
//
// 1) Top-level keys beside m, n, p:
//    {"profiles":{"57":{"s":{"8":{"fn":2,"ft":6}}}}, "supLast":12, "months":0, "score":0}
//    s = how that agent treated each of our candidates. It is the only tally the
//    seats read: rankOf orders the harvest by it and whip finds the allies by it.
//
// 2) Identity is the marker only: a think amount carrying our marker says a
//    teammate stood on the same plot that day. No roster index, no plot number.
// ─────────────────────────────────────────────────────────────────────────────

// supportRec is how one voter treated one of our Trade candidates.
type supportRec struct {
	ForN       int `json:"fn,omitempty"` // Yes on electing the candidate
	ForTok     int `json:"ft,omitempty"` // tokens on those votes
	AgainstN   int `json:"an,omitempty"` // No on its election, or Yes on revoking it
	AgainstTok int `json:"at,omitempty"` // tokens on those votes
	RivalN     int `json:"rn,omitempty"` // Yes for a rival, same day and office
}

// profile is one row per agent id: how that agent has treated our candidates.
type profile struct {
	Sup map[int]supportRec `json:"s,omitempty"` // key = candidate ID
}

// memory sits at the top level of v.Memory beside m, n, p; names never overlap.
// It holds only what a seat reads. The vote and placement tallies went out with
// the spy branch: a recount nobody reads costs memory and buys nothing.
type memory struct {
	Profiles map[int]*profile `json:"profiles"` // key = agent ID
	SupLast  int              `json:"supLast"`  // watermark of Sup
	// journal from loadJournal, for ally; not saved here
	journal `json:"-"`
	// Kept from public/society-example.go.
	Months int     `json:"months"` // months completed
	Score  float64 `json:"score"`  // score at the last month end
}

// prof returns the profile of id, creating it if needed.
func (m *memory) prof(id int) *profile {
	p := m.Profiles[id]
	if p == nil {
		p = &profile{}
		m.Profiles[id] = p
	}
	return p
}

// memLoad reads the saved keys (the journal is tagged "-") and the journal itself.
func memLoad(v View) memory {
	var m memory
	if len(v.Memory) > 0 && json.Unmarshal(v.Memory, &m) != nil {
		m = memory{}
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

// supUpdate records each voter's stance on our Trade and Justice candidates and
// Yes votes for rivals. Both offices are polled because rankOf reads the whole
// table: on an outpost the Justice ballot is often the only one that shows how
// the plot's residents treat us.
func supUpdate(m *memory, v View) {
	type slot struct {
		plot, day int
		key       string // office, so Trade and Justice ballots closing the same day never merge
	}
	ours := map[slot][]int{} // teammate candidates per plot, day and office
	for _, q := range v.Proposals {
		if q == nil || !ourOffice(q.Input.Key) ||
			!settled(q.Status, len(q.Electorate), q.Closes, m.SupLast, v.AbsoluteDay) {
			continue
		}
		t := q.Input.Target
		if !ally(m.journal, t) {
			continue
		}
		if q.Input.Kind == "elect" {
			k := slot{q.Plot, q.Closes, q.Input.Key}
			ours[k] = append(ours[k], t)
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
	// rivals: a non-teammate for the same office, same plot and day
	for _, q := range v.Proposals {
		if q == nil || q.Input.Kind != "elect" || !ourOffice(q.Input.Key) || ally(m.journal, q.Input.Target) ||
			!settled(q.Status, len(q.Electorate), q.Closes, m.SupLast, v.AbsoluteDay) {
			continue
		}
		for _, t := range ours[slot{q.Plot, q.Closes, q.Input.Key}] {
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

// ourOffice reports whether an office is one we contest, and so one whose
// ballots supUpdate learns from.
func ourOffice(key string) bool { return key == "trade" || key == "justice" }

// memSave merges the journal (if j) and the payload (if m) into the current memory,
// keeping every other key. Like Section A, nothing is written above the memory limit.
func memSave(v View, j *journal, m any) json.RawMessage {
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

const (
	// outpostCrew is how many of the fifty man the outposts instead of the
	// banner. It is a roster-index split, so every copy must agree on it.
	outpostCrew = 10
	// A thin day buys a two-day cushion rather than one; a normal day gathers
	// the meal only, because the field it comes from belongs to everybody.
	reserveLow  = 3 // harvest when we hold less than DailyFood + reserveLow
	reserveHigh = 4 // and top up to DailyFood + reserveHigh
	// fieldFloor is the stock a plot must keep per resident before anybody takes
	// a surplus. Growth is a share of the standing field while meals are a fixed
	// count per head, so a plot only feeds itself from residents*DailyFood/growth
	// upwards: two carrots and 40% is five per resident. Below that line every
	// harvest makes tomorrow's shortfall bigger, and the field hits zero with no
	// way back — a plot that opened full can be empty in eight days.
	fieldFloor = 5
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

// ─────────────────────────────────────────────────────────────────────────────
// SECTION P — premise 1: placement. This is the only part implemented so far.
//
// Four measured facts drive the rules below; none of them was guessed.
//
// 1) The field. Growth is 40% of the stock and does not depend on head-count,
//    while residents eat 2 each, so a plot holds its residents only while
//    `0.4*Stock >= 2*residents`, i.e. `Stock >= 5*residents`. Stock starts at
//    0.8*Capacity and never passes Capacity, so break-even is
//    `residents <= 0.16*Capacity`. Above it the field spirals to zero, and zero
//    growth is zero forever: the whole plot starves within days. Measured on a
//    400-capacity plot: 42 residents end the month at full stock, 57 are all
//    dead by day 30. Measured on a 600-capacity plot: 66 residents sit at full
//    stock for the whole month. `Capacity/7` is the line this file uses.
// 2) The vote is not head-count. `tally` counts *tokens*, every resident holds
//    `VotingTokens` (6) per day, and a vote costs one mind no matter how many
//    tokens ride on it. The built-in policies spend one token per vote, so six
//    residents who each spend all six tokens outvote thirty-six who spend one.
// 3) The world has no slack. Total capacity is `population * CapacityPerAgent`,
//    i.e. exactly `Capacity/10` per resident. Any plot where we are a majority
//    therefore needs more than its safe density, and it can only be safe if the
//    other teams leave it. They do not: g4 walks plots by capacity and g6 by a
//    golden-ratio hash, and neither looks at occupancy — measured, a plot we
//    fill with 26 of us is joined by 31 others and every one of the 57 dies.
// 4) Blight, not hunger, is what actually kills a plot. A blight bills exactly
//    `len(residents)` carrots, so crowding scales the casualty count linearly,
//    and the bill is only paid if another plot's Trade gifts carrots in. Of the
//    8 blights in the two-group replay, 5 killed their whole plot and every one
//    of those 5 was short by the full resident count. So the residents a plot may
//    hold are capped by the relief we can raise for it, not only by the field.
//
// So premise 1 has two levels, and this placement serves the stronger one that
// survives contact with the engine:
//
//   - keep the tribe alive: never stand where the field cannot feed us, and
//     never stand where a blight would outrun the relief our outposts can plant;
//   - hold the plot politically: concentrate on one banner plot, win its seats
//     with tokens rather than with bodies. Measured with 18 of us and 24 others
//     on a 400-capacity plot: we hold Justice. Head-count majority on that plot
//     is what kills it, so it is not the goal.
//
// Placement is one pass in a shuffled order and everybody is re-placed every
// month, so there is nothing to predict: read the plot as it stands, join while
// it can still feed us, and go where there is room when it cannot. Every rule
// below is written so that all 50 of us reach the same answer from the same
// view — anything that read "how many of us are already here" would hand the 50
// agents 50 different answers as the pass fills the plot. Which of us mans the
// banner is therefore decided by roster index, not by arrival (see inBanner).
// ─────────────────────────────────────────────────────────────────────────────

// Placement tunables. Every one of them is a measured line, not a guess.
const (
	// feedPerResident: the field holds `Capacity/feedPerResident` residents.
	// See fact 1 above; the old value of 10 was 40% too conservative.
	feedPerResident = 7
	// clusterShare is the concentration dial: the share of the tribe the banner
	// plot should hold. 0 spreads the tribe evenly, 1 piles all of it on one
	// plot. It is only an upper bound — lmax still decides, so raising it past
	// the plot's ceiling changes nothing.
	clusterShare = 0.50
	// clusterShareBlind is the dial for month 1, when no teammate can be named
	// yet and so no relief can be organised. Measured: the four month-one
	// blights all went unrescued and wiped their plot, so month 1 stays spread.
	clusterShareBlind = 0.25
	// reliefPerTrade is the relief one Trade is expected to plant on another
	// plot in one day. Measured on the two-group replay: donors planted 53, 49,
	// 54 and 48, but only when their store was full, so 30 is the honest average
	// for a Trade that has been harvesting all month. Raising it makes the field
	// the binding ceiling everywhere; lowering it makes the relief ceiling bite
	// and pushes the tribe onto the smaller plots.
	reliefPerTrade = 30
	// bannerMargin is how much more room another plot must offer before we give
	// up last month's banner. Without it the banner flips every month and
	// nothing about holding a plot over time can be observed.
	bannerMargin = 6
)

// budget is the residents a plot feeds for a whole month.
func budget(v View, plot int) int {
	if plot < 0 || plot >= len(v.Plots) || v.Plots[plot].Capacity <= 0 {
		return 0
	}
	return v.Plots[plot].Capacity / feedPerResident
}

// load is how many agents already stand on a plot.
func load(v View, plot int) int {
	if plot < 0 || plot >= len(v.Plots) {
		return 0
	}
	return len(v.Plots[plot].Residents)
}

// alliesOn counts the teammates already standing on one plot, ourselves
// excluded. It is zero in month 1: the marker is only written during eating,
// which happens after placement, so the first month can read a plot but not who
// stands on it. From month 2 on the count is exact.
func alliesOn(v View, j journal, plot int) int {
	if plot < 0 || plot >= len(v.Plots) {
		return 0
	}
	n := 0
	for _, id := range v.Plots[plot].Residents {
		if id != v.Self.ID && ally(j, id) {
			n++
		}
	}
	return n
}

// othersOn is everyone on the plot who is not one of us.
func othersOn(v View, j journal, plot int) int {
	return load(v, plot) - alliesOn(v, j, plot)
}

// blind reports that no teammate can be named yet. That is month 1 and only
// month 1: markers are written during eating, which runs after placement, so at
// placement time the first month can read a plot but not who stands on it.
func blind(j journal) bool {
	for _, p := range j.Peers {
		if p.Team {
			return false
		}
	}
	return true
}

// expectedRivals is how many residents of other tribes a plot should end up
// with. Both rival placements we can see allocate by capacity and neither looks
// at occupancy — g4 walks plots by capacity, g6 spreads by a golden-ratio hash —
// so capacity share is the honest estimate, and it is order independent, which
// matters here: placement runs one agent at a time, so a rule that read the live
// count would give the 50 of us 50 different answers as the pass fills the plot.
func expectedRivals(v View, plot int) int {
	sum := 0
	for _, p := range v.Plots {
		sum += p.Capacity
	}
	if sum <= 0 || plot < 0 || plot >= len(v.Plots) {
		return 0
	}
	ours := v.Settings.Copies
	population := sum / v.Settings.CapacityPerAgent
	if v.Settings.CapacityPerAgent <= 0 || population < ours {
		// The settings do not let us read the population, so assume every tribe
		// is our size, which is what every coursework world we have seen is.
		population = ours * max(1, len(v.Plots))
	}
	rivals := population - ours
	if rivals < 0 {
		rivals = 0
	}
	return rivals * v.Plots[plot].Capacity / sum
}

// reliefBandwidth is the carrots we expect to plant into a blighted plot in one
// day. Aid has to cross a plot boundary (transferFood turns a gift into relief
// only off the plot it was given on), so the plot's own Trade cannot pay for its
// own blight and only the other plots' Trades count. A blight bills exactly
// `len(residents)` carrots, so this doubles as a ceiling on the residents a
// blight here could be rescued for.
//
// Every Trade counts, not only ours: measured on the two-group replay, the three
// rescues that worked were all paid by other tribes' Trades (53+9, 49+9, 54+8)
// and the five that failed had no donor at all. Our own outposts are worth having
// because they plant on demand, not because they are the only donor.
//
// The count is read from memory, not from the view: the reset wipes every role
// and the day-3 elections have not run yet when placement happens, so at
// placement time no plot holds an office and last month's count is the only
// honest estimate. In month 1 there is none, and the field is the only ceiling.
func reliefBandwidth(j journal) int { return j.Trades * reliefPerTrade }

// tradesOff is what reliefBandwidth will read next month: the plots other than
// the banner that hold a Trade right now. Call it at close, when the roles of
// the month are still in place.
func tradesOff(v View, banner int) int {
	n := 0
	for _, p := range v.Plots {
		if p.ID == banner {
			continue
		}
		if _, ok := p.Roles["trade"]; ok {
			n++
		}
	}
	return n
}

// lmax is the most residents a plot may hold: two ceilings, whichever bites
// first. The field one is the starvation spiral; the relief one is a blight
// nobody can pay for. The relief ceiling only applies once some Trade exists to
// count — before that, refusing to stand anywhere would be read off a rule that
// has not started yet rather than off the plot. A small plot needs less relief,
// so when the relief ceiling does bind this rule prefers the small plots, which
// is the right way round.
func lmax(v View, j journal, plot int) int {
	food := budget(v, plot)
	if bw := reliefBandwidth(j); bw > 0 && bw < food {
		return bw
	}
	return food
}

// quota is how many of us the banner should hold: the concentration dial,
// capped so our own bodies plus the other tribes' still fit under lmax.
func quota(v View, j journal, plot int) int {
	target := int(math.Round(clusterTarget(v, j) * float64(v.Settings.Copies)))
	if room := lmax(v, j, plot) - expectedRivals(v, plot); room < target {
		target = room
	}
	return max(0, min(target, v.Settings.Copies-outpostCrew))
}

// clusterTarget is this month's value of the concentration dial.
func clusterTarget(v View, j journal) float64 {
	if blind(j) {
		return clusterShareBlind
	}
	return clusterShare
}

// inBanner is whether this agent is one of the ones who mans the banner. The
// main plot is held by a fixed block of the tribe rather than by whoever reaches
// it first, for two reasons. Placement runs in a shuffled order, so a
// first-come rule would hand the plot to a different set of agents every month
// and nothing about holding it over time could be measured. And in month 1 no
// agent can name its teammates, so a head-count rule would let all 50 of us in
// and put the whole tribe on one field. The roster index is read from our own
// name, is the same for every one of us, and needs no recognition: the first
// outpostCrew indices take the outposts, the next block mans the banner.
func inBanner(v View, quota int) bool {
	rank := myIndex(v)
	if rank < 1 {
		// Not a roster name we can read: fall back to a uniform spread of ids.
		rank = v.Self.ID%max(1, v.Settings.Copies) + 1
	}
	return rank > outpostCrew && rank <= outpostCrew+quota
}

// heldPlot is last month's banner, or -1 before one has been recorded.
func heldPlot(j journal) int {
	if j.Held <= 0 {
		return -1
	}
	return j.Held - 1
}

// banner is the plot we mean to hold: the one with the most room for us once the
// other tribes arrive, ties to the bigger field, which is where a token majority
// buys the most seats. Last month's banner keeps the post unless another plot
// offers bannerMargin more, so a banner survives the monthly reset instead of
// being re-derived from an empty roster every month.
//
// Every plot is ranked even when none of them has room left: the answer is then
// a banner nobody joins, which still names the plot the outposts should fund,
// rather than no banner at all.
func banner(v View, j journal) int {
	best, bestRoom := -1, 0
	for _, p := range v.Plots {
		r := lmax(v, j, p.ID) - expectedRivals(v, p.ID)
		if best < 0 || r > bestRoom || (r == bestRoom && p.Capacity > v.Plots[best].Capacity) {
			best, bestRoom = p.ID, r
		}
	}
	if h := heldPlot(j); h >= 0 && h < len(v.Plots) && h != best {
		if room := lmax(v, j, h) - expectedRivals(v, h); room+bannerMargin >= bestRoom {
			return h
		}
	}
	return best
}

// fill is how much of a plot's safe density is already taken. Comparison is by
// ratio, so a small plot that is empty wins over a big one that is half full.
func fill(v View, plot int) float64 {
	b := budget(v, plot)
	if b <= 0 {
		return 1
	}
	return float64(load(v, plot)) / float64(b)
}

// thinnest is the plot with the least of its safe density taken, ties to the
// lower id. `loose` also drops plots whose field is already gone.
func thinnest(v View, skip int, loose bool) int {
	best := -1
	for _, p := range v.Plots {
		if p.ID == skip || budget(v, p.ID) <= 0 {
			continue
		}
		if loose && p.Stock != nil && *p.Stock <= 0 {
			continue
		}
		if best < 0 || fill(v, p.ID) < fill(v, best) {
			best = p.ID
		}
	}
	return best
}

// choosePlot is the single placement decision: the banner while it can still
// feed us and still want us, then the plot with the most room left, then the
// banner again, then anything with food in it. Placement is the one seat-blind
// phase — the reset has wiped every role — so every agent runs this same
// function and the seat follows from where the tribe ends up.
func choosePlot(v View) int {
	if len(v.Plots) == 0 {
		return 0
	}
	j := loadJournal(v)
	b := banner(v, j)
	if b >= 0 && inBanner(v, quota(v, j, b)) && load(v, b) < lmax(v, j, b) {
		return b
	}
	if alt := thinnest(v, b, true); alt >= 0 {
		return alt
	}
	if b >= 0 {
		return b
	}
	if alt := thinnest(v, -1, false); alt >= 0 {
		return alt
	}
	return 0
}

// SECTION Q — the other layers of the general idea, in the order of README
// section 10. Where a member stands and which office it holds are the hinge:
// every member derives both the same way, so there is no privileged class left
// and the division of labour is one table that every phase reads.
// ─────────────────────────────────────────────────────────────────────────────

// place is where a member stands for the month: the plot it settled on, read
// together with where the banner is and whether we hold an office here.
type place uint8

const (
	placeMain    place = iota // the banner plot we defend
	placeOutpost              // a plot we contest for an office
	placeAway                 // neither: nobody of ours stands here
)

// office is the set of departments a member holds. Both can be held at once and
// the engine gates each duty on its own role, so all four combinations exist.
type office uint8

const (
	officeNone office = iota
	officeTrade
	officeJustice
	officeBoth
)

// officeOf reads this plot's Roles for our own id. Nothing is stored, so month
// rollover needs no hand-over.
func officeOf(v View) office {
	p := v.Plots[v.Self.Plot]
	trade, justice := p.Roles["trade"] == v.Self.ID, p.Roles["justice"] == v.Self.ID
	switch {
	case trade && justice:
		return officeBoth
	case trade:
		return officeTrade
	case justice:
		return officeJustice
	}
	return officeNone
}

// placeOf derives where we stand from facts every teammate can read the same
// way: whether this plot is the banner, whether we hold an office here, whether
// it is one of the outposts we are contesting, and whether any teammate stands
// here with us. j is this agent's journal, already loaded.
func placeOf(v View, j journal) place {
	if v.Self.Plot == banner(v, j) {
		return placeMain
	}
	if officeOf(v) != officeNone {
		return placeOutpost // a plot where we hold the office is one we contest
	}
	for _, id := range outpostTargetsOf(v, j) {
		if id == v.Self.Plot {
			return placeOutpost
		}
	}
	if len(matesOnOf(v, j, v.Self.Plot)) == 0 {
		return placeAway
	}
	return placeOutpost
}

// duty is what one seat is for, and the table below is the whole division of
// labour: every phase looks its own row up instead of re-deriving the rule inline.
type duty struct {
	// stand: put our own motions on the floor and vote them.
	stand bool
	// fund: hand our surplus to the local Trade, the only office that can plant
	// a rescue or feed a neighbour.
	fund bool
	// feed: spend the local Trade's carrots on our own residents. This is the
	// banner's trade: it may keep its people eating, but it must not send a
	// carrot over the fence.
	feed bool
	// rescue: spend the local Trade's carrots on another plot's blight. Only an
	// outpost grows this, because the engine plants relief only across plots.
	rescue bool
}

// dutyOf is the row a phase reads: table[place][office].
//
// The banner is the plot we defend, so nothing standing there grows for somebody
// else: its field is the body reserve that keeps our voters alive, and a banner
// that remits its own cushion starves the seat it was funding. Every carrot a
// rescue needs is grown on an outpost, where the field is larger than the
// headcount it feeds. That split is what this table makes explicit.
//
// The table lives in the function rather than at package level because the
// harness forbids package state shared between individuals, and it is a value
// literal, so keeping it here costs nothing.
func dutyOf(v View, j journal) duty {
	table := [3][4]duty{
		// banner — politics and the locals' meals, never a cross-plot gift
		{
			officeNone:    {stand: true, fund: true},
			officeTrade:   {stand: true, feed: true},
			officeJustice: {stand: true, fund: true},
			officeBoth:    {stand: true, feed: true},
		},
		// outpost — the only place a rescue is grown and sent from
		{
			officeNone:    {stand: true, fund: true},
			officeTrade:   {stand: true, rescue: true},
			officeJustice: {stand: true, fund: true},
			officeBoth:    {stand: true, rescue: true},
		},
		// away — nobody of ours stands for this plot, so there is no local Trade
		// to fund and no office to defend. Keep the carrots.
		{},
	}
	return table[placeOf(v, j)][officeOf(v)]
}

// outpostTargetsOf ranks the plots worth an office: not the main plot, still
// holding food, and thinnest first because a thin plot is the cheapest place for
// a short token stack to carry the ballot. Ties break on plot id for determinism.
func outpostTargetsOf(v View, j journal) []int {
	b := banner(v, j)
	var out []int
	for _, p := range v.Plots {
		if p.ID == b || p.Stock == nil || *p.Stock <= 0 {
			continue
		}
		out = append(out, p.ID)
	}
	sort.Slice(out, func(i, k int) bool {
		oi, ok := othersOn(v, j, out[i]), othersOn(v, j, out[k])
		if oi != ok {
			return oi < ok
		}
		return out[i] < out[k]
	})
	return out
}

// agenda lists what we put on the floor. The engine validates every motion, so
// each branch is guarded by the same facts validateProposal checks: "found"
// only before a government exists, "elect" only after it does. Only one member
// writes each motion (the lowest-id teammate standing on the plot), but the
// proposals merge by key, so co-sponsorship is free if that member is excluded.
func agenda(v View, m *memory) []Proposal {
	p := v.Plots[v.Self.Plot]
	if !dutyOf(v, m.journal).stand {
		return nil
	}
	if !p.Government {
		return []Proposal{{Kind: "found", Plot: p.ID}}
	}
	mates := matesOn(v, m, p.ID)
	if len(mates) == 0 {
		return nil
	}
	var out []Proposal
	for _, key := range []string{"trade", "justice"} {
		if holder, ok := p.Roles[key]; ok && ally(m.journal, holder) {
			continue
		}
		// Trade goes to the lowest id; Justice to the next one so one exclusion
		// cannot take both departments.
		c := mates[0]
		if key == "justice" && len(mates) > 1 {
			c = mates[1]
		}
		if v.Self.ID != c {
			continue
		}
		out = append(out, Proposal{Kind: "elect", Key: key, Plot: p.ID, Target: c})
	}
	return out
}

// whip spends our voting tokens on the ballots that close today. Tokens decide
// ballots (tally sums tokens, not heads), so all six go on one motion rather
// than one each on six: 6 tokens beat 1 token six times over.
//
// We contend for our own offices and defend the arithmetic, and we deliberately
// leave other teams' offices alone. A plot whose Trade we blocked has nobody to
// plant relief, so the blight takes it, and our members standing on it die with
// it — a rival Trade is worth more to us than a vacant one.
func whip(v View, m *memory) []VoteChoice {
	// Mind is renewed from the plot's weather every day and the last of it is
	// thought away after eating, so the day starts with about the weather rate —
	// 4 on the worst weather. A reserve would silence exactly the bad days, which
	// are the days a ballot matters. Hold back only what one vote costs.
	if v.Self.VotingTokens <= 0 || availableOf(v) < v.Settings.VoteCost {
		return nil
	}
	var ours, hostile []string
	for _, p := range v.Proposals {
		if p.Status != "open" || p.Plot != v.Self.Plot {
			continue
		}
		switch p.Input.Kind {
		case "elect":
			if ally(m.journal, p.Input.Target) {
				ours = append(ours, p.ID)
			}
		case "revoke":
			if ally(m.journal, p.Input.Target) {
				hostile = append(hostile, p.ID)
			}
		case "dissolve":
			hostile = append(hostile, p.ID)
		case "policy":
			if p.Input.Key == "tokenAllocation" {
				hostile = append(hostile, p.ID)
			}
		case "repeal":
			if p.Input.Key == "threshold" {
				hostile = append(hostile, p.ID)
			}
		}
	}
	sort.Strings(ours)
	sort.Strings(hostile)
	t := v.Self.VotingTokens
	if len(ours) > 0 {
		return []VoteChoice{{Proposal: ours[0], Choice: "yes", Tokens: t}}
	}
	if len(hostile) > 0 {
		return []VoteChoice{{Proposal: hostile[0], Choice: "no", Tokens: t}}
	}
	return nil
}

// reliefTarget is the blighted plot this Trade answers: our own banner first,
// then every other plot that is still short of carrots and has a Trade to receive
// them, biggest shortfall first, our roster index choosing among the rest so that
// two blights on the same day are covered by two donors instead of every donor
// stacking on the same plot. Both the harvest and the transfer phases consult it,
// so what a Trade stockpiles is exactly what it is then asked for.
//
// The banner comes first and takes no turn: a blight there endangers the seat
// itself, every resident of it is a voter we placed, and its need can exceed one
// Trade's 60-carrot store — so every outpost Trade offers it the full shortfall
// and the ones the engine cannot fit are rejected rather than wasted, leaving the
// carrots with the donor. Everywhere else the rotation still applies.
//
// A blighted plot whose Trade is gone is out of reach, not overlooked: the engine
// accepts an interplot gift only if the recipient holds Trade, so a plot that
// lost its representative has no door left to knock on. That is why the exclusion
// of a Trade is worth a rescue of its own, and why `relief` falls back to feeding
// our own neighbours when the list comes back empty.
func reliefTarget(v View, j journal) (to, need int, ok bool) {
	mine := v.Self.Plot
	main := banner(v, j)
	type rescue struct {
		Plot, To, Need int
	}
	var list []rescue
	for _, q := range v.Plots {
		if q.ID == mine || q.AidNeeded <= 0 {
			continue
		}
		tr, has := q.Roles["trade"]
		if !has || tr == v.Self.ID {
			continue
		}
		list = append(list, rescue{Plot: q.ID, To: tr, Need: q.AidNeeded})
	}
	if len(list) == 0 {
		return 0, 0, false
	}
	sort.Slice(list, func(a, b int) bool {
		if (list[a].Plot == main) != (list[b].Plot == main) {
			return list[a].Plot == main
		}
		if list[a].Need != list[b].Need {
			return list[a].Need > list[b].Need
		}
		return list[a].Plot < list[b].Plot
	})
	if list[0].Plot == main {
		return list[0].To, list[0].Need, true
	}
	t := list[max(0, myIndex(v)-1)%len(list)]
	return t.To, t.Need, true
}

// relief spends an outpost Trade's carrots on a plot that is short of them. A
// blight that is not answered removes every resident for the month, so every
// blighted plot is worth a rescue, not just our banner: the banner was simply
// where a missing rescue used to hurt most. Only an outpost Trade gets here —
// `duties[placeMain][officeTrade]` sets feed and not rescue, because the banner
// is the one plot whose carrots must stay at home: it may feed its own residents,
// but a carrot it sends over the fence is a carrot it never gets back.
//
// The amount is clamped to the shortfall, because a gift is limited to the balance
// the engine snapshots at the start of the phase: what we hold when we decide is
// all we can send, so the only thing that saves the plot is that this offer
// already covers the bill. One meal is kept back and no more: the field pays for
// tomorrow's meal in the next harvest phase, while a Trade that cannot cover the
// bill saves nobody. On a day with nothing blighted the same carrots feed the
// hungriest neighbour instead, which is where the body reserve that keeps a voter
// in the plot comes from.
func relief(v View, j journal) *Offer {
	p := v.Plots[v.Self.Plot]
	if p.Roles["trade"] != v.Self.ID {
		return nil
	}
	spare := v.Self.Food - v.Settings.DailyFood
	if spare <= 0 {
		return nil
	}
	if to, need, ok := reliefTarget(v, j); ok {
		if give := min(spare, need); give > 0 {
			return &Offer{To: to, Amount: give}
		}
	}
	return feedLocal(v, spare)
}

// feedLocal gifts the hungriest resident of our own plot, preferring one who
// missed a meal yesterday: the body reserve only refills by eating, and a resident
// at zero is excluded from the plot for good.
func feedLocal(v View, spare int) *Offer {
	p := v.Plots[v.Self.Plot]
	food, ate := localNeed(v)
	daily := v.Settings.DailyFood
	best, least, starving := -1, daily, false
	for _, id := range p.Residents {
		f, known := food[id]
		if id == v.Self.ID || !known || f >= daily {
			continue
		}
		y, seen := ate[id]
		was := seen && y < daily
		if best < 0 || (was && !starving) || (was == starving && f < least) {
			best, least, starving = id, f, was
		}
	}
	if best < 0 {
		return nil
	}
	give := min(min(spare, daily-least), v.Settings.PersonalCapacity-least)
	if give <= 0 {
		return nil
	}
	return &Offer{To: best, Amount: give}
}

// fieldBudget is how many carrots our plot's field can give to a rescue today.
// Growth is a share of the standing stock while meals are a fixed count per head,
// so a field under `fieldFloor` carrots per resident shrinks every day no matter
// who harvests it, and the carrots that hold it there are not ours to send. The
// budget is therefore what is left once tomorrow's growth has put the field back
// above its floor and every resident standing here has eaten: take exactly it and
// the plot is where it started, take a carrot more and it never recovers. Those
// residents are the voters who keep the seat, and they eat from this field, so a
// rescue that eats into the budget starves the seat it was meant to defend.
func fieldBudget(stock *int, capacity int, residents []int, daily, growthPercent int) int {
	if stock == nil || len(residents) == 0 {
		return 0
	}
	s := *stock
	grown := min(max(0, capacity-s), s*growthPercent/100)
	floor := max(capacity/2, fieldFloor*len(residents))
	return max(0, s+grown-floor-len(residents)*daily)
}

// fieldRoom is how many carrots each resident of a plot may take today and still
// leave the field the stock it needs to feed them tomorrow. Growth is a share of
// the standing field while meals are a fixed count per head, so below
// `fieldFloor` carrots per resident the field shrinks every day no matter who
// harvests; above it, the surplus is a free crop. Half the capacity is the other
// floor: a field that size grows fast enough to absorb a blight and to refill
// before the month turns, so it is never worth eating into. A plot already under
// either line has nothing to spare and the limit there is the meal itself —
// stopping short of that would starve the very residents the floor protects.
func fieldRoom(stock *int, capacity int, residents []int, daily int) int {
	if stock == nil || len(residents) == 0 {
		return 0
	}
	floor := max(capacity/2, fieldFloor*len(residents))
	if *stock <= floor {
		return daily
	}
	return max(daily, (*stock-floor)/len(residents))
}

// rankOf is our harvest_order ballot. Rank aims are ordered by how much we want
// the field left for them: teammates first (their surplus is our surplus), then
// residents who backed our candidates, then strangers, then known opponents. An
// empty ballot abstains and is ordered last, so somebody must always be named.
func rankOf(v View, m *memory) []int {
	p := v.Plots[v.Self.Plot]
	var mates, friends, strangers, rivals []int
	for _, id := range p.Residents {
		s := backedBy(m, id)
		switch {
		case ally(m.journal, id):
			mates = append(mates, id)
		case s > 0:
			friends = append(friends, id)
		case s < 0:
			rivals = append(rivals, id)
		default:
			strangers = append(strangers, id)
		}
	}
	for _, s := range [][]int{mates, friends, strangers, rivals} {
		sort.Ints(s)
	}
	out := append(append(append(mates, friends...), strangers...), rivals...)
	if len(out) == 0 {
		return nil
	}
	return out
}

// matesOnOf is matesOn against a journal we already hold.
func matesOnOf(v View, j journal, plot int) []int {
	var out []int
	for _, id := range v.Plots[plot].Residents {
		if ally(j, id) {
			out = append(out, id)
		}
	}
	sort.Ints(out)
	return out
}

// matesOn lists confirmed teammates on a plot, ascending id.
func matesOn(v View, m *memory, plot int) []int { return matesOnOf(v, m.journal, plot) }

// ourTrade returns the plot's Trade if it is a confirmed teammate.
func ourTrade(v View, m *memory, plot int) (int, bool) {
	id, ok := v.Plots[plot].Roles["trade"]
	if !ok || !ally(m.journal, id) {
		return -1, false
	}
	return id, true
}

// supportScore is ForTok - AgainstTok, the For part discounted for rival backers.
func supportScore(r supportRec) float64 {
	s := -float64(r.AgainstTok)
	if r.ForN > 0 {
		s += float64(r.ForTok) * float64(r.ForN) / float64(r.ForN+r.RivalN)
	}
	return s
}

// backedBy sums how one agent treated every candidate of ours it ever voted on.
// Every key in Sup is one of ours, so a positive total means it has backed us.
// Keys are visited in id order: the scores are fractions, and a map walk would
// make the last bit of the sum depend on Go's iteration order.
func backedBy(m *memory, id int) float64 {
	p := m.Profiles[id]
	if p == nil {
		return 0
	}
	ks := make([]int, 0, len(p.Sup))
	for k := range p.Sup {
		ks = append(ks, k)
	}
	sort.Ints(ks)
	s := 0.0
	for _, k := range ks {
		s += supportScore(p.Sup[k])
	}
	return s
}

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

// donation is what a member without the local Trade hands over. The Trade is the
// only office that can plant relief, so feeding it is how a plot with none of our
// office-holders still funds a rescue: the surplus normally, and everything but
// today's meal while the banner is blighted.
func donation(v View, m *memory) int {
	rep, ours := ourTrade(v, m, v.Self.Plot)
	if !ours {
		// A rival or a vacant office plants nothing for us, so the carrots stay.
		return 0
	}
	daily := v.Settings.DailyFood
	n := max(0, v.Self.Food-daily-reserveHigh)
	// A blight on the banner endangers the seat itself, not just a field: strip
	// down to today's meal so the local Trade has the most to plant. Only an
	// outpost pays for this — the engine plants relief only across plots, so the
	// banner's own Trade cannot treat the banner, and a member standing on the
	// banner who strips would lock its cushion in a store that can never spend it.
	if v.Self.Plot != banner(v, m.journal) && v.Plots[banner(v, m.journal)].AidNeeded > 0 {
		n = max(0, v.Self.Food-daily)
	}
	// only what fits in the Trade's store
	if food, _ := localNeed(v); n > 0 {
		if f, known := food[rep]; known {
			n = min(n, max(0, v.Settings.RepresentativeCapacity-f))
		}
	}
	return n
}

// Decide is the one path every member runs. There is no spy branch left: the
// seat is the (place, office) pair derived from where we stand and which office we
// hold, and duties says what that seat is for. Three phases read the table —
// proposals (stand), transfers (fund, rescue) and harvest (rescue) — so a Trade on
// the banner and a Trade on an outpost now do different work.
func Decide(v View) Action {
	if v.Phase == "placement" {
		j := loadJournal(v)
		p := choosePlot(v) // seat-blind: the seat follows from where we settle
		// Record the banner for next month. The plot reset wipes every plot, so
		// this is what lets the tribe keep one instead of re-deriving it from an
		// empty roster every month.
		j.Held = banner(v, j) + 1
		return Action{PlotChoice: &p, Memory: memSave(v, &j, nil)}
	}
	// A failed plot excludes every resident at once and leaves the seat standing
	// nowhere, yet the engine still asks an excluded member to close the day and
	// the month. Those two phases read no plot, so they run; every other phase
	// would index Plots[-1] and take the day's decision down with it.
	if v.Self.Plot < 0 || v.Self.Plot >= len(v.Plots) {
		switch v.Phase {
		case "close":
			return Action{Memory: seatCloseMemory(v)}
		case "month_end":
			return Action{Memory: seatMonthEnd(v)}
		}
		return Action{}
	}
	p := v.Plots[v.Self.Plot]
	a := Action{}
	switch v.Phase {
	case "harvest_order":
		a.HarvestRanking = rankOf(v, memAt(v))
	case "pledges":
		// Founding costs GovernmentCost mind, charged to the Yes voters. Reserve
		// nothing beyond a proposal and today's vote, pledge the rest.
		if !p.Government {
			need := v.Settings.ProposalCost + 2*v.Settings.VoteCost
			a.Pledge = map[string]float64{"local": max(0, v.Self.Mind-need)}
		}
	case "proposals":
		a.Proposals = agenda(v, memAt(v))
	case "voting":
		a.OrderedVotes = whip(v, memAt(v))
	case "transfers":
		m := memAt(v)
		switch d := dutyOf(v, m.journal); {
		case d.rescue:
			a.Gift = relief(v, m.journal) // an outpost Trade answers somebody else's blight
		case d.feed:
			// The banner's Trade may feed its own residents — that is the body
			// reserve that keeps its voters in the plot — but a carrot it sends
			// over the fence is a carrot the banner never gets back.
			if spare := v.Self.Food - v.Settings.DailyFood; spare > 0 {
				a.Gift = feedLocal(v, spare)
			}
		case d.fund:
			a.Donate = donation(v, m)
		}
	case "harvest":
		daily := v.Settings.DailyFood
		aim := 2 * daily
		if v.Self.Food < daily+reserveLow {
			aim = daily + reserveHigh // a thin day buys a two-day cushion
		}
		a.Harvest = max(0, aim-v.Self.Food)
		// The field is everybody's, and its growth is a share of what stays in it,
		// so a store filled on day 1 is paid for by every resident for the rest of
		// the month. Take the surplus above the plot's break-even stock, not the
		// crop; under the line take the meal and nothing more.
		if room := fieldRoom(p.Stock, p.Capacity, p.Residents, daily); a.Harvest > room-v.Self.Harvested {
			a.Harvest = max(0, room-v.Self.Harvested)
		}
		m := memAt(v)
		if d := dutyOf(v, m.journal); d.rescue {
			// The rescue we will make is planted in the same day's transfers, which
			// read the Food we hold here, so the Trade fills up for it now. Storage
			// is the Trade's ceiling, fieldBudget is what the field can give without
			// sinking below the stock that grows tomorrow's crop, and a rescue we
			// cannot complete is not worth stripping either for, so this top-up is
			// exempt from the floor above: the carrots are somebody else's crop, not
			// our cushion. Only an outpost Trade grows a rescue at all — the banner
			// keeps its whole budget, because that is the plot we are defending.
			if _, need, ok := reliefTarget(v, m.journal); ok {
				want := daily + min(need, v.Settings.RepresentativeCapacity-daily)
				budget := fieldBudget(p.Stock, p.Capacity, p.Residents, daily, v.Settings.DailyGrowthPercent)
				a.Harvest = max(a.Harvest, min(want-v.Self.Food, budget))
			}
		}
		// A ration_breach is political evidence a Justice can sanction, so the
		// rescue stops at the agreed quota: losing our own seat saves no plot.
		if q := p.Rules["quota"]; q.Mode == "limited" {
			a.Harvest = min(a.Harvest, max(0, int(q.Amount)-v.Self.Harvested))
		}
	case "eating":
		// Everything left is thought: mind is renewed from the plot's weather every
		// day and nothing after eating can spend it, so holding some back buys
		// nothing. The marker rides on the amount, which is how a teammate on the
		// same plot recognises us the next day.
		a.Eat = min(v.Self.Food, v.Settings.DailyFood)
		a.Think = stamp(v, mintMarker(v.Self.Name)) // MUST: stamp the marker
	case "close":
		// MUST: fold Section A's journal and the support table behind rankOf
		a.Memory = seatCloseMemory(v)
	case "month_end":
		a.Memory = seatMonthEnd(v)
	}
	return a
}

// memAt is the memory with Section A's journal attached: the seat, the agenda and
// the whip all read teammate facts through it.
func memAt(v View) *memory {
	m := memLoad(v)
	m.journal = loadJournal(v)
	return &m
}

// closeJournal folds Section A's day into the journal: who was on the plot and
// where the other Trades stood. Every seat runs it at close.
func closeJournal(v View) journal {
	j := loadJournal(v)
	observe(v, &j)
	j.Trades = tradesOff(v, banner(v, j))
	return j
}

// recordMonth stamps the completed month onto the memory being saved.
func recordMonth(m *memory, v View) {
	m.Months++
	m.Score = v.Self.Score
}

// seatCloseMemory folds the day's journal and the support table behind rankOf and
// whip. Those two are the only readers of memory, so this is the only recount.
func seatCloseMemory(v View) json.RawMessage {
	j := closeJournal(v)
	m := memLoad(v)
	m.journal = j
	supUpdate(&m, v)
	return memSave(v, &j, &m)
}

// seatMonthEnd recounts before the ballot reset (the watermark stops double
// counting) and records the month.
func seatMonthEnd(v View) json.RawMessage {
	m := memLoad(v)
	supUpdate(&m, v)
	recordMonth(&m, v)
	return memSave(v, nil, &m)
}
