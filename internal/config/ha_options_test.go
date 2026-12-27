package config_test

import (
	"os"
	"path/filepath"
	"testing"

	"github.com/DamiaPoquet/armarito/internal/config"
)

func TestLoadHAOptions(t *testing.T) {
	dir := t.TempDir()
	optsPath := filepath.Join(dir, "options.json")

	// Missing options file is ignored cleanly.
	cfg := config.Default()
	loaded, err := cfg.LoadHAOptions(optsPath)
	if err != nil || loaded {
		t.Fatalf("missing file: loaded=%v err=%v", loaded, err)
	}

	// Valid Home Assistant options override defaults.
	content := `{
		"language": "es",
		"currency": "EUR",
		"energy_unit": "kJ",
		"due_soon_days": 10,
		"load_sample_data": true,
		"direct_access_auth": "disabled"
	}`
	if err := os.WriteFile(optsPath, []byte(content), 0o600); err != nil {
		t.Fatalf("write options: %v", err)
	}

	loaded, err = cfg.LoadHAOptions(optsPath)
	if err != nil || !loaded {
		t.Fatalf("load options: loaded=%v err=%v", loaded, err)
	}
	if cfg.Language != "es" || cfg.Currency != "EUR" || cfg.EnergyUnit != "kJ" || cfg.DefaultDueSoonDays != 10 || !cfg.Demo || cfg.AuthMode != config.AuthDisabled {
		t.Fatalf("unexpected loaded config: %+v", cfg)
	}

	// Invalid JSON returns an error.
	if err := os.WriteFile(optsPath, []byte(`{not-json`), 0o600); err != nil {
		t.Fatalf("write bad json: %v", err)
	}
	if _, err := cfg.LoadHAOptions(optsPath); err == nil {
		t.Fatal("expected error for invalid JSON options file")
	}
}
