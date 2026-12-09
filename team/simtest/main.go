// Temporary full-game test: all six coursework groups, default settings,
// reporting per month scores, plots, offices and key events. Delete when done.
//
//	go run ./team/simtest -seed 42 -months 3 [-decision-ms 100] [-parallel N] [-stop-day 3]
//		[-set blightChance=0.1 ...] [-csv out/dir] [-replay] [-lineup preset:stockpiler,group-4,...]
package main

import (
	"bufio"
	"crypto/sha256"
	"encoding/json"
	"errors"
	"flag"
	"fmt"
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"sort"
	"strings"
	"sync"
	"time"

	"selforg-garden/pkg/society"
)

const defaultLineup = "group-1,group-4,group-6,group-2,group-3,group-5"

func main() {
	seed := flag.Int64("seed", 42, "seed")
	months := flag.Int("months", 3, "months")
	parallel := flag.Int("parallel", -1, "concurrent deciders per phase (0 = sequential engine; -1 = auto: 8 when the budget is at least 1000 ms, else 4)")
	stopDay := flag.Int("stop-day", 0, "stop after this many days (0 = run to the end)")
	decisionMS := flag.Int("decision-ms", 1000, "decision budget in ms (default matches the web server; 0 = engine default)")
	dump := flag.String("dump", "", "write the hashed event stream and final state, one JSON per line")
	timer := flag.String("timer", "auto", "time charged against the decision budget: wall, cpu (strategy process CPU + overhead), or auto (wall when sequential, cpu when parallel)")
	overheadMS := flag.Float64("overhead-ms", 3, "fixed per-call overhead added to CPU time when -timer=cpu")
	lineupFlag := flag.String("lineup", defaultLineup, "comma-separated teams/<dir> names or preset:<policy>")
	replay := flag.Bool("replay", false, "write replays/amoeboids-<id>.json, the same file as the web UI's Download replay")
	replayWeb := flag.Bool("replay-web", false, "like -replay, and also save the run under .local/data/society/runs so the web UI lists it in Saved worlds")
	replayDir := flag.String("replay-dir", "replays", "directory for -replay files")
	csvDir := flag.String("csv", "", "write experiment CSVs (monthly, daily, per plot, per agent) into this directory")
	runLabel := flag.String("run", "", "run label written into every CSV row (default: the lineup)")
	subject := flag.Int("subject", 0, "lineup slot under study; COHORT in the CSVs is every other team")
	var sets setFlags
	flag.Var(&sets, "set", "override a game setting, repeatable: -set blightChance=0.1 -set plots=8 -set weatherRates=[12,8,4] (names as in pkg/society Settings, any case; applied after -months and -decision-ms)")
	flag.Parse()
	lineup := strings.Split(*lineupFlag, ",")
	s := society.DefaultSettings()
	s.Months = *months
	if *decisionMS > 0 {
		s.DecisionMS = *decisionMS
	}
	if err := sets.apply(&s); err != nil {
		fmt.Fprintln(os.Stderr, "-set:", err)
		os.Exit(1)
	}
	if *parallel < 0 {
		// On an 8-core laptop 8-way is the fastest (12 and 16 are no faster) but
		// inflates timing about 1.3x; 4-way keeps timing close to a sequential run.
		*parallel = 4
		if s.DecisionMS >= 1000 {
			*parallel = 8
		}
	}
	procs := max(1, *parallel)
	var teams []society.Team
	var workers []*pool
	for _, g := range lineup {
		if policy, ok := strings.CutPrefix(g, "preset:"); ok {
			workers = append(workers, &pool{})
			teams = append(teams, society.Team{Name: policy, Policy: policy})
			continue
		}
		name := g
		if b, err := os.ReadFile(filepath.Join("teams", g, "team.json")); err == nil {
			var t struct{ Name string }
			json.Unmarshal(b, &t)
			name = t.Name
		}
		exe, cleanup, err := build(filepath.Join("teams", g))
		if err != nil {
			fmt.Fprintln(os.Stderr, err)
			os.Exit(1)
		}
		defer cleanup()
		pl := &pool{free: make(chan *worker, procs)}
		for k := 0; k < procs; k++ {
			wk, err := startWorker(exe)
			if err != nil {
				fmt.Fprintln(os.Stderr, err)
				os.Exit(1)
			}
			defer wk.close()
			pl.all = append(pl.all, wk)
			pl.free <- wk
		}
		workers = append(workers, pl)
		teams = append(teams, society.Team{Name: name, Policy: "minimalist"})
	}
	w, err := society.New(s, teams, *seed)
	if err != nil {
		fmt.Fprintln(os.Stderr, err)
		os.Exit(1)
	}
	w.Parallel = *parallel
	if *timer == "auto" {
		*timer = "wall"
		if *parallel > 1 {
			// The CPU timer is Windows-only; elsewhere auto stays on wall time.
			if cyclesPerSecond = calibrateCycles(); cyclesPerSecond > 0 {
				*timer = "cpu"
			}
		}
	}
	if *timer == "cpu" {
		if cyclesPerSecond <= 0 {
			cyclesPerSecond = calibrateCycles()
		}
		if cyclesPerSecond <= 0 {
			fmt.Fprintln(os.Stderr, "CPU timer unavailable on this platform; use -timer=wall")
			os.Exit(1)
		}
		overhead := time.Duration(*overheadMS * float64(time.Millisecond))
		w.DecisionTime = func(id int, wall time.Duration) time.Duration {
			return lastCPU.get(id) + overhead
		}
		fmt.Printf("timer cpu: %.2f GHz cycle rate, overhead %.1f ms\n", cyclesPerSecond/1e9, *overheadMS)
	} else {
		fmt.Println("timer wall")
	}
	for _, a := range w.Agents {
		if workers[a.Team].free != nil {
			w.Deciders[a.ID] = workers[a.Team].decide
		}
	}
	fmt.Printf("seed %d, %d months x %d days, %d teams x %d, parallel %d, decisionMS %d, stop-day %d\n", *seed, s.Months, s.Days, len(teams), s.Copies, *parallel, s.DecisionMS, *stopDay)
	if len(sets) > 0 {
		fmt.Printf("settings changed: %s\n", strings.Join(sets, " "))
	}
	hash := sha256.New()
	var dumpFile *os.File
	if *dump != "" {
		dumpFile, _ = os.Create(*dump)
		defer dumpFile.Close()
	}
	write := func(b []byte) {
		hash.Write(b)
		if dumpFile != nil {
			dumpFile.Write(append(b, '\n'))
		}
	}
	phaseTime := map[string]time.Duration{}
	timeouts := map[string]int{}
	seen := map[int]bool{}
	kinds := map[string]bool{"blight": true, "plot_failed": true, "blight_rescued": true, "excluded": true, "bumper": true, "dissolution": true}
	ev := map[string]int{}
	monthTimeouts := make([]int, len(teams))
	var rec *replayWriter
	if *replay || *replayWeb {
		if rec, err = newReplayWriter(*replayDir, *replayWeb); err == nil {
			err = rec.frame(w)
		}
		if err != nil {
			fmt.Fprintln(os.Stderr, "replay:", err)
			os.Exit(1)
		}
	}
	var mx *metrics
	if *csvDir != "" {
		label := *runLabel
		if label == "" {
			label = *lineupFlag
		}
		if mx, err = newMetrics(*csvDir, label, *seed, teams, *subject); err != nil {
			fmt.Fprintln(os.Stderr, "csv:", err)
			os.Exit(1)
		}
	}
	start := time.Now()
	for !w.Done {
		t0 := time.Now()
		if err := w.Step(); err != nil {
			fmt.Fprintln(os.Stderr, err)
			os.Exit(1)
		}
		phaseTime[w.Phase] += time.Since(t0)
		if rec != nil {
			if err := rec.frame(w); err != nil {
				fmt.Fprintln(os.Stderr, "replay:", err)
				os.Exit(1)
			}
		}
		for i, pl := range workers {
			if err := pl.failure(); err != nil {
				fmt.Fprintln(os.Stderr, teams[i].Name, err)
				os.Exit(1)
			}
		}
		for _, e := range w.Events {
			if seen[e.ID] {
				continue
			}
			seen[e.ID] = true
			if mx != nil {
				mx.event(w, e)
			}
			b, _ := json.Marshal(e)
			write(b)
			if e.Kind == "rejected" && strings.Contains(e.Message, "time budget") && e.Actor >= 0 {
				timeouts[fmt.Sprintf("%s/%s", short(teams[w.Agents[e.Actor].Team].Name), e.Phase)]++
				monthTimeouts[w.Agents[e.Actor].Team]++
			}
			if kinds[e.Kind] {
				k := e.Kind
				if e.Kind == "excluded" {
					k = "excluded:" + reason(e.Message)
				}
				ev[k]++
			}
		}
		if mx != nil && w.Phase == "close" {
			mx.day(w)
			if w.Day == s.Days || (*stopDay > 0 && w.AbsoluteDay >= *stopDay) {
				mx.month(w) // a run stopped early still gets its partial month
			}
		}
		if w.Phase == "close" && w.Day == s.Days {
			report(w, teams, workers, monthTimeouts, ev)
			ev = map[string]int{}
			fmt.Printf("   (elapsed %s)\n", time.Since(start).Round(time.Second))
		}
		if *stopDay > 0 && w.Phase == "close" && w.AbsoluteDay >= *stopDay {
			break
		}
	}
	// final state: every agent and plot, plus the event stream hashed above
	for _, a := range w.Agents {
		b, _ := json.Marshal(struct {
			A   *society.Agent
			Mem json.RawMessage
		}{a, a.Memory})
		write(b)
	}
	for _, p := range w.Plots {
		b, _ := json.Marshal(p)
		write(b)
	}
	fmt.Printf("\nstopped at month %d day %d after %s\n", w.Month, w.Day, time.Since(start).Round(time.Millisecond))
	fmt.Printf("STATE HASH %x\n", hash.Sum(nil))
	if mx != nil {
		if err := mx.close(); err != nil {
			fmt.Fprintln(os.Stderr, "csv:", err)
			os.Exit(1)
		}
		fmt.Printf("csv %s\n", *csvDir)
	}
	if rec != nil {
		if err := rec.close(w.Done); err != nil {
			fmt.Fprintln(os.Stderr, "replay:", err)
			os.Exit(1)
		}
		fmt.Printf("replay %s (%d frames)\n", rec.path, len(rec.frames))
		if rec.webDir != "" {
			fmt.Printf("web run %s (Saved worlds)\n", rec.id)
		}
	}
	var names []string
	var total time.Duration
	for k, d := range phaseTime {
		names = append(names, k)
		total += d
	}
	sort.Slice(names, func(a, b int) bool { return phaseTime[names[a]] > phaseTime[names[b]] })
	fmt.Print("phase time:")
	for _, k := range names {
		fmt.Printf(" %s=%.1fs(%.0f%%)", k, phaseTime[k].Seconds(), 100*phaseTime[k].Seconds()/total.Seconds())
	}
	fmt.Println()
	fmt.Print("team decide time:")
	for i, pl := range workers {
		fmt.Printf(" %s=%.1fs/%d", short(teams[i].Name), pl.busy.Seconds(), pl.calls)
	}
	fmt.Println()
	fmt.Printf("timeouts: %v\n", timeouts)
	fmt.Println("decide latency (ms): team   p50   p90   p99  p99.9    max  >50ms  >100ms")
	var all []time.Duration
	for i, pl := range workers {
		if len(pl.took) == 0 {
			continue
		}
		all = append(all, pl.took...)
		fmt.Println(latencyRow(short(teams[i].Name), pl.took))
	}
	fmt.Println(latencyRow("ALL", all))
	fmt.Println("strategy CPU (ms):    team   p50   p90   p99  p99.9    max  >50ms  >100ms")
	var cpuAll, gapAll []time.Duration
	for i, pl := range workers {
		if len(pl.cpu) == 0 {
			continue
		}
		cpuAll = append(cpuAll, pl.cpu...)
		for k := range pl.cpu {
			gapAll = append(gapAll, pl.took[k]-pl.cpu[k])
		}
		fmt.Println(latencyRow(short(teams[i].Name), pl.cpu))
	}
	if len(cpuAll) > 0 {
		fmt.Println(latencyRow("ALL", cpuAll))
		fmt.Println("wall - CPU (ms):")
		fmt.Println(latencyRow("ALL", gapAll))
	}
}

