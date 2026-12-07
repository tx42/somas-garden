package handler

import (
	"bytes"
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"runtime"
	"selforg-garden/pkg/society"
	"slices"
	"strings"
	"testing"
	"time"
)

func societyRequest(t *testing.T, method, path, body string) (int, map[string]json.RawMessage) {
	t.Helper()
	r := httptest.NewRequest(method, "/api/society/"+path, strings.NewReader(body))
	r.Header.Set("Authorization", "Bearer test-society-secret")
	w := httptest.NewRecorder()
	SocietyHandler(w, r)
	var v map[string]json.RawMessage
	if e := json.Unmarshal(w.Body.Bytes(), &v); e != nil {
		t.Fatalf("%s: %v, %s", path, e, w.Body.String())
	}
	return w.Code, v
}
func TestSocietyHTTPReplaySurvivesSessionLoss(t *testing.T) {
	t.Setenv("SELFORG_ENGINE_SECRET", "test-society-secret")
	t.Setenv("SOCIETY_DATA_DIR", t.TempDir())
	code, v := societyRequest(t, "POST", "runs", `{"seed":4,"settings":{"copies":2,"plots":3,"days":2,"months":2}}`)
	if code != 201 {
		t.Fatalf("create: %d %s", code, v["error"])
	}
	var id string
	_ = json.Unmarshal(v["id"], &id)
	code, v = societyRequest(t, "POST", "runs/"+id+"/step", `{"count":32}`)
	if code != 200 {
		t.Fatal(code, v)
	}
	if string(v["status"]) != `"complete"` {
		t.Fatalf("expected completion: %s", v["status"])
	}
	_, v = societyRequest(t, "POST", "runs/"+id+"/pause", "{}")
	if string(v["status"]) != `"complete"` {
		t.Fatal("pausing a completed run changed its terminal status")
	}
	latest := append([]byte(nil), v["snapshot"]...)
	if bytes.Contains(latest, []byte(`"memory"`)) {
		t.Fatal("observer snapshot leaked memory")
	}
	_, history := societyRequest(t, "GET", "runs/"+id+"/history", "")
	var frames []frameIndex
	_ = json.Unmarshal(history["frames"], &frames)
	if len(frames) != 33 {
		t.Fatalf("expected 32 phases plus initial frame, got %d", len(frames))
	}
	societyRuns.Lock()
	delete(societyRuns.runs, id)
	societyRuns.Unlock()
	code, v = societyRequest(t, "GET", "runs/"+id, "")
	if code != 200 || !bytes.Equal(bytes.TrimSpace(latest), bytes.TrimSpace(v["snapshot"])) {
		t.Fatal("saved final replay did not survive in-memory session loss")
	}
	_, v = societyRequest(t, "GET", "runs/"+id+"/frames/0", "")
	var first struct {
		Phase string `json:"phase"`
	}
	_ = json.Unmarshal(v["snapshot"], &first)
	if first.Phase != "ready" {
		t.Fatal("initial replay frame missing")
	}
	code, _ = societyRequest(t, "GET", "runs/../../etc/passwd", "")
	if code == 200 {
		t.Fatal("invalid path accepted")
	}
}
func TestEventHistorySupportsFrameAndKindFilters(t *testing.T) {
	t.Setenv("SELFORG_ENGINE_SECRET", "test-society-secret")
	t.Setenv("SOCIETY_DATA_DIR", t.TempDir())
	_, v := societyRequest(t, "POST", "runs", `{"seed":4,"settings":{"copies":2,"plots":3,"days":2,"months":2}}`)
	var id string
	_ = json.Unmarshal(v["id"], &id)
	if code, _ := societyRequest(t, "POST", "runs/"+id+"/step", `{"count":32}`); code != 200 {
		t.Fatal(code)
	}
	var all, one, filtered []society.Event
	_, v = societyRequest(t, "GET", "runs/"+id+"/events", "")
	_ = json.Unmarshal(v["events"], &all)
	if len(all) == 0 {
		t.Fatal("run recorded no events")
	}
	kind := all[0].Kind
	_, v = societyRequest(t, "GET", "runs/"+id+"/events?kinds="+kind, "")
	_ = json.Unmarshal(v["events"], &filtered)
	for _, e := range filtered {
		if e.Kind != kind {
			t.Fatalf("kind filter returned %q", e.Kind)
		}
	}
	want := 0
	for _, e := range all {
		if e.Kind == kind {
			want++
		}
	}
	if len(filtered) != want {
		t.Fatalf("kind filter returned %d of %d %q events", len(filtered), want, kind)
	}
	var frame struct {
		Events []society.Event `json:"events"`
	}
	_, v = societyRequest(t, "GET", "runs/"+id+"/frames/1", "")
	_ = json.Unmarshal(v["snapshot"], &frame)
	_, v = societyRequest(t, "GET", "runs/"+id+"/events?afterFrame=0&untilFrame=1", "")
	_ = json.Unmarshal(v["events"], &one)
	if len(one) != len(frame.Events) {
		t.Fatalf("frame filter returned %d events, frame 1 has %d", len(one), len(frame.Events))
	}
	for i := range one {
		if one[i].ID != frame.Events[i].ID || one[i].Kind != frame.Events[i].Kind {
			t.Fatal("frame filter returned events from another frame")
		}
	}
}

