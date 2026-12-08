# FRED mixed-plot blight study

How does blight change survival for Envoys, Barons and Sunchasers when they share a plot with FRED? Each mixed plot has three FRED residents. Its control has the same total population, all from the partner team. A fourth pair compares an all-FRED plot with an all-Locust plot. Each seed randomizes which side of each pair receives FRED. All eight plots share a world and can exchange relief, so outcomes within a world can influence one another.

## Generate the multi-level figure

From the repository root, run the study with Python 3 and Go. This reproduces the settings used for the six-level figure, with seeds 42 through 45 at every level.

```sh
python3 experiments/fred/blight_plot_study.py \
  --levels 0 4 8 12 20 32 --seed 42 --seeds 4 --days 30 --months 2
```

Open `.local/agent-experiments/fred-blight/blight-sweep.svg` in a browser. The accompanying `blight-sweep.csv` contains one row per blight level, seed, month and plot. The `blight_pct` column identifies the level.

`--levels` takes whole percentages of daily blight chance on eligible plots. Supply at least two distinct values from 0 through 96. Passing `--levels` by itself selects 0, 4, 8, 12, 20 and 32. For a quick check, use `--levels 0 12 --seeds 2 --days 5 --months 1`.

### Read the 12 panels

Each column follows one plot pair. The solid line shows the plot containing FRED and the dashed line shows its control. Read across the horizontal axis to see how each outcome changes with blight.

| Row                   | What it measures                                                                                                                                        |
| --------------------- | ------------------------------------------------------------------------------------------------------------------------------------------------------- |
| Survival              | Percentage of possible resident-days lived. The first three columns track the partner team's residents. The fourth tracks all residents on each plot.   |
| Day of first shortage | Mean first day when closing stock fell below one daily ration for the original population. A month without a shortage counts as day 31 in a 30-day run. |
| Ration-adequate days  | Percentage of occupied days when closing stock could feed every resident still alive on the plot.                                                       |

## Run a single blight level

For a detailed report at one level, use `--blight` with a probability. Here `0.12` selects the same 12% chance as `12` in the sweep.

```sh
python3 experiments/fred/blight_plot_study.py \
  --blight 0.12 --seeds 12 --days 30 --months 4 \
  --starting-stock 0.8 --weather-persistence 0.6 \
  --growth-percent 40 --daily-food 2
```

This writes `blight-plot-results.csv`, `BLIGHT_PLOT_RESULTS.md` and `blight-plot-comparison.svg` in the same output directory. Running without arguments uses these single-level settings and starts at seed 42. Both modes accept `--output-dir` to keep runs separate. The default directory is Git-ignored.