func latencyRow(name string, d []time.Duration) string {
	s := append([]time.Duration(nil), d...)
	sort.Slice(s, func(a, b int) bool { return s[a] < s[b] })
	q := func(f float64) float64 {
		return float64(s[min(len(s)-1, int(f*float64(len(s))))].Microseconds()) / 1000
	}
	over := func(ms int64) int {
		n := 0
		for _, x := range s {
			if x > time.Duration(ms)*time.Millisecond {
				n++
			}
		}
		return n
	}
	return fmt.Sprintf("                    %-5s %6.1f %5.1f %5.1f %6.1f %6.1f %6d %7d", name, q(.5), q(.9), q(.99), q(.999), q(1), over(50), over(100))
}

// pool is one team's set of strategy processes; a call borrows a free one.
type pool struct {
	free  chan *worker
	all   []*worker
	mu    sync.Mutex
	busy  time.Duration
	calls int
	maxMs float64
	took  []time.Duration
	cpu   []time.Duration
}

// lastCPU holds each agent's most recent strategy CPU time for the engine's
// DecisionTime hook, which reads it after the call returns.
var lastCPU = &cpuLog{m: map[int]time.Duration{}}

type cpuLog struct {
	mu sync.Mutex
	m  map[int]time.Duration
}

func (c *cpuLog) set(id int, d time.Duration) {
	c.mu.Lock()
	c.m[id] = d
	c.mu.Unlock()
}

