//go:build agent

// somas:api=9
// Import through Team behaviours. Each individual keeps its own memory.
package main

import (
	"encoding/json"
	"math"
	"sort"
)

func Decide(v View) Action {
	mem := loadMemory(v)
	id := coreIdentity(mem.IdentityDrift)

	// Scan events and closed proposals in phases that consume or finalise them.
	switch v.Phase {
	case "placement", "proposals", "voting", "transfers", "close", "month_end":
		updateSocialAndEnv(v, mem, id)
	}

	state := evaluateInternalState(v, mem, id)

	a := Action{}
	switch v.Phase {
	case "placement":
		a = decidePlacement(v, state)
	case "harvest_order":
		a = decideHarvestOrder(v, state)
	case "harvest":
		a = decideHarvest(v, state)
	case "pledges":
		a = decidePledges(v, state)
	case "proposals":
		a = decideProposals(v, state)
	case "voting":
		a = decideVoting(v, state)
	case "transfers":
		a = decideTransfers(v, state)
	case "eating":
		a = decideConsumption(v, state)
	case "close":
		observeDailyClose(v, mem)
	case "month_end":
		observeDailyClose(v, mem)
		evaluateAndAdaptMonthEnd(v, mem, id)
	}

	if encoded := saveMemory(v, mem); encoded != nil {
		a.Memory = encoded
	}
	return a
}

const (
	memoryVersion         = 2
	maxToleratedOffences  = 2
	failedMotionCooldown  = 10
	offenceHistoryMaxDays = 30
	maxSatisfactionLogs   = 12
	maxTrackedAgents      = 60
	minSurvivalMind       = 2.0
)

// --- Identity ---

type Identity struct {
	SelfPreservation        float64
	PersonalProsperity      float64
	CollectiveProsperity    float64
	TeamProsperity          float64
	PoliticalAmbition       float64
	LeadershipResp          float64
	InstitutionalPreference float64
	Meritocracy             float64
	Cooperation             float64
	Reciprocity             float64
	Fairness                float64
	Intolerance             float64
	Forgiveness             float64
	LongTerm                float64
	RiskTolerance           float64
	Adaptability            float64
	Curiosity               float64
}

func coreIdentity(drift map[string]float64) Identity {
	d := func(k string, base float64) float64 {
		if drift == nil {
			return base
		}
		return clamp(base+clamp(drift[k], -0.1, 0.1), 0.0, 1.0)
	}
	return Identity{
		SelfPreservation:        d("self_preservation", 0.85),
		PersonalProsperity:      d("personal_prosperity", 0.70),
		CollectiveProsperity:    d("collective_prosperity", 0.80),
		TeamProsperity:          d("team_prosperity", 0.70),
		PoliticalAmbition:       d("political_ambition", 0.90),
		LeadershipResp:          d("leadership_resp", 0.85),
		InstitutionalPreference: d("institutional_pref", 0.90),
		Meritocracy:             d("meritocracy", 0.80),
		Cooperation:             d("cooperation", 0.80),
		Reciprocity:             d("reciprocity", 0.75),
		Fairness:                d("fairness", 0.80),
		Intolerance:             d("intolerance", 0.65),
		Forgiveness:             d("forgiveness", 0.55),
		LongTerm:                d("long_term", 0.80),
		RiskTolerance:           d("risk_tolerance", 0.45),
		Adaptability:            d("adaptability", 0.50),
		Curiosity:               d("curiosity", 0.30),
	}
}

// --- Memory ---

type SatisfactionRecord struct {
	Month        int     `json:"m"`
	Score        float64 `json:"s"`
	ActiveDays   int     `json:"ad"`
	Excluded     bool    `json:"ex,omitempty"`
	PlotID       int     `json:"p"`
	StockRatio   float64 `json:"sr"`
	PoliticalMnd float64 `json:"pm"`
	HeldOffice   bool    `json:"ho,omitempty"`
}

type PersonalHistory struct {
	PreviousSatisfaction  []SatisfactionRecord `json:"ps,omitempty"`
	PreviousRoles         map[string]int       `json:"pr,omitempty"`
	SuccessfulStrategies  map[string]int       `json:"ss,omitempty"`
	FailedStrategies      map[string]int       `json:"fs,omitempty"`
	LeadershipPerformance float64              `json:"lp,omitempty"`
	OfficeMonths          int                  `json:"om,omitempty"`
	NonOfficeMonths       int                  `json:"nm,omitempty"`
	OfficeScoreSum        float64              `json:"os,omitempty"`
	NonOfficeScoreSum     float64              `json:"ns,omitempty"`
}

type AgentProfile struct {
	Trustworthiness    float64 `json:"t"`
	Competence         float64 `json:"c"`
	Cooperativeness    float64 `json:"co"`
	Confidence         float64 `json:"cf"`
	OffenceFrequency   float64 `json:"of,omitempty"`
	OffenceLog         []int   `json:"ol,omitempty"`
	PeerRecommendation float64 `json:"pr"`
	PeerRecWeight      float64 `json:"pw,omitempty"`
	Observations       int     `json:"ob"`
	LastSeenDay        int     `json:"ls"`
	AllySupport        int     `json:"as,omitempty"`
	OppCount           int     `json:"oc,omitempty"`
}

type PlotStats struct {
	Samples    int     `json:"n"`
	AvgStock   float64 `json:"as"`
	Blights    int     `json:"b,omitempty"`
	Rescues    int     `json:"r,omitempty"`
	Exclusions int     `json:"e,omitempty"`
}

type MonthState struct {
	Month              int             `json:"m"`
	LastEventID        int             `json:"le,omitempty"`
	ActionTags         []string        `json:"at,omitempty"`
	ProcessedProposals map[string]bool `json:"pp,omitempty"`
	TopRankCount       map[int]int     `json:"tr,omitempty"`
	RankedDays         int             `json:"rd,omitempty"`
	InOfficeDays       int             `json:"od,omitempty"`
}

type DayPlan struct {
	Day int `json:"d"`
}

type AdaptableParams struct {
	HarvestLeeway   float64 `json:"hl"`
	AllyReliability float64 `json:"ar"`
	AmbitionMargin  float64 `json:"am"`
	RevokeThreshold float64 `json:"rt"`
	BufferDays      float64 `json:"bd"`
	MindReserve     float64 `json:"mr"`
}

type Memory struct {
	Version         int                   `json:"v"`
	LastDay         int                   `json:"ld"`
	PersonalHistory PersonalHistory       `json:"ph"`
	SocialHistory   map[int]*AgentProfile `json:"sh,omitempty"`
	EnvHistory      map[int]*PlotStats    `json:"eh,omitempty"`
	FailedMotions   map[string]int        `json:"fm,omitempty"`
	Params          AdaptableParams       `json:"p"`
	IdentityDrift   map[string]float64    `json:"id,omitempty"`
	MonthState      MonthState            `json:"ms"`
	DayPlan         DayPlan               `json:"dp"`
	Changed         bool                  `json:"-"`
}

func defaultParams() AdaptableParams {
	return AdaptableParams{
		HarvestLeeway:   1.0,
		AllyReliability: 0.65,
		AmbitionMargin:  0.10,
		RevokeThreshold: 0.55,
		BufferDays:      1.0,
		MindReserve:     minSurvivalMind,
	}
}

func newEmptyMemory(month, absDay int) *Memory {
	return &Memory{
		Version:    memoryVersion,
		Params:     defaultParams(),
		MonthState: MonthState{Month: month},
		DayPlan:    DayPlan{Day: absDay},
	}
}

func loadMemory(v View) *Memory {
	m := newEmptyMemory(v.Month, v.AbsoluteDay)
	if len(v.Memory) > 2 && string(v.Memory) != "null" {
		var parsed Memory
		if err := json.Unmarshal(v.Memory, &parsed); err == nil && parsed.Version == memoryVersion {
			m = &parsed
			if m.Params.AllyReliability <= 0 {
				m.Params.AllyReliability = 0.65
			}
			if m.Params.MindReserve <= 0 {
				m.Params.MindReserve = minSurvivalMind
			}
			if m.Params.HarvestLeeway <= 0 {
				m.Params.HarvestLeeway = 1.0
			}
		} else {
			m.Changed = true
		}
	}

	// Detect new world: AbsoluteDay restarts and agent IDs are reshuffled.
	if m.LastDay > 0 && v.AbsoluteDay < m.LastDay {
		m.SocialHistory = nil
		m.FailedMotions = nil
		m.PersonalHistory.PreviousRoles = nil
		m.MonthState = MonthState{Month: v.Month}
		m.DayPlan = DayPlan{Day: v.AbsoluteDay}
		m.Changed = true
	} else {
		// Reset monthly tracking only when a new month begins.
		if m.MonthState.Month != v.Month {
			m.MonthState = MonthState{Month: v.Month}
			m.Changed = true
		}
		if m.DayPlan.Day != v.AbsoluteDay {
			m.DayPlan = DayPlan{Day: v.AbsoluteDay}
		}
	}
	return m
}

