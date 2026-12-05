package agenttest

import (
	"encoding/csv"
	"encoding/json"
	"errors"
	"io"
	"os"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
	"testing"

	"selforg-garden/pkg/society"
)

func TestTwoMonthCSV(t *testing.T) {
	path := filepath.Join(t.TempDir(), "out.csv")
	var finished *society.World
	attach := func(w *society.World) (func(), error) {
		for _, a := range w.Agents {
			if a.Team != 0 {
				continue
			}
			w.Deciders[a.ID] = func(v society.Observation) society.Decision {
				// All tested residents starve in month one. In month two,
				// each gathers four, eats two, and scores four for thinking.
				if v.Month == 2 {
					return society.Decision{Harvest: 4, Eat: 2, Think: 4}
				}
				return society.Decision{}
			}
		}
		return func() { finished = w }, nil
	}
	args := []string{"-output", path, "-agent-name", "Example", "-opponents", "minimalist", "-agent-copies", "2", "-opponent-copies", "1", "-days", "1", "-months", "2", "-plots", "1", "-set", "ruleThreshold=voters", "-set", "startingStock=1"}
	if err := Run(attach, args); err != nil {
		t.Fatal(err)
	}
	if finished == nil || len(finished.Months) != 2 || finished.Months[0].Teams[0].Mean == finished.Months[1].Teams[0].Mean {
		t.Fatal("expected two different monthly results and a closed runtime")
	}
	f, err := os.Open(path)
	if err != nil {
		t.Fatal(err)
	}
	defer f.Close()
	rows, err := csv.NewReader(f).ReadAll()
	if err != nil || len(rows) != 3 {
		t.Fatalf("CSV %v: %v", rows, err)
	}
	record := map[string]string{}
	for i, key := range rows[0] {
		record[key] = rows[1][i]
	}
	final := finished.Snapshot().Stats
	for key, want := range map[string]string{
		"team": "Example", "team_copies": "2", "mean_score": "2.0000", "exclusions": "2",
		"alive": "2", "alive_fraction": "1.0000", "stored_food": "4", "ruleThreshold": "tokens",
		"field_food": strconv.Itoa(final.Food), "governments": strconv.Itoa(final.Governments),
	} {
		if got := record[key]; got != want {
			t.Errorf("%s = %s, want %s", key, got, want)
		}
	}
}

func TestFailureKeepsCompletedCSV(t *testing.T) {
	dir := t.TempDir()
	path := filepath.Join(dir, "result.csv")
	if err := os.WriteFile(path, []byte("previous result"), 0600); err != nil {
		t.Fatal(err)
	}
	closed := 0
	attach := func(w *society.World) (func(), error) {
		for _, a := range w.Agents {
			if a.Team == 0 {
				w.Deciders[a.ID] = func(v society.Observation) society.Decision {
					if w.Seed == 43 && v.Phase == "pledges" {
						return society.Decision{Error: "fixture failure"}
					}
					return society.Decision{}
				}
			}
		}
		return func() { closed++ }, nil
	}
	err := Run(attach, []string{"-seed", "42", "-seeds", "2", "-opponents", "minimalist", "-days", "1", "-months", "1", "-plots", "1", "-agent-copies", "1", "-opponent-copies", "1", "-output", path})
	if err == nil || !strings.Contains(err.Error(), "fixture failure") || closed != 2 {
		t.Fatalf("error=%v, closed=%d", err, closed)
	}
	if data, err := os.ReadFile(path); err != nil || string(data) != "previous result" {
		t.Fatalf("previous file changed: %q, %v", data, err)
	}
	entries, err := os.ReadDir(dir)
	if err != nil || len(entries) != 1 {
		t.Fatalf("unexpected output files: %v, %v", entries, err)
	}

	err = writeOutput(path, func(w io.Writer) error {
		if _, err := io.WriteString(w, "incomplete"); err != nil {
			return err
		}
		return errors.New("failed to finish export")
	})
	if err == nil {
		t.Fatal("wanted a write error")
	}
	if data, err := os.ReadFile(path); err != nil || string(data) != "previous result" {
		t.Fatalf("failed write replaced file: %q, %v", data, err)
	}
}

func TestSweepRangeEndpoints(t *testing.T) {
	for _, tc := range []struct {
		text  string
		count int
		last  string
	}{
		{"0:999", 1000, "999"}, {"0:1000", 0, ""}, {"3:1", 3, "1"}, {"0.4:1:0.2", 4, "1"}, {"0:0.000000000003:0.000000000001", 4, "0.000000000003"}, {"1:5:3", 2, "4"}, {"1:1:0.02", 1, "1"}, {"NaN:2", 0, ""}, {"1:+Inf", 0, ""}, {"1:5:0", 0, ""}, {"1:5:-1", 0, ""},
	} {
		t.Run(tc.text, func(t *testing.T) {
			got, err := numericRange(tc.text, json.RawMessage("1"))
			if tc.count == 0 {
				if err == nil {
					t.Fatal("wanted error")
				}
				return
			}
			if err != nil || len(got) != tc.count || string(got[len(got)-1]) != tc.last {
				t.Fatalf("values=%v, error=%v", got, err)
			}
		})
	}
}

func TestMixedRadixOrder(t *testing.T) {
	axes := map[string][]json.RawMessage{"a": {json.RawMessage("1"), json.RawMessage("2")}, "b": {json.RawMessage("3"), json.RawMessage("4"), json.RawMessage("5")}}
	var got []string
	for i := 0; i < 6; i++ {
		got = append(got, scenarioLabel(combinationAt(i, []string{"a", "b"}, axes)))
	}
	want := []string{"a=1;b=3", "a=1;b=4", "a=1;b=5", "a=2;b=3", "a=2;b=4", "a=2;b=5"}
	if !slices.Equal(got, want) {
		t.Fatalf("%v", got)
	}
}

func TestDefaultOutputNameStaysInDirectory(t *testing.T) {
	for _, name := range []string{"../other", "..", "/tmp/data", "C:\\x", "./", "Team 4", "🌿", "مجموعة"} {
		part := slug(name)
		if !filepath.IsLocal(part) || filepath.Base(part) != part || part == "." || part == "" {
			t.Errorf("slug(%q) = %q", name, part)
		}
	}
	if slug("Team 4") != "team4" {
		t.Fatal("common paths should remain compatible")
	}
}
