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
// SECTION A — identity.
//
// A four-digit marker in the last decimals of Think names a teammate; two days
// of agreement (allyDays) make an id one. The table lives in v.Memory, the one
// thing the monthly reset keeps. observe runs at close only.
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
	// Held is last month's banner plus one, 0 before the first month: the only
	// trace of it that survives the plot reset.
	Held int `json:"h,omitempty"`
	// Trades is how many plots other than Held held a Trade at the last close.
	// Roles are wiped at placement, so last month is the only readable estimate.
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
// SECTION B — memory. Every member keeps the same table; no spy branch is left
// to keep it secret for.
//
// Beside m, n, p: {"profiles":{"57":{"s":{"8":{"fn":2,"ft":6}}}},"supLast":12,
// "months":0,"score":0}. s is how that agent treated each of our candidates, and
// it is the only tally the seats read.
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

// memory sits beside m, n, p in v.Memory and holds only what a seat reads.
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

// settled: closed in (watermark, today] and actually voted on; never test "passed".
func settled(status string, electorate int, closes, watermark, today int) bool {
	return status != "open" && electorate > 0 && closes > watermark && closes <= today
}

// supUpdate records each voter's stance on our Trade and Justice candidates, and
// Yes votes for rivals on the same office.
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

// ourOffice reports whether an office is one we contest.
func ourOffice(key string) bool { return key == "trade" || key == "justice" }

// memSave merges the journal (if j) and the payload (if m), keeping other keys.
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
	// outpostCrew is how many of the fifty man the outposts; a roster-index split,
	// so every copy agrees on it.
	outpostCrew = 10
	// A thin day buys a two-day cushion rather than one.
	reserveLow  = 3 // harvest when we hold less than DailyFood + reserveLow
	reserveHigh = 4 // and top up to DailyFood + reserveHigh
	// fieldFloor is the stock per resident a plot must keep before anybody takes a
	// surplus. Below it every harvest makes tomorrow's shortfall bigger.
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
// SECTION P — premise 1: placement.
//
// Four measured facts: growth is 0.4 of the standing stock whatever the head
// count, so a plot holds its people only while Stock >= 5n; a ballot counts
// tokens, not heads; capacity is Capacity/10 per resident; and blight, not
// hunger, is what kills a plot.
//
// So keep the tribe alive where the field can feed it and a blight stays payable,
// and hold one plot politically with tokens rather than bodies. Placement is one
// shuffled pass, so every rule below must be readable from the view alone.
// Measurements: README §1.
// ─────────────────────────────────────────────────────────────────────────────

// Placement tunables. Every one of them is a measured line, not a guess.
const (
	// feedPerResident: the field holds Capacity/feedPerResident residents.
	feedPerResident = 7
	// clusterShare is the concentration dial: the share of the tribe the banner
	// should hold. An upper bound only — lmax still decides.
	clusterShare = 0.50
	// clusterShareBlind is the dial for month 1, when no teammate can be named and
	// no relief organised, so the tribe stays spread.
	clusterShareBlind = 0.25
	// reliefPerTrade is the relief one Trade is expected to plant on another plot
	// in one day; a Trade that has harvested all month manages about this much.
	reliefPerTrade = 30
	// bannerMargin is how much more room another plot must offer before we give up
	// last month's banner, so a banner cannot flip every month.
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

// alliesOn counts the teammates already standing on a plot, ourselves excluded.
// It is zero in month 1: markers are written during eating, after placement.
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

// blind reports that no teammate can be named yet: month 1 and only month 1.
func blind(j journal) bool {
	for _, p := range j.Peers {
		if p.Team {
			return false
		}
	}
	return true
}

// expectedRivals is how many residents of other tribes a plot should end up with.
// Both rival placements we can see allocate by capacity and ignore occupancy, and
// capacity share is order independent — which matters, because placement runs one
// agent at a time.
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
		// The settings do not let us read the population, so assume every tribe is
		// our size.
		population = ours * max(1, len(v.Plots))
	}
	rivals := population - ours
	if rivals < 0 {
		rivals = 0
	}
	return rivals * v.Plots[plot].Capacity / sum
}

// reliefBandwidth is the carrots we expect to plant into a blighted plot in one
// day. Aid has to cross a plot boundary, so a plot's own Trade cannot pay its own
// blight and only the other plots' Trades count. Every Trade counts, not only
// ours. The count comes from memory, because the reset wipes every role before
// placement runs; month 1 has no history, so the field is the only ceiling.
func reliefBandwidth(j journal) int { return j.Trades * reliefPerTrade }