func pruneMemory(v View, m *Memory) {
	if n := len(m.PersonalHistory.PreviousSatisfaction); n > maxSatisfactionLogs {
		m.PersonalHistory.PreviousSatisfaction = m.PersonalHistory.PreviousSatisfaction[n-maxSatisfactionLogs:]
	}
	m.PersonalHistory.LeadershipPerformance = round3(sanitize(m.PersonalHistory.LeadershipPerformance, 0.0))
	m.PersonalHistory.OfficeScoreSum = round3(sanitize(m.PersonalHistory.OfficeScoreSum, 0.0))
	m.PersonalHistory.NonOfficeScoreSum = round3(sanitize(m.PersonalHistory.NonOfficeScoreSum, 0.0))

	for k, day := range m.FailedMotions {
		if v.AbsoluteDay-day > failedMotionCooldown {
			delete(m.FailedMotions, k)
		}
	}
	for id, prof := range m.SocialHistory {
		if prof == nil {
			delete(m.SocialHistory, id)
			continue
		}
		kept := prof.OffenceLog[:0]
		for _, d := range prof.OffenceLog {
			if v.AbsoluteDay-d <= offenceHistoryMaxDays {
				kept = append(kept, d)
			}
		}
		if len(kept) > 5 {
			kept = kept[len(kept)-5:]
		}
		prof.OffenceLog = kept
		prof.Trustworthiness = round3(sanitize(prof.Trustworthiness, 0.5))
		prof.Competence = round3(sanitize(prof.Competence, 0.5))
		prof.Cooperativeness = round3(sanitize(prof.Cooperativeness, 0.5))
		prof.Confidence = round3(sanitize(prof.Confidence, 0.0))
		prof.OffenceFrequency = round3(sanitize(prof.OffenceFrequency, 0.0))
		prof.PeerRecommendation = round3(sanitize(prof.PeerRecommendation, 0.5))
		prof.PeerRecWeight = round3(sanitize(prof.PeerRecWeight, 0.0))
	}
	for k, val := range m.IdentityDrift {
		m.IdentityDrift[k] = round3(clamp(sanitize(val, 0.0), -0.1, 0.1))
	}
	m.Params.HarvestLeeway = round3(sanitize(m.Params.HarvestLeeway, 1.0))
	m.Params.AllyReliability = round3(sanitize(m.Params.AllyReliability, 0.65))
	m.Params.AmbitionMargin = round3(sanitize(m.Params.AmbitionMargin, 0.10))
	m.Params.RevokeThreshold = round3(sanitize(m.Params.RevokeThreshold, 0.55))
	m.Params.BufferDays = round3(sanitize(m.Params.BufferDays, 1.0))
	m.Params.MindReserve = round3(sanitize(m.Params.MindReserve, minSurvivalMind))

	if len(m.SocialHistory) > maxTrackedAgents {
		compactSocialHistory(m, maxTrackedAgents)
	}
}

func compactSocialHistory(m *Memory, keepCount int) {
	type entry struct {
		id  int
		obs int
	}
	all := make([]entry, 0, len(m.SocialHistory))
	for id, prof := range m.SocialHistory {
		all = append(all, entry{id: id, obs: prof.Observations})
	}
	sort.Slice(all, func(i, j int) bool {
		if all[i].obs != all[j].obs {
			return all[i].obs > all[j].obs
		}
		return all[i].id < all[j].id
	})
	keep := make(map[int]bool, keepCount)
	for i := 0; i < keepCount && i < len(all); i++ {
		keep[all[i].id] = true
	}
	for id := range m.SocialHistory {
		if !keep[id] {
			delete(m.SocialHistory, id)
		}
	}
}

func saveMemory(v View, m *Memory) json.RawMessage {
	if !m.Changed {
		return nil
	}
	m.Version = memoryVersion
	m.LastDay = v.AbsoluteDay
	pruneMemory(v, m)

	limit := v.Settings.MemoryBytes
	if limit <= 0 {
		limit = 1 << 20
	}
	target := int(0.25 * float64(limit))
	hard := int(0.90 * float64(limit))

	data, err := json.Marshal(m)
	if err != nil {
		return nil
	}

	if len(data) > target {
		for id, prof := range m.SocialHistory {
			if prof.Observations < 3 && v.AbsoluteDay-prof.LastSeenDay > offenceHistoryMaxDays {
				delete(m.SocialHistory, id)
			}
		}
		if next, err := json.Marshal(m); err == nil {
			data = next
		}
	}

	if len(data) > hard {
		minimal := struct {
			Version         int                `json:"v"`
			LastDay         int                `json:"ld"`
			PersonalHistory PersonalHistory    `json:"ph"`
			Params          AdaptableParams    `json:"p"`
			IdentityDrift   map[string]float64 `json:"id,omitempty"`
			MonthState      MonthState         `json:"ms"`
			DayPlan         DayPlan            `json:"dp"`
		}{
			Version:         m.Version,
			LastDay:         m.LastDay,
			PersonalHistory: m.PersonalHistory,
			Params:          m.Params,
			IdentityDrift:   m.IdentityDrift,
			MonthState:      MonthState{Month: m.MonthState.Month, ActionTags: m.MonthState.ActionTags},
			DayPlan:         m.DayPlan,
		}
		minData, err := json.Marshal(minimal)
		if err != nil || len(minData) > hard {
			return nil
		}
		data = minData
	}

	m.Changed = false
	return data
}

// --- Perception & Knowledge Updates ---

func ensureAgent(m *Memory, id int) *AgentProfile {
	if m.SocialHistory == nil {
		m.SocialHistory = make(map[int]*AgentProfile, 16)
	}
	p, ok := m.SocialHistory[id]
	if !ok || p == nil {
		p = &AgentProfile{
			Trustworthiness:    0.5,
			Competence:         0.5,
			Cooperativeness:    0.5,
			PeerRecommendation: 0.5,
		}
		m.SocialHistory[id] = p
	}
	return p
}

func ensurePlotStats(m *Memory, plotID int) *PlotStats {
	if m.EnvHistory == nil {
		m.EnvHistory = make(map[int]*PlotStats, 6)
	}
	ps, ok := m.EnvHistory[plotID]
	if !ok || ps == nil {
		ps = &PlotStats{AvgStock: 0.5}
		m.EnvHistory[plotID] = ps
	}
	return ps
}

func addPeerRecommendation(target *AgentProfile, recommenderTrust, signal float64) {
	if recommenderTrust <= 0.1 {
		return
	}
	newWeight := target.PeerRecWeight + recommenderTrust
	target.PeerRecommendation = clamp((target.PeerRecommendation*target.PeerRecWeight+signal*recommenderTrust)/newWeight, 0, 1)
	target.PeerRecWeight = math.Min(10.0, newWeight)
}

func updateSocialAndEnv(v View, m *Memory, id Identity) {
	for _, ev := range v.Actions {
		if ev.ID <= m.MonthState.LastEventID {
			continue
		}
		m.MonthState.LastEventID = ev.ID
		m.Changed = true

		switch ev.Kind {
		case "harvest":
			if ev.Actor >= 0 && ev.Actor != v.Self.ID {
				p := ensureAgent(m, ev.Actor)
				p.Observations++
				p.LastSeenDay = v.AbsoluteDay
				p.Competence = clamp(p.Competence+0.03, 0, 1)
				if !ev.Breach {
					p.Trustworthiness = clamp(p.Trustworthiness+0.02*id.Forgiveness, 0, 1)
				}
				p.Confidence = clamp(float64(p.Observations)/10.0, 0, 1)
			}
		case "ration_breach":
			if ev.Actor >= 0 && ev.Actor != v.Self.ID {
				p := ensureAgent(m, ev.Actor)
				p.Observations++
				p.LastSeenDay = v.AbsoluteDay
				p.OffenceFrequency += 1.0
				p.OffenceLog = append(p.OffenceLog, v.AbsoluteDay)
				// Scale breach trust penalty by Intolerance.
				penalty := 0.12 + 0.12*id.Intolerance
				p.Trustworthiness = clamp(p.Trustworthiness-penalty, 0, 1)
				p.Cooperativeness = clamp(p.Cooperativeness-0.10*(0.5+id.Intolerance), 0, 1)
				p.Confidence = clamp(float64(p.Observations)/10.0, 0, 1)
			}
		case "received", "relief_planted", "relief_used":
			if ev.Actor >= 0 && ev.Actor != v.Self.ID {
				p := ensureAgent(m, ev.Actor)
				p.Observations++
				p.LastSeenDay = v.AbsoluteDay
				p.Trustworthiness = clamp(p.Trustworthiness+0.15*id.Forgiveness, 0, 1)
				p.Cooperativeness = clamp(p.Cooperativeness+0.12*id.Cooperation+0.05, 0, 1)
				p.Confidence = clamp(float64(p.Observations)/10.0, 0, 1)
			}
			if ev.Kind == "relief_planted" || ev.Kind == "relief_used" {
				ensurePlotStats(m, ev.Plot).Rescues++
			}
		case "sanction_applied":
			if ev.Target >= 0 && ev.Target != v.Self.ID {
				p := ensureAgent(m, ev.Target)
				p.Observations++
				p.LastSeenDay = v.AbsoluteDay
				p.OffenceFrequency += 0.5
				p.OffenceLog = append(p.OffenceLog, v.AbsoluteDay)
				if ev.Actor >= 0 && ev.Actor != v.Self.ID {
					// If a trusted Justice officer sanctioned target, record negative peer recommendation.
					officerTrust := agentTrust(ev.Actor, m)
					if officerTrust >= 0.55 {
						addPeerRecommendation(p, officerTrust, 0.25)
					}
				}
			}
		case "excluded":
			if ev.Actor >= 0 && ev.Actor != v.Self.ID {
				p := ensureAgent(m, ev.Actor)
				p.Competence = clamp(p.Competence-0.20, 0, 1)
				p.LastSeenDay = v.AbsoluteDay
			}
			ensurePlotStats(m, ev.Plot).Exclusions++
		case "blight":
			ensurePlotStats(m, ev.Plot).Blights++
		case "blight_rescued":
			ensurePlotStats(m, ev.Plot).Rescues++
		}
	}

	for _, prop := range v.Proposals {
		if prop.Status == "open" {
			continue
		}
		if m.MonthState.ProcessedProposals != nil && m.MonthState.ProcessedProposals[prop.ID] {
			continue
		}
		if m.MonthState.ProcessedProposals == nil {
			m.MonthState.ProcessedProposals = make(map[string]bool, len(v.Proposals))
		}
		m.MonthState.ProcessedProposals[prop.ID] = true
		m.Changed = true

		if prop.Status == "failed" || prop.Status == "rejected" {
			if m.FailedMotions == nil {
				m.FailedMotions = make(map[string]int, 4)
			}
			m.FailedMotions[motionSignature(prop.Input)] = v.AbsoluteDay
		}

		// Recognise like-minded authors and co-sponsors.
		if isLikeMindedProposal(prop.Input) {
			for _, sid := range prop.Sponsors {
				if sid >= 0 && sid != v.Self.ID {
					sp := ensureAgent(m, sid)
					sp.AllySupport++
					sp.Cooperativeness = clamp(sp.Cooperativeness+0.06*id.Cooperation, 0, 1)
					sp.LastSeenDay = v.AbsoluteDay
				}
			}
			if prop.Author >= 0 && prop.Author != v.Self.ID && len(prop.Sponsors) == 0 {
				ap := ensureAgent(m, prop.Author)
				ap.AllySupport++
				ap.Cooperativeness = clamp(ap.Cooperativeness+0.06*id.Cooperation, 0, 1)
				ap.LastSeenDay = v.AbsoluteDay
			}
		}

		myVote := prop.Votes[v.Self.ID]
		for voterID, choice := range prop.Votes {
			if voterID == v.Self.ID || choice == "abstain" {
				continue
			}
			p := ensureAgent(m, voterID)
			p.Observations++
			p.LastSeenDay = v.AbsoluteDay
			if myVote == "yes" || myVote == "no" {
				if choice == myVote {
					p.AllySupport++
					p.Cooperativeness = clamp(p.Cooperativeness+0.08*id.Cooperation, 0, 1)
					// Weighted peer recommendation toward author or election nominee.
					recTrust := agentTrust(voterID, m)
					if prop.Input.Kind == "elect" && prop.Input.Target >= 0 && prop.Input.Target != v.Self.ID {
						sig := 0.75
						if choice == "no" {
							sig = 0.25
						}
						addPeerRecommendation(ensureAgent(m, prop.Input.Target), recTrust, sig)
					} else if prop.Author >= 0 && prop.Author != v.Self.ID && choice == "yes" {
						addPeerRecommendation(ensureAgent(m, prop.Author), recTrust*0.5, 0.70)
					}
				} else {
					p.OppCount++
					p.Cooperativeness = clamp(p.Cooperativeness-0.06, 0, 1)
				}
			}
			p.Confidence = clamp(float64(p.Observations)/10.0, 0, 1)
		}
	}
}

