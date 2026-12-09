package main

import (
	"encoding/json"
	"fmt"
	"sort"
	"strings"

	"selforg-garden/pkg/society"
)

// setFlags collects repeated -set name=value overrides of the game settings.
type setFlags []string

func (f *setFlags) String() string { return strings.Join(*f, " ") }

func (f *setFlags) Set(v string) error {
	if !strings.Contains(v, "=") {
		return fmt.Errorf("want name=value, got %q", v)
	}
	*f = append(*f, v)
	return nil
}

// apply writes each override into s through the settings' own JSON form, so
// names match the json tags (any case) and values are type-checked by the
// engine's decoder. The result is validated like a web-created world.
func (f setFlags) apply(s *society.Settings) error {
	if len(f) == 0 {
		return nil
	}
	b, err := json.Marshal(s)
	if err != nil {
		return err
	}
	fields := map[string]json.RawMessage{}
	if err := json.Unmarshal(b, &fields); err != nil {
		return err
	}
	byLower := map[string]string{}
	for k := range fields {
		byLower[strings.ToLower(k)] = k
	}
	for _, kv := range f {
		name, value, _ := strings.Cut(kv, "=")
		key, ok := byLower[strings.ToLower(strings.TrimSpace(name))]
		if !ok {
			names := make([]string, 0, len(fields))
			for k := range fields {
				names = append(names, k)
			}
			sort.Strings(names)
			return fmt.Errorf("unknown setting %q; known: %s", name, strings.Join(names, ", "))
		}
		value = strings.TrimSpace(value)
		raw := json.RawMessage(value)
		if !json.Valid(raw) { // bare words such as ruleThreshold=tokens
			raw, _ = json.Marshal(value)
		}
		fields[key] = raw
	}
	if b, err = json.Marshal(fields); err != nil {
		return err
	}
	var out society.Settings
	if err := json.Unmarshal(b, &out); err != nil {
		return err
	}
	*s = out
	return nil
}