// tradesOff is what reliefBandwidth will read next month: the plots other than
// the banner that hold a Trade now. Call it at close.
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

// lmax is the most residents a plot may hold: the field ceiling or the relief
// ceiling, whichever bites first. The relief ceiling only applies once some Trade
// exists to count.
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

// inBanner is whether this agent mans the banner. The main plot goes to a fixed
// block of the tribe rather than to whoever arrives first: placement order is
// shuffled, and in month 1 a head-count rule would put all fifty of us on one
// field. The first outpostCrew indices take the outposts, the next block the
// banner.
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

// banner is the plot we mean to hold: the most room for us once the other tribes
// arrive, ties to the bigger field. Last month's banner keeps the post unless
// another plot offers bannerMargin more. Every plot is ranked even when none has
// room left, so a banner always names the plot the outposts should fund.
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

// fill is how much of a plot's safe density is already taken; compared by ratio.
func fill(v View, plot int) float64 {
	b := budget(v, plot)
	if b <= 0 {
		return 1
	}
	return float64(load(v, plot)) / float64(b)
}

// thinnest is the plot with the least of its safe density taken. `loose` also
// drops plots whose field is already gone.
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

// choosePlot is the single placement decision: the banner while it can feed us,
// then the plot with the most room, then the banner again, then anything with
// food in it.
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
// section 10. Where a member stands and which office it holds are the hinge: one
// table of duties that every phase reads.
// ─────────────────────────────────────────────────────────────────────────────

// place is where a member stands for the month.
type place uint8

const (
	placeMain    place = iota // the banner plot we defend
	placeOutpost              // a plot we contest for an office
	placeAway                 // neither: nobody of ours stands here
)

// office is the set of departments a member holds; all four combinations exist.
type office uint8

const (
	officeNone office = iota
	officeTrade
	officeJustice
	officeBoth
)

// officeOf reads this plot's Roles for our own id; nothing is stored.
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

// tradeOurs reports that the Trade on one plot is a teammate's or our own: the
// test that decides whether a second office there is worth fighting for.
func tradeOurs(v View, m *memory, plot int) bool {
	if plot < 0 || plot >= len(v.Plots) {
		return false
	}
	h, ok := v.Plots[plot].Roles["trade"]
	return ok && (h == v.Self.ID || ally(m.journal, h))
}

// placeOf derives where we stand from facts every teammate reads alike.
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

// duty is what one seat is for; the table below is the whole division of labour.
type duty struct {
	// stand: put our own motions on the floor and vote them.
	stand bool
	// fund: hand our surplus to the local Trade, the only office that can plant
	// a rescue or feed a neighbour.
	fund bool
	// feed: spend the local Trade's carrots on our own residents, never across
	// the fence.
	feed bool
	// rescue: spend the local Trade's carrots on another plot's blight.
	rescue bool
	// judge: answer the breach receipts the engine has issued on this plot.
	judge bool
	// eat: how many meals' worth the seat leaves in hand. Food does not survive
	// the reset, so a pile carried past the last day is satisfaction deleted.
	eat int
}

// dutyOf is the row a phase reads: table[place][office]. The banner grows nothing
// for somebody else — its field is the body reserve that keeps our voters alive —
// and every rescue is grown on an outpost. The table lives in the function because
// the harness forbids package state.
func dutyOf(v View, j journal) duty {
	table := [3][4]duty{
		// banner — politics and the locals' meals, never a cross-plot gift
		{
			officeNone:    {stand: true, fund: true, eat: 1},
			officeTrade:   {stand: true, feed: true, eat: 1},
			officeJustice: {stand: true, fund: true, judge: true, eat: 1},
			officeBoth:    {stand: true, feed: true, judge: true, eat: 1},
		},
		// outpost — where a rescue is grown; its Trade is the one seat that keeps
		// more than a meal in hand
		{
			officeNone:    {stand: true, fund: true, eat: 1},
			officeTrade:   {stand: true, rescue: true, eat: 2},
			officeJustice: {stand: true, fund: true, judge: true, eat: 1},
			officeBoth:    {stand: true, rescue: true, judge: true, eat: 2},
		},
		// away — no office to defend and no local Trade to fund; eat the pile.
		{
			officeNone:    {eat: 1},
			officeTrade:   {eat: 1},
			officeJustice: {eat: 1},
			officeBoth:    {eat: 1},
		},
	}
	return table[placeOf(v, j)][officeOf(v)]
}