func observeDailyClose(v View, m *Memory) {
	if v.Self.Plot < 0 || v.Self.Plot >= len(v.Plots) {
		return
	}
	pl := v.Plots[v.Self.Plot]

	// Sample local plot stock health.
	if pl.Stock != nil && pl.Capacity > 0 {
		ps := ensurePlotStats(m, pl.ID)
		ratio := clamp(float64(*pl.Stock)/float64(pl.Capacity), 0, 1)
		ps.Samples++
		ps.AvgStock = ((ps.AvgStock * float64(ps.Samples-1)) + ratio) / float64(ps.Samples)
		m.Changed = true
	}

	// Track top HarvestOrder slot concentration for subgroup clique detection.
	if len(pl.HarvestOrder) >= 3 {
		if m.MonthState.TopRankCount == nil {
			m.MonthState.TopRankCount = make(map[int]int, 8)
		}
		m.MonthState.RankedDays++
		m.MonthState.TopRankCount[pl.HarvestOrder[0]]++
		if len(pl.HarvestOrder) >= 6 {
			m.MonthState.TopRankCount[pl.HarvestOrder[1]]++
		}
		m.Changed = true
	}

	// Track PreviousRoles and in-office days for LeadershipPerformance.
	heldAny := false
	for role, holder := range pl.Roles {
		if holder == v.Self.ID {
			heldAny = true
			if m.PersonalHistory.PreviousRoles == nil {
				m.PersonalHistory.PreviousRoles = make(map[string]int, 2)
			}
			m.PersonalHistory.PreviousRoles[role]++
		}
	}
	if heldAny {
		m.MonthState.InOfficeDays++
		m.Changed = true
	}
}

// --- Internal State ---

type InternalState struct {
	Identity             Identity
	Memory               *Memory
	RemainingLifetime    float64
	TotalGenerationDays  float64
	ResourceScarcity     float64
	EnvironmentalRisk    float64
	SocialTrust          float64
	SocialCooperation    float64
	GovEffectiveness     float64
	CliqueBiasDetected   float64
	CurrentInfluence     float64
	AuthorityOpportunity float64
	DesireForAuthority   float64
}

func evaluateInternalState(v View, m *Memory, id Identity) InternalState {
	totalDays := float64(max(1, v.Settings.Days))
	remDays := float64(max(1, v.Settings.Days-v.Day+1))

	scarcity := 0.5
	envRisk := clamp(v.Settings.BlightChance*2.0, 0.1, 0.9)
	socialTrust := 0.5
	socialCoop := 0.5
	govEff := 0.0
	cliqueBias := 0.0
	influence := 0.0

	if v.Self.Plot >= 0 && v.Self.Plot < len(v.Plots) {
		pl := v.Plots[v.Self.Plot]
		if pl.Stock != nil && pl.Capacity > 0 {
			scarcity = clamp(1.0-float64(*pl.Stock)/float64(pl.Capacity), 0, 1)
		}
		if pl.AidNeeded > 0 {
			envRisk = clamp(envRisk+0.35, 0, 1)
		}

		if len(pl.Residents) > 0 {
			sumT, sumC := 0.0, 0.0
			count := 0
			for _, rid := range pl.Residents {
				if rid == v.Self.ID {
					continue
				}
				sumT += agentTrust(rid, m)
				if prof, ok := m.SocialHistory[rid]; ok {
					sumC += prof.Cooperativeness
				} else {
					sumC += 0.5
				}
				count++
			}
			if count > 0 {
				socialTrust = sumT / float64(count)
				socialCoop = sumC / float64(count)
			}
		}

		if pl.Government {
			govEff = 0.65
			if pl.Rules["harvestOrder"].Mode == "ranked" {
				govEff += 0.15
			}
			if _, ok := pl.Roles["trade"]; ok {
				govEff += 0.10
			}
			if _, ok := pl.Roles["justice"]; ok {
				govEff += 0.10
			}
			govEff = clamp(govEff, 0, 1)
		}

		// Subgroup favouritism / clique detection from HarvestOrder concentration + officer conduct.
		if m.MonthState.RankedDays >= 4 && len(pl.Residents) >= 3 {
			slotsPerDay := 1.0
			if len(pl.Residents) >= 6 {
				slotsPerDay = 2.0
			}
			totalSlots := float64(m.MonthState.RankedDays) * slotsPerDay
			fairSlotShare := slotsPerDay / float64(len(pl.Residents))
			maxShare := 0.0
			maxHolder := -1
			for rid, cnt := range m.MonthState.TopRankCount {
				share := float64(cnt) / totalSlots
				if share > maxShare {
					maxShare = share
					maxHolder = rid
				}
			}
			if maxHolder >= 0 && maxHolder != v.Self.ID && maxShare > math.Max(0.45, fairSlotShare*2.5) {
				if agentTrust(maxHolder, m) < 0.55 {
					cliqueBias += clamp((maxShare-fairSlotShare)*0.8, 0, 0.55)
				}
			}
		}

		for _, rid := range pl.Roles {
			if rid != v.Self.ID {
				if prof, ok := m.SocialHistory[rid]; ok && prof.OffenceFrequency > maxToleratedOffences {
					cliqueBias += 0.45
				}
			} else {
				influence += 0.45
			}
		}
		cliqueBias = clamp(cliqueBias, 0, 1)
	}

	if v.Settings.VotingTokens > 0 {
		influence += 0.3 * clamp(float64(v.Self.VotingTokens)/float64(max(1, v.Settings.VotingTokens*2)), 0, 1)
	}

	authOpp := clamp(socialCoop*(1.0-govEff+cliqueBias), 0, 1)
	leadBonus := clamp(m.PersonalHistory.LeadershipPerformance/50.0, -0.15, 0.20)
	desireAuth := clamp(id.PoliticalAmbition*0.6+id.LeadershipResp*0.4*(1.0-govEff+cliqueBias)+leadBonus, 0, 1)

	return InternalState{
		Identity:             id,
		Memory:               m,
		RemainingLifetime:    remDays,
		TotalGenerationDays:  totalDays,
		ResourceScarcity:     scarcity,
		EnvironmentalRisk:    envRisk,
		SocialTrust:          socialTrust,
		SocialCooperation:    socialCoop,
		GovEffectiveness:     govEff,
		CliqueBiasDetected:   cliqueBias,
		CurrentInfluence:     clamp(influence, 0, 1),
		AuthorityOpportunity: authOpp,
		DesireForAuthority:   desireAuth,
	}
}

// --- Phase: Placement ---

type placementEval struct {
	ResourceSecurity    float64
	SocialCompatibility float64
	AllyPresence        float64
	MindPotential       float64
	AuthorityPotential  float64
	EnvironmentalRisk   float64
}

