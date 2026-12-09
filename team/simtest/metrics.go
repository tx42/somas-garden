package main

import (
	"encoding/csv"
	"fmt"
	"math"
	"os"
	"path/filepath"
	"sort"
	"strconv"

	"selforg-garden/pkg/society"
)

// metrics writes the experiment CSVs into one directory:
//
//	monthly.csv          per month and group (each team, COHORT, ALL): scores, spread, Gini, survival, exclusions
//	society_monthly.csv  per month: food and population per plot, governance, relief
//	daily.csv            per day and group: alive, score mean/median, Gini
//	plots_daily.csv      per day and plot: stock, residents, government, crop event
//	agents.csv           per month and agent: final score, alive, exclusions, eaten
//
// COHORT is every team except the subject slot (-subject), so runs that swap
// the subject keep the same cohort agents.
type metrics struct {
	run     string
	seed    int64
	teams   []society.Team
	subject int
	files   []*os.File
	out     map[string]*csv.Writer

	// month accumulators
	ev        map[string]int
	excl      map[int]map[string]int // team -> reason -> count
	govDays   int                    // days with at least one government
	govPlot   int                    // plot-days under a government
	stockSum  float64                // sum over days of mean plot stock
	popSum    float64                // sum over days of mean residents per plot
	foodGini  float64                // sum over days of plot-stock Gini
	monthDays int
}

var metricHeaders = map[string][]string{
	"monthly":         {"run", "seed", "month", "group", "agents", "alive_end", "alive_frac", "score_mean", "score_median", "score_p10", "score_p90", "score_gini", "agents_excluded", "exclusions", "excl_starved", "excl_plot_failed", "excl_vote", "eaten_mean", "stored_mean", "thought_mean"},
	"society_monthly": {"run", "seed", "month", "food_per_plot", "pop_per_plot", "plot_food_gini", "gov_days", "gov_plot_days", "rules_activated", "ballots", "sanctions", "blights", "blight_rescued", "plot_failed", "bumpers", "excl_plot_failed", "excl_starved", "excl_vote"},
	"daily":           {"run", "seed", "month", "day", "abs_day", "group", "alive", "score_mean", "score_median", "score_gini"},
	"plots_daily":     {"run", "seed", "month", "day", "abs_day", "plot", "stock", "residents", "government", "crop_event"},
	"agents":          {"run", "seed", "month", "agent", "team", "cohort", "score", "alive", "exclusions", "eaten", "stored", "thought"},
}

func newMetrics(dir, run string, seed int64, teams []society.Team, subject int) (*metrics, error) {
	if err := os.MkdirAll(dir, 0755); err != nil {
		return nil, err
	}
	m := &metrics{run: run, seed: seed, teams: teams, subject: subject, out: map[string]*csv.Writer{}}
	for name, header := range metricHeaders {
		f, err := os.Create(filepath.Join(dir, name+".csv"))
		if err != nil {
			return nil, err
		}
		m.files = append(m.files, f)
		m.out[name] = csv.NewWriter(f)
		m.out[name].Write(header)
	}
	m.resetMonth()
	return m, nil
}

func (m *metrics) resetMonth() {
	m.ev, m.excl = map[string]int{}, map[int]map[string]int{}
	m.govDays, m.govPlot, m.stockSum, m.popSum, m.foodGini, m.monthDays = 0, 0, 0, 0, 0, 0
}

func (m *metrics) row(name string, cells ...any) {
	rec := []string{m.run, strconv.FormatInt(m.seed, 10)}
	for _, c := range cells {
		switch v := c.(type) {
		case float64:
			rec = append(rec, strconv.FormatFloat(v, 'f', 4, 64))
		case bool:
			rec = append(rec, map[bool]string{false: "0", true: "1"}[v])
		default:
			rec = append(rec, fmt.Sprint(v))
		}
	}
	m.out[name].Write(rec)
}

// event counts one new engine event.
func (m *metrics) event(w *society.World, e society.Event) {
	switch e.Kind {
	case "blight", "bumper", "blight_rescued", "plot_failed", "activated", "ballot", "sanction_applied":
		m.ev[e.Kind]++
	case "excluded":
		if e.Actor >= 0 && e.Actor < len(w.Agents) {
			t := w.Agents[e.Actor].Team
			if m.excl[t] == nil {
				m.excl[t] = map[string]int{}
			}
			m.excl[t][reason(e.Message)]++
		}
	}
}

// groups returns each team, then COHORT and ALL, as lists of agents.
func (m *metrics) groups(w *society.World) ([]string, [][]*society.Agent) {
	names := make([]string, 0, len(m.teams)+2)
	for _, t := range m.teams {
		names = append(names, t.Name)
	}
	names = append(names, "COHORT", "ALL")
	gs := make([][]*society.Agent, len(names))
	for _, a := range w.Agents {
		gs[a.Team] = append(gs[a.Team], a)
		if a.Team != m.subject {
			gs[len(m.teams)] = append(gs[len(m.teams)], a)
		}
		gs[len(m.teams)+1] = append(gs[len(m.teams)+1], a)
	}
	return names, gs
}