// outpostTargetsOf ranks the plots worth an office: not the main plot, still
// holding food, thinnest first. Ties break on plot id.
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

// agenda lists what we put on the floor. Each branch is guarded by the same facts
// validateProposal checks. Only one member writes each motion, but proposals merge
// by key, so co-sponsorship is free.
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
		// On an outpost only Trade is worth a ballot of its own; Justice is filed
		// only where it comes free.
		if key == "justice" && p.ID != banner(v, m.journal) && !tradeOurs(v, m, p.ID) {
			continue
		}
		holder, held := p.Roles[key]
		mine := held && ally(m.journal, holder)
		// A seat we hold is not safe: an office changes hands on recency, however
		// large our majority was, and the engine refuses to elect the sitting
		// holder, so re-election passes the seat to the next teammate.
		if mine && !underContest(v, m, p.ID, key) {
			continue
		}
		// Trade goes to the lowest id; Justice to the next one so one exclusion
		// cannot take both departments.
		c := mates[0]
		if key == "justice" && len(mates) > 1 {
			c = mates[1]
		}
		if mine {
			c = -1
			for _, id := range mates {
				if id != holder {
					c = id
					break
				}
			}
			if c < 0 {
				continue
			}
		}
		if v.Self.ID != c {
			continue
		}
		out = append(out, Proposal{Kind: "elect", Key: key, Plot: p.ID, Target: c})
	}
	// The ration cap rides behind the offices: filed only on the banner, only on a
	// day the seats need none of our tokens, and only where the plot is not already
	// under our number.
	if len(out) == 0 && p.ID == banner(v, m.journal) && v.Self.ID == mates[0] {
		// A cap a rival got through is ours to correct; a cap already in place is
		// not refiled.
		if at, ok := quotaHere(v); !ok || at != rationCap(v) {
			if !pendingRule(v, p.ID, "quota") {
				out = append(out, Proposal{Kind: "policy", Key: "quota", Plot: p.ID, Rule: rationRule(v)})
			}
		}
	}
	return out
}

// rationSlack widens the cap above a day's meals. Two carrots is the cushion our
// own harvest already aims at, so the law costs us almost nothing while still
// indicting a rival that eats eight a day.
const rationSlack = 2

// rationCap is the daily harvest limit we stand for on the plot we govern. It is
// a banner position, not a law we take with us.
func rationCap(v View) int {
	return max(0, v.Settings.DailyFood+rationSlack)
}

// quotaHere is the limit this plot is under, and whether it is under one at all.
// It reads the plot's own rules rather than rationCap: outside the banner the
// number is not ours to set, and a hard-coded cap would either starve us under a
// law we never passed or put us in breach of one we did.
func quotaHere(v View) (int, bool) {
	if q, ok := v.Plots[v.Self.Plot].Rules["quota"]; ok && q.Mode == "limited" {
		return max(0, int(q.Amount)), true
	}
	return 0, false
}

// quotaStance is the number our ballot accepts on this plot: the cap we stand for
// where we govern, and elsewhere whatever the locals already agreed.
func quotaStance(v View, atBanner bool) (int, bool) {
	if atBanner {
		return rationCap(v), true
	}
	return quotaHere(v)
}

// rationRule is the cap in the form the engine normalises a policy input to.
func rationRule(v View) Rule {
	return Rule{Mode: "limited", Amount: float64(rationCap(v))}
}

// pendingRule reports a motion for the same rule already on its way in; ballots
// merge only inside one day, so a second filing buys nothing.
func pendingRule(v View, plot int, key string) bool {
	for _, q := range v.Pending {
		if q.Plot == plot && q.Input.Kind == "policy" && q.Input.Key == key {
			return true
		}
	}
	return false
}

// underContest reports that another tribe has an elect ballot open for the office
// while none of ours is.
func underContest(v View, m *memory, plot int, key string) bool {
	theirs, answered := false, false
	for _, p := range v.Proposals {
		if p.Status != "open" || p.Plot != plot || p.Input.Kind != "elect" || p.Input.Key != key {
			continue
		}
		if ally(m.journal, p.Input.Target) || p.Input.Target == v.Self.ID {
			answered = true
		} else {
			theirs = true
		}
	}
	return theirs && !answered
}

// stacksPerLine is the members a ballot needs behind it. Three six-token stacks
// out-token anything the presets muster on one ballot, so three is the floor at
// which a line wins rather than merely shows up.
const stacksPerLine = 3