func TestSocietyAsyncRunAndAuth(t *testing.T) {
	t.Setenv("SELFORG_ENGINE_SECRET", "test-society-secret")
	t.Setenv("SOCIETY_DATA_DIR", t.TempDir())
	r := httptest.NewRequest("GET", "/api/society/config", nil)
	w := httptest.NewRecorder()
	SocietyHandler(w, r)
	if w.Code != http.StatusUnauthorized {
		t.Fatal("engine endpoint was not authenticated")
	}
	_, v := societyRequest(t, "POST", "runs", `{"settings":{"copies":1,"plots":2,"days":2,"months":1}}`)
	var id string
	_ = json.Unmarshal(v["id"], &id)
	code, _ := societyRequest(t, "POST", "runs/"+id+"/run", `{"until":"year"}`)
	if code != 200 {
		t.Fatal("run did not start")
	}
	deadline := time.Now().Add(10 * time.Second)
	for time.Now().Before(deadline) {
		_, v = societyRequest(t, "GET", "runs/"+id, "")
		if string(v["status"]) == `"complete"` {
			return
		}
		time.Sleep(5 * time.Millisecond)
	}
	t.Fatalf("asynchronous run did not complete: %s", v["status"])
}
func TestStrategySourceCannotShareMutableStateOrUseIO(t *testing.T) {
	cases := []string{
		"package main\nimport \"os\"\nfunc Decide(v View) Action{return Action{}}",
		"package main\nvar shared int\nfunc Decide(v View) Action{shared++;return Action{}}",
		"package main\nfunc init(){}\nfunc Decide(v View) Action{return Action{}}",
		"package main\nfunc Decide(v View) Action{go func(){}();return Action{}}",
		"//go:linkname x runtime.foo\npackage main\nfunc Decide(v View) Action{return Action{}}",
		"package main\nimport \"unicode\"\nfunc Decide(v View) Action{delete(unicode.Categories,\"L\");return Action{}}",
		"package main\nimport \"strconv\"\nfunc Decide(v View) Action{strconv.ErrRange=nil;return Action{}}",
	}
	for _, src := range cases {
		if validateSocietySource(src) == nil {
			t.Fatalf("unsafe strategy accepted: %s", src)
		}
	}
	if e := validateSocietySource("package main\nimport \"math\"\nfunc Decide(v View) Action{return Action{Think:math.Max(0,v.Self.Mind-2)}}"); e != nil {
		t.Fatal(e)
	}
}

