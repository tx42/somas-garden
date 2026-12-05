// Package agenttest runs a team strategy against built-in policies
// across seeds and configurable simulation settings.
package agenttest

import (
	"bytes"
	"encoding/csv"
	"encoding/json"
	"errors"
	"flag"
	"fmt"
	"io"
	"math"
	"os"
	"path/filepath"
	"reflect"
	"sort"
	"strconv"
	"strings"
	"unicode"

	"selforg-garden/pkg/society"
)

type Config struct {
	AgentName       string
	FirstSeed       int64
	Seeds           int
	AgentCopies     int
	OpponentCopies  int
	Opponents       []string
	Settings        society.Settings
	Sweep           map[string][]json.RawMessage
	AgentParameters map[string]json.RawMessage // Reserved for a future strategy parameter adapter.
	Output          string
}

type configFile struct {
	AgentName       string                       `json:"agentName"`
	FirstSeed       *int64                       `json:"firstSeed"`
	Seeds           *int                         `json:"seeds"`
	AgentCopies     *int                         `json:"agentCopies"`
	OpponentCopies  *int                         `json:"opponentCopies"`
	Opponents       []string                     `json:"opponents"`
	Settings        json.RawMessage              `json:"settings"`
	Sweep           map[string][]json.RawMessage `json:"sweep"`
	AgentParameters map[string]json.RawMessage   `json:"agentParameters"`
	Output          string                       `json:"output"`
}

func defaults() Config {
	policies := society.DefaultTeams()
	opponents := make([]string, len(policies))
	for i, team := range policies {
		opponents[i] = team.Policy
	}
	return Config{AgentName: "TeamAgent", FirstSeed: 42, Seeds: 1, AgentCopies: 10, OpponentCopies: 10, Opponents: opponents, Settings: society.DefaultSettings(), Sweep: map[string][]json.RawMessage{}}
}

