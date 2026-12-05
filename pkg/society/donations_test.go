package society

import "testing"

// donationWorld places n residents on plot 0 with no government, so no Trade
// representative exists and only resident donations can move carrots.
func donationWorld(t *testing.T, n int) *World {
	t.Helper()
	w := smallWorld(t, n)
	for i := range w.Agents {
		resident(w, i)
		w.Deciders[i] = func(Observation) Decision { return Decision{} }
	}
	return w
}

func countKind(w *World, kind string) int {
	n := 0
	for _, e := range w.Events {
		if e.Kind == kind {
			n++
		}
	}
	return n
}

func TestResidentDonationWithoutGovernment(t *testing.T) {
	w := donationWorld(t, 3)
	w.Agents[0].Food, w.Agents[1].Food, w.Agents[2].Food = 6, 0, 1
	w.Deciders[0] = func(Observation) Decision {
		return Decision{Donations: []Offer{{To: 1, Amount: 4}, {To: 2, Amount: 1}}}
	}
	w.transfers()
	if a, b, c := w.Agents[0].Food, w.Agents[1].Food, w.Agents[2].Food; a != 1 || b != 4 || c != 2 {
		t.Fatalf("balances = %d, %d, %d; want 1, 4, 2", a, b, c)
	}
	var found bool
	for _, e := range w.Events {
		if e.Kind == "resident_donation" && e.Actor == 0 && e.Target == 1 && e.Amount == 4 {
			found = true
		}
	}
	if !found || countKind(w, "resident_donation") != 2 || countKind(w, "received") != 2 {
		t.Fatal("resident donations were not recorded with donor, recipient and amount")
	}
	if countKind(w, "rejected") != 0 {
		t.Fatal("valid donations were rejected")
	}
}

func TestResidentDonationRejectsInvalidOffers(t *testing.T) {
	s := DefaultSettings()
	s.Copies, s.Plots = 5, 2
	w, err := New(s, []Team{{Policy: "sunchaser"}}, 3)
	if err != nil {
		t.Fatal(err)
	}
	for _, a := range w.Agents {
		a.Plot = 0
		w.Deciders[a.ID] = func(Observation) Decision { return Decision{} }
	}
	w.Agents[4].Plot = 1
	w.Agents[3].Alive = false
	w.Agents[0].Food = 5
	w.Deciders[0] = func(Observation) Decision {
		return Decision{Donations: []Offer{{To: 0, Amount: 1}, {To: 4, Amount: 1}, {To: 3, Amount: 1}}}
	}
	w.transfers()
	if w.Agents[0].Food != 5 || w.Agents[4].Food != 0 || countKind(w, "rejected") != 3 {
		t.Fatalf("invalid donations moved carrots: donor %d, rejected %d", w.Agents[0].Food, countKind(w, "rejected"))
	}
	w.Deciders[0] = func(Observation) Decision {
		return Decision{Donations: []Offer{{To: 1, Amount: 1}, {To: 1, Amount: 1}, {To: 2, Amount: -2}}}
	}
	w.transfers()
	if w.Agents[0].Food != 4 || w.Agents[1].Food != 1 || countKind(w, "rejected") != 5 {
		t.Fatalf("duplicate or negative donation accepted: donor %d, recipient %d, rejected %d", w.Agents[0].Food, w.Agents[1].Food, countKind(w, "rejected"))
	}
	w.Deciders[0] = func(Observation) Decision {
		return Decision{Donations: []Offer{{To: 1, Amount: 1}, {To: 2, Amount: 1}, {To: 1, Amount: 1}, {To: 2, Amount: 1}}}
	}
	w.transfers()
	if w.Agents[0].Food != 4 || countKind(w, "rejected") != 6 {
		t.Fatal("a list longer than the local population was processed")
	}
}

func TestResidentDonationCapacityAndBalance(t *testing.T) {
	w := donationWorld(t, 3)
	w.Agents[0].Food = 3
	w.Agents[1].Food = w.Settings.PersonalCapacity - 2
	w.Deciders[0] = func(Observation) Decision {
		return Decision{Donations: []Offer{{To: 1, Amount: 10}, {To: 2, Amount: 10}}}
	}
	w.transfers()
	if w.Agents[1].Food != w.Settings.PersonalCapacity || w.Agents[2].Food != 1 || w.Agents[0].Food != 0 {
		t.Fatalf("capacity or balance ignored: donor %d, full recipient %d, other %d", w.Agents[0].Food, w.Agents[1].Food, w.Agents[2].Food)
	}
}

