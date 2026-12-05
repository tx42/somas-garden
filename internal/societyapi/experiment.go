package handler

import (
	"errors"
	"io"

	"selforg-garden/pkg/society"
)

// ImportExperimentStrategy compiles a coursework source bundle through the same
// importer as the group roster. The returned function attaches the real worker
// to the tested team in each experiment world and returns its cleanup function.
func ImportExperimentStrategy(input io.Reader) (func(*society.World) (func(), error), error) {
	result, err := ImportGroupBehaviour(input)
	if err != nil {
		return nil, err
	}
	strategy, ok := result.(map[string]string)
	if !ok {
		return nil, errors.New("the experiment runner requires a Go agent")
	}
	return func(world *society.World) (func(), error) {
		world.Teams[0].StrategyID = strategy["id"]
		world.Teams[0].Policy = "custom"
		run := &societyRun{World: world}
		if err := run.attachStrategies(); err != nil {
			run.closeWorkers()
			return nil, err
		}
		return run.closeWorkers, nil
	}, nil
}
