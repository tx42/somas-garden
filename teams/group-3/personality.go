package main

// Experiments edit only this file (plan.md §11). Package-level variables are
// not allowed in uploaded strategies, so every table is returned by a function.

// Personality holds the parameters drawn for each copy at the start of a run.
type Personality struct {
	Gluttony   float64 `json:"gf"` // g_food: weight on food utility in V
	Engagement float64 `json:"gm"` // g_mind: weight on mind utility in V
	Gamma      int     `json:"ga"` // γ: branching factor of the lookahead
	L          int     `json:"l"`  // lookahead depth
	K          float64 `json:"k"`  // selfishness: weight on our own value
	Empathy    float64 `json:"e"`  // e: weight on the mean of the other residents' values (1 = they count as much as us, together)
	Universal  float64 `json:"u"`  // u: how far we assume the others follow the rule we choose (1 = everyone, 0 = nobody: free-riding)
}

// Spread is the standard deviation of each per-copy draw.
type Spread struct {
	Gluttony, Engagement, Gamma, L, K, Empathy, Universal float64
}

// Profile is one named sub-population of our team.
type Profile struct {
	Name  string
	Share float64
	Mean  Personality
	Sigma Spread
}

// profiles lists the sub-populations. Shares are normalised when drawing.
func profiles() []Profile {
	return []Profile{{
		Name:  "baseline",
		Share: 1,
		Mean:  Personality{Gluttony: 1, Engagement: 1, Gamma: 3, L: 2, K: 1, Empathy: 1, Universal: 1},
		Sigma: Spread{Gluttony: 0.1, Engagement: 0.1, Gamma: 0, L: 0, K: 0.1, Empathy: 0.1},
	}}
}

// Params holds every system tunable from plan.md §12.
type Params struct {
	// Memory bank.
	CM, KM  int
	RhoPrun float64
	// Similarity and transitions.
	Kernel        string // "cosine" or "rbf"
	H             float64
	WS, WA        float64
	ProbMode      string // "softmax" or "normalised"
	Tau           float64
	Kappa         float64
	MemMode       string  // "local": weight state neighbours by action similarity; "level": ignore the action
	KRoot         int     // state neighbours retrieved at the root
	HA            float64 // action-similarity bandwidth in "local" mode
	NA            float64 // action-matched memories needed before the action-local estimate gets half weight
	DayWin        float64 // memories are only matched within this many days of the month of today
	N0            float64 // scored predictions before memory gets half its accuracy weight
	AccDecay      float64 // each month end, earlier months' accuracy sums are scaled by this (1 = whole run counts equally)
	KCand         int     // D2 and D13: residents fully evaluated, chosen by a cheap score
	ECapExtra     int
	PExclSelf     float64 // value we place on our own survival: penalty in V if we are (projected to be) excluded
	PExclOthers   float64 // value we place on each other resident's survival (weighted by e, inside their value)
	BodyRisk      float64
	DiscD         float64 // daily discount on future utility in Ĝ_model (1 = none)
	SancP         float64 // prior chance a quota breach is sanctioned when Justice is held
	WRel          float64
	BetaH, TauAct float64
	BFood, EMax   int
	// Ledger and credit.
	LendDays         float64
	LendRate         float64
	Phi0, Alpha      float64
	WTo, WOut, WDue  float64
	Lambda, WRec, WV float64
	LambdaS          float64
	ReliefProb       float64
	// D1 placement.
	WSun, WFood, WSoc, WSim, WGreed, TauPlace float64
	PlaceSlack                                float64 // how far over carrying capacity a plot may be expected to be and still be joined
	// D3 harvest.
	WQ    float64
	HMult []float64
	// D6 proposals.
	GateB, GateA, GateBm, GateC, GateTheta, LambdaM float64
	NSim, MMax                                      int
	EtaRel                                          float64
	EtaRevoke                                       float64 // extra scale on the revoke-officer prior: its seven terms sum to ±3.5
	// D8, D9, D13 transfers.
	EtaDon, EtaGift, EtaExt, EtaPeer, Rho float64
	InsPrior                              float64 // carrots per resident per day assumed paid into relief pools once a plot has Trade
	ReliefMargin                          float64 // each Trade holder sends this × (need ÷ helpers) to a blighted plot
	FeasMargin                            float64 // collective survival guard: meals projected with this extra share
	// D10 sanctions.
	EtaDet float64
	// Empathy.
	WEmp float64
}

