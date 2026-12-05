// Command agenttest runs coursework experiments. The Python launcher supplies
// the selected source bundle on stdin. The compiled strategy lives in a private
// temporary workspace for this invocation.
package main

import (
	"fmt"
	"io"
	"os"

	"selforg-garden/experiments/agenttest"
	handler "selforg-garden/internal/societyapi"
	"selforg-garden/pkg/society"
)

func main() {
	if err := run(os.Args[1:], os.Stdin); err != nil {
		fmt.Fprintln(os.Stderr, err)
		os.Exit(2)
	}
}

func run(args []string, input io.Reader) error {
	dir, err := os.MkdirTemp("", "somas-agenttest-")
	if err != nil {
		return err
	}
	defer os.RemoveAll(dir)
	if err := os.Setenv("SOCIETY_DATA_DIR", dir); err != nil {
		return err
	}

	// Parse experiment options first. Import once, then start a fresh strategy
	// worker for each world so independent seeds share only the compiled binary.
	var attach func(*society.World) (func(), error)
	return agenttest.Run(func(world *society.World) (func(), error) {
		if attach == nil {
			var err error
			attach, err = handler.ImportExperimentStrategy(input)
			if err != nil {
				return nil, err
			}
		}
		return attach(world)
	}, args)
}