func evaluatePlacement(v View, st InternalState, plotIdx int, totalCap, settled int, avgRegen float64) placementEval {
	pl := v.Plots[plotIdx]
	capPerAgent := max(1, v.Settings.CapacityPerAgent)
	totalPop := float64(totalCap) / float64(capPerAgent)
	unsettled := math.Max(0, totalPop-float64(settled)-1.0)
	expectedNew := unsettled * (float64(pl.Capacity) / math.Max(1.0, float64(totalCap)))
	predictedPop := float64(len(pl.Residents)) + 1.0 + expectedNew

	growthRate := float64(v.Settings.DailyGrowthPercent) / 100.0
	stock := float64(pl.Capacity)
	if pl.Stock != nil {
		stock = float64(*pl.Stock)
	}
	effectiveStock := math.Min(float64(pl.Capacity), stock)
	sustainable := (growthRate * effectiveStock) / (1.0 + growthRate)
	demand := predictedPop * float64(max(1, v.Settings.DailyFood))
	resourceSec := 1.0
	if demand > 0 {
		resourceSec = math.Min(1.0, sustainable/demand)
	}

	totalCompat := 0.0
	allyCount := 0
	for _, rid := range pl.Residents {
		compat := 0.5
		if prof, ok := st.Memory.SocialHistory[rid]; ok {
			prior := 0.5
			if prof.PeerRecWeight > 0 {
				w := clamp(prof.PeerRecWeight/2.0, 0, 1)
				prior = w*prof.PeerRecommendation + (1.0-w)*0.5
			}
			if prof.Observations > 0 {
				raw := 0.4*prof.Trustworthiness + 0.4*prof.Cooperativeness + 0.2*prof.Competence
				compat = prof.Confidence*raw + (1.0-prof.Confidence)*prior
			} else {
				compat = prior
			}
			if prof.AllySupport > prof.OppCount {
				allyCount++
			}
		}
		totalCompat += compat
	}
	socialCompat := (totalCompat + 0.5*expectedNew) / math.Max(1.0, float64(len(pl.Residents))+expectedNew)
	allyPresence := 0.0
	if len(pl.Residents) > 0 {
		allyPresence = float64(allyCount) / float64(len(pl.Residents))
	}

	expectedRegen := v.Settings.WeatherPersistence*pl.Regeneration + (1.0-v.Settings.WeatherPersistence)*avgRegen
	mindPot := 0.0
	if v.Settings.MindCapacity > 0 {
		mindPot = math.Min(1.0, expectedRegen/v.Settings.MindCapacity)
	}

	effectiveGov := 0.0
	if pl.Government {
		effectiveGov = 0.75 * (1.0 - st.CliqueBiasDetected)
	}
	govImprovement := resourceSec * (1.0 - effectiveGov)
	authPot := st.DesireForAuthority * socialCompat * govImprovement * (st.RemainingLifetime / st.TotalGenerationDays)

	return placementEval{
		ResourceSecurity:    resourceSec,
		SocialCompatibility: socialCompat,
		AllyPresence:        allyPresence,
		MindPotential:       mindPot,
		AuthorityPotential:  authPot,
		EnvironmentalRisk:   v.Settings.BlightChance,
	}
}

func decidePlacement(v View, st InternalState) Action {
	if len(v.Plots) == 0 {
		return Action{}
	}
	totalCap, settled := 0, 0
	for _, p := range v.Plots {
		totalCap += p.Capacity
		settled += len(p.Residents)
	}
	avgRegen := 0.0
	for _, r := range v.Settings.WeatherRates {
		avgRegen += r
	}
	if len(v.Settings.WeatherRates) > 0 {
		avgRegen /= float64(len(v.Settings.WeatherRates))
	}

	rng := NewRandom(v.RandomSeed)
	start := rng.Intn(len(v.Plots))
	bestIdx := start
	bestPotential := -math.MaxFloat64

	for offset := 0; offset < len(v.Plots); offset++ {
		idx := (start + offset) % len(v.Plots)
		ev := evaluatePlacement(v, st, idx, totalCap, settled, avgRegen)
		successProb := clamp(0.5*ev.ResourceSecurity+0.5*ev.SocialCompatibility, 0.1, 0.99)
		// Expected Benefit combines Personal, Team (like-minded allies), and Collective prosperity weights.
		personalTerm := (0.6*st.Identity.SelfPreservation + 0.4*st.Identity.PersonalProsperity) * (0.75*ev.ResourceSecurity + 0.25*ev.MindPotential)
		teamTerm := st.Identity.TeamProsperity * (0.5*ev.AllyPresence + 0.5*ev.SocialCompatibility) * 0.35
		collectiveTerm := (0.6*st.Identity.CollectiveProsperity + 0.4*st.Identity.Cooperation) * ev.SocialCompatibility
		successBenefit := personalTerm + teamTerm + collectiveTerm + 0.85*ev.AuthorityPotential
		failureBenefit := 0.2 * ev.MindPotential
		riskPenalty := (1.0 - st.Identity.RiskTolerance) * ev.EnvironmentalRisk
		potential := successProb*successBenefit + (1.0-successProb)*failureBenefit - riskPenalty

		if potential > bestPotential {
			bestPotential = potential
			bestIdx = idx
		}
	}
	chosenID := v.Plots[bestIdx].ID
	return Action{PlotChoice: &chosenID}
}

// --- Phase: Harvest Order ---

func decideHarvestOrder(v View, st InternalState) Action {
	if v.Self.Plot < 0 || v.Self.Plot >= len(v.Plots) {
		return Action{}
	}
	residents := v.Plots[v.Self.Plot].Residents
	if len(residents) == 0 {
		return Action{}
	}
	ranked := make([]int, len(residents))
	copy(ranked, residents)

	sort.SliceStable(ranked, func(i, j int) bool {
		si := residentPriorityScore(ranked[i], v, st)
		sj := residentPriorityScore(ranked[j], v, st)
		if math.Abs(si-sj) > 1e-6 {
			return si > sj
		}
		return ranked[i] < ranked[j]
	})
	return Action{HarvestRanking: ranked}
}

func residentPriorityScore(id int, v View, st InternalState) float64 {
	if id == v.Self.ID {
		return 0.65 + 0.20*st.Identity.PersonalProsperity
	}
	prof, ok := st.Memory.SocialHistory[id]
	if !ok || (prof.Observations == 0 && prof.PeerRecWeight <= 0) {
		return 0.50
	}
	trust := agentTrust(id, st.Memory)
	if prof.OffenceFrequency > maxToleratedOffences && trust < 0.3 {
		return -1.0 * (0.5 + st.Identity.Intolerance)
	}
	meritWeight := 0.15 + 0.15*st.Identity.Meritocracy
	coopWeight := 0.35 * st.Identity.Cooperation / 0.80
	trustWeight := math.Max(0.20, 1.0-meritWeight-coopWeight)
	score := trustWeight*trust + coopWeight*prof.Cooperativeness + meritWeight*prof.Competence

	if prof.AllySupport > prof.OppCount {
		score += 0.15 * st.Identity.TeamProsperity
	} else if prof.AllySupport == 0 && prof.OppCount == 0 && prof.Cooperativeness <= 0.50 {
		score -= 0.08 * st.Identity.Intolerance
	}
	return score
}

// --- Phase: Harvest ---

func decideHarvest(v View, st InternalState) Action {
	if v.Self.Plot < 0 || v.Self.Plot >= len(v.Plots) {
		return Action{}
	}
	pl := v.Plots[v.Self.Plot]
	stock := pl.Capacity
	if pl.Stock != nil {
		stock = *pl.Stock
	}
	if stock <= 0 {
		return Action{Harvest: 0}
	}

	growthRate := float64(v.Settings.DailyGrowthPercent) / 100.0
	effectiveStock := math.Min(float64(pl.Capacity), float64(stock))
	sustainablePool := (growthRate * effectiveStock) / (1.0 + growthRate)
	fairShare := sustainablePool / math.Max(1.0, float64(len(pl.Residents)))

	policyCap := math.MaxFloat64
	if q, ok := pl.Rules["quota"]; ok && q.Mode == "limited" && q.Amount > 0 {
		policyCap = q.Amount
	}

	capLimit := v.Settings.PersonalCapacity
	isTradeRep := false
	if rep, ok := pl.Roles["trade"]; ok && rep == v.Self.ID && v.Settings.RepresentativeCapacity > capLimit {
		capLimit = v.Settings.RepresentativeCapacity
		isTradeRep = true
	}
	maxStore := max(0, capLimit-v.Self.Food)
	dailyNeed := v.Settings.DailyFood
	safeReserve := max(0, 2*dailyNeed-v.Self.Food)
	if isTradeRep || pl.CropEvent == "bumper" {
		safeReserve = max(safeReserve, 2*dailyNeed)
	}
	if float64(safeReserve) > policyCap {
		safeReserve = int(math.Floor(policyCap))
	}
	candidates := [7]int{
		0,
		min(int(math.Floor(math.Min(fairShare, policyCap))), maxStore),
		min(min(dailyNeed, int(math.Floor(policyCap))), maxStore),
		min(dailyNeed, maxStore),
		min(safeReserve, maxStore),
		min(int(math.Floor(fairShare*st.Memory.Params.HarvestLeeway)), maxStore),
		min(stock, maxStore),
	}

	bestAmount := 0
	bestPotential := -math.MaxFloat64
	_, hasJustice := pl.Roles["justice"]
	lifeRatio := st.RemainingLifetime / st.TotalGenerationDays

	for i, amt := range candidates {
		if amt < 0 || amt > stock || amt > maxStore {
			continue
		}
		dup := false
		for j := 0; j < i; j++ {
			if candidates[j] == amt {
				dup = true
				break
			}
		}
		if dup {
			continue
		}

		foodGain := estimateFoodUtility(v.Self.Food+amt, v)
		remStock := float64(stock - amt)
		collapseRisk := 0.0
		if pl.Capacity > 0 {
			ratio := remStock / float64(pl.Capacity)
			if ratio < 0.35 {
				collapseRisk = (0.35 - ratio) / 0.35
			}
		}
		depletionPenalty := collapseRisk * lifeRatio

		sanctionCost := 0.0
		if float64(amt) > policyCap {
			if hasJustice {
				sanctionCost = 0.65
			} else {
				sanctionCost = 0.15
			}
		}
		repBaseline := fairShare
		if pl.CropEvent == "bumper" || (pl.Capacity > 0 && float64(stock) > 0.5*float64(pl.Capacity)) {
			repBaseline = math.Max(fairShare, float64(safeReserve))
		}
		repCost := math.Max(0, float64(amt)-repBaseline) / math.Max(1.0, float64(dailyNeed)) * st.Identity.Fairness * 0.4

		blightReserveBonus := 0.0
		if pl.CropEvent == "bumper" && float64(amt) <= policyCap {
			blightReserveBonus = (0.7*st.Identity.CollectiveProsperity + 0.3*st.Identity.TeamProsperity) * 0.25 * float64(amt) / math.Max(1.0, float64(dailyNeed))
		} else if pl.Capacity > 0 && float64(stock) > 0.70*float64(pl.Capacity) && float64(amt) <= math.Max(fairShare, float64(safeReserve)) {
			blightReserveBonus = (0.7*st.Identity.CollectiveProsperity + 0.3*st.Identity.TeamProsperity) * 0.18 * float64(amt) / math.Max(1.0, float64(dailyNeed))
		} else if pl.Capacity > 0 && float64(stock) > 0.5*float64(pl.Capacity) && (v.Self.Food+amt <= 2*dailyNeed || isTradeRep) {
			blightReserveBonus = (0.7*st.Identity.CollectiveProsperity + 0.3*st.Identity.TeamProsperity) * 0.15 * float64(amt) / math.Max(1.0, float64(dailyNeed))
		}

		personalWeight := 0.75*st.Identity.SelfPreservation + 0.25*st.Identity.PersonalProsperity
		potential := personalWeight*foodGain +
			blightReserveBonus -
			st.Identity.CollectiveProsperity*depletionPenalty -
			sanctionCost - repCost

		if potential > bestPotential {
			bestPotential = potential
			bestAmount = amt
		}
	}

	if bestAmount > int(math.Ceil(fairShare)) {
		recordTag(st.Memory, "greedy_harvest")
	} else {
		recordTag(st.Memory, "compliant_harvest")
	}
	return Action{Harvest: bestAmount}
}

