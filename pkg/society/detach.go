package society

import (
	"encoding/json"
	"maps"
	"slices"
)

// detachView returns a deep copy of an observation, so a strategy cannot edit
// live world state through it. It replaces a JSON round trip that dominated
// simulation time; the copy marshals to the same JSON (see detach_test.go).
func detachView(v Observation) Observation {
	out := v
	out.Actions = cloneEvents(v.Actions)
	out.Records = cloneEvents(v.Records)
	out.Receipts = cloneEvents(v.Receipts)
	if v.RecordPages != nil {
		out.RecordPages = make([]RecordPage, len(v.RecordPages))
		for i, p := range v.RecordPages {
			p.Rows = cloneEvents(p.Rows)
			out.RecordPages[i] = p
		}
	}
	if v.Pending != nil {
		out.Pending = make([]Pending, len(v.Pending))
		for i, p := range v.Pending {
			p.Input.Rule = cloneRule(p.Input.Rule)
			out.Pending[i] = p
		}
	}
	out.SanctionCases = slices.Clone(v.SanctionCases)
	out.Self = v.Self
	out.Self.Pledges = maps.Clone(v.Self.Pledges)
	out.Self.Memory = nil // json:"-" in the JSON contract
	out.Memory = slices.Clone(v.Memory)
	out.Settings.WeatherRates = slices.Clone(v.Settings.WeatherRates)
	if v.Plots != nil {
		out.Plots = make([]PlotView, len(v.Plots))
		for i, p := range v.Plots {
			if p.Stock != nil {
				s := *p.Stock
				p.Stock = &s
			}
			p.Roles = maps.Clone(p.Roles)
			p.Residents = slices.Clone(p.Residents)
			p.HarvestOrder = slices.Clone(p.HarvestOrder)
			if p.Rules != nil {
				rules := make(map[string]Rule, len(p.Rules))
				for k, r := range p.Rules {
					rules[k] = cloneRule(r)
				}
				p.Rules = rules
			}
			out.Plots[i] = p
		}
	}
	if v.Proposals != nil {
		out.Proposals = make([]*Proposal, len(v.Proposals))
		for i, p := range v.Proposals {
			if p == nil {
				continue
			}
			c := *p
			if p.EvidenceReceipt != nil {
				e := cloneEvent(*p.EvidenceReceipt)
				c.EvidenceReceipt = &e
			}
			c.Sponsors = slices.Clone(p.Sponsors)
			c.Input.Rule = cloneRule(p.Input.Rule)
			c.TokenSpends = maps.Clone(p.TokenSpends)
			c.Electorate = maps.Clone(p.Electorate)
			c.Votes = maps.Clone(p.Votes)
			c.PlotVotes = maps.Clone(p.PlotVotes)
			c.RepresentativePlots = maps.Clone(p.RepresentativePlots)
			if p.FoundingFunding != nil {
				f := *p.FoundingFunding
				c.FoundingFunding = &f
			}
			out.Proposals[i] = &c
		}
	}
	return out
}

func cloneRule(r Rule) Rule {
	r.Members = slices.Clone(r.Members)
	r.Powers = slices.Clone(r.Powers)
	return r
}

func cloneEvent(e Event) Event {
	e.Members = slices.Clone(e.Members)
	e.Rule = cloneRule(e.Rule)
	return e
}

func cloneEvents(es []Event) []Event {
	if es == nil {
		return nil
	}
	out := make([]Event, len(es))
	for i, e := range es {
		out[i] = cloneEvent(e)
	}
	return out
}

// detachViewJSON is the original JSON round trip, kept as the reference.
func detachViewJSON(v Observation) Observation {
	b, _ := json.Marshal(v)
	var detached Observation
	_ = json.Unmarshal(b, &detached)
	return detached
}
