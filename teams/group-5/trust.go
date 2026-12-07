//go:build agent

package main

import (
	"slices"
)

const (
	forgiveness = 0.8
)

const (
	trustForPledge           = 0.05
	trustForRelief           = 0.30
	trustForSkippedRelief    = -0.20
	trustAfterDonationMisuse = -0.90
	trustForProperSanction   = 0.05
	trustForFiningEmptyStore = -0.20
	trustForMissedSanction   = -0.05
	trustForVoteAgreement    = 0.02
	trustForQuotaCompliance  = 0.02
	trustForQuotaBreach      = -0.20
	trustPerExtraCarrot      = -0.05
)

// trust is the score used for ranking, placement, nominations and votes.
func (m *memory) trust(id int) float64 { return m.Trust[id] }

func (m *memory) moreTrusted(a, b int) bool {
	return b < 0 || m.trust(a) > m.trust(b) || (m.trust(a) == m.trust(b) && a < b)
}

func recordVoteAgreement(v View, trustChange map[int]float64) {
	for _, b := range v.Proposals {
		if b.Closes != v.AbsoluteDay {
			continue
		}
		mine := b.Votes[v.Self.ID]
		if mine != "yes" && mine != "no" {
			continue
		}
		for id, other := range b.Votes {
			if other == mine {
				trustChange[id] += trustForVoteAgreement
			} else if other == "yes" || other == "no" {
				trustChange[id] -= trustForVoteAgreement
			}
		}
	}
}

func (m *memory) reviewOpenBreaches(v View, morning []plotMemory, trustChange map[int]float64) {
	queued := map[int]bool{}
	for _, p := range v.Pending {
		if p.Input.Kind == "sanction" {
			queued[p.Input.Evidence] = true
		}
	}
	for evidence, b := range m.Breaches {
		p := v.Plots[b.Plot]
		if !p.Government || !slices.Contains(p.Residents, b.Target) {
			delete(m.Breaches, evidence)
			continue
		}
		if b.Day == v.Day-1 && b.Day < v.Settings.Days-2 && !queued[evidence] && morning[b.Plot].Justice >= 0 {
			trustChange[morning[b.Plot].Justice] += trustForMissedSanction
		}
	}
}