func estimateFoodUtility(totalFood int, v View) float64 {
	need := math.Max(1.0, float64(v.Settings.DailyFood))
	if totalFood <= 0 {
		return -1.0
	}
	if totalFood < v.Settings.DailyFood {
		return 0.5 * (float64(totalFood) / need)
	}
	surplus := float64(totalFood - v.Settings.DailyFood)
	return 1.0 + 0.25*math.Log1p(surplus/need)
}

// --- Phase: Pledges ---

func decidePledges(v View, st InternalState) Action {
	if v.Self.Plot < 0 || v.Self.Plot >= len(v.Plots) {
		return Action{}
	}
	pl := v.Plots[v.Self.Plot]
	if pl.Government {
		return Action{}
	}

	reserve := st.Memory.Params.MindReserve
	if st.RemainingLifetime > 3 {
		reserve = v.Settings.VoteCost
	}
	mindBudget := math.Max(0, v.Self.Mind-reserve)
	if mindBudget <= 0 || v.Settings.GovernmentCost <= 0 {
		return Action{}
	}

	expectedVoters := math.Max(1.0, float64(len(pl.Residents))*0.5)
	deficit := math.Max(0, v.Settings.GovernmentCost-expectedVoters*v.Settings.VoteCost)
	if deficit <= 0 {
		return Action{}
	}

	expectedAllyPledge := st.Memory.Params.AllyReliability * 0.5 * deficit
	effectiveDeficit := math.Max(0, deficit-expectedAllyPledge)
	fairShare := effectiveDeficit / math.Max(1.0, float64(len(pl.Residents)))

	candidates := [3]float64{0, fairShare, math.Min(effectiveDeficit, mindBudget)}
	bestAmt := 0.0
	bestPotential := 0.0
	mindScale := math.Max(1.0, math.Max(v.Settings.MindCapacity, v.Self.Mind))

	for _, amt := range candidates {
		if amt > mindBudget || amt <= 0 {
			continue
		}
		deltaSuccess := math.Min(1.0, amt/deficit) * 0.6
		collectiveGain := st.Identity.InstitutionalPreference * (st.RemainingLifetime / st.TotalGenerationDays)
		esteemGain := (amt / math.Max(1.0, v.Settings.GovernmentCost)) * st.Identity.Reciprocity
		mindCost := normalisedMindCost(amt, mindScale)
		potential := deltaSuccess*collectiveGain + esteemGain - mindCost

		if potential > bestPotential {
			bestPotential = potential
			bestAmt = amt
		}
	}

	if bestAmt <= 0 {
		return Action{}
	}
	return Action{Pledge: map[string]float64{"local": round3(bestAmt)}}
}

// --- Phase: Proposals ---

func isLikeMindedProposal(in Proposal) bool {
	switch in.Kind {
	case "found":
		return true
	case "policy":
		switch in.Key {
		case "harvestOrder":
			return in.Rule.Mode == "ranked"
		case "quota":
			return in.Rule.Mode == "limited"
		case "tokenAllocation":
			return in.Rule.Mode == "participation" || in.Rule.Mode == "restraint"
		}
	}
	return false
}

func openAllyNominee(v View, st InternalState, plotID int, roleKey string) (int, bool) {
	bestID := -1
	bestScore := -1.0
	for _, p := range v.Proposals {
		if p.Status != "open" || p.Plot != plotID || p.Input.Kind != "elect" || p.Input.Key != roleKey {
			continue
		}
		tid := p.Input.Target
		if tid == v.Self.ID {
			return v.Self.ID, true
		}
		trust := agentTrust(tid, st.Memory)
		minTrust := clamp(0.55-st.Memory.Params.AmbitionMargin, 0.35, 0.65)
		if roleKey == "trade" {
			minTrust = math.Min(minTrust, 0.45)
		}
		if trust < minTrust {
			continue
		}
		if prof, ok := st.Memory.SocialHistory[tid]; ok && prof.OppCount > prof.AllySupport {
			continue
		}
		score := trust + 0.05*float64(p.Yes)
		if score > bestScore || (math.Abs(score-bestScore) < 1e-6 && tid < bestID) {
			bestScore = score
			bestID = tid
		}
	}
	return bestID, bestID >= 0
}

func motionSignature(in Proposal) string {
	return in.Kind + ":" + in.Key + ":" + in.Rule.Mode
}

func isDesignatedProposer(v View, st InternalState, residents []int) bool {
	if len(residents) == 0 {
		return false
	}
	// Deduplicate ProposalCost among self + confirmed allies on the same plot without ceding Day 1 to non-proposers.
	coalition := make([]int, 0, len(residents))
	for _, rid := range residents {
		if rid == v.Self.ID {
			coalition = append(coalition, rid)
		} else if prof, ok := st.Memory.SocialHistory[rid]; ok && prof.AllySupport >= prof.OppCount+2 && agentTrust(rid, st.Memory) >= 0.55 {
			coalition = append(coalition, rid)
		}
	}
	sort.Ints(coalition)
	return len(coalition) > 0 && coalition[(v.Day-1)%len(coalition)] == v.Self.ID
}

func bestCoalitionNominee(v View, st InternalState, residents []int, roleKey string) int {
	if allyID, found := openAllyNominee(v, st, v.Self.Plot, roleKey); found {
		return allyID
	}
	// Deterministic coalition nominee so teammates never split ballots simultaneously.
	bestID := v.Self.ID
	for _, rid := range residents {
		if rid == v.Self.ID {
			continue
		}
		prof, ok := st.Memory.SocialHistory[rid]
		if !ok || prof.AllySupport <= prof.OppCount || agentTrust(rid, st.Memory) < 0.58 {
			continue
		}
		if roleKey == "trade" && rid < bestID {
			bestID = rid
		} else if roleKey == "justice" && rid > bestID {
			bestID = rid
		}
	}
	return bestID
}

func decideProposals(v View, st InternalState) Action {
	if v.Self.Plot < 0 || v.Self.Plot >= len(v.Plots) {
		return Action{}
	}
	pl := v.Plots[v.Self.Plot]
	_, hasTrade := pl.Roles["trade"]
	urgent := !pl.Government || !hasTrade
	if !isDesignatedProposer(v, st, pl.Residents) {
		return Action{}
	}
	reserve := st.Memory.Params.MindReserve
	if urgent {
		reserve = v.Settings.VoteCost
	}
	mindLeft := math.Max(0, v.Self.Mind-v.Self.Pledges["local"]-reserve)
	if mindLeft < v.Settings.ProposalCost {
		return Action{}
	}
	var candidates [7]Proposal
	nCand := 0

	if !pl.Government {
		candidates[nCand] = Proposal{Kind: "found", Plot: pl.ID}
		nCand++
	} else {
		if curTrade, ok := pl.Roles["trade"]; !ok {
			target := bestCoalitionNominee(v, st, pl.Residents, "trade")
			candidates[nCand] = Proposal{Kind: "elect", Plot: pl.ID, Key: "trade", Target: target}
			nCand++
		} else if curTrade != v.Self.ID && (st.CliqueBiasDetected > st.Memory.Params.RevokeThreshold || agentTrust(curTrade, st.Memory) < 0.40) {
			candidates[nCand] = Proposal{Kind: "revoke", Plot: pl.ID, Key: "trade", Target: curTrade}
			nCand++
		}

		if curJustice, ok := pl.Roles["justice"]; !ok {
			target := bestCoalitionNominee(v, st, pl.Residents, "justice")
			candidates[nCand] = Proposal{Kind: "elect", Plot: pl.ID, Key: "justice", Target: target}
			nCand++
		} else if curJustice != v.Self.ID && (st.CliqueBiasDetected > st.Memory.Params.RevokeThreshold || agentTrust(curJustice, st.Memory) < 0.40) {
			candidates[nCand] = Proposal{Kind: "revoke", Plot: pl.ID, Key: "justice", Target: curJustice}
			nCand++
		}

		if pl.Rules["harvestOrder"].Mode != "ranked" {
			candidates[nCand] = Proposal{Kind: "policy", Plot: pl.ID, Key: "harvestOrder", Rule: Rule{Mode: "ranked"}}
			nCand++
		}
		allocation := pl.Rules["tokenAllocation"]
		baseGrant := math.Max(float64(v.Settings.VotingTokens), allocation.Amount)
		if st.RemainingLifetime > 2 && (allocation.Mode != "participation" || allocation.Amount < baseGrant || allocation.Limit != 1) {
			candidates[nCand] = Proposal{Kind: "policy", Plot: pl.ID, Key: "tokenAllocation", Rule: Rule{Mode: "participation", Amount: baseGrant, Limit: 1}}
			nCand++
		}
		if mindLeft > 2*v.Settings.ProposalCost+v.Settings.VoteCost && st.RemainingLifetime > 8 {
			if pl.Rules["threshold"].Mode != "tokens" && st.SocialCooperation > 0.55 {
				candidates[nCand] = Proposal{Kind: "policy", Plot: pl.ID, Key: "threshold", Rule: Rule{Mode: "tokens", Amount: 0.60}}
				nCand++
			}
		}
		if pl.Rules["quota"].Mode != "limited" && nCand < len(candidates) {
			candidates[nCand] = Proposal{Kind: "policy", Plot: pl.ID, Key: "quota", Rule: Rule{Mode: "limited", Amount: float64(max(1, v.Settings.DailyFood))}}
			nCand++
		}
	}

	var bestProp *Proposal
	bestPotential := 0.0
	passProb := clamp(0.40+0.45*st.SocialCooperation*st.Identity.Cooperation/0.80, 0.15, 0.90)
	cost := normalisedMindCost(v.Settings.ProposalCost, mindLeft)

	for i := 0; i < nCand; i++ {
		cand := candidates[i]
		cooldown := failedMotionCooldown
		if cand.Kind == "found" || (cand.Kind == "elect" && cand.Key == "trade") {
			cooldown = 2
		}
		if failDay, failed := st.Memory.FailedMotions[motionSignature(cand)]; failed && v.AbsoluteDay-failDay <= cooldown {
			continue
		}
		motionVal := evaluateProposalInput(cand, v.Self.ID, nil, v, st)
		potential := passProb*motionVal - cost
		if potential > bestPotential {
			bestPotential = potential
			c := cand
			bestProp = &c
		}
	}

	if bestProp == nil {
		return Action{}
	}
	switch {
	case bestProp.Kind == "found":
		recordTag(st.Memory, "founded_gov")
	case bestProp.Kind == "elect" && bestProp.Target == v.Self.ID:
		recordTag(st.Memory, "self_nominated")
	case bestProp.Kind == "policy":
		recordTag(st.Memory, "proposed_policy")
	}
	return Action{Proposals: []Proposal{*bestProp}}
}