func TestSharedBehavioursRunPinnedWorkspaceCopies(t *testing.T) {
	t.Setenv("SELFORG_ENGINE_SECRET", "test-society-secret")
	t.Setenv("SOCIETY_DATA_DIR", t.TempDir())
	goName := "go"
	if runtime.GOOS == "windows" {
		goName += ".exe"
	}
	t.Setenv("GO_BINARY", filepath.Join(runtime.GOROOT(), "bin", goName))
	importGo := func(n int) string {
		t.Helper()
		source := fmt.Sprintf("package main\nfunc Decide(v View) Action { return Action{Harvest:%d} }", n)
		body, _ := json.Marshal(map[string]string{"name": "FRED", "source": source})
		code, result := societyRequest(t, "POST", "strategies/import", string(body))
		var id string
		if code != 200 || json.Unmarshal(result["id"], &id) != nil || !validRunID(id) {
			t.Fatalf("could not import Go: %d %s", code, result)
		}
		return id
	}
	first := importGo(2)
	if second := importGo(2); second != first {
		t.Fatal("repeated imports should reuse the workspace copy")
	}
	code, visual := societyRequest(t, "POST", "strategies/import", `{"name":"Visual","builder":{"harvest":3}}`)
	if code != 200 || string(visual["policy"]) != `"builder"` {
		t.Fatalf("could not import builder: %d %s", code, visual)
	}
	origins := []society.CourseworkSource{
		{Group: 1, Path: "teams/group-1/agent.go", Revision: strings.Repeat("a", 64), Commit: strings.Repeat("c", 40), Repository: "example/coursework"},
		{Group: 2, Path: "teams/group-2/builder.json", Revision: strings.Repeat("b", 64)},
	}
	visual["coursework"], _ = json.Marshal(origins[1])
	body, _ := json.Marshal(map[string]any{
		"settings": map[string]int{"plots": 1, "copies": 1},
		"teams":    []any{society.Team{Name: "FRED", StrategyID: first, Coursework: &origins[0]}, visual},
	})
	code, run := societyRequest(t, "POST", "runs", string(body))
	var id string
	if code != 201 || json.Unmarshal(run["id"], &id) != nil {
		t.Fatalf("could not create shared game: %d %s", code, run)
	}
	defer forgetSocietyRun(id)
	if next := importGo(1); next == first {
		t.Fatal("replacing a shared behaviour must create a new workspace copy")
	}
	forgetSocietyRun(id) // Reattach from saved behaviour and private checkpoint.
	code, run = societyRequest(t, "POST", "runs/"+id+"/step", `{"count":3}`)
	var snap society.Snapshot
	if code != 200 || json.Unmarshal(run["snapshot"], &snap) != nil || snap.Phase != "harvest" {
		t.Fatalf("saved group game did not run: %d %s", code, run)
	}
	for _, a := range snap.Agents {
		if a.Error != "" || a.Harvested != []int{2, 3}[a.Team] {
			t.Fatalf("incorrect group behaviour for team %d: harvested %d, error %s", a.Team, a.Harvested, a.Error)
		}
	}
	// Export streams both the original and the resumed frames from disk.
	code, export := societyRequest(t, "GET", "runs/"+id+"/export", "")
	var frames []society.Snapshot
	if code != 200 || json.Unmarshal(export["frames"], &frames) != nil || len(frames) != 4 {
		t.Fatalf("could not export the four saved frames: %d", code)
	}
	for _, frame := range frames {
		for group, team := range frame.Teams {
			if team.Coursework == nil || *team.Coursework != origins[group] {
				t.Fatalf("lost coursework source in phase %s: %+v", frame.Phase, team)
			}
		}
	}
	for _, invalid := range []string{
		`{"name":"bad","source":"not Go"}`,
		`{"name":"bad","builder":{"vote":"invalid"}}`,
		`{"name":"bad","builder":{},"source":"package main"}`,
	} {
		if code, _ := societyRequest(t, "POST", "strategies/import", invalid); code != 400 {
			t.Fatalf("invalid behaviour accepted (%d)", code)
		}
	}
}