// whip spends our voting tokens on the ballots that close today, and the tribe
// divides them rather than queueing behind one: tokens decide a ballot and one
// vote costs one mind whatever rides on it, so a whole stack goes on one motion —
// just not the same motion as the next member, since Trade and Justice close the
// same day. The split is by roster index, the one number every member reads alike.
//
// One office is one decision, so our own elect beats a rival elect by out-tallying
// it; a seat changes hands on recency, so a contested office we hold is answered
// first. Other teams' offices we leave alone: a plot whose Trade we blocked has
// nobody to plant relief. Evidence: README §1.2.
func whip(v View, m *memory) []VoteChoice {
	// Mind is renewed from the plot's weather daily and the rest is thought away
	// after eating, so hold back only what one vote costs.
	if v.Self.VotingTokens <= 0 || availableOf(v) < v.Settings.VoteCost {
		return nil
	}
	plot := v.Self.Plot
	main := plot == banner(v, m.journal)
	offer := map[string]string{}
	// seat: rival ballots that would take an office we hold, one subject per key,
	// because the biggest yes among them is the only one that can activate.
	seat := map[string][]string{}
	var wipe, hostile []string
	var law []voteLine
	for _, p := range v.Proposals {
		if p.Status != "open" || p.Plot != plot {
			continue
		}
		switch p.Input.Kind {
		case "elect":
			if ally(m.journal, p.Input.Target) || p.Input.Target == v.Self.ID {
				// Two ballots on one office are one decision: every member must
				// back the same one, so lowest id.
				key := "elect/" + p.Input.Key
				if kept, ok := offer[key]; !ok || p.ID < kept {
					offer[key] = p.ID
				}
			} else if held, ok := v.Plots[plot].Roles[p.Input.Key]; ok && (held == v.Self.ID || ally(m.journal, held)) {
				// A seat is not defended by our own ballot: a rival elect that
				// closes today takes it, so the answer is a "no" on it.
				seat[p.Input.Key] = append(seat[p.Input.Key], p.ID)
			}
		case "revoke":
			if ally(m.journal, p.Input.Target) || p.Input.Target == v.Self.ID {
				wipe = append(wipe, p.ID)
			}
		case "dissolve":
			// A dissolution takes the offices and the rules together, the cap
			// included, so it is defended against like an office.
			wipe = append(wipe, p.ID)
		case "policy":
			switch p.Input.Key {
			case "quota":
				// Only this plot's own number is a yes: looser leaves the
				// overeaters theirs, tighter is a law we would break ourselves.
				if at, ok := quotaStance(v, main); ok && p.Input.Rule.Mode == "limited" && int(p.Input.Rule.Amount) == at {
					law = append(law, voteLine{p.ID, "yes"})
				} else {
					law = append(law, voteLine{p.ID, "no"})
				}
			case "tokenAllocation":
				hostile = append(hostile, p.ID)
			}
		case "repeal":
			switch p.Input.Key {
			case "quota":
				law = append(law, voteLine{p.ID, "no"})
			case "threshold":
				hostile = append(hostile, p.ID)
			}
		}
	}
	// One office is one ballot, so a rival we answer with a ballot of our own needs
	// no line of its own. Defence is what is left, and a dissolution outranks it.
	var own, extra []voteLine
	sort.Strings(wipe)
	for _, id := range wipe {
		own = append(own, voteLine{id, "no"})
	}
	for _, key := range []string{"trade", "justice"} {
		if _, ok := offer["elect/"+key]; ok {
			continue
		}
		if ids := seat[key]; len(ids) > 0 {
			// Only the strongest can activate and we cannot see the votes, so the
			// block answers the lowest id.
			sort.Strings(ids)
			own = append(own, voteLine{ids[0], "no"})
		}
	}
	for _, key := range []string{"elect/trade", "elect/justice"} {
		if id, ok := offer[key]; ok {
			own = append(own, voteLine{id, "yes"})
		}
	}
	// The cap is a line of its own, after the seats: a law we lose costs a day, a
	// seat we lose costs the plot's Trade.
	extra = append(extra, law...)
	// An outpost fights only for what is ours; the banner fights everything.
	lines := own
	if main {
		lines = append(lines, extra...)
	}
	if len(lines) == 0 {
		if !main || len(hostile) == 0 {
			return nil
		}
		sort.Strings(hostile)
		return []VoteChoice{{Proposal: hostile[0], Choice: "no", Tokens: v.Self.VotingTokens}}
	}
	// Three stacks a line and two lines at most. Month 1 reads zero here, so the
	// banner fights one line and the second seat rides on the plot's spare yes.
	limit := 1
	if main {
		limit = min(2, max(1, (alliesOn(v, m.journal, plot)+1)/stacksPerLine))
	}
	if len(lines) > limit {
		lines = lines[:limit]
	}
	pick := 0
	if len(lines) > 1 {
		if i := myIndex(v); i >= 0 {
			pick = i % len(lines)
		}
	}
	return []VoteChoice{{Proposal: lines[pick].id, Choice: lines[pick].choice, Tokens: v.Self.VotingTokens}}
}

