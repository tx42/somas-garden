//go:build agent

package main

import (
	"slices"
	"sort"
)

func votePriority(in Proposal) int {
	switch in.Kind {
	case "found":
		return 0
	case "dissolve":
		return 1
	}
	switch in.Key {
	case "trade":
		return 2
	case "quota":
		return 3
	case "threshold", "tokenAllocation":
		return 4
	case "justice":
		return 5
	case "harvestOrder":
		return 6
	}
	return 7
}

func (m *memory) preferredCandidates(v View) map[string]int {
	p := v.Plots[v.Self.Plot]
	best := map[string]int{"trade": -1, "justice": -1}
	for _, b := range v.Proposals {
		in := b.Input
		if b.Status != "open" || b.Plot != p.ID || in.Kind != "elect" {
			continue
		}
		h := holder(p.Roles, in.Key)
		if h >= 0 && m.trust(in.Target) <= m.trust(h) {
			continue
		}
		if m.trust(in.Target) < 0 && (in.Key == "justice" || h >= 0) {
			continue
		}
		old := best[in.Key]
		if in.Target == v.Self.ID || (old != v.Self.ID && m.moreTrusted(in.Target, old)) {
			best[in.Key] = in.Target
		}
	}
	return best
}

func yesOrNo(yes bool) string {
	if yes {
		return "yes"
	}
	return "no"
}

// An empty choice abstains at no cost. Every Yes or No costs one mind, so
// FRED only opposes changes that hurt the plot.
func policyVote(v View, in Proposal, desiredQuota int, quotaBallot bool) string {
	rule := in.Rule
	switch in.Key {
	case "quota":
		if rule.Mode == "limited" && rule.Amount == float64(desiredQuota) {
			return "yes"
		}
		// A rival amount loses to our ballot on Yes tokens, so oppose it
		// only when there is no ballot for our amount.
		if rule.Mode == "unlimited" || !quotaBallot {
			return "no"
		}
	case "harvestOrder":
		return yesOrNo(rule.Mode == "ranked")
	case "threshold":
		return yesOrNo(rule.Amount <= v.Settings.RuleFraction)
	}
	// Token allocation: abstain (see wantedProposals).
	return ""
}

func (m *memory) ballotVote(v View, in Proposal, candidates map[string]int, desiredQuota int, quotaBallot bool) string {
	switch in.Kind {
	case "found":
		if remaining(v) >= 2 {
			return "yes"
		}
	case "dissolve":
		return "no"
	case "elect":
		if in.Target == candidates[in.Key] {
			return "yes"
		}
		if m.trust(in.Target) < 0 {
			return "no"
		}
	case "revoke":
		return yesOrNo(in.Key == "justice" && m.trust(in.Target) < 0)
	case "repeal":
		if in.Key == "quota" {
			return "no"
		}
	case "policy":
		return policyVote(v, in, desiredQuota, quotaBallot)
	}
	return ""
}

type rankedVote struct {
	vote     VoteChoice
	priority int
	contest  string // Conflict subject, for ballots that compete on Yes tokens.
}

// keyBallot is a ballot that helpers join after FRED ballots fail.
func keyBallot(in Proposal, choice string) bool {
	switch {
	case in.Kind == "found" || in.Kind == "dissolve":
		return true
	case in.Key == "trade":
		return true
	case in.Key == "quota":
		return choice == "yes"
	}
	return false
}