func TestCompiledStrategyMemoryIsolationAndTimeout(t *testing.T) {
	t.Setenv("SOCIETY_DATA_DIR", t.TempDir())
	goName := "go"
	if runtime.GOOS == "windows" {
		goName += ".exe"
	}
	t.Setenv("GO_BINARY", filepath.Join(runtime.GOROOT(), "bin", goName))
	rec := strategyRecord{ID: newRunID(), Name: "Memory test", Source: `package main
import("encoding/json";"math")
func Decide(v View) Action { if v.Phase=="invalid"{return Action{Think:math.NaN()}};var m map[string]int; _=json.Unmarshal(v.Memory,&m);if m==nil{m=map[string]int{}};m["n"]++;m["random"]=int(NewRandom(v.RandomSeed).Int31());b,_:=json.Marshal(m);return Action{Memory:b} }`}
	if e := buildSocietyStrategy(rec); e != nil {
		t.Fatal(e)
	}
	worker := &strategyWorker{id: rec.ID, budget: time.Second}
	defer worker.Close()
	a := worker.Decide(society.Observation{RandomSeed: 42, Memory: json.RawMessage(`{"n":0}`)})
	b := worker.Decide(society.Observation{RandomSeed: 42, Memory: json.RawMessage(`{"n":10}`)})
	var first, second map[string]int
	_ = json.Unmarshal(a.Memory, &first)
	_ = json.Unmarshal(b.Memory, &second)
	if first["n"] != 1 || second["n"] != 11 || first["random"] != second["random"] {
		t.Fatalf("private memory/randomness not isolated: %+v %+v; %s %s", first, second, a.Error, b.Error)
	}
	invalid := worker.Decide(society.Observation{Phase: "invalid"})
	if !strings.Contains(invalid.Error, "invalid decision") {
		t.Fatalf("non-finite output failed silently: %+v", invalid)
	}
	worker.Close()
	slow := strategyRecord{ID: newRunID(), Name: "Timeout test", Source: `package main
func Decide(v View) Action { for {} }`}
	if e := buildSocietyStrategy(slow); e != nil {
		t.Fatal(e)
	}
	timed := &strategyWorker{id: slow.ID, budget: 25 * time.Millisecond}
	defer timed.Close()
	result := timed.Decide(society.Observation{})
	if !strings.Contains(result.Error, "time limit") {
		t.Fatalf("nonterminating strategy was not stopped: %+v", result)
	}
}

func TestPrivateStrategyCopiesStoredGoHelpers(t *testing.T) {
	t.Setenv("SELFORG_ENGINE_SECRET", "test-society-secret")
	t.Setenv("SOCIETY_DATA_DIR", t.TempDir())
	goName := "go"
	if runtime.GOOS == "windows" {
		goName += ".exe"
	}
	t.Setenv("GO_BINARY", filepath.Join(runtime.GOROOT(), "bin", goName))
	source := "package main\nfunc Decide(v View) Action { return choose(v) }"
	helpers := []strategyFile{
		{"choose.go", "package main\nfunc choose(v View) Action { return Action{Harvest: amount} }"},
		{"values.go", "package main\nconst amount = 3"},
	}
	request := func(path, name, source string, files any) map[string]json.RawMessage {
		t.Helper()
		body, err := json.Marshal(map[string]any{"name": name, "source": source, "files": files})
		if err != nil {
			t.Fatal(err)
		}
		code, result := societyRequest(t, "POST", path, string(body))
		if code < 200 || code >= 300 {
			t.Fatalf("POST %s returned %d: %s", path, code, result["error"])
		}
		return result
	}
	group := request("strategies/import", "Class agent", source, helpers)
	var groupID string
	if err := json.Unmarshal(group["id"], &groupID); err != nil {
		t.Fatal(err)
	}
	code, stored := societyRequest(t, "GET", "strategies/"+groupID, "")
	var files []strategyFile
	if code != 200 || json.Unmarshal(stored["files"], &files) != nil || !slices.Equal(files, helpers) {
		t.Fatal("imported group lost source files")
	}
	// File picker order and group directory order do not affect the saved copy.
	slices.Reverse(files)
	copied := request("strategies", "Private copy", source, files)
	var copyID string
	if json.Unmarshal(copied["id"], &copyID) != nil || !validRunID(copyID) || copyID == groupID {
		t.Fatal("expected a distinct private strategy ID")
	}
	code, stored = societyRequest(t, "GET", "strategies/"+copyID, "")
	if code != 200 || json.Unmarshal(stored["files"], &files) != nil || !slices.Equal(files, helpers) {
		t.Fatal("private copy lost source files")
	}
	// Rebuilding from its saved source must require neither the group folder
	// nor the executable produced during setup.
	if err := os.Remove(strategyExecutable(strategyDir(copyID))); err != nil {
		t.Fatal(err)
	}
	run := fmt.Sprintf(`{"settings":{"copies":1,"plots":1},"teams":[{"name":"Private copy","policy":"custom","strategyId":%q}]}`, copyID)
	code, reply := societyRequest(t, "POST", "runs", run)
	var runID string
	if code != 201 || json.Unmarshal(reply["id"], &runID) != nil {
		t.Fatalf("recompile failed: %d %s", code, reply["error"])
	}
	defer forgetSocietyRun(runID)
	code, reply = societyRequest(t, "POST", "runs/"+runID+"/step", `{"count":3}`)
	var snap society.Snapshot
	if code != 200 || json.Unmarshal(reply["snapshot"], &snap) != nil || len(snap.Agents) != 1 || snap.Agents[0].Harvested != 3 {
		t.Fatal("the private copy did not run its helpers")
	}
}

