package society

import (
	"bytes"
	"encoding/json"
	"testing"
)

// The deep copy must marshal to exactly the same JSON as the original round
// trip, and must not share mutable state with the world.
func TestDetachViewMatchesJSONRoundTrip(t *testing.T) {
	s := DefaultSettings()
	s.Copies, s.Plots, s.Days, s.Months = 4, 2, 6, 2
	w, err := New(s, []Team{{Policy: "warden"}, {Policy: "sunchaser"}, {Policy: "envoy"}}, 5)
	if err != nil {
		t.Fatal(err)
	}
	checked := 0
	for !w.Done {
		if err := w.Step(); err != nil {
			t.Fatal(err)
		}
		for _, a := range w.Agents {
			raw := w.rawView(a.ID)
			a.Memory = json.RawMessage(`{"x":1}`)
			raw.Memory = a.Memory
			fast, slow := detachView(raw), detachViewJSON(raw)
			fb, _ := json.Marshal(fast)
			sb, _ := json.Marshal(slow)
			if !bytes.Equal(fb, sb) {
				t.Fatalf("day %d %s agent %d: copies differ\nfast %s\nslow %s", w.AbsoluteDay, w.Phase, a.ID, fb, sb)
			}
			// Mutating the copy must leave the world untouched.
			before, _ := json.Marshal(w.rawView(a.ID))
			for i := range fast.Plots {
				fast.Plots[i].Residents = append(fast.Plots[i].Residents[:0], -9)
				if fast.Plots[i].Stock != nil {
					*fast.Plots[i].Stock = -9
				}
				for k := range fast.Plots[i].Roles {
					fast.Plots[i].Roles[k] = -9
				}
			}
			for _, p := range fast.Proposals {
				if p != nil {
					p.Status = "edited"
					for k := range p.Votes {
						p.Votes[k] = "edited"
					}
				}
			}
			for i := range fast.Actions {
				fast.Actions[i].Kind = "edited"
				for j := range fast.Actions[i].Members {
					fast.Actions[i].Members[j] = -9
				}
			}
			for k := range fast.Self.Pledges {
				fast.Self.Pledges[k] = -9
			}
			after, _ := json.Marshal(w.rawView(a.ID))
			if !bytes.Equal(before, after) {
				t.Fatalf("day %d agent %d: editing the copy changed the world", w.AbsoluteDay, a.ID)
			}
			checked++
		}
	}
	if checked == 0 {
		t.Fatal("no views checked")
	}
}