// Run attaches the caller's strategy runtime to each world and closes it before the next run.
func Run(attach func(*society.World) (func(), error), args []string) error {
	cfg := defaults()
	configPath := configArg(args)
	if configPath != "" {
		if err := loadConfig(configPath, &cfg); err != nil {
			return err
		}
	}

	fs := flag.NewFlagSet("agent experiment", flag.ContinueOnError)
	fs.SetOutput(os.Stderr)
	name := fs.String("agent-name", cfg.AgentName, "label for the strategy being tested")
	seed := fs.Int64("seed", cfg.FirstSeed, "first seed in the inclusive seed sequence")
	seeds := fs.Int("seeds", cfg.Seeds, "number of consecutive seeds per setting combination")
	agentCopies := fs.Int("agent-copies", cfg.AgentCopies, "number of tested agents in each world")
	opponentCopies := fs.Int("opponent-copies", cfg.OpponentCopies, "number of agents for each selected built-in opponent")
	opponents := fs.String("opponents", strings.Join(cfg.Opponents, ","), "comma-separated built-in policies: warden,tinkerer,locust,envoy,baron,sunchaser,minimalist,stockpiler,feaster")
	days := fs.Int("days", cfg.Settings.Days, "days per month")
	months := fs.Int("months", cfg.Settings.Months, "months per world")
	plots := fs.Int("plots", cfg.Settings.Plots, "number of plots")
	output := fs.String("output", cfg.Output, "CSV path; default is .local/agent-experiments/<agent>/results.csv; use - for stdout")
	fs.String("config", configPath, "JSON experiment configuration")
	var sets, sweeps stringFlags
	fs.Var(&sets, "set", "set any JSON-named game setting, e.g. dailyFood=3 (repeatable)")
	fs.Var(&sweeps, "sweep", "setting values or inclusive numeric range, e.g. blightChance=0.04,0.12 or dailyFood=1:3:1 (repeatable)")
	if err := fs.Parse(args); err != nil {
		if errors.Is(err, flag.ErrHelp) {
			return nil
		}
		return err
	}
	if fs.NArg() > 0 {
		return fmt.Errorf("unexpected arguments: %s", strings.Join(fs.Args(), " "))
	}
	if *seeds < 1 || *agentCopies < 1 || *opponentCopies < 1 {
		return errors.New("seeds and team sizes must be positive")
	}
	if *seed > math.MaxInt64-int64(*seeds-1) {
		return errors.New("seed sequence exceeds the signed 64-bit range")
	}
	cfg.AgentName, cfg.FirstSeed, cfg.Seeds = *name, *seed, *seeds
	cfg.AgentCopies, cfg.OpponentCopies = *agentCopies, *opponentCopies
	cfg.Settings.Days, cfg.Settings.Months, cfg.Settings.Plots = *days, *months, *plots
	cfg.Settings.Copies = cfg.OpponentCopies
	cfg.Output = *output
	cfg.Opponents = splitNonempty(*opponents)
	if len(cfg.AgentParameters) > 0 {
		return errors.New("agentParameters are reserved for a future strategy adapter; current runs vary game settings only")
	}
	if strings.TrimSpace(cfg.AgentName) == "" {
		return errors.New("agent-name cannot be empty")
	}
	if len(cfg.Opponents) == 0 {
		return errors.New("choose at least one built-in opponent")
	}
	if err := applySets(&cfg.Settings, sets); err != nil {
		return err
	}
	if err := addSweeps(cfg.Settings, cfg.Sweep, sweeps); err != nil {
		return err
	}
	axes, err := validateSweeps(cfg.Settings, cfg.Sweep)
	if err != nil {
		return err
	}
	teams, err := makeTeams(cfg)
	if err != nil {
		return err
	}
	if cfg.Output == "" {
		cfg.Output = filepath.Join(".local", "agent-experiments", slug(cfg.AgentName), "results.csv")
	}
	// Select one combination at a time so a wide sweep cannot exhaust memory.
	combinations := 1
	for _, key := range axes {
		width := len(cfg.Sweep[key])
		if combinations > math.MaxInt/width {
			return errors.New("too many setting combinations")
		}
		combinations *= width
	}
	if combinations > math.MaxInt/cfg.Seeds/len(teams) {
		return errors.New("too many result rows")
	}
	fmt.Fprintf(os.Stderr, "%s: %d setting combinations × %d seeds × %d teams = %d result rows\n", cfg.AgentName, combinations, cfg.Seeds, len(teams), combinations*cfg.Seeds*len(teams))
	if cfg.Output != "-" {
		fmt.Fprintf(os.Stderr, "CSV: %s\n", cfg.Output)
	}
	return writeOutput(cfg.Output, func(out io.Writer) error {
		writer := csv.NewWriter(out)
		fields, err := settingFields(cfg.Settings)
		if err != nil {
			return err
		}
		header := append([]string{"seed", "agent_name", "agent_copies", "team", "team_copies"}, fields...)
		header = append(header, "mean_score", "alive", "alive_fraction", "exclusions", "stored_food", "field_food", "governments", "scenario")
		if err := writer.Write(header); err != nil {
			return err
		}
		for scenario := 0; scenario < combinations; scenario++ {
			overrides := combinationAt(scenario, axes, cfg.Sweep)
			label := scenarioLabel(overrides)
			settings, err := withOverrides(cfg.Settings, overrides)
			if err != nil {
				return fmt.Errorf("scenario %d: %w", scenario+1, err)
			}
			for i := 0; i < cfg.Seeds; i++ {
				seed := cfg.FirstSeed + int64(i)
				world, err := society.New(settings, teams, seed)
				if err == nil {
					err = playWorld(world, attach)
				}
				if err != nil {
					return fmt.Errorf("scenario %d, seed %d: %w", scenario+1, seed, err)
				}
				if err := writeWorld(writer, world, cfg, label); err != nil {
					return err
				}
				writer.Flush()
				if err := writer.Error(); err != nil {
					return err
				}
				fmt.Fprintf(os.Stderr, "%s: setting %d/%d, seed %d complete\n", cfg.AgentName, scenario+1, combinations, seed)
			}
		}
		return nil
	})
}