func TestPrivateStrategyValidatesHelpers(t *testing.T) {
	t.Setenv("SELFORG_ENGINE_SECRET", "test-society-secret")
	t.Setenv("SOCIETY_DATA_DIR", t.TempDir())
	for _, tc := range []struct {
		files [][]string
		want  string
	}{
		{[][]string{{"one.go", "package main", "unexpected"}}, "[filename, source]"},
		{[][]string{{"one.go", "package main"}, {"one.go", "package main"}}, "duplicate"},
		{[][]string{{"aux.go", "package main"}}, "invalid"},
		{[][]string{{"one.go", strings.Repeat(" ", 1048576)}}, "1 MiB combined"},
		{[][]string{{"one.go", "package main\nvar answer = 1"}}, "package variables"},
	} {
		for _, path := range []string{"strategies", "strategies/import"} {
			body, _ := json.Marshal(map[string]any{"name": "Test", "source": "package main\nfunc Decide(v View) Action { return Action{} }", "files": tc.files})
			code, reply := societyRequest(t, "POST", path, string(body))
			if code != 400 || !strings.Contains(string(reply["error"]), tc.want) {
				t.Errorf("%s: expected %q, got %d %s", path, tc.want, code, reply["error"])
			}
		}
	}
}

func TestDownloadableStrategyRunsThroughWorker(t *testing.T) {
	t.Setenv("SOCIETY_DATA_DIR", t.TempDir())
	binary := "go"
	if runtime.GOOS == "windows" {
		binary = "go.exe"
	}
	t.Setenv("GO_BINARY", filepath.Join(runtime.GOROOT(), "bin", binary))
	source, err := os.ReadFile(filepath.Join("..", "..", "public", "society-example.go"))
	if err != nil {
		t.Fatal(err)
	}
	rec := strategyRecord{ID: newRunID(), Name: "Example", Source: string(source)}
	if err := buildSocietyStrategy(rec); err != nil {
		t.Fatal(err)
	}
	worker := &strategyWorker{id: rec.ID, budget: time.Second}
	defer worker.Close()
	v := society.Observation{Phase: "harvest_order", Day: 2, Self: society.Agent{ID: 8, Plot: 0, Food: 6}, Settings: society.DefaultSettings(), Plots: []society.PlotView{
		{ID: 0, Residents: []int{0, 8}, Roles: map[string]int{"trade": 8}},
		{ID: 1, Residents: []int{4}, Roles: map[string]int{"trade": 4}, AidNeeded: 2},
	}}
	placement := v
	placement.Phase = "placement"
	placement.Self.Plot = -1
	if got := worker.Decide(placement); got.PlotChoice == nil || *got.PlotChoice != 1 {
		t.Fatalf("uploaded example did not choose the less crowded field: %+v", got)
	}
	if got := worker.Decide(v); !slices.Equal(got.HarvestRanking, []int{8, 0}) {
		t.Fatalf("example ranking = %+v", got)
	}
	v.Phase = "transfers"
	if got := worker.Decide(v); got.Gift == nil || got.Gift.To != 4 || got.Gift.Amount != 2 {
		t.Fatalf("example gift = %+v", got)
	}
}

