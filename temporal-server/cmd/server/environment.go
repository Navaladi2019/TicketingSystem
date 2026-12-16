package main

import (
	"errors"
	"fmt"
	"os"
	"slices"
	"strings"
)

// checkEnv refuses an env that does not name a configuration in configDir
// (ADR-020 D3). config.LoadConfig can't: it turns an empty name into
// development, which keeps every workflow in memory.
func checkEnv(configDir, env string) error {
	envs, err := environments(configDir)
	if err != nil {
		return err
	}
	if slices.Contains(envs, env) {
		return nil
	}
	choices := "choose one of: " + strings.Join(envs, ", ")
	if env == "" {
		return errors.New("--env is required; " + choices)
	}
	return fmt.Errorf("unknown --env %q; %s", env, choices)
}

// environments lists the configurations in configDir, sorted: its *.yaml files
// without base.yaml, which applies to all of them, and without zone files
// (<env>_<zone>.yaml).
func environments(configDir string) ([]string, error) {
	entries, err := os.ReadDir(configDir) // sorted by name
	if err != nil {
		return nil, fmt.Errorf("config directory: %w", err)
	}
	var envs []string
	for _, e := range entries {
		name, isYAML := strings.CutSuffix(e.Name(), ".yaml")
		if isYAML && !e.IsDir() && name != "" && name != "base" && !strings.Contains(name, "_") {
			envs = append(envs, name)
		}
	}
	if len(envs) == 0 {
		return nil, fmt.Errorf("no environment (<env>.yaml) in config directory %s", configDir)
	}
	return envs, nil
}
