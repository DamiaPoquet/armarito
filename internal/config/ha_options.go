package config

import (
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strings"
)

// HAOptions matches the settings file Home Assistant saves at /data/options.json.
type HAOptions struct {
	Language         string `json:"language"`
	Currency         string `json:"currency"`
	EnergyUnit       string `json:"energy_unit"`
	DueSoonDays      *int   `json:"due_soon_days"`
	LoadSampleData   *bool  `json:"load_sample_data"`
	DirectAccessAuth string `json:"direct_access_auth"`
}

// LoadHAOptions reads Home Assistant app settings from path when the file exists.
func (c *Config) LoadHAOptions(path string) (bool, error) {
	path = strings.TrimSpace(path)
	if path == "" {
		return false, nil
	}
	cleanPath := filepath.Clean(path)
	// #nosec G304 -- options path comes from server config or the --ha-options flag, not web requests
	raw, err := os.ReadFile(cleanPath)
	if err != nil {
		if errors.Is(err, os.ErrNotExist) {
			return false, nil
		}
		return false, fmt.Errorf("read Home Assistant options %s: %w", path, err)
	}
	if len(strings.TrimSpace(string(raw))) == 0 {
		return false, nil
	}

	var opts HAOptions
	if err := json.Unmarshal(raw, &opts); err != nil {
		return false, fmt.Errorf("parse Home Assistant options %s: %w", path, err)
	}

	if v := strings.ToLower(strings.TrimSpace(opts.Language)); v == "auto" || v == "en" || v == "es" {
		c.Language = v
	}
	if v := strings.TrimSpace(opts.Currency); v != "" {
		c.Currency = v
	}
	if v := strings.TrimSpace(opts.EnergyUnit); v == "kcal" || v == "kJ" {
		c.EnergyUnit = v
	}
	if opts.DueSoonDays != nil && *opts.DueSoonDays >= 1 && *opts.DueSoonDays <= 365 {
		c.DefaultDueSoonDays = *opts.DueSoonDays
	}
	if opts.LoadSampleData != nil {
		c.Demo = *opts.LoadSampleData
	}
	switch strings.ToLower(strings.TrimSpace(opts.DirectAccessAuth)) {
	case string(AuthLocal):
		c.AuthMode = AuthLocal
	case string(AuthDisabled):
		c.AuthMode = AuthDisabled
	}
	return true, nil
}