func TestResidentDonationsCannotForwardSameDayReceipts(t *testing.T) {
	w := donationWorld(t, 3)
	w.Agents[0].Food = 4
	w.Deciders[0] = func(Observation) Decision { return Decision{Donations: []Offer{{To: 1, Amount: 4}}} }
	w.Deciders[1] = func(Observation) Decision { return Decision{Donations: []Offer{{To: 2, Amount: 4}}} }
	w.transfers()
	if w.Agents[1].Food != 4 || w.Agents[2].Food != 0 {
		t.Fatalf("received carrots were forwarded the same day: %d, %d", w.Agents[1].Food, w.Agents[2].Food)
	}
}

func TestResidentDonationsAlongsideTrade(t *testing.T) {
	w := donationWorld(t, 3)
	p := w.Plots[0]
	p.Government = true
	p.Roles = map[string]int{"trade": 0}
	w.Agents[1].Food, w.Agents[2].Food = 6, 0
	// Resident 1 donates to Trade and to a neighbour on the same day.
	w.Deciders[1] = func(Observation) Decision {
		return Decision{Donate: 2, Donations: []Offer{{To: 2, Amount: 3}}}
	}
	w.transfers()
	if w.Agents[0].Food != 2 || w.Agents[1].Food != 1 || w.Agents[2].Food != 3 {
		t.Fatalf("balances = %d, %d, %d", w.Agents[0].Food, w.Agents[1].Food, w.Agents[2].Food)
	}
	if countKind(w, "donation") != 1 || countKind(w, "resident_donation") != 1 {
		t.Fatal("Trade donations and resident donations must be recorded separately")
	}
}

func TestResidentDonationDoesNotCountAsBlightRelief(t *testing.T) {
	w := donationWorld(t, 2)
	w.Day, w.AbsoluteDay = 4, 4
	w.Settings.BlightChance, w.Settings.BumperChance = 1, 0
	p := w.Plots[0]
	p.Stock = 20
	w.cropEvent(p)
	w.Agents[0].Food = 5
	w.Deciders[0] = func(Observation) Decision { return Decision{Donations: []Offer{{To: 1, Amount: 5}}} }
	w.transfers()
	if p.CropEvent != "failed" {
		t.Fatalf("local resident donations rescued a blighted plot: %+v", p)
	}
}

func TestBuilderRejectsNegativeResidentDonation(t *testing.T) {
	s := DefaultSettings()
	rule := BehaviorRule{Phase: "transfers", Op: "always", Action: Decision{Donations: []Offer{{To: 1, Amount: -1}}}}
	team := Team{Policy: "builder", Builder: &Builder{Rules: []BehaviorRule{rule}}}
	if err := s.ValidateBehaviour(team); err == nil {
		t.Fatal("negative builder donation accepted")
	}
	team.Builder.Rules[0].Action.Donations = []Offer{{To: 1, Amount: 2}}
	if err := s.ValidateBehaviour(team); err != nil {
		t.Fatalf("valid builder donation rejected: %v", err)
	}
}

// A full month in which every resident shares one carrot a day with a
// neighbour. Carrots are conserved by transfers and donations appear in records.
func TestResidentDonationsInFullMonth(t *testing.T) {
	s := DefaultSettings()
	s.Copies, s.Plots, s.Months, s.Days = 4, 2, 1, 10
	s.BlightChance = 0 // a failed plot deletes carrots, which is not a transfer
	w, err := New(s, []Team{{Policy: "stockpiler"}, {Policy: "minimalist"}}, 11)
	if err != nil {
		t.Fatal(err)
	}
	for _, a := range w.Agents {
		id, team := a.ID, w.Teams[a.Team]
		w.Deciders[id] = func(v Observation) Decision {
			if v.Phase != "transfers" || v.Self.Food == 0 {
				return builtinDecision(v, team)
			}
			for _, other := range v.Plots[v.Self.Plot].Residents {
				if other != id {
					return Decision{Donations: []Offer{{To: other, Amount: 1}}}
				}
			}
			return Decision{}
		}
	}
	for !w.Done {
		before := 0
		for _, a := range w.Agents {
			before += a.Food
		}
		if err := w.Step(); err != nil {
			t.Fatal(err)
		}
		if w.Phase == "transfers" {
			after := 0
			for _, a := range w.Agents {
				after += a.Food
			}
			if after != before {
				t.Fatalf("day %d transfers changed carrots held from %d to %d", w.AbsoluteDay, before, after)
			}
		}
	}
	if countKind(w, "resident_donation") == 0 {
		t.Fatal("no resident donations recorded in a month of sharing")
	}
}