// voteLine is one ballot and the side of it a member's stack takes.
type voteLine struct {
	id     string
	choice string
}

// reliefTarget is the blighted plot this Trade answers: our own banner first, then
// the biggest shortfall, our roster index choosing among the rest so two blights on
// one day get two donors. Harvest and transfers both consult it.
//
// A blighted plot whose Trade is gone is out of reach, not overlooked: the engine
// accepts an interplot gift only if the recipient holds Trade.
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
// blighted plot is worth a rescue; a banner's carrots stay at home. The amount is
// clamped to the shortfall, since a gift is limited to the balance snapshotted at
// the start of the phase. With nothing blighted the carrots feed a neighbour.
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
// missed a meal yesterday: the body reserve only refills by eating.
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

// fieldBudget is how many carrots our plot's field can give to a rescue today:
// what is left once tomorrow's growth has put the field back above its floor and
// every resident here has eaten. Take a carrot more and it never recovers.
func fieldBudget(stock *int, capacity int, residents []int, daily, growthPercent int) int {
	if stock == nil || len(residents) == 0 {
		return 0
	}
	s := *stock
	grown := min(max(0, capacity-s), s*growthPercent/100)
	floor := max(capacity/2, fieldFloor*len(residents))
	return max(0, s+grown-floor-len(residents)*daily)
}

// fieldRoom is how many carrots each resident may take today and still leave the
// field the stock it needs to feed them tomorrow. Half the capacity is the other
// floor: a field that size absorbs a blight and refills before the month turns.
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

// rankOf is our harvest_order ballot: teammates first, then residents who backed
// our candidates, then strangers, then known opponents.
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

// backedBy sums how one agent treated every candidate of ours. Keys are visited in
// id order: the scores are fractions and a map walk would make the last bit depend
// on Go's iteration order.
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