func playWorld(world *society.World, attach func(*society.World) (func(), error)) error {
	closeRuntime, err := attach(world)
	if err != nil {
		return err
	}
	defer closeRuntime()
	// Some steps call several decisions. Remember the first failure even if a
	// later callback would clear the agent's Error field before the step ends.
	var decisionErr error
	for id, decide := range world.Deciders {
		world.Deciders[id] = func(v society.Observation) society.Decision {
			if decisionErr != nil {
				return society.Decision{}
			}
			if v.Self.Error != "" {
				decisionErr = fmt.Errorf("month %d day %d, agent %d: %s", v.Month, v.Day, v.Self.ID, v.Self.Error)
				return society.Decision{}
			}
			action := decide(v)
			if action.Error != "" {
				decisionErr = fmt.Errorf("month %d day %d, %s, agent %d: %s", v.Month, v.Day, v.Phase, v.Self.ID, action.Error)
			}
			return action
		}
	}
	for !world.Done {
		if err := world.Step(); err != nil {
			return err
		}
		if decisionErr != nil {
			return decisionErr
		}
		for id := range world.Deciders {
			if message := world.Agents[id].Error; message != "" {
				return fmt.Errorf("month %d day %d, %s, agent %d: %s", world.Month, world.Day, world.Phase, id, message)
			}
		}
	}
	return nil
}

func writeWorld(writer *csv.Writer, world *society.World, cfg Config, scenario string) error {
	settingValues, err := settingRecord(world.Settings)
	if err != nil {
		return err
	}
	type totals struct {
		score                            float64
		count, alive, exclusions, stored int
	}
	teams := make([]totals, len(world.Teams))
	for _, month := range world.Months {
		for _, result := range month.Teams {
			teams[result.Team].score += result.Mean
			teams[result.Team].exclusions += result.Exclusions
		}
	}
	for _, agent := range world.Agents {
		t := &teams[agent.Team]
		t.count++
		t.stored += agent.Food
		if agent.Alive {
			t.alive++
		}
	}
	// Only endpoint field totals are needed. Copying a full replay snapshot
	// would also duplicate and encode the complete final month's event log.
	fieldFood, governments := 0, 0
	for _, plot := range world.Plots {
		fieldFood += plot.Stock
		if plot.Government {
			governments++
		}
	}
	for i, t := range teams {
		record := []string{
			strconv.FormatInt(world.Seed, 10), cfg.AgentName, strconv.Itoa(cfg.AgentCopies),
			world.Teams[i].Name, strconv.Itoa(t.count),
		}
		record = append(record, settingValues...)
		record = append(record,
			number(t.score/float64(len(world.Months))),
			strconv.Itoa(t.alive), number(float64(t.alive)/float64(t.count)),
			strconv.Itoa(t.exclusions), strconv.Itoa(t.stored),
			strconv.Itoa(fieldFood), strconv.Itoa(governments), scenario,
		)
		if err := writer.Write(record); err != nil {
			return err
		}
	}
	return nil
}

type stringFlags []string

func (f *stringFlags) String() string         { return strings.Join(*f, ";") }
func (f *stringFlags) Set(value string) error { *f = append(*f, value); return nil }

func configArg(args []string) string {
	var path string
	for i := 0; i < len(args); i++ {
		arg := args[i]
		if arg == "--" {
			break
		}
		if strings.HasPrefix(arg, "--") {
			arg = arg[1:]
		}
		if value, ok := strings.CutPrefix(arg, "-config="); ok {
			path = value
		} else if arg == "-config" && i+1 < len(args) {
			i++
			path = args[i]
		}
	}
	return path
}

func loadConfig(path string, cfg *Config) error {
	data, err := os.ReadFile(path)
	if err != nil {
		return err
	}
	if !json.Valid(data) {
		return errors.New("invalid experiment config JSON")
	}
	var raw configFile
	decoder := json.NewDecoder(bytes.NewReader(data))
	decoder.DisallowUnknownFields()
	if err = decoder.Decode(&raw); err != nil {
		return err
	}
	if raw.AgentName != "" {
		cfg.AgentName = raw.AgentName
	}
	if raw.FirstSeed != nil {
		cfg.FirstSeed = *raw.FirstSeed
	}
	if raw.Seeds != nil {
		cfg.Seeds = *raw.Seeds
	}
	if raw.AgentCopies != nil {
		cfg.AgentCopies = *raw.AgentCopies
	}
	if raw.OpponentCopies != nil {
		cfg.OpponentCopies = *raw.OpponentCopies
	}
	if raw.Opponents != nil {
		cfg.Opponents = raw.Opponents
	}
	if len(raw.Settings) > 0 {
		if err = json.Unmarshal(raw.Settings, &cfg.Settings); err != nil {
			return fmt.Errorf("settings: %w", err)
		}
	}
	if raw.Sweep != nil {
		cfg.Sweep = raw.Sweep
	}
	cfg.AgentParameters, cfg.Output = raw.AgentParameters, raw.Output
	return nil
}

