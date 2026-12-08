//go:build agent

// The blight plot comparison is a FRED-specific example built on the shared
// experiment adapter. Other groups use agenttest.Main directly.
package main

import (
	"encoding/csv"
	"flag"
	"fmt"
	"math/rand"
	"os"
	"selforg-garden/pkg/society"
	"strconv"
	"strings"
)

func blightPlotStudyMain(args []string) {
	cfg := society.DefaultSettings()
	fs := flag.NewFlagSet("blight-plot-study", flag.ContinueOnError)
	seed := fs.Int64("seed", 42, "first simulation seed")
	seeds := fs.Int("seeds", 12, "number of consecutive seeds")
	fs.IntVar(&cfg.Days, "days", cfg.Days, "days per month")
	fs.IntVar(&cfg.Months, "months", 4, "monthly resets per world")
	startingStock := fs.Float64("starting-stock", cfg.StartingStock, "starting field stock fraction")
	persistence := fs.Float64("weather-persistence", cfg.WeatherPersistence, "weather persistence")
	blight := fs.Float64("blight", 0.12, "blight chance")
	growth := fs.Int("growth-percent", cfg.DailyGrowthPercent, "daily growth percentage")
	dailyFood := fs.Int("daily-food", cfg.DailyFood, "daily food per agent")
	output := fs.String("output", ".local/agent-experiments/fred-blight/plot-results.csv", "CSV output path")
	if err := fs.Parse(args); err != nil {
		fail(err)
	}
	if fs.NArg() != 0 || *seeds < 1 {
		fail(fmt.Errorf("invalid blight study arguments"))
	}
	cfg.StartingStock, cfg.WeatherPersistence, cfg.BlightChance = *startingStock, *persistence, *blight
	cfg.DailyGrowthPercent, cfg.DailyFood = *growth, *dailyFood
	runBlightPlotStudy(cfg, *seed, *seeds, *output)
}

func fail(err error) { fmt.Fprintln(os.Stderr, err); os.Exit(1) }

type plotMonthResult struct {
	Seed                                                             int64
	Month, Plot, Capacity, FirstScarcityDay, FirstEmptyDay           int
	Treatment, Policy                                                string
	BlightDays, OccupiedDays, RationAdequateDays                     int
	AliveAgentDays, EndingAlive, EndingStock                         int
	FredAliveDays, OtherAliveDays, FredEndingAlive, OtherEndingAlive int
	InitialFred, InitialOther, InitialResidents                      int
}

