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
tick_minutes = 10
`
	if err := os.WriteFile(path, []byte(file), 0o600); err != nil {
		t.Fatal(err)
	}

	cfg, err := Load(path, []string{
		"LIBRETROOPERS_WAR_TICK_MINUTES=2",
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
	if cfg.War.TickMinutes != 2 {
		t.Errorf("env should override file: tick_minutes = %d", cfg.War.TickMinutes)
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
	cfg.War.TickMinutes = 0
	err := cfg.Validate()
	if err == nil {
		t.Fatal("want error")
	}
	for _, want := range []string{"database.driver", "galaxy.registration", "war.tick_minutes"} {
		if !strings.Contains(err.Error(), want) {
			t.Errorf("error %q does not mention %s", err, want)
		}
	}
}

func TestBadEnvValue(t *testing.T) {
	_, err := Load("", []string{"LIBRETROOPERS_WAR_TICK_MINUTES=soon"})
	if err == nil || !strings.Contains(err.Error(), "LIBRETROOPERS_WAR_TICK_MINUTES") {
		t.Fatalf("want error naming the variable, got %v", err)
	}
}
