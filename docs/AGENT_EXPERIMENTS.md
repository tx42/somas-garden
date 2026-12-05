# Agent experiments

Run a Go coursework agent against built-in teams on your machine. The runner uses the game's strategy validator and worker, including its per-decision time limit. From the repository root, with Python 3 and Go installed, try a short match.

```sh
python3 experiments/agenttest/run.py --strategy-dir teams/group-4 -- \
  -agent-name Dialists -opponents sunchaser,envoy -seed 42 \
  -agent-copies 2 -opponent-copies 2 -plots 2 -days 3 -months 2
```

`--strategy-dir` selects the directory's `agent.go` and its Go helpers. To select individual files, use `--agent-file path/to/agent.go` and repeat `--agent-file` for each helper. Each individual has its own private memory.

## Compare settings and seeds

```sh
python3 experiments/agenttest/run.py --strategy-dir teams/group-4 -- \
  -config experiments/agenttest/example.json -seeds 3 \
  -set dailyFood=3 -sweep startingStock=0.4:1.0:0.2 \
  -sweep 'weatherRates=[12,8,4];[8,4,2]'
```

Each combination runs the same sequence of seeds beginning at `-seed`. CLI flags override the [example configuration](../experiments/agenttest/example.json). Use JSON setting names from [Settings](../pkg/society/types.go). Separate scalar alternatives with commas and array alternatives with semicolons. Numeric ranges use `start:stop[:step]`, include the end when the steps reach it, and allow up to 1,000 values. Use `-agent-copies` for the tested team and `-opponent-copies` for every opponent. The world's default `copies` field follows the latter.

## Read the CSV

Each row represents one team in one completed world. Columns include the seed, team size and settings actually used by the engine. The `scenario` column records the requested sweep values.

| Column                      | Measurement                                                                                                                                             |
| --------------------------- | ------------------------------------------------------------------------------------------------------------------------------------------------------- |
| `mean_score`                | Average of the team's recorded monthly mean scores. Each monthly mean includes every original team member, including individuals excluded that month.   |
| `exclusions`                | Total team exclusions across all months. The same individual can be excluded again after a monthly reset.                                               |
| `alive`, `alive_fraction`   | Team members still active at the **end of the final month**, as a count and a fraction of the original team size.                                       |
| `stored_food`               | Carrots held by the team at the end of the final month.                                                                                                 |
| `field_food`, `governments` | Carrots on fields and plots with a government at the end of the final month, across the **whole world**. The values repeat for each team in that world. |

The default file is `.local/agent-experiments/<agent>/results.csv`. Choose another path with `-output path.csv`. A successful run replaces that file after all worlds finish. A failed run leaves any earlier file in place. Pass `-output -` to stream completed worlds to stdout as they finish.