func runBlightPlotStudy(settings society.Settings, firstSeed int64, seeds int, output string) {
	settings.Plots = 8
	populations := []int{8, 11, 13, 8}
	teams := []society.Team{
		{Name: "FRED", Policy: "warden", Copies: 17},
		{Name: "Envoys", Policy: "envoy", Copies: 13},
		{Name: "Barons", Policy: "baron", Copies: 19},
		{Name: "Sunchasers", Policy: "sunchaser", Copies: 23},
		{Name: "Locusts", Policy: "locust", Copies: 8},
	}
	if err := settings.Validate(len(teams)); err != nil {
		fail(err)
	}
	out := os.Stdout
	if output != "" {
		f, err := os.Create(output)
		if err != nil {
			fail(err)
		}
		defer f.Close()
		out = f
	}
	w := csv.NewWriter(out)
	if err := w.Write([]string{"seed", "month", "plot", "pair", "capacity", "group", "policy", "initial_fred", "initial_other", "initial_residents", "first_scarcity_day", "first_empty_day", "blight_days", "occupied_days", "ration_adequate_days", "alive_agent_days", "fred_alive_days", "other_alive_days", "ending_alive", "fred_ending_alive", "other_ending_alive", "ending_stock"}); err != nil {
		fail(err)
	}

	for run := 0; run < seeds; run++ {
		seed := firstSeed + int64(run)
		world, err := society.New(settings, teams, seed)
		if err != nil {
			fail(err)
		}
		treatmentPlot, controlPlot := make([]int, 4), make([]int, 4)
		rng := rand.New(rand.NewSource(seed + 32452843))
		for pair := 0; pair < 4; pair++ {
			if rng.Intn(2) == 0 {
				treatmentPlot[pair], controlPlot[pair] = pair, pair+4
			} else {
				treatmentPlot[pair], controlPlot[pair] = pair+4, pair
			}
		}
		for _, agent := range world.Agents {
			a := agent
			team := teams[a.Team]
			world.Deciders[a.ID] = func(v View) Action {
				if v.Phase == "placement" {
					ordinal, parseErr := strconv.Atoi(strings.TrimPrefix(a.Name, team.Name+" "))
					if parseErr != nil {
						return Action{Error: "invalid experiment roster name"}
					}
					var plot int
					switch a.Team {
					case 0:
						pair := 3
						if ordinal <= 3*3 {
							pair = (ordinal - 1) / 3
						}
						plot = treatmentPlot[pair]
					case 1, 2, 3:
						pair := a.Team - 1
						if ordinal <= populations[pair]-3 {
							plot = treatmentPlot[pair]
						} else {
							plot = controlPlot[pair]
						}
					case 4:
						plot = controlPlot[3]
					}
					return Action{PlotChoice: &plot}
				}
				if a.Team == 0 {
					return Decide(v)
				}
				return society.BuiltinDecision(v, team)
			}
		}

		monthly := make([][]plotMonthResult, settings.Months)
		for !world.Done {
			if err = world.Step(); err != nil {
				fail(err)
			}
			if world.Phase != "close" {
				continue
			}
			mi := world.Month - 1
			if mi < 0 || mi >= len(monthly) {
				continue
			}
			if len(monthly[mi]) == 0 {
				for plotID, plot := range world.Plots {
					pair := plotID
					if pair >= 4 {
						pair -= 4
					}
					isTreatment := plotID == treatmentPlot[pair]
					group, policy := "control", teams[pair+1].Name
					if isTreatment {
						group = "mixed"
						if pair == 3 {
							group, policy = "FRED_only", "FRED"
						} else {
							policy = "FRED+" + policy
						}
					}
					initialFred, initialOther := 0, populations[pair]
					if group == "mixed" {
						initialFred, initialOther = 3, populations[pair]-3
					}
					if group == "FRED_only" {
						initialFred, initialOther = populations[pair], 0
					}
					monthly[mi] = append(monthly[mi], plotMonthResult{Seed: seed, Month: world.Month, Plot: plotID, Capacity: plot.Capacity, Treatment: group, Policy: policy, InitialFred: initialFred, InitialOther: initialOther, InitialResidents: populations[pair], FirstScarcityDay: -1, FirstEmptyDay: -1})
				}
			}
			for plotID, plot := range world.Plots {
				row := &monthly[mi][plotID]
				alive, fredAlive, otherAlive := 0, 0, 0
				for _, a := range world.Agents {
					if a.Alive && a.Plot == plotID {
						alive++
						if a.Team == 0 {
							fredAlive++
						} else {
							otherAlive++
						}
					}
				}
				if alive > 0 {
					row.OccupiedDays++
					row.AliveAgentDays += alive
					row.FredAliveDays += fredAlive
					row.OtherAliveDays += otherAlive
					if plot.Stock >= settings.DailyFood*alive {
						row.RationAdequateDays++
					}
				}
				if row.FirstScarcityDay < 0 && plot.Stock < settings.DailyFood*row.InitialResidents {
					row.FirstScarcityDay = world.Day
				}
				if row.FirstEmptyDay < 0 && plot.Stock == 0 {
					row.FirstEmptyDay = world.Day
				}
				for _, event := range world.Events {
					if event.AbsoluteDay == world.AbsoluteDay && event.Plot == plotID && event.Kind == "blight" {
						row.BlightDays++
						break
					}
				}
				if world.Day == settings.Days {
					row.EndingAlive, row.EndingStock = alive, plot.Stock
					row.FredEndingAlive, row.OtherEndingAlive = fredAlive, otherAlive
				}
			}
		}
		for _, month := range monthly {
			for _, row := range month {
				err = w.Write([]string{strconv.FormatInt(row.Seed, 10), strconv.Itoa(row.Month), strconv.Itoa(row.Plot), strconv.Itoa(row.Plot % 4), strconv.Itoa(row.Capacity), row.Treatment, row.Policy, strconv.Itoa(row.InitialFred), strconv.Itoa(row.InitialOther), strconv.Itoa(row.InitialResidents), strconv.Itoa(row.FirstScarcityDay), strconv.Itoa(row.FirstEmptyDay), strconv.Itoa(row.BlightDays), strconv.Itoa(row.OccupiedDays), strconv.Itoa(row.RationAdequateDays), strconv.Itoa(row.AliveAgentDays), strconv.Itoa(row.FredAliveDays), strconv.Itoa(row.OtherAliveDays), strconv.Itoa(row.EndingAlive), strconv.Itoa(row.FredEndingAlive), strconv.Itoa(row.OtherEndingAlive), strconv.Itoa(row.EndingStock)})
				if err != nil {
					fail(err)
				}
			}
		}
		w.Flush()
		if err := w.Error(); err != nil {
			fail(err)
		}
		fmt.Fprintf(os.Stderr, "blight plot study: seed %d complete\n", seed)
	}
	w.Flush()
	if err := w.Error(); err != nil {
		fail(err)
	}
}