// --- Phase: Voting ---

func groupInfluenceOnTokenRule(v View, st InternalState, mode string) (float64, float64) {
	if v.Self.Plot < 0 || v.Self.Plot >= len(v.Plots) || len(st.Memory.SocialHistory) == 0 {
		return 0, 0
	}
	allySum, oppSum := 0.0, 0.0
	allyCnt, oppCnt := 0, 0
	for _, rid := range v.Plots[v.Self.Plot].Residents {
		if rid == v.Self.ID {
			continue
		}
		prof, ok := st.Memory.SocialHistory[rid]
		if !ok {
			continue
		}
		delta := 0.0
		if mode == "participation" {
			if prof.AllySupport+prof.OppCount > 0 {
				delta = 0.35
			} else {
				delta = -0.15
			}
		} else if mode == "restraint" {
			if prof.OffenceFrequency == 0 {
				delta = 0.30
			} else {
				delta = -0.30
			}
		}
		if prof.AllySupport > prof.OppCount {
			allySum += delta
			allyCnt++
		} else if prof.OppCount > prof.AllySupport {
			oppSum += delta
			oppCnt++
		}
	}
	avgAlly, avgOpp := 0.0, 0.0
	if allyCnt > 0 {
		avgAlly = allySum / float64(allyCnt)
	}
	if oppCnt > 0 {
		avgOpp = oppSum / float64(oppCnt)
	}
	return avgAlly, avgOpp
}

func evaluateProposalInput(in Proposal, author int, sponsors []int, v View, st InternalState) float64 {
	sponsorScore := 0.5
	meritW := 0.25 + 0.15*st.Identity.Meritocracy
	coopW := 0.30
	trustW := 1.0 - meritW - coopW

	scoreResident := func(id int) float64 {
		if id == v.Self.ID {
			return 0.85
		}
		t := agentTrust(id, st.Memory)
		if prof, ok := st.Memory.SocialHistory[id]; ok && prof.Observations > 0 {
			raw := trustW*prof.Trustworthiness + coopW*prof.Cooperativeness + meritW*prof.Competence
			return prof.Confidence*raw + (1.0-prof.Confidence)*t
		}
		return t
	}

	if len(sponsors) > 0 {
		sum := 0.0
		for _, sid := range sponsors {
			sum += scoreResident(sid)
		}
		sponsorScore = sum / float64(len(sponsors))
	} else if author >= 0 {
		sponsorScore = scoreResident(author)
	}

	foodSec, survival, coop, fairness := 0.0, 0.0, 0.0, 0.0
	ownInfl, allyInfl, oppInfl := 0.0, 0.0, 0.0
	protocolWeight := 1.0
	constRisk := 0.0

	switch in.Kind {
	case "found":
		protocolWeight = 1.25
		foodSec, survival, coop, fairness = 0.35, 0.45, 0.55, 0.40
		ownInfl = 0.30
	case "dissolve":
		protocolWeight = 1.15
		if st.CliqueBiasDetected > 0.6 {
			fairness, coop = 0.40, 0.20
		} else {
			foodSec, survival, coop, fairness = -0.35, -0.45, -0.50, -0.30
		}
	case "elect":
		protocolWeight = 1.05
		if in.Target == v.Self.ID {
			ownInfl = 0.80 + st.Memory.Params.AmbitionMargin
			foodSec, survival, coop, fairness = 0.40, 0.45, 0.50, 0.55
		} else {
			candScore := scoreResident(in.Target)
			coop = (candScore - 0.30) * 0.95
			fairness = (candScore - 0.30) * 0.85
			survival = 0.30
			if prof, ok := st.Memory.SocialHistory[in.Target]; ok && prof.AllySupport > prof.OppCount {
				allyInfl = 0.65 * st.Identity.TeamProsperity / 0.70
			} else if candScore >= 0.50 {
				allyInfl = 0.45
			} else if ok && prof.OppCount > prof.AllySupport {
				oppInfl = 0.50
				constRisk += 0.15
			}
		}
	case "revoke":
		protocolWeight = 1.05
		t := agentTrust(in.Target, st.Memory)
		if t < 0.35 || st.CliqueBiasDetected > 0.5 {
			fairness, coop = 0.55, 0.40
			if prof, ok := st.Memory.SocialHistory[in.Target]; ok && prof.OppCount > prof.AllySupport {
				oppInfl = -0.40 // Revoking an opponent reduces opponent influence.
			}
		} else {
			fairness, coop = -0.50, -0.45
			if prof, ok := st.Memory.SocialHistory[in.Target]; ok && prof.AllySupport > prof.OppCount {
				allyInfl = -0.45
			}
		}
	case "policy":
		switch in.Key {
		case "harvestOrder":
			if in.Rule.Mode == "ranked" {
				foodSec, fairness, coop = 0.45, 0.60, 0.45
			} else {
				fairness = -0.25
			}
		case "quota":
			if in.Rule.Mode == "limited" {
				foodSec, survival, fairness = 0.55*st.ResourceScarcity+0.15, 0.45, 0.50
			} else {
				foodSec, survival = -0.35, -0.30
			}
		case "tokenAllocation":
			current := v.Plots[v.Self.Plot].Rules["tokenAllocation"]
			base := current.Amount
			if base <= 0 {
				base = float64(v.Settings.VotingTokens)
			}
			// Compare the floor for all residents before valuing any participation bonus.
			fairness = clamp((in.Rule.Amount-base)/math.Max(1, base), -1, 0)
			if in.Rule.Mode == "participation" || in.Rule.Mode == "restraint" {
				fairness += 0.45
				coop = 0.40
				ownInfl = 0.25
				allyInfl, oppInfl = groupInfluenceOnTokenRule(v, st, in.Rule.Mode)
			}
			if in.Rule.Mode == "participation" && in.Rule.Limit > 0 && st.RemainingLifetime > 1 {
				// A distinct Yes or No earns credit, regardless of whether the motion passes.
				coop += 0.50 / float64(in.Rule.Limit)
				protocolWeight += 0.25
			}
		case "threshold":
			if in.Rule.Amount >= 0.5 && in.Rule.Amount <= 0.75 {
				fairness = 0.35
			} else if in.Rule.Amount > 0.85 {
				constRisk += 0.35
				fairness = -0.30
			}
		}
	case "repeal":
		fairness, coop = -0.20, -0.20
	}

	welfare := 0.30*foodSec + 0.25*survival + 0.25*coop + 0.20*fairness
	sponsorMult := 1.0 - 0.5*sponsorScore
	if welfare >= 0 {
		sponsorMult = 0.5 + 0.5*sponsorScore
	}

	politicalGain := 0.5*ownInfl + 0.3*allyInfl - 0.2*oppInfl
	baseValue := sponsorMult*welfare + 0.4*st.Identity.PoliticalAmbition*politicalGain*math.Max(0, welfare)
	return (protocolWeight * baseValue) - constRisk
}