func (c *cpuLog) get(id int) time.Duration {
	c.mu.Lock()
	defer c.mu.Unlock()
	return c.m[id]
}

func (p *pool) decide(v society.Observation) society.Decision {
	wk := <-p.free
	var c0 uint64
	if wk.cycles != nil {
		c0 = wk.cycles()
	}
	t := time.Now()
	d := wk.decide(v)
	took := time.Since(t)
	var cpu time.Duration
	if wk.cycles != nil {
		cpu = cyclesToDuration(wk.cycles() - c0)
		lastCPU.set(v.Self.ID, cpu)
	}
	p.free <- wk
	p.mu.Lock()
	p.busy += took
	p.calls++
	p.took = append(p.took, took)
	if wk.cycles != nil {
		p.cpu = append(p.cpu, cpu)
	}
	if ms := float64(took.Microseconds()) / 1000; ms > p.maxMs {
		p.maxMs = ms
	}
	p.mu.Unlock()
	return d
}

func (p *pool) failure() error {
	for _, wk := range p.all {
		if wk.err != nil {
			return wk.err
		}
	}
	return nil
}

func reason(m string) string {
	switch {
	case strings.Contains(m, "blight"):
		return "plot failed"
	case strings.Contains(m, "Body"):
		return "starved"
	default:
		return "vote"
	}
}

