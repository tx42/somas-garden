//go:build agent

// somas:api=9
// Empathy agent: see plan.md for the specification and changes.md for deviations.
package main

// Decide is called once per phase with this agent's view and private memory.
func Decide(v View) Action {
	switch v.Phase {
	case "records", "record_pages":
		// Every public event since yesterday is already in v.Actions (D5).
		return Action{}
	}
	s := loadState(v)
	r := NewRandom(v.RandomSeed)
	s.rnd = r.Float64
	if v.Phase == "placement" && v.Day == 1 {
		if v.Month == 1 || s.C.P.Gamma == 0 {
			s.resetRun()
		}
		s.resetMonth()
	}
	if s.C.P.Gamma == 0 {
		s.C.P = drawPersonality(v.RandomSeed)
	}
	s.ingest()
	s.holdTrust()
	s.observePlots()
	s.noteCrowd()
	a := Action{}
	onPlot := s.mp() >= 0 && v.Self.Alive
	var l *look
	if onPlot {
		l = s.newLook()
	}
	switch v.Phase {
	case "placement":
		p := s.doPlacement()
		a.PlotChoice = &p
	case "harvest_order":
		if onPlot {
			x, aux, cum := s.stateVec()
			ballot, last := s.doRanking(l, x)
			a.HarvestRanking = ballot
			s.record(x, aux, cum, s.actD2(last), s.predict(l, x, s.actD2(last)))
		}
	case "harvest":
		if onPlot {
			x, aux, cum := s.stateVec()
			n, act := s.doHarvest(l, x)
			a.Harvest = n
			s.record(x, aux, cum, act, s.predict(l, x, act))
		}
	case "pledges":
		if onPlot {
			a.Pledge = map[string]float64{"local": s.doPledge()}
		}
	case "proposals":
		if onPlot {
			x, aux, cum := s.stateVec()
			ps, act := s.doProposals(l, x)
			a.Proposals = ps
			s.record(x, aux, cum, act, s.predict(l, x, act))
		}
	case "voting":
		if onPlot {
			x, aux, cum := s.stateVec()
			vs, act := s.doVoting(l, x)
			a.OrderedVotes = vs
			s.record(x, aux, cum, act, s.predict(l, x, act))
		}
	case "transfers":
		if onPlot {
			x, aux, cum := s.stateVec()
			t := s.doTransfers(l, x)
			a.Donate, a.Donations, a.Gift, a.Orders = t.donate, t.donations, t.gift, t.orders
			s.record(x, aux, cum, t.act, s.predict(l, x, t.act))
		}
	case "eating":
		if onPlot {
			x, aux, cum := s.stateVec()
			eat, think, act := s.doEating(l, x)
			a.Eat, a.Think = eat, think
			s.record(x, aux, cum, act, s.predict(l, x, act))
		}
	case "close":
		s.closeDay()
		s.commitDay()
	case "month_end":
		s.fillReturns()
	}
	if v.Phase != "pledges" {
		// Pledges change nothing worth keeping: today's events are ingested
		// again next call, so skipping the write saves a full memory encode.
		a.Memory = s.save()
	}
	return a
}