func defaultParams() Params {
	return Params{
		// Memory bank size and pruning.
		CM:      128, // bank length that triggers pruning
		KM:      20,  // cluster centres kept per full bank (scaled by phase count)
		RhoPrun: 0.5, // fraction of each cluster merged into its centroid

		// State similarity and memory retrieval.
		Kernel:   "rbf",     // state kernel: "cosine" or "rbf"
		H:        0.7,       // rbf bandwidth: larger = broader/softer neighbours
		WS:       1,         // legacy state weight; unused in this build
		WA:       3,         // legacy action weight; unused in this build
		ProbMode: "softmax", // branch probabilities: "softmax" or "normalised"
		Tau:      0.2,       // softmax temperature: smaller = sharper branch choice
		Kappa:    0,         // support shrinkage: confidence = mass/(mass+kappa)
		MemMode:  "local",   // "local" = action-matched neighbours, "level" = ignore action
		KRoot:    8,         // state neighbours retrieved at the root
		HA:       0.15,      // action-similarity bandwidth in "local" mode (higher reduces the similarity value closer to our action node)
		NA:       3,         // action-matched memories for half-weight local estimate higher (towards 10) means that decisions are more action based
		// wheras the lower NA is more state based
		DayWin: 120, // only match memories within this many days of the month
		N0:     10,  // scored predictions before memory gets half accuracy weight (lower = trust memory sooner)
		// Recent accuracy counts most: month 1, scored before memory had any
		// history, otherwise held wAcc near 0.5 after memory became the better predictor.
		AccDecay: 0.7,

		// Evaluation, model projection and action choice.
		KCand:       8,    // residents fully evaluated for ranking (D2) and sanctions (D13)
		ECapExtra:   2,    // extra meals/day added to projected eating capacity
		PExclSelf:   30,   // V penalty if we are projected to be excluded
		PExclOthers: 30,   // V penalty per other resident projected excluded (scaled by empathy)
		BodyRisk:    0.25, // risk aversion for low body/food reserves
		DiscD:       0.9,  // daily discount on future utility (1 = no discount)
		SancP:       0.8,  // prior chance a quota breach is sanctioned under Justice
		WRel:        1,    // weight on outstanding relationships/owed balances in V
		BetaH:       1,    // heuristic-anchor weight when blending model/memory with heuristic
		TauAct:      0,    // action-choice temperature (0 = always pick the best)
		BFood:       2,    // food buffer kept before overeating
		EMax:        2,    // max extra meals/day when overeating

		// Ledger, trust and decay.
		LendDays:   60,   // days over which an owed balance is repaid
		LendRate:   0.15, // interest charged on the outstanding ledger
		Phi0:       0.5,  // prior reciprocity before we have history
		Alpha:      2,    // pseudo-count strength for ratio estimates (reciprocity etc.)
		WTo:        0.5,  // legacy ledger weight; unused in this build
		WOut:       0.4,  // legacy ledger weight; unused in this build
		WDue:       0.4,  // legacy ledger weight; unused in this build
		Lambda:     0.97, // daily decay for sanctions/transfer memories
		WRec:       0.5,  // mix of reciprocity vs generosity in cooperative score cs
		WV:         0.5,  // mix of voting agreement vs behavioural similarity in compatibility
		LambdaS:    0.9,  // EMA smoothing for slowly-updated records (higher = smoother)
		ReliefProb: 0.8,  // assumed success chance of blight relief in the model

		// D1 placement.
		WSun:       1, // unused since empathic placement (audit Round 20)
		WFood:      1, // unused since empathic placement
		WSoc:       1, // unused since empathic placement
		WSim:       1, // unused since empathic placement
		WGreed:     1, // unused since empathic placement
		TauPlace:   2, // placement softmax temperature over plot scores (utility units); 2 tested best (audit Round 20)
		PlaceSlack: 0, // unused since empathic placement

		// D3 harvest.
		WQ:    0.9,                                   // weight on enforced quota vs fair share (1-WQ) = fairshare weight
		HMult: []float64{0.5, 0.75, 1, 1.25, 1.5, 2}, // harvest multipliers to simulate

		// D6 proposals.
		GateB:     0,   // proposal gate bias
		GateA:     1,   // gate weight on other residents' mean mind
		GateBm:    1,   // gate weight on our available mind
		GateC:     1,   // gate penalty for recent proposal activity
		GateTheta: 0.5, // gate probability threshold for proposing (when governed)
		LambdaM:   0.8, // legacy motion smoothing; unused in this build
		NSim:      3,   // top motions fully simulated
		MMax:      2,   // max proposals submitted per day (each still needs ProposalCost mind)
		EtaRel:    1,   // scale on the motion-relevance prior
		EtaRevoke: 0.3, // revoke prior: an idle but blameless Trade holder scored up to +1.5 unscaled

		// D8/D9/D13 transfers and relief.
		EtaDon:       1,   // donation propensity to blighted plots (weighted by compliance)
		EtaGift:      1,   // gift value scale when transferring to others
		EtaExt:       0.5, // legacy external-transfer scale; unused in this build
		EtaPeer:      1,   // peer-transfer propensity (weighted by compliance)
		Rho:          2,   // exponent on own compliance in transfer propensities
		InsPrior:     0.2, // assumed carrots/resident/day paid into pools once Trade exists
		ReliefMargin: 1.5, // each Trade holder sends this x (need / helpers) to a blighted plot
		FeasMargin:   0.1, // extra meal share added to projected need in the survival guard

		// D10 sanctions.
		EtaDet: 0.5, // value weight for sanctioning a detected breach (severity x target compliance)

		// Empathy.
		WEmp: 5, // empathy EMA horizon: higher = slower adaptation to observed empathy
	}
}

// drawPersonality picks a profile by share and draws each parameter from a
// normal distribution around its mean, truncated to a sensible range.
func drawPersonality(seed int64) Personality {
	r := NewRandom(seed)
	ps := profiles()
	total := 0.0
	for _, p := range ps {
		total += p.Share
	}
	u, pick := r.Float64()*total, ps[len(ps)-1]
	for _, p := range ps {
		if u < p.Share {
			pick = p
			break
		}
		u -= p.Share
	}
	norm := func(mean, sd, lo, hi float64) float64 {
		for i := 0; i < 10; i++ {
			x := mean + sd*r.NormFloat64()
			if x >= lo && x <= hi {
				return x
			}
		}
		return clamp(mean, lo, hi)
	}
	m, s := pick.Mean, pick.Sigma
	return Personality{
		Gluttony:   norm(m.Gluttony, s.Gluttony, 0, 3),
		Engagement: norm(m.Engagement, s.Engagement, 0, 3),
		Gamma:      int(norm(float64(m.Gamma), s.Gamma, 1, 8) + 0.5),
		L:          int(norm(float64(m.L), s.L, 1, 5) + 0.5),
		K:          norm(m.K, s.K, 0, 10),
		Empathy:    norm(m.Empathy, s.Empathy, 0, 5),
		Universal:  norm(m.Universal, s.Universal, 0, 1),
	}
}