func TestImportedStrategyCanDonateToResidents(t *testing.T) {
	t.Setenv("SOCIETY_DATA_DIR", t.TempDir())
	binary := "go"
	if runtime.GOOS == "windows" {
		binary = "go.exe"
	}
	t.Setenv("GO_BINARY", filepath.Join(runtime.GOROOT(), "bin", binary))
	source := `package main

func Decide(v View) Action {
	var a Action
	if v.Phase != "transfers" {
		return a
	}
	for _, id := range v.Plots[v.Self.Plot].Residents {
		if id != v.Self.ID {
			a.Donations = append(a.Donations, Offer{To: id, Amount: 1})
		}
	}
	return a
}
`
	rec := strategyRecord{ID: newRunID(), Name: "Sharers", Source: source}
	if err := buildSocietyStrategy(rec); err != nil {
		t.Fatal(err)
	}
	worker := &strategyWorker{id: rec.ID, budget: time.Second}
	defer worker.Close()
	v := society.Observation{Phase: "transfers", Day: 2, Self: society.Agent{ID: 8, Plot: 0, Food: 6}, Settings: society.DefaultSettings(), Plots: []society.PlotView{
		{ID: 0, Residents: []int{0, 8, 3}},
	}}
	want := []society.Offer{{To: 0, Amount: 1}, {To: 3, Amount: 1}}
	if got := worker.Decide(v); !slices.Equal(got.Donations, want) {
		t.Fatalf("imported donations = %+v, want %+v", got.Donations, want)
	}
}

func TestTwoImportedTeamsSeeEarlierPlacements(t *testing.T) {
	t.Setenv("SELFORG_ENGINE_SECRET", "test-society-secret")
	t.Setenv("SOCIETY_DATA_DIR", t.TempDir())
	binary := "go"
	if runtime.GOOS == "windows" {
		binary = "go.exe"
	}
	t.Setenv("GO_BINARY", filepath.Join(runtime.GOROOT(), "bin", binary))
	var teams []society.Team
	for plot, name := range []string{"A", "B"} {
		source := fmt.Sprintf(`package main
import "encoding/json"
func Decide(v View) Action {
	if v.Phase != "placement" { return Action{} }
	plot := %d
	seen := len(v.Plots[0].Residents) + len(v.Plots[1].Residents)
	memory,_ := json.Marshal(seen)
	return Action{PlotChoice:&plot, Memory:memory}
}`, plot)
		body, _ := json.Marshal(map[string]string{"name": name, "source": source})
		code, res := societyRequest(t, "POST", "strategies", string(body))
		if code != 201 {
			t.Fatalf("upload %s: %d %s", name, code, res["error"])
		}
		var id string
		if err := json.Unmarshal(res["id"], &id); err != nil {
			t.Fatal(err)
		}
		teams = append(teams, society.Team{Name: name, StrategyID: id})
	}
	body, _ := json.Marshal(map[string]any{"teams": teams, "seed": 42, "settings": map[string]int{"copies": 50, "plots": 2}})
	code, res := societyRequest(t, "POST", "runs", string(body))
	if code != 201 {
		t.Fatalf("shared run: %d %s", code, res["error"])
	}
	var id string
	if err := json.Unmarshal(res["id"], &id); err != nil {
		t.Fatal(err)
	}
	defer forgetSocietyRun(id)
	code, res = societyRequest(t, "POST", "runs/"+id+"/step", `{"count":1}`)
	if code != 200 {
		t.Fatalf("placements: %d %s", code, res["error"])
	}
	run, err := loadRun(id)
	if err != nil {
		t.Fatal(err)
	}
	seen := map[int]bool{}
	for _, a := range run.World.Agents {
		var n int
		if err := json.Unmarshal(a.Memory, &n); err != nil || a.Plot != a.Team || a.Error != "" || n < 0 || n >= 100 || seen[n] {
			t.Fatalf("resident %d: plot %d team %d memory %s error %s", a.ID, a.Plot, a.Team, a.Memory, a.Error)
		}
		seen[n] = true
	}
	if len(seen) != 100 {
		t.Fatalf("saw %d placement turns", len(seen))
	}
}