// report prints one month. Scores reset at every meteor, so they are the month's own.
func report(w *society.World, teams []society.Team, workers []*pool, timeouts []int, ev map[string]int) {
	n := len(teams)
	score, alive, cnt, eaten, thought, excl := make([]float64, n), make([]int, n), make([]int, n), make([]float64, n), make([]float64, n), make([]int, n)
	for _, a := range w.Agents {
		score[a.Team] += a.Score
		cnt[a.Team]++
		eaten[a.Team] += float64(a.TotalEaten)
		thought[a.Team] += a.Thought
		excl[a.Team] += a.Exclusions
		if a.Alive {
			alive[a.Team]++
		}
	}
	fmt.Printf("\n===== month %d =====\n", w.Month)
	idx := make([]int, n)
	for i := range idx {
		idx[i] = i
	}
	sort.Slice(idx, func(a, b int) bool { return score[idx[a]] > score[idx[b]] })
	fmt.Printf("   %-24s %8s %6s %8s %8s %6s %9s %8s\n", "team", "score", "alive", "eaten", "thought", "excl", "maxWallMs", "timeouts")
	for r, i := range idx {
		fmt.Printf("%d. %-24s %8.1f %3d/%-2d %8.1f %8.1f %6d %9.0f %8d\n", r+1, teams[i].Name, score[i]/float64(cnt[i]), alive[i], cnt[i],
			eaten[i]/float64(cnt[i]), thought[i]/float64(cnt[i]), excl[i], workers[i].maxMs, timeouts[i])
		workers[i].maxMs, timeouts[i] = 0, 0
	}
	for _, p := range w.Plots {
		c := map[string]int{}
		for _, id := range p.Residents {
			c[short(teams[w.Agents[id].Team].Name)]++
		}
		var parts []string
		for k, v := range c {
			parts = append(parts, fmt.Sprintf("%s %d", k, v))
		}
		sort.Slice(parts, func(a, b int) bool { return num(parts[a]) > num(parts[b]) })
		var roles []string
		for k, id := range p.Roles {
			roles = append(roles, k+"="+short(teams[w.Agents[id].Team].Name))
		}
		sort.Strings(roles)
		fmt.Printf("   plot %d cap %3d stock %3d res %2d gov %-5v %-30s | %s\n", p.ID, p.Capacity, p.Stock, len(p.Residents), p.Government, strings.Join(roles, " "), strings.Join(parts, ", "))
	}
	var keys []string
	for k := range ev {
		keys = append(keys, k)
	}
	sort.Strings(keys)
	fmt.Print("   events:")
	for _, k := range keys {
		fmt.Printf(" %s=%d", k, ev[k])
	}
	fmt.Println()
}