func (m *memory) voting(v View) []VoteChoice {
	if remaining(v) == 0 {
		return nil
	}
	clerk, helper := m.clerk(v), m.voter(v)
	if !clerk && !helper {
		return nil
	}
	candidates := m.preferredCandidates(v)
	desiredQuota := m.localQuota(v)
	quotaBallot := false
	open := map[string]int{}
	for _, b := range v.Proposals {
		if b.Status != "open" || b.Plot != v.Self.Plot {
			continue
		}
		in := b.Input
		if in.Kind == "policy" && in.Key == "quota" && in.Rule.Mode == "limited" && in.Rule.Amount == float64(desiredQuota) {
			quotaBallot = true
		}
		open[contest(in)]++
	}
	var choices []rankedVote
	for _, b := range v.Proposals {
		if b.Status != "open" || b.Plot != v.Self.Plot {
			continue
		}
		if b.Input.Key == "justice" && remaining(v) < 2 {
			continue
		}
		choice := m.ballotVote(v, b.Input, candidates, desiredQuota, quotaBallot)
		if choice == "" || (!clerk && !keyBallot(b.Input, choice)) {
			continue
		}
		c := rankedVote{vote: VoteChoice{Proposal: b.ID, Choice: choice, Tokens: 1}, priority: votePriority(b.Input)}
		if choice == "yes" && open[contest(b.Input)] > 1 {
			c.contest = contest(b.Input)
		}
		choices = append(choices, c)
	}
	sort.SliceStable(choices, func(i, j int) bool {
		a, b := choices[i], choices[j]
		if a.priority != b.priority {
			return a.priority < b.priority
		}
		return a.vote.Choice == "yes" && b.vote.Choice == "no"
	})
	return allocateVotes(v, choices)
}

func contest(in Proposal) string {
	switch in.Kind {
	case "elect", "revoke":
		return "role/" + in.Key
	case "policy", "repeal":
		return "rule/" + in.Key
	}
	return in.Kind
}

// Each accepted vote costs one mind whatever its tokens, so leftover tokens
// go first to a Yes facing a rival ballot on the same subject, else to the
// top-priority Yes.
func allocateVotes(v View, choices []rankedVote) []VoteChoice {
	tokens, mind := v.Self.VotingTokens, freeMind(v)
	var votes []VoteChoice
	extra, firstYes := -1, -1
	for _, c := range choices {
		if tokens < 1 || mind+1e-7 < v.Settings.VoteCost {
			break
		}
		if c.vote.Choice == "yes" {
			if firstYes < 0 {
				firstYes = len(votes)
			}
			if c.contest != "" && extra < 0 {
				extra = len(votes)
			}
		}
		votes = append(votes, c.vote)
		tokens--
		mind -= v.Settings.VoteCost
	}
	if extra < 0 {
		extra = firstYes
	}
	if extra < 0 && len(votes) > 0 {
		extra = 0
	}
	if extra >= 0 {
		votes[extra].Tokens += tokens
	}
	return votes
}

// backs reports whether we sponsored a ballot or would vote Yes on it.
func (m *memory) backs(v View, sponsors []int, in Proposal) bool {
	if slices.Contains(sponsors, v.Self.ID) {
		return true
	}
	return m.ballotVote(v, in, m.preferredCandidates(v), m.localQuota(v), true) == "yes"
}

// reviewOwnBallots raises the number of FRED voters on our plot after a
// FRED-sponsored ballot fails, and lowers it again after a clean day.
func (m *memory) reviewOwnBallots(v View) {
	plot := v.Self.Plot
	if plot < 0 || plot >= len(v.Plots) {
		return
	}
	if m.Escalate == nil {
		m.Escalate = map[int]int{}
	}
	ours, lost := 0, 0
	for _, b := range v.Proposals {
		if b.Plot != plot || b.Closes != v.AbsoluteDay {
			continue
		}
		if !m.backs(v, b.Sponsors, b.Input) {
			continue
		}
		ours++
		switch b.Status {
		case "failed", "tied", "superseded":
			// A founding ballot can also fail for lack of pledges.
			if b.No > 0 || b.Status != "failed" || b.Total == 0 {
				lost++
			}
		}
	}
	switch {
	case lost > 0:
		m.Escalate[plot] = min(maxEscalation, m.Escalate[plot]+1)
	case ours > 0 && m.Escalate[plot] > 0:
		m.Escalate[plot]--
	}
	if m.Escalate[plot] == 0 {
		delete(m.Escalate, plot)
	}
}
