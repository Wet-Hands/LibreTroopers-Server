// Package config loads the galaxy's TOML config file and applies
// environment variable overrides on top of it.
//
// Every key can be overridden with LIBRETROOPERS_<SECTION>_<KEY>, for
// example LIBRETROOPERS_DATABASE_DSN or LIBRETROOPERS_WAR_TURN_HOURS.
// List values are comma-separated.
package config

import (
	"errors"
	"fmt"
	"os"
	"reflect"
	"strconv"
	"strings"

	"github.com/BurntSushi/toml"
)

// EnvPrefix is the prefix for environment variable overrides.
const EnvPrefix = "LIBRETROOPERS"

// Registration modes. See the design doc, "Auth and registration".
const (
	RegistrationOpen     = "open"
	RegistrationInvite   = "invite"
	RegistrationApproval = "approval"
	RegistrationOIDC     = "oidc"
)

// Database drivers. Only SQLite is supported today; the driver field
// exists so that others can be added without changing the config format.
const (
	DriverSQLite = "sqlite"
)

// Config is the whole config file.
type Config struct {
	Galaxy   Galaxy   `toml:"galaxy"`
	Server   Server   `toml:"server"`
	War      War      `toml:"war"`
	Database Database `toml:"database"`
	Auth     Auth     `toml:"auth"`
	TURN     TURN     `toml:"turn"`
	Ruleset  Ruleset  `toml:"ruleset"`
}

// Galaxy describes the galaxy to players.
type Galaxy struct {
	Name         string `toml:"name"`
	PublicURL    string `toml:"public_url"`
	Registration string `toml:"registration"`
}

// Server holds process-level settings.
type Server struct {
	Listen  string `toml:"listen"`
	DataDir string `toml:"data_dir"`
	// TrustProxy makes the server take client IP addresses from the
	// X-Forwarded-For header. Enable it only behind a reverse proxy
	// (such as Caddy) that sets the header, or clients can forge it.
	TrustProxy bool `toml:"trust_proxy"`
}

// War holds the GM's pacing settings for the war simulation.
type War struct {
	// TurnHours is how long a turn lasts.
	TurnHours  float64 `toml:"turn_hours"`
	WarSpeed   float64 `toml:"war_speed"`
	MinPlayers int     `toml:"min_players"`
}

// Database selects and locates the database.
type Database struct {
	Driver string `toml:"driver"`
	DSN    string `toml:"dsn"`
}

// Auth configures logins and registration.
type Auth struct {
	// SessionHours is how long a login lasts.
	SessionHours int `toml:"session_hours"`
	// RegistrationsPerHour limits new accounts per IP address.
	RegistrationsPerHour int `toml:"registrations_per_hour"`
	// Passkeys lets players sign in with passkeys on the galaxy's
	// website. They need a domain name in galaxy.public_url, and https
	// unless it is localhost.
	Passkeys bool `toml:"passkeys"`
}

// TURN configures short-lived credentials for the GM's coturn server.
type TURN struct {
	URLs []string `toml:"urls"`
	// SharedSecretEnv names the environment variable holding the coturn
	// shared secret, so the secret itself never sits in the config file.
	SharedSecretEnv string `toml:"shared_secret_env"`
}

// Ruleset locates the ruleset the galaxy plays with.
type Ruleset struct {
	Path string `toml:"path"`
}

// Default returns the config used for any key the file leaves out.
func Default() Config {
	return Config{
		Galaxy: Galaxy{
			Name:         "Unnamed Galaxy",
			PublicURL:    "http://localhost:8080",
			Registration: RegistrationApproval,
		},
		Server: Server{
			Listen:  ":8080",
			DataDir: "data",
		},
		War: War{
			TurnHours:  12,
			WarSpeed:   1.0,
			MinPlayers: 20,
		},
		Database: Database{
			Driver: DriverSQLite,
			DSN:    "data/galaxy.db",
		},
		Auth: Auth{
			SessionHours:         24,
			RegistrationsPerHour: 5,
		},
		TURN: TURN{
			SharedSecretEnv: "TURN_SECRET",
		},
		Ruleset: Ruleset{
			Path: "rulesets/example",
		},
	}
}

// Load reads the config file at path (if path is not empty), applies
// environment overrides from environ (as os.Environ returns), and
// validates the result.
func Load(path string, environ []string) (Config, error) {
	cfg, _, err := LoadWithWarnings(path, environ)
	return cfg, err
}

// removed are keys older versions read, and why they are ignored now.
var removed = map[string]string{
	"war.tick_minutes": "war.tick_minutes is no longer used: turns last war.turn_hours (12 by default)",
}

