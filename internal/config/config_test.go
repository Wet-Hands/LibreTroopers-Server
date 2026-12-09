package config

import (
	"os"
	"path/filepath"
	"reflect"
	"strings"
	"testing"
)

func TestLoadDefaultsWithoutFile(t *testing.T) {
	cfg, err := Load("", nil)
	if err != nil {
		t.Fatal(err)
	}
	if !reflect.DeepEqual(cfg, Default()) {
		t.Fatalf("got %+v, want defaults", cfg)
	}
}

func TestLoadFileThenEnv(t *testing.T) {
	path := filepath.Join(t.TempDir(), "config.toml")
	const file = `
[galaxy]
name = "The Orion Front"
registration = "invite"

[war]
turn_hours = 10
`
	if err := os.WriteFile(path, []byte(file), 0o600); err != nil {
		t.Fatal(err)
	}

	cfg, err := Load(path, []string{
		"LIBRETROOPERS_WAR_TURN_HOURS=2.5",
		"LIBRETROOPERS_WAR_WAR_SPEED=1.5",
		"LIBRETROOPERS_TURN_URLS=turn:a:3478, turn:b:3478",
		"UNRELATED=1",
	})
	if err != nil {
		t.Fatal(err)
	}
	if cfg.Galaxy.Name != "The Orion Front" || cfg.Galaxy.Registration != RegistrationInvite {
		t.Errorf("file values not applied: %+v", cfg.Galaxy)
	}
	if cfg.War.TurnHours != 2.5 {
		t.Errorf("env should override file: turn_hours = %v", cfg.War.TurnHours)
	}
	if cfg.War.WarSpeed != 1.5 {
		t.Errorf("war_speed = %v", cfg.War.WarSpeed)
	}
	if want := []string{"turn:a:3478", "turn:b:3478"}; !reflect.DeepEqual(cfg.TURN.URLs, want) {
		t.Errorf("turn urls = %q, want %q", cfg.TURN.URLs, want)
	}
	if cfg.Server.Listen != ":8080" {
		t.Errorf("unset keys should keep defaults: listen = %q", cfg.Server.Listen)
	}
}

func TestLoadRejectsUnknownKeys(t *testing.T) {
	path := filepath.Join(t.TempDir(), "config.toml")
	if err := os.WriteFile(path, []byte("[war]\ntick_minuts = 5\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	_, err := Load(path, nil)
	if err == nil || !strings.Contains(err.Error(), "tick_minuts") {
		t.Fatalf("want unknown key error, got %v", err)
	}
}

func TestValidate(t *testing.T) {
	cfg := Default()
	cfg.Database.Driver = "postgres"
	cfg.Galaxy.Registration = "anyone"
	cfg.War.TurnHours = 0
	err := cfg.Validate()
	if err == nil {
		t.Fatal("want error")
	}
	for _, want := range []string{"database.driver", "galaxy.registration", "war.turn_hours"} {
		if !strings.Contains(err.Error(), want) {
			t.Errorf("error %q does not mention %s", err, want)
		}
	}
}

func TestBadEnvValue(t *testing.T) {
	_, err := Load("", []string{"LIBRETROOPERS_WAR_TURN_HOURS=soon"})
	if err == nil || !strings.Contains(err.Error(), "LIBRETROOPERS_WAR_TURN_HOURS") {
		t.Fatalf("want error naming the variable, got %v", err)
	}
}

func TestRemovedKeysWarn(t *testing.T) {
	path := filepath.Join(t.TempDir(), "config.toml")
	if err := os.WriteFile(path, []byte("[war]\ntick_minutes = 5\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	cfg, warnings, err := LoadWithWarnings(path, []string{"LIBRETROOPERS_WAR_TICK_MINUTES=5"})
	if err != nil {
		t.Fatal(err)
	}
	if cfg.War.TurnHours != 12 || len(warnings) != 2 || !strings.Contains(warnings[0], "turn_hours") {
		t.Errorf("turn hours %v, warnings %q", cfg.War.TurnHours, warnings)
	}
}