func decideVoting(v View, st InternalState) Action {
	tokens := v.Self.VotingTokens
	mind := v.Self.Mind
	for _, pledged := range v.Self.Pledges {
		mind -= pledged
	}
	if v.Self.Plot < 0 || v.Self.Plot >= len(v.Plots) || tokens <= 0 {
		return Action{}
	}
	pl := v.Plots[v.Self.Plot]
	if justice, ok := pl.Roles["justice"]; ok && justice == v.Self.ID && len(v.SanctionCases) > 0 {
		mind -= v.Settings.JusticeCost
	}
	// Protect the usual thinking reserve while leaving room for one important ballot.
	mind = math.Min(mind, math.Max(v.Settings.VoteCost, mind-st.Memory.Params.MindReserve))
	if mind+1e-7 < v.Settings.VoteCost {
		return Action{}
	}

	type ballot struct {
		vote     VoteChoice
		priority float64
	}
	var ballots []ballot
	preferred := make(map[string]int)
	nominees := make(map[string]int)
	allies, opponents := countPlotAlliesAndOpps(v, st)
	// Unknown residents may vote either way. Even without a voting history, our ballot can matter.
	unknown := math.Max(0, float64(len(pl.Residents)-1)-allies-opponents)
	yes := (allies + 0.5*unknown) * st.Memory.Params.AllyReliability
	no := (opponents + 0.5*unknown) * st.Memory.Params.AllyReliability
	participation := pl.Rules["tokenAllocation"].Mode == "participation" && st.RemainingLifetime > 1
	mindCost := 0.0
	if v.Settings.VoteCost > 0 {
		mindCost = 0.80 * normalisedMindCost(v.Settings.VoteCost, mind)
	}
	for _, p := range v.Proposals {
		if p.Status != "open" || p.Plot != pl.ID {
			continue
		}
		value := evaluateProposalInput(p.Input, p.Author, p.Sponsors, v, st)
		election := p.Input.Kind == "elect"
		if election {
			nominees[p.Input.Key]++
		}
		if math.Abs(value) < 0.05 {
			continue
		}
		choice := "yes"
		support, opposition := yes, no
		if value < 0 {
			choice = "no"
			support, opposition = no, yes
		}
		chance := logisticPassProb(float64(p.Yes)+support, float64(p.No)+opposition, p.Fraction)
		// Close votes deserve more weight. A decisive endorsement still counts in a contested election.
		priority := math.Abs(value) * (0.5 + 2*chance*(1-chance))
		if participation {
			priority += 0.04 / float64(max(1, pl.Rules["tokenAllocation"].Limit))
		}
		if priority <= mindCost {
			continue
		}
		item := ballot{VoteChoice{Proposal: p.ID, Choice: choice, Tokens: 1}, priority}
		if election && choice == "yes" {
			if idx, ok := preferred[p.Input.Key]; ok {
				if priority > ballots[idx].priority {
					ballots[idx] = item
				}
				continue
			}
			preferred[p.Input.Key] = len(ballots)
		}
		ballots = append(ballots, item)
	}
	for role, idx := range preferred {
		if nominees[role] > 1 {
			ballots[idx].priority *= 1.5
		}
	}
	sort.SliceStable(ballots, func(i, j int) bool { return ballots[i].priority > ballots[j].priority })

	count := min(tokens, len(ballots))
	// Additional motions cost mind just to enter. Keep breadth for a participation bonus
	// or for decisions almost as important as the first.
	if v.Settings.VoteCost > 0 && count > 1 {
		cutoff := ballots[0].priority * math.Min(0.80, v.Settings.VoteCost*v.Settings.ThinkingReward)
		if participation {
			cutoff *= 0.80
		}
		for count > 1 && ballots[count-1].priority < cutoff {
			count--
		}
	}
	if float64(count)*v.Settings.VoteCost > math.Max(0, mind)+1e-7 {
		count = int(math.Floor((math.Max(0, mind) + 1e-7) / v.Settings.VoteCost))
	}
	if count == 0 {
		return Action{}
	}
	// Mind is charged once per ballot. Give each chosen motion a voice, then divide today's
	// remaining tokens by priority. Saving them past this phase earns nothing.
	chosen := ballots[:count]
	totalPriority := 0.0
	for _, b := range chosen {
		totalPriority += b.priority
	}
	extra := tokens - count
	votes := make([]VoteChoice, count)
	type remainder struct {
		index    int
		fraction float64
	}
	remainders := make([]remainder, count)
	left := extra
	for i, b := range chosen {
		share := float64(extra) * b.priority / totalPriority
		whole := int(math.Floor(share))
		votes[i] = b.vote
		votes[i].Tokens += whole
		left -= whole
		remainders[i] = remainder{i, share - float64(whole)}
	}
	sort.SliceStable(remainders, func(i, j int) bool { return remainders[i].fraction > remainders[j].fraction })
	for _, r := range remainders[:left] {
		votes[r.index].Tokens++
	}
	return Action{OrderedVotes: votes}
}

func countPlotAlliesAndOpps(v View, st InternalState) (float64, float64) {
	if v.Self.Plot < 0 || v.Self.Plot >= len(v.Plots) || len(st.Memory.SocialHistory) == 0 {
		return 0, 0
	}
	allies, opps := 0.0, 0.0
	for _, rid := range v.Plots[v.Self.Plot].Residents {
		if rid == v.Self.ID {
			continue
		}
		if prof, ok := st.Memory.SocialHistory[rid]; ok {
			if prof.AllySupport > prof.OppCount {
				allies += 1.0
			} else if prof.OppCount > prof.AllySupport {
				opps += 1.0
			}
		}
	}
	return allies, opps
}

func logisticPassProb(yes, no, frac float64) float64 {
	total := yes + no
	if total <= 0 {
		return 0.5
	}
	return 1.0 / (1.0 + math.Exp(-6.0*((yes/total)-frac)))
}

// --- Phase: Transfers & Justice Orders ---

func decideTransfers(v View, st InternalState) Action {
	if v.Self.Plot < 0 || v.Self.Plot >= len(v.Plots) {
		return Action{}
	}
	a := Action{}
	pl := v.Plots[v.Self.Plot]

	if justiceID, ok := pl.Roles["justice"]; ok && justiceID == v.Self.ID && len(v.SanctionCases) > 0 {
		c := v.SanctionCases[0]
		sanction := "fine"
		trust := agentTrust(c.Target, st.Memory)
		if prof, exists := st.Memory.SocialHistory[c.Target]; exists {
			if prof.OffenceFrequency > maxToleratedOffences && trust < (0.25+0.20*st.Identity.Intolerance) {
				sanction = "last_place"
			} else if c.Amount <= 1 && prof.OffenceFrequency <= 1 && trust >= 0.5 {
				sanction = "warning"
			}
		} else if c.Amount <= 1 {
			sanction = "warning"
		}
		a.Orders = []Order{{
			Kind:     "sanction",
			Plot:     pl.ID,
			Target:   c.Target,
			Evidence: c.Evidence,
			Sanction: sanction,
		}}
	}

	tradeID, hasTrade := pl.Roles["trade"]
	if !hasTrade {
		return a
	}

	anyBlight := false
	for _, other := range v.Plots {
		if other.AidNeeded > 0 {
			anyBlight = true
			break
		}
	}

	buffer := float64(v.Settings.DailyFood) * (1.0 + st.EnvironmentalRisk*st.Memory.Params.BufferDays)
	if anyBlight {
		buffer = float64(v.Settings.DailyFood)
	}
	surplus := max(0, v.Self.Food-int(math.Ceil(buffer)))
	if surplus <= 0 {
		return a
	}

	if tradeID == v.Self.ID {
		if !anyBlight {
			return a
		}
		repSurplus := max(0, v.Self.Food-v.Settings.DailyFood)
		for _, other := range v.Plots {
			if other.ID == pl.ID || other.AidNeeded <= 0 {
				continue
			}
			if recipient, ok := other.Roles["trade"]; ok {
				amt := min(repSurplus, other.AidNeeded)
				if amt > 0 && st.Identity.LeadershipResp >= 0.3 {
					a.Gift = &Offer{To: recipient, Amount: amt}
					recordTag(st.Memory, "relief_given")
					return a
				}
			}
		}
	} else {
		repTrust := agentTrust(tradeID, st.Memory)
		// Only donate during active blights so rival Trade holders (e.g. Barons/Locusts) cannot eat proactive donations.
		if anyBlight && repTrust >= 0.30 {
			amt := surplus
			if v.Settings.RepresentativeCapacity > 0 {
				amt = min(amt, v.Settings.RepresentativeCapacity)
			}
			socialGain := repTrust*st.Identity.Reciprocity + (0.6*st.Identity.CollectiveProsperity+0.4*st.Identity.LeadershipResp)*0.55
			transferCost := float64(amt) / math.Max(1.0, float64(v.Self.Food))
			if socialGain-transferCost > 0 && amt > 0 {
				a.Donate = amt
				recordTag(st.Memory, "relief_given")
			}
		}
	}
	return a
}

// --- Phase: Eating & Thinking ---

func decideConsumption(v View, st InternalState) Action {
	foodAvail := v.Self.Food
	bestEat := 0
	isTradeRep := false
	if v.Self.Plot >= 0 && v.Self.Plot < len(v.Plots) {
		if rep, ok := v.Plots[v.Self.Plot].Roles["trade"]; ok && rep == v.Self.ID {
			isTradeRep = true
		}
	}

	if foodAvail > 0 {
		// Accountability: as Trade, protect the public relief chest until the final day before meteor reset.
		if isTradeRep && v.Day < v.Settings.Days {
			bestEat = min(foodAvail, v.Settings.DailyFood)
			if v.Settings.RepresentativeCapacity > 0 && foodAvail > v.Settings.RepresentativeCapacity*3/4 {
				bestEat = min(foodAvail, v.Settings.DailyFood+1)
			}
		} else {
			targetBuffer := 2 * v.Settings.DailyFood
			eatAboveBuffer := max(0, foodAvail-targetBuffer)
			candidates := [5]int{
				0,
				min(foodAvail, v.Settings.DailyFood),
				min(foodAvail, int(math.Round(float64(v.Settings.DailyFood)*1.5))),
				eatAboveBuffer,
				foodAvail,
			}
			bestPotential := -math.MaxFloat64
			lifeRatio := st.RemainingLifetime / st.TotalGenerationDays
			denom := math.Max(1.0, float64(targetBuffer))

			for _, amt := range candidates {
				immUtil := estimateFoodUtility(amt, v)
				if amt > v.Settings.DailyFood && st.RemainingLifetime > 4 && foodAvail <= targetBuffer {
					base := estimateFoodUtility(v.Settings.DailyFood, v)
					immUtil = base + (immUtil-base)*(1.0-0.6*lifeRatio)
				}
				saved := foodAvail - amt
				effectiveSaved := math.Min(float64(saved), float64(targetBuffer))
				bufferWeight := math.Max(st.EnvironmentalRisk, 0.35)
				if st.RemainingLifetime <= 4 {
					bufferWeight = 0
				}
				bufferVal := math.Min(1.0, effectiveSaved/denom) * bufferWeight * lifeRatio * 1.5
				personalW := 0.75*st.Identity.SelfPreservation + 0.25*st.Identity.PersonalProsperity
				potential := personalW*immUtil + st.Identity.LongTerm*bufferVal
				if potential > bestPotential {
					bestPotential = potential
					bestEat = amt
				}
			}
		}
	}

	reserve := math.Min(st.Memory.Params.MindReserve, v.Settings.VoteCost)
	if v.Self.Plot >= 0 && v.Self.Plot < len(v.Plots) {
		pl := v.Plots[v.Self.Plot]
		_, hasTrade := pl.Roles["trade"]
		_, hasJustice := pl.Roles["justice"]
		needsGov := !pl.Government || !hasTrade || !hasJustice || pl.Rules["harvestOrder"].Mode != "ranked"
		if needsGov && st.AuthorityOpportunity > 0.35 && st.RemainingLifetime > 5 {
			reserve = math.Max(st.Memory.Params.MindReserve, 4.0)
		}
	}
	if v.Day >= v.Settings.Days {
		reserve = 0
	}
	thinkAmt := math.Max(0, v.Self.Mind-v.Self.Pledges["local"]-reserve)
	return Action{Eat: bestEat, Think: round3(thinkAmt)}
}