func splitNonempty(s string) []string {
	var out []string
	for _, part := range strings.Split(s, ",") {
		if value := strings.TrimSpace(part); value != "" {
			out = append(out, value)
		}
	}
	return out
}

func applySets(settings *society.Settings, sets []string) error {
	for _, item := range sets {
		key, value, ok := strings.Cut(item, "=")
		if !ok {
			return fmt.Errorf("setting %q must use name=value", item)
		}
		raw, err := settingRaw(*settings)
		if err != nil {
			return err
		}
		base, ok := raw[key]
		if !ok {
			return fmt.Errorf("unknown game setting %q", key)
		}
		if key == "copies" {
			return errors.New("use -agent-copies and -opponent-copies to set team population")
		}
		parsed, err := parseValue(value, base)
		if err != nil {
			return fmt.Errorf("setting %s: %w", key, err)
		}
		raw[key] = parsed
		if err = decodeSettings(raw, settings); err != nil {
			return fmt.Errorf("setting %s: %w", key, err)
		}
	}
	return nil
}

func addSweeps(settings society.Settings, sweeps map[string][]json.RawMessage, flags []string) error {
	for _, item := range flags {
		key, valuesText, ok := strings.Cut(item, "=")
		if !ok {
			return fmt.Errorf("sweep %q must use setting=value,value", item)
		}
		base, err := settingRaw(settings)
		if err != nil {
			return err
		}
		baseValue, ok := base[key]
		if !ok {
			return fmt.Errorf("unknown game setting %q", key)
		}
		parts := splitSweepValues(valuesText)
		if parts == nil {
			rangeValues, rangeErr := numericRange(valuesText, baseValue)
			if rangeErr != nil {
				return fmt.Errorf("sweep %s: %w", key, rangeErr)
			}
			sweeps[key] = rangeValues
			continue
		}
		values := make([]json.RawMessage, 0, len(parts))
		for _, part := range parts {
			value, err := parseValue(strings.TrimSpace(part), baseValue)
			if err != nil {
				return fmt.Errorf("sweep %s: %w", key, err)
			}
			values = append(values, value)
		}
		sweeps[key] = values
	}
	return nil
}

func splitSweepValues(text string) []string {
	text = strings.TrimSpace(text)
	if json.Valid([]byte(text)) && (strings.HasPrefix(text, "[") || strings.HasPrefix(text, "{")) {
		return []string{text}
	}
	if strings.Contains(text, ";") {
		return strings.Split(text, ";")
	}
	if strings.Contains(text, ",") {
		return strings.Split(text, ",")
	}
	if strings.Contains(text, ":") {
		return nil
	}
	return []string{text}
}

