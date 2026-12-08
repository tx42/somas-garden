//go:build agent

package main

// Record the opening store with the receipt. A Justice elected later in the
// month can still distinguish a hungry resident from a repeat offender.
func (m *memory) observeBreaches(v View) {
	if m.Breaches == nil {
		m.Breaches = map[int]breach{}
	}
	empty := map[int]bool{}
	for _, e := range v.Actions {
		if e.AbsoluteDay != v.AbsoluteDay {
			continue
		}
		switch e.Kind {
		case "harvest":
			empty[e.Actor] = e.Food-int(e.Amount) == 0
		case "ration_breach":
			m.Breaches[e.ID] = breach{
				Day: e.Day, Plot: e.Plot, Target: e.Actor,
				Excess: int(e.Amount), Empty: empty[e.Actor],
			}
		}
	}
}

func sanctionFor(b breach, prior int) string {
	if b.Empty || prior == 0 {
		return "warning"
	}
	if prior == 1 {
		return "lastPlace"
	}
	return "fine"
}

func (m *memory) justiceOrders(v View) []Order {
	if remaining(v) == 0 || holder(v.Plots[v.Self.Plot].Roles, "justice") != v.Self.ID {
		return nil
	}
	m.observeBreaches(v)
	counts := map[int]int{}
	for id, count := range m.Sanctions {
		counts[id] = count
	}
	// Private counts were saved last night. Today's orders follow any
	// sanctions that took effect this morning.
	for _, e := range v.Actions {
		if e.AbsoluteDay == v.AbsoluteDay && e.Kind == "sanction_applied" {
			counts[e.Actor]++
		}
	}
	for _, p := range v.Pending {
		if p.Input.Kind == "sanction" {
			counts[p.Input.Target]++
		}
	}
	budget := freeMind(v)
	var orders []Order
	// The API returns open cases in increasing evidence ID.
	for _, c := range v.SanctionCases {
		if budget+1e-7 < v.Settings.JusticeCost {
			break
		}
		b, ok := m.Breaches[c.Evidence]
		if !ok || b.Day >= v.Settings.Days-2 {
			continue
		}
		kind := sanctionFor(b, counts[c.Target])
		order := Order{Kind: "sanction", Plot: v.Self.Plot, Target: c.Target, Evidence: c.Evidence, Sanction: kind}
		if kind == "fine" {
			order.Amount = c.Amount
		}
		orders = append(orders, order)
		counts[c.Target]++
		budget -= v.Settings.JusticeCost
	}
	return orders
}