// --- Phase: Month End (MAPE-K Analyse & Plan) ---

func evaluateAndAdaptMonthEnd(v View, m *Memory, id Identity) {
	stockRatio := 0.0
	if v.Self.Plot >= 0 && v.Self.Plot < len(v.Plots) {
		pl := v.Plots[v.Self.Plot]
		if pl.Stock != nil && pl.Capacity > 0 {
			stockRatio = clamp(float64(*pl.Stock)/float64(pl.Capacity), 0, 1)
		}
	}

	heldOffice := m.MonthState.InOfficeDays >= 3
	rec := SatisfactionRecord{
		Month:        v.Month,
		Score:        round3(v.Self.Score),
		ActiveDays:   v.Self.ActiveDays,
		Excluded:     !v.Self.Alive,
		PlotID:       v.Self.Plot,
		StockRatio:   round3(stockRatio),
		PoliticalMnd: round3(v.Self.PoliticalMind),
		HeldOffice:   heldOffice,
	}

	// Update LeadershipPerformance (mean score with self in office vs without, weighted by sample confidence).
	if heldOffice {
		m.PersonalHistory.OfficeMonths++
		m.PersonalHistory.OfficeScoreSum += v.Self.Score
	} else {
		m.PersonalHistory.NonOfficeMonths++
		m.PersonalHistory.NonOfficeScoreSum += v.Self.Score
	}
	if m.PersonalHistory.OfficeMonths > 0 && m.PersonalHistory.NonOfficeMonths > 0 {
		meanWith := m.PersonalHistory.OfficeScoreSum / float64(m.PersonalHistory.OfficeMonths)
		meanWithout := m.PersonalHistory.NonOfficeScoreSum / float64(m.PersonalHistory.NonOfficeMonths)
		samples := float64(m.PersonalHistory.OfficeMonths + m.PersonalHistory.NonOfficeMonths)
		conf := clamp(samples/6.0, 0, 1)
		m.PersonalHistory.LeadershipPerformance = round3(conf * (meanWith - meanWithout))
	}

	// Compute 3-month moving baseline before appending current month.
	history := m.PersonalHistory.PreviousSatisfaction
	baseline := 0.0
	hasBaseline := len(history) > 0
	if hasBaseline {
		start := max(0, len(history)-3)
		for i := start; i < len(history); i++ {
			baseline += history[i].Score
		}
		baseline /= float64(len(history) - start)
	}

	m.PersonalHistory.PreviousSatisfaction = append(m.PersonalHistory.PreviousSatisfaction, rec)

	// Attribute full-month ActionTags stored in MonthState.
	if hasBaseline && len(m.MonthState.ActionTags) > 0 {
		if m.PersonalHistory.SuccessfulStrategies == nil {
			m.PersonalHistory.SuccessfulStrategies = make(map[string]int, 6)
		}
		if m.PersonalHistory.FailedStrategies == nil {
			m.PersonalHistory.FailedStrategies = make(map[string]int, 6)
		}
		for _, tag := range m.MonthState.ActionTags {
			if rec.Score >= baseline {
				m.PersonalHistory.SuccessfulStrategies[tag]++
			} else {
				m.PersonalHistory.FailedStrategies[tag]++
			}
		}
	}

	step := id.Adaptability * 0.05
	succGreedy := m.PersonalHistory.SuccessfulStrategies["greedy_harvest"]
	failGreedy := m.PersonalHistory.FailedStrategies["greedy_harvest"]
	if failGreedy > succGreedy {
		m.Params.HarvestLeeway = clamp(m.Params.HarvestLeeway-step, 0.85, 1.35)
	} else if succGreedy > failGreedy {
		m.Params.HarvestLeeway = clamp(m.Params.HarvestLeeway+step, 0.85, 1.35)
	}

	// Calibrate AllyReliability from observed ally vs opponent voting history.
	allyTotal, oppTotal := 0, 0
	for _, prof := range m.SocialHistory {
		allyTotal += prof.AllySupport
		oppTotal += prof.OppCount
	}
	if allyTotal+oppTotal > 0 {
		obsRel := float64(allyTotal) / float64(allyTotal+oppTotal)
		m.Params.AllyReliability = clamp(0.7*m.Params.AllyReliability+0.3*obsRel, 0.35, 0.85)
	}

	// Adapt MindReserve, AmbitionMargin, and RevokeThreshold from political outcomes.
	succSelf := m.PersonalHistory.SuccessfulStrategies["self_nominated"]
	failSelf := m.PersonalHistory.FailedStrategies["self_nominated"]
	if succSelf > failSelf {
		m.Params.AmbitionMargin = clamp(m.Params.AmbitionMargin+step*0.5, 0.0, 0.25)
	} else if failSelf > succSelf {
		m.Params.AmbitionMargin = clamp(m.Params.AmbitionMargin-step*0.5, 0.0, 0.25)
	}

	succPol := succSelf + m.PersonalHistory.SuccessfulStrategies["founded_gov"]
	failPol := failSelf + m.PersonalHistory.FailedStrategies["founded_gov"]
	if succPol > failPol {
		m.Params.MindReserve = clamp(m.Params.MindReserve+0.25, 1.5, 4.5)
	} else if failPol > succPol {
		m.Params.MindReserve = clamp(m.Params.MindReserve-0.25, 1.5, 4.5)
		m.Params.RevokeThreshold = clamp(m.Params.RevokeThreshold-step, 0.35, 0.70)
	}

	if m.IdentityDrift == nil {
		m.IdentityDrift = make(map[string]float64, 2)
	}
	if !v.Self.Alive {
		m.Params.BufferDays = clamp(m.Params.BufferDays+0.15, 0.5, 2.5)
		m.IdentityDrift["self_preservation"] = clamp(m.IdentityDrift["self_preservation"]+0.02, -0.1, 0.1)
	} else if hasBaseline && rec.Score >= baseline {
		m.IdentityDrift["collective_prosperity"] = clamp(m.IdentityDrift["collective_prosperity"]+0.01, -0.1, 0.1)
	}

	// Exploration: with probability 0.1 * Curiosity, nudge one parameter randomly.
	rng := NewRandom(v.RandomSeed)
	if rng.Float64() < 0.1*id.Curiosity {
		dir := 1.0
		if rng.Intn(2) == 0 {
			dir = -1.0
		}
		switch rng.Intn(5) {
		case 0:
			m.Params.HarvestLeeway = clamp(m.Params.HarvestLeeway+dir*0.05, 0.85, 1.35)
		case 1:
			m.Params.AmbitionMargin = clamp(m.Params.AmbitionMargin+dir*0.03, 0.0, 0.25)
		case 2:
			m.Params.RevokeThreshold = clamp(m.Params.RevokeThreshold+dir*0.05, 0.35, 0.70)
		case 3:
			m.Params.BufferDays = clamp(m.Params.BufferDays+dir*0.15, 0.5, 2.5)
		case 4:
			m.Params.MindReserve = clamp(m.Params.MindReserve+dir*0.25, 1.5, 4.5)
		}
	}

	m.Changed = true
}

// --- Helpers ---

func agentTrust(id int, m *Memory) float64 {
	prof, ok := m.SocialHistory[id]
	if !ok {
		return 0.5
	}
	prior := 0.5
	if prof.PeerRecWeight > 0 {
		w := clamp(prof.PeerRecWeight/2.0, 0, 1)
		prior = w*prof.PeerRecommendation + (1.0-w)*0.5
	}
	return prof.Confidence*prof.Trustworthiness + (1.0-prof.Confidence)*prior
}

func normalisedMindCost(cost, mindBudget float64) float64 {
	if mindBudget <= 0 {
		return 1.0
	}
	return clamp(cost/mindBudget, 0, 1) * 0.5
}

func recordTag(m *Memory, tag string) {
	for _, existing := range m.MonthState.ActionTags {
		if existing == tag {
			return
		}
	}
	m.MonthState.ActionTags = append(m.MonthState.ActionTags, tag)
	m.Changed = true
}

func clamp(v, lo, hi float64) float64 {
	if v < lo {
		return lo
	}
	if v > hi {
		return hi
	}
	return v
}

func sanitize(v, fallback float64) float64 {
	if math.IsNaN(v) || math.IsInf(v, 0) {
		return fallback
	}
	return v
}

func round3(v float64) float64 {
	return math.Round(v*1000.0) / 1000.0
}