func short(s string) string {
	switch s {
	case "Self Organising Friends":
		return "SOF"
	case "The Organisation":
		return "Org"
	case "8 Agents in a System":
		return "8A"
	case "Team F.R.E.D":
		return "FRED"
	case "Group 2":
		return "G2"
	}
	return s
}

func num(s string) int {
	var n int
	fmt.Sscanf(s[strings.LastIndex(s, " ")+1:], "%d", &n)
	return n
}

func build(dir string) (string, func(), error) {
	engine, err := os.ReadFile(filepath.Join("internal", "societyapi", "society_strategy.go"))
	if err != nil {
		return "", nil, fmt.Errorf("run from the repository root: %w", err)
	}
	const open = "const societyWrapper = `"
	i := strings.Index(string(engine), open)
	if i < 0 {
		return "", nil, errors.New("engine wrapper not found")
	}
	rest := string(engine)[i+len(open):]
	j := strings.Index(rest, "`")
	os.MkdirAll(".local", 0o755)
	tmp, err := os.MkdirTemp(".local", "simtest-build-")
	if err != nil {
		return "", nil, err
	}
	cleanup := func() { os.RemoveAll(tmp) }
	files, _ := filepath.Glob(filepath.Join(dir, "*.go"))
	args := []string{"build", "-tags", "agent", "-trimpath", "-o", ""}
	for _, f := range files {
		if strings.HasSuffix(f, "_test.go") {
			continue
		}
		b, _ := os.ReadFile(f)
		dst := filepath.Join(tmp, filepath.Base(f))
		os.WriteFile(dst, b, 0o600)
		args = append(args, dst)
	}
	os.WriteFile(filepath.Join(tmp, "zz_wrapper.go"), []byte(rest[:j]), 0o600)
	args = append(args, filepath.Join(tmp, "zz_wrapper.go"))
	exe := filepath.Join(tmp, "strategy")
	if runtime.GOOS == "windows" {
		exe += ".exe"
	}
	args[5] = exe
	cmd := exec.Command("go", args...)
	cmd.Env = append(os.Environ(), "CGO_ENABLED=0")
	if b, err := cmd.CombinedOutput(); err != nil {
		cleanup()
		return "", nil, fmt.Errorf("%s could not compile:\n%s", dir, b)
	}
	abs, _ := filepath.Abs(exe)
	return abs, cleanup, nil
}

type worker struct {
	cmd    *exec.Cmd
	in     io.WriteCloser
	out    *bufio.Reader
	err    error
	cycles func() uint64 // strategy process CPU cycles, nil if unavailable
}

func startWorker(exe string) (*worker, error) {
	w := &worker{cmd: exec.Command(exe)}
	var err error
	if w.in, err = w.cmd.StdinPipe(); err != nil {
		return nil, err
	}
	stdout, err := w.cmd.StdoutPipe()
	if err != nil {
		return nil, err
	}
	w.out = bufio.NewReaderSize(stdout, 1<<20)
	if err := w.cmd.Start(); err != nil {
		return nil, err
	}
	line, err := w.out.ReadString('\n')
	if err != nil || line != "ready\n" {
		w.close()
		return nil, fmt.Errorf("strategy did not start: %q %v", line, err)
	}
	w.cycles = cpuCounter(w.cmd.Process.Pid)
	return w, nil
}

func (w *worker) decide(v society.Observation) society.Decision {
	if w.err != nil {
		return society.Decision{}
	}
	b, _ := json.Marshal(v)
	if _, err := w.in.Write(append(b, '\n')); err != nil {
		w.err = err
		return society.Decision{}
	}
	line, err := w.out.ReadBytes('\n')
	if err != nil {
		w.err = fmt.Errorf("strategy stopped: %w", err)
		return society.Decision{}
	}
	var d society.Decision
	if err := json.Unmarshal(line, &d); err != nil {
		return society.Decision{Error: "strategy returned an invalid decision"}
	}
	return d
}

func (w *worker) close() {
	if w.in != nil {
		w.in.Close()
	}
	if w.cmd.Process != nil {
		w.cmd.Process.Kill()
		w.cmd.Wait()
	}
}
