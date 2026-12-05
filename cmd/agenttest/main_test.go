package main

import (
	"bytes"
	"encoding/csv"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"testing"
)

// Exercise the CLI's import, worker lifecycle and source isolation across seeds.
func TestRunCourseworkExperiment(t *testing.T) {
	goName := "go"
	if runtime.GOOS == "windows" {
		goName = "go.exe"
	}
	t.Setenv("GO_BINARY", filepath.Join(runtime.GOROOT(), "bin", goName))
	workspace := t.TempDir()
	t.Setenv("SOCIETY_DATA_DIR", workspace)
	path := filepath.Join(t.TempDir(), "results.csv")
	args := []string{"-agent-name", "Coursework", "-seed", "4", "-seeds", "2", "-days", "1", "-months", "1",
		"-plots", "1", "-agent-copies", "1", "-opponent-copies", "1", "-opponents", "minimalist", "-output", path}
	source := `{"name":"Experiment","source":"package main\nfunc Decide(v View) Action { return Action{} }"}`
	if err := run(args, strings.NewReader(source)); err != nil {
		t.Fatal(err)
	}
	data, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	rows, err := csv.NewReader(bytes.NewReader(data)).ReadAll()
	if err != nil || len(rows) != 5 {
		t.Fatalf("expected a header and four per-team results: %d rows, %v", len(rows), err)
	}
	if entries, err := os.ReadDir(workspace); err != nil || len(entries) != 0 {
		t.Fatalf("experiment should leave the game workspace untouched: %v, %v", entries, err)
	}
	if err := run(args, strings.NewReader(`{"name":"Missing decision","source":"package main"}`)); err == nil {
		t.Error("an agent missing Decide must fail the standard import")
	}
}