func numericRange(text string, base json.RawMessage) ([]json.RawMessage, error) {
	var sample any
	if err := json.Unmarshal(base, &sample); err != nil {
		return nil, err
	}
	if _, ok := sample.(float64); !ok {
		return nil, fmt.Errorf("ranges use start:stop[:step] and require a numeric setting")
	}
	parts := strings.Split(text, ":")
	if len(parts) < 2 || len(parts) > 3 {
		return nil, fmt.Errorf("use start:stop or start:stop:step")
	}
	start, err := strconv.ParseFloat(strings.TrimSpace(parts[0]), 64)
	if err != nil {
		return nil, err
	}
	stop, err := strconv.ParseFloat(strings.TrimSpace(parts[1]), 64)
	if err != nil {
		return nil, err
	}
	step := 1.0
	if start > stop {
		step = -1
	}
	if len(parts) == 3 {
		step, err = strconv.ParseFloat(strings.TrimSpace(parts[2]), 64)
		if err != nil {
			return nil, err
		}
	}
	if math.IsNaN(start) || math.IsInf(start, 0) || math.IsNaN(stop) || math.IsInf(stop, 0) || math.IsNaN(step) || math.IsInf(step, 0) {
		return nil, errors.New("range bounds and step must be finite")
	}
	if step == 0 || (start < stop && step < 0) || (start > stop && step > 0) {
		return nil, fmt.Errorf("range step must point from start toward stop")
	}
	intervals := (stop - start) / step
	// Treat the last value as the endpoint if decimal-to-binary rounding put
	// the computed interval count a few representable values either side.
	end := math.Round(intervals)
	if math.Abs(intervals-end) <= 4*(math.Nextafter(intervals, math.Inf(1))-intervals) {
		intervals = end
	}
	if math.IsInf(intervals, 0) || intervals >= 1000 {
		return nil, errors.New("range exceeds 1000 values")
	}
	out := make([]json.RawMessage, int(intervals)+1)
	previous := start
	for i := range out {
		value := start + float64(i)*step
		if i > 0 && float64(i) == intervals {
			value = stop
		}
		if i > 0 && value == previous {
			return nil, errors.New("range step is too small to change the value")
		}
		out[i] = json.RawMessage(strconv.FormatFloat(value, 'f', -1, 64))
		previous = value
	}
	return out, nil
}

func parseValue(value string, base json.RawMessage) (json.RawMessage, error) {
	value = strings.TrimSpace(value)
	if value == "" {
		return nil, errors.New("value cannot be empty")
	}
	var original any
	if err := json.Unmarshal(base, &original); err != nil {
		return nil, err
	}
	if _, isString := original.(string); isString && !strings.HasPrefix(value, "\"") {
		b, err := json.Marshal(value)
		return b, err
	}
	if !json.Valid([]byte(value)) {
		return nil, fmt.Errorf("%q is not valid JSON; arrays must be JSON values", value)
	}
	return json.RawMessage(value), nil
}

func validateSweeps(settings society.Settings, sweeps map[string][]json.RawMessage) ([]string, error) {
	base, err := settingRaw(settings)
	if err != nil {
		return nil, err
	}
	keys := make([]string, 0, len(sweeps))
	for key, values := range sweeps {
		if _, ok := base[key]; !ok {
			return nil, fmt.Errorf("unknown sweep setting %q", key)
		}
		if key == "copies" {
			return nil, errors.New("use agentCopies and opponentCopies to set team population")
		}
		if len(values) == 0 {
			return nil, fmt.Errorf("sweep %s has no values", key)
		}
		keys = append(keys, key)
	}
	sort.Strings(keys)
	return keys, nil
}

func combinationAt(index int, keys []string, axes map[string][]json.RawMessage) map[string]json.RawMessage {
	row := make(map[string]json.RawMessage, len(keys))
	for i := len(keys) - 1; i >= 0; i-- {
		key := keys[i]
		values := axes[key]
		row[key] = values[index%len(values)]
		index /= len(values)
	}
	return row
}

func withOverrides(settings society.Settings, overrides map[string]json.RawMessage) (society.Settings, error) {
	raw, err := settingRaw(settings)
	if err != nil {
		return society.Settings{}, err
	}
	for key, value := range overrides {
		raw[key] = value
	}
	var result society.Settings
	if err = decodeSettings(raw, &result); err != nil {
		return result, err
	}
	return result, nil
}

func settingRaw(settings society.Settings) (map[string]json.RawMessage, error) {
	b, err := json.Marshal(settings)
	if err != nil {
		return nil, err
	}
	var raw map[string]json.RawMessage
	err = json.Unmarshal(b, &raw)
	if err != nil {
		return nil, err
	}
	// Include fields that use omitempty and are currently zero so every public
	// simulation setting remains addressable by -set and -sweep.
	typeOf := reflect.TypeOf(settings)
	valueOf := reflect.ValueOf(settings)
	for i := 0; i < typeOf.NumField(); i++ {
		field := typeOf.Field(i)
		name := strings.Split(field.Tag.Get("json"), ",")[0]
		if name == "" || name == "-" {
			continue
		}
		if _, exists := raw[name]; exists {
			continue
		}
		encoded, marshalErr := json.Marshal(valueOf.Field(i).Interface())
		if marshalErr != nil {
			return nil, marshalErr
		}
		raw[name] = encoded
	}
	return raw, err
}