// day records the close of a day.
func (m *metrics) day(w *society.World) {
	names, gs := m.groups(w)
	for i, g := range gs {
		scores, alive := make([]float64, 0, len(g)), 0
		for _, a := range g {
			scores = append(scores, a.Score)
			if a.Alive {
				alive++
			}
		}
		m.row("daily", w.Month, w.Day, w.AbsoluteDay, names[i], alive, mean(scores), quantile(scores, 0.5), gini(scores))
	}
	gov, stocks, pops := 0, []float64{}, 0.0
	for _, p := range w.Plots {
		m.row("plots_daily", w.Month, w.Day, w.AbsoluteDay, p.Name, p.Stock, len(p.Residents), p.Government, p.CropEvent)
		if p.Government {
			gov++
		}
		stocks = append(stocks, float64(p.Stock))
		pops += float64(len(p.Residents))
	}
	if gov > 0 {
		m.govDays++
	}
	m.govPlot += gov
	m.stockSum += mean(stocks)
	m.popSum += pops / float64(len(w.Plots))
	m.foodGini += gini(stocks)
	m.monthDays++
}

// month records the close of the last day of a month (before the meteor reset).
func (m *metrics) month(w *society.World) {
	names, gs := m.groups(w)
	for i, g := range gs {
		var scores []float64
		alive, excluded, exclusions := 0, 0, 0
		var eaten, stored, thought float64
		reasons := map[string]int{}
		for _, a := range g {
			scores = append(scores, a.Score)
			if a.Alive {
				alive++
			}
			if a.Exclusions > 0 {
				excluded++
			}
			exclusions += a.Exclusions
			eaten += float64(a.TotalEaten)
			stored += float64(a.Food)
			thought += a.Thought
		}
		for t, rs := range m.excl {
			if i == t || (i == len(m.teams) && t != m.subject) || i == len(m.teams)+1 {
				for r, n := range rs {
					reasons[r] += n
				}
			}
		}
		n := float64(len(g))
		m.row("monthly", w.Month, names[i], len(g), alive, float64(alive)/n, mean(scores), quantile(scores, 0.5), quantile(scores, 0.1), quantile(scores, 0.9), gini(scores),
			excluded, exclusions, reasons["starved"], reasons["plot failed"], reasons["vote"], eaten/n, stored/n, thought/n)
	}
	all := map[string]int{}
	for _, rs := range m.excl {
		for r, n := range rs {
			all[r] += n
		}
	}
	d := float64(max(m.monthDays, 1))
	m.row("society_monthly", w.Month, m.stockSum/d, m.popSum/d, m.foodGini/d, m.govDays, m.govPlot, m.ev["activated"], m.ev["ballot"], m.ev["sanction_applied"],
		m.ev["blight"], m.ev["blight_rescued"], m.ev["plot_failed"], m.ev["bumper"], all["plot failed"], all["starved"], all["vote"])
	for _, a := range w.Agents {
		m.row("agents", w.Month, a.ID, m.teams[a.Team].Name, a.Team != m.subject, a.Score, a.Alive, a.Exclusions, a.TotalEaten, a.Food, a.Thought)
	}
	m.resetMonth()
	m.flush()
}

func (m *metrics) flush() {
	for _, c := range m.out {
		c.Flush()
	}
}

func (m *metrics) close() error {
	m.flush()
	var err error
	for _, f := range m.files {
		if e := f.Close(); e != nil && err == nil {
			err = e
		}
	}
	return err
}

func mean(xs []float64) float64 {
	if len(xs) == 0 {
		return 0
	}
	s := 0.0
	for _, x := range xs {
		s += x
	}
	return s / float64(len(xs))
}

// quantile uses linear interpolation between order statistics.
func quantile(xs []float64, q float64) float64 {
	if len(xs) == 0 {
		return 0
	}
	s := append([]float64(nil), xs...)
	sort.Float64s(s)
	pos := q * float64(len(s)-1)
	lo := int(math.Floor(pos))
	hi := min(lo+1, len(s)-1)
	return s[lo] + (s[hi]-s[lo])*(pos-float64(lo))
}

// gini is the mean absolute difference over twice the mean (0 = equal); 0 when the mean is not positive.
func gini(xs []float64) float64 {
	m := mean(xs)
	if len(xs) == 0 || m <= 0 {
		return 0
	}
	s := append([]float64(nil), xs...)
	sort.Float64s(s)
	var acc float64
	n := float64(len(s))
	for i, x := range s {
		acc += (2*float64(i+1) - n - 1) * x
	}
	return acc / (n * n * m)
}
