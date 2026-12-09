package main

import (
	"bufio"
	"compress/gzip"
	"crypto/rand"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"time"

	"selforg-garden/pkg/society"
)

// replayWriter records one World.Snapshot per step in the same formats the web
// server uses: the "Download replay" export file, and optionally a saved run
// that the web UI lists under Saved worlds (frames + index.json, no checkpoint).
type replayWriter struct {
	id      string
	path    string
	file    *os.File
	out     *bufio.Writer
	webDir  string
	frames  []replayFrame
	created string
}

// replayFrame mirrors internal/societyapi frameIndex.
type replayFrame struct {
	Index  int           `json:"index"`
	Month  int           `json:"month"`
	Day    int           `json:"day"`
	Phase  string        `json:"phase"`
	Meteor bool          `json:"meteor"`
	Stats  society.Stats `json:"stats"`
}

func newReplayWriter(dir string, web bool) (*replayWriter, error) {
	b := make([]byte, 16)
	if _, err := rand.Read(b); err != nil {
		return nil, err
	}
	r := &replayWriter{id: hex.EncodeToString(b), created: time.Now().UTC().Format(time.RFC3339)}
	if err := os.MkdirAll(dir, 0755); err != nil {
		return nil, err
	}
	r.path = filepath.Join(dir, "amoeboids-"+r.id+".json")
	f, err := os.Create(r.path)
	if err != nil {
		return nil, err
	}
	r.file, r.out = f, bufio.NewWriterSize(f, 1<<20)
	if web {
		r.webDir = filepath.Join(".local", "data", "society", "runs", r.id)
		if err := os.MkdirAll(r.webDir, 0700); err != nil {
			return nil, err
		}
	}
	return r, nil
}

func (r *replayWriter) frame(w *society.World) error {
	snap := w.Snapshot()
	b, err := json.Marshal(snap)
	if err != nil {
		return err
	}
	index := len(r.frames)
	if index == 0 {
		fmt.Fprintf(r.out, `{"version":%d,"id":%q,"frames":[`, snap.Version, r.id)
	} else {
		r.out.WriteString(",")
	}
	r.out.Write(b)
	if r.webDir != "" {
		f, err := os.Create(filepath.Join(r.webDir, fmt.Sprintf("%05d.json.gz", index)))
		if err != nil {
			return err
		}
		z, _ := gzip.NewWriterLevel(f, gzip.BestSpeed)
		z.Write(append(b, '\n'))
		if err := z.Close(); err != nil {
			f.Close()
			return err
		}
		if err := f.Close(); err != nil {
			return err
		}
	}
	r.frames = append(r.frames, replayFrame{index, snap.Month, snap.Day, snap.Phase, snap.Meteor, snap.Stats})
	return nil
}

func (r *replayWriter) close(done bool) error {
	r.out.WriteString("]}")
	if err := r.out.Flush(); err != nil {
		return err
	}
	if err := r.file.Close(); err != nil {
		return err
	}
	if r.webDir == "" {
		return nil
	}
	// Without a checkpoint the web server treats the run as replay-only.
	status := "archived"
	if done {
		status = "complete"
	}
	b, err := json.Marshal(map[string]any{"id": r.id, "status": status, "frames": r.frames, "created": r.created})
	if err != nil {
		return err
	}
	return os.WriteFile(filepath.Join(r.webDir, "index.json"), b, 0600)
}