// LoadWithWarnings is Load that also reports keys it ignored because
// they were removed.
func LoadWithWarnings(path string, environ []string) (Config, []string, error) {
	cfg := Default()
	var warnings []string
	if path != "" {
		md, err := toml.DecodeFile(path, &cfg)
		if err != nil {
			return Config{}, nil, fmt.Errorf("read config %s: %w", path, err)
		}
		var unknown []string
		for _, k := range md.Undecoded() {
			if why, ok := removed[k.String()]; ok {
				warnings = append(warnings, fmt.Sprintf("config %s: %s", path, why))
				continue
			}
			unknown = append(unknown, k.String())
		}
		if len(unknown) > 0 {
			return Config{}, nil, fmt.Errorf("config %s: unknown keys: %v", path, unknown)
		}
	}
	for key, why := range removed {
		name := strings.ToUpper(EnvPrefix + "_" + strings.ReplaceAll(key, ".", "_"))
		for _, kv := range environ {
			if strings.HasPrefix(kv, name+"=") {
				warnings = append(warnings, name+": "+why)
			}
		}
	}
	if err := applyEnv(&cfg, environ); err != nil {
		return Config{}, nil, err
	}
	if err := cfg.Validate(); err != nil {
		return Config{}, nil, err
	}
	return cfg, warnings, nil
}

// Validate reports every invalid setting at once.
func (c Config) Validate() error {
	var errs []error
	if strings.TrimSpace(c.Galaxy.Name) == "" {
		errs = append(errs, errors.New("galaxy.name is empty"))
	}
	switch c.Galaxy.Registration {
	case RegistrationOpen, RegistrationInvite, RegistrationApproval, RegistrationOIDC:
	default:
		errs = append(errs, fmt.Errorf("galaxy.registration %q: want open, invite, approval or oidc", c.Galaxy.Registration))
	}
	if c.Server.Listen == "" {
		errs = append(errs, errors.New("server.listen is empty"))
	}
	if c.Server.DataDir == "" {
		errs = append(errs, errors.New("server.data_dir is empty"))
	}
	if c.War.TurnHours <= 0 {
		errs = append(errs, errors.New("war.turn_hours must be positive"))
	}
	if c.War.WarSpeed <= 0 {
		errs = append(errs, errors.New("war.war_speed must be positive"))
	}
	if c.War.MinPlayers <= 0 {
		errs = append(errs, errors.New("war.min_players must be positive"))
	}
	switch c.Database.Driver {
	case DriverSQLite:
	default:
		errs = append(errs, fmt.Errorf("database.driver %q: only %q is supported", c.Database.Driver, DriverSQLite))
	}
	if c.Database.DSN == "" {
		errs = append(errs, errors.New("database.dsn is empty"))
	}
	if c.Auth.SessionHours <= 0 {
		errs = append(errs, errors.New("auth.session_hours must be positive"))
	}
	if c.Auth.RegistrationsPerHour < 0 {
		errs = append(errs, errors.New("auth.registrations_per_hour must not be negative"))
	}
	if c.Ruleset.Path == "" {
		errs = append(errs, errors.New("ruleset.path is empty"))
	}
	return errors.Join(errs...)
}

// applyEnv walks the config's sections and sets any field that has a
// matching LIBRETROOPERS_<SECTION>_<KEY> variable.
func applyEnv(cfg *Config, environ []string) error {
	env := make(map[string]string, len(environ))
	for _, kv := range environ {
		if k, v, ok := strings.Cut(kv, "="); ok {
			env[k] = v
		}
	}

	root := reflect.ValueOf(cfg).Elem()
	for i := range root.NumField() {
		section := root.Type().Field(i).Tag.Get("toml")
		sv := root.Field(i)
		for j := range sv.NumField() {
			key := sv.Type().Field(j).Tag.Get("toml")
			name := strings.ToUpper(EnvPrefix + "_" + section + "_" + key)
			raw, ok := env[name]
			if !ok {
				continue
			}
			if err := setField(sv.Field(j), raw); err != nil {
				return fmt.Errorf("%s: %w", name, err)
			}
		}
	}
	return nil
}

func setField(f reflect.Value, raw string) error {
	switch f.Kind() {
	case reflect.String:
		f.SetString(raw)
	case reflect.Int:
		n, err := strconv.Atoi(raw)
		if err != nil {
			return err
		}
		f.SetInt(int64(n))
	case reflect.Float64:
		n, err := strconv.ParseFloat(raw, 64)
		if err != nil {
			return err
		}
		f.SetFloat(n)
	case reflect.Bool:
		b, err := strconv.ParseBool(raw)
		if err != nil {
			return err
		}
		f.SetBool(b)
	case reflect.Slice:
		if f.Type().Elem().Kind() != reflect.String {
			return fmt.Errorf("unsupported list type %s", f.Type())
		}
		var parts []string
		for p := range strings.SplitSeq(raw, ",") {
			if p = strings.TrimSpace(p); p != "" {
				parts = append(parts, p)
			}
		}
		f.Set(reflect.ValueOf(parts))
	default:
		return fmt.Errorf("unsupported type %s", f.Type())
	}
	return nil
}

// TURNSecret returns the coturn shared secret from the environment
// variable the config names, or "" if it is unset.
func (c Config) TURNSecret() string {
	if c.TURN.SharedSecretEnv == "" {
		return ""
	}
	return os.Getenv(c.TURN.SharedSecretEnv)
}