func decodeSettings(raw map[string]json.RawMessage, dst *society.Settings) error {
	b, err := json.Marshal(raw)
	if err != nil {
		return err
	}
	return json.Unmarshal(b, dst)
}

func settingFields(settings society.Settings) ([]string, error) {
	raw, err := settingRaw(settings)
	if err != nil {
		return nil, err
	}
	keys := make([]string, 0, len(raw))
	for key := range raw {
		keys = append(keys, key)
	}
	sort.Strings(keys)
	return keys, nil
}

func settingRecord(settings society.Settings) ([]string, error) {
	raw, err := settingRaw(settings)
	if err != nil {
		return nil, err
	}
	keys := make([]string, 0, len(raw))
	for key := range raw {
		keys = append(keys, key)
	}
	sort.Strings(keys)
	values := make([]string, len(keys))
	for i, key := range keys {
		var decoded any
		if err = json.Unmarshal(raw[key], &decoded); err != nil {
			return nil, err
		}
		if text, ok := decoded.(string); ok {
			values[i] = text
		} else {
			values[i] = strings.TrimSpace(string(raw[key]))
		}
	}
	return values, nil
}

func scenarioLabel(overrides map[string]json.RawMessage) string {
	keys := make([]string, 0, len(overrides))
	for key := range overrides {
		keys = append(keys, key)
	}
	sort.Strings(keys)
	parts := make([]string, 0, len(keys))
	for _, key := range keys {
		parts = append(parts, key+"="+strings.TrimSpace(string(overrides[key])))
	}
	return strings.Join(parts, ";")
}

func makeTeams(cfg Config) ([]society.Team, error) {
	teams := []society.Team{{Name: cfg.AgentName, Policy: "warden", Copies: cfg.AgentCopies}}
	known := map[string]society.PresetInfo{}
	for _, p := range society.Presets() {
		known[strings.ToLower(p.Policy)] = p
		known[normalize(p.Name)] = p
	}
	for _, selected := range cfg.Opponents {
		key := strings.ToLower(strings.TrimSpace(selected))
		preset, ok := known[key]
		if !ok {
			preset, ok = known[normalize(selected)]
		}
		if !ok {
			return nil, fmt.Errorf("unknown opponent %q; use a built-in policy name from -opponents", selected)
		}
		teams = append(teams, society.Team{Name: preset.Name, Policy: preset.Policy, Copies: cfg.OpponentCopies})
	}
	return teams, nil
}

func normalize(value string) string {
	value = strings.ToLower(value)
	return strings.NewReplacer(" ", "", "-", "", "_", "").Replace(value)
}

func slug(value string) string {
	var clean strings.Builder
	for _, r := range strings.ToLower(value) {
		if unicode.IsLetter(r) || unicode.IsDigit(r) {
			clean.WriteRune(r)
		}
	}
	name := clean.String()
	if name == "" || !filepath.IsLocal(name) {
		return "agent"
	}
	return name
}

func number(v float64) string { return strconv.FormatFloat(v, 'f', 4, 64) }

// Complete a file in its destination directory, then publish it with one rename.
// Stdout deliberately streams rows as worlds complete.
func writeOutput(path string, write func(io.Writer) error) error {
	if path == "-" {
		return write(os.Stdout)
	}
	dir := filepath.Dir(path)
	if err := os.MkdirAll(dir, 0o755); err != nil {
		return err
	}
	f, err := os.CreateTemp(dir, ".results-*.tmp")
	if err != nil {
		return err
	}
	defer os.Remove(f.Name())
	err = write(f)
	closeErr := f.Close()
	if err != nil {
		return err
	}
	if closeErr != nil {
		return closeErr
	}
	return os.Rename(f.Name(), path)
}