// donation is what a member without the local Trade hands over: the surplus, or
// everything but today's meal while the banner is blighted.
func donation(v View, m *memory) int {
	rep, ours := ourTrade(v, m, v.Self.Plot)
	if !ours {
		// A rival or a vacant office plants nothing for us, so the carrots stay.
		return 0
	}
	daily := v.Settings.DailyFood
	n := max(0, v.Self.Food-daily-reserveHigh)
	// A blight on the banner endangers the seat itself, so strip down to today's
	// meal — but only from an outpost, whose Trade can actually plant it.
	if b := banner(v, m.journal); b >= 0 && v.Self.Plot != b && v.Plots[b].AidNeeded > 0 {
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

// judgements is the Justice docket: one order per breaching resident, the remedy
// scaling with the size of the breach. The measure is quotaHere, the plot's own
// limit, not the cap we stand for on the banner, because the engine issues a
// receipt against the law in force where the breach happened. Nothing reads the
// journal: the same breach buys the same remedy whoever committed it.
func judgements(v View) []Order {
	limit, ok := quotaHere(v)
	if !ok || len(v.SanctionCases) == 0 {
		return nil
	}
	// Mind is the only cost, charged per order, and eating still has to write the
	// marker with what is left — one thought's worth is held back for that.
	budget, cost := availableOf(v)-1, v.Settings.JusticeCost
	if cost <= 0 || budget < cost {
		return nil
	}
	type docket struct {
		target, evidence, excess int
	}
	// One resident is one case today: a repeat offender's older receipts stay open,
	// and spreading the docket over more residents reaches more of the plot.
	worst := map[int]docket{}
	for _, c := range v.SanctionCases {
		if d, seen := worst[c.Target]; !seen || c.Amount > d.excess ||
			(c.Amount == d.excess && c.Evidence < d.evidence) {
			worst[c.Target] = docket{target: c.Target, evidence: c.Evidence, excess: c.Amount}
		}
	}
	due := make([]docket, 0, len(worst))
	for _, d := range worst {
		due = append(due, d)
	}
	// Biggest breach first: it is the one doing the damage today, so a day the
	// mind runs out loses the small cases rather than the large ones.
	sort.Slice(due, func(i, k int) bool {
		if due[i].excess != due[k].excess {
			return due[i].excess > due[k].excess
		}
		return due[i].evidence < due[k].evidence
	})
	slots := min(len(due), int(budget/cost))
	out := make([]Order, 0, slots)
	for _, d := range due[:slots] {
		o := Order{Kind: "sanction", Plot: v.Self.Plot, Target: d.target, Evidence: d.evidence}
		if d.excess > limit {
			// A whole allowance over: last place defers the next day's harvest, the
			// only lever left once the carrots are eaten.
			o.Sanction = "lastPlace"
		} else {
			// A slip inside one allowance: hand back the excess. The engine caps a
			// fine at what the resident still holds, so it cannot overdraw.
			o.Sanction, o.Amount = "fine", d.excess
		}
		out = append(out, o)
	}
	return out
}

// eatKeep is the stock a seat leaves in hand after eating. Nothing crosses a month
// boundary, so a carrot carried on the last day is satisfaction thrown away. Only
// an outpost Trade's rescue has work to do with a stock.
func eatKeep(v View, j journal) int {
	if v.Day >= v.Settings.Days {
		return 0 // the reset deletes whatever is left tonight
	}
	daily := v.Settings.DailyFood
	d := dutyOf(v, j)
	keep := daily * d.eat
	if d.rescue {
		if _, need, ok := reliefTarget(v, j); ok {
			keep = max(keep, daily+min(need, v.Settings.RepresentativeCapacity-daily))
		}
	}
	return keep
}

// rationOf is what one member eats today: the meal, plus everything above the
// stock its seat keeps. The quota caps what we take from the field, not what we eat.
func rationOf(v View, j journal) int {
	return min(v.Self.Food, max(v.Settings.DailyFood, v.Self.Food-eatKeep(v, j)))
}

// Decide is the one path every member runs: the (place, office) pair derived from
// where we stand and which office we hold, looked up in dutyOf. Four phases read
// the table — proposals, transfers, harvest and eating.
func Decide(v View) Action {
	if v.Phase == "placement" {
		j := loadJournal(v)
		p := choosePlot(v) // seat-blind: the seat follows from where we settle
		// Record the banner for next month; the plot reset wipes every other trace of
		// it.
		j.Held = banner(v, j) + 1
		return Action{PlotChoice: &p, Memory: memSave(v, &j, nil)}
	}
	// A failed plot excludes every resident at once and leaves the seat standing
	// nowhere. close and month_end read no plot, so they still run.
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
		d := dutyOf(v, m.journal)
		if d.judge {
			a.Orders = judgements(v) // answer the receipts, whoever they name
		}
		switch {
		case d.rescue:
			a.Gift = relief(v, m.journal) // an outpost Trade answers somebody else's blight
		case d.feed:
			// The banner's Trade may feed its own residents but never sends a carrot
			// over the fence.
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
		// The field is everybody's and grows from what stays in it, so take the
		// surplus above the plot's break-even stock, not the crop.
		if room := fieldRoom(p.Stock, p.Capacity, p.Residents, daily); a.Harvest > room-v.Self.Harvested {
			a.Harvest = max(0, room-v.Self.Harvested)
		}
		m := memAt(v)
		if d := dutyOf(v, m.journal); d.rescue {
			// The rescue is planted in the same day's transfers, which read the Food
			// we hold here. Storage is the Trade's ceiling, fieldBudget is what the
			// field can give, and this top-up is exempt from the floor above: the
			// carrots are somebody else's crop.
			if _, need, ok := reliefTarget(v, m.journal); ok {
				want := daily + min(need, v.Settings.RepresentativeCapacity-daily)
				budget := fieldBudget(p.Stock, p.Capacity, p.Residents, daily, v.Settings.DailyGrowthPercent)
				a.Harvest = max(a.Harvest, min(want-v.Self.Food, budget))
			}
		}
		// A ration_breach is evidence our own Justice could sanction, so the rescue
		// stops at the plot's own quota — the local rule, not the cap we propose on
		// the banner.
		if limit, ok := quotaHere(v); ok {
			a.Harvest = min(a.Harvest, max(0, limit-v.Self.Harvested))
		}
	case "eating":
		// Everything left is thought: mind is renewed daily and nothing after eating
		// can spend it. The marker rides on the amount, which is how a teammate here
		// recognises us tomorrow. eatKeep says how much of the pile the seat needs.
		a.Eat = rationOf(v, memAt(v).journal)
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
