// Package settings lets GMs change some of the galaxy's config while it
// runs, and the look of its website, from the admin panel.
//
// There are two sorts of setting. Config settings come from the config
// file and LIBRETROOPERS_* environment variables; a GM can override the
// ones listed in Defs. Site settings (the website's theme, fonts and
// names) only exist here, with a built-in default. Overrides of both are
// stored in the database and win until a GM resets them. Keys that shape
// the process itself (listen address, data folder, database, public URL,
// proxy trust) can only be set in the config, because changing them
// needs a restart anyway.
package settings

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"math"
	"regexp"
	"slices"
	"sync"
	"sync/atomic"
	"time"

	"github.com/wet-hands/libretroopers-server/internal/config"
	"github.com/wet-hands/libretroopers-server/internal/store"
	"github.com/wet-hands/libretroopers-server/internal/store/db"
)

// Kinds of setting value.
const (
	KindString = "string"
	KindInt    = "integer"
	KindNumber = "number"
	KindEnum   = "enum"
	KindBool   = "boolean"
	KindColor  = "color" // "#rrggbb"; "" means automatic when Optional
	KindFont   = "font"  // a FontIDs entry, or FilePrefix and an uploaded file
	KindImage  = "image" // "" or an uploaded file's name
	KindTerm   = "term"  // a Term: a name's singular and plural
	KindList   = "list"  // some of Options, in the order chosen
	KindLinks  = "links" // up to Max Links
	KindText   = "text"  // text that may span lines, up to Max characters
)

// Def describes one setting a GM can change.
type Def struct {
	Key   string
	Group string
	Label string
	Help  string
	Kind  string
	// Options lists the allowed values of an enum or list setting.
	Options []string
	// Min and Max bound numeric settings, the length of strings and text,
	// and how many links a links setting holds.
	Min, Max float64
	// Optional lets a color or font be "": automatic.
	Optional bool
	// Pattern, if set, is what a string must match (when not empty).
	Pattern *regexp.Regexp
	// Default is a site setting's value until a GM changes it. Config
	// settings have none: the config gives their value.
	Default any

	get func(*config.Config) any
	set func(*config.Config, any)
}

// Site reports whether d is a site setting rather than a config one.
func (d Def) Site() bool { return d.get == nil }

// Defs are the settings a GM can change, in the order the panel shows them.
var Defs = append(configDefs, siteDefs...)

var configDefs = []Def{
	{
		Key: "galaxy.name", Group: "Galaxy", Label: "Galaxy name", Kind: KindString, Min: 1, Max: 64,
		Help: "Shown to players in the launcher and on the war map.",
		get:  func(c *config.Config) any { return c.Galaxy.Name },
		set:  func(c *config.Config, v any) { c.Galaxy.Name = v.(string) },
	},
	{
		Key: "galaxy.registration", Group: "Galaxy", Label: "Registration", Kind: KindEnum,
		Options: []string{config.RegistrationOpen, config.RegistrationInvite, config.RegistrationApproval, config.RegistrationOIDC},
		Help:    "open: anyone can join. invite: new players need a code. approval: a GM approves each new player. oidc: new players sign up with a sign-in provider.",
		get:     func(c *config.Config) any { return c.Galaxy.Registration },
		set:     func(c *config.Config, v any) { c.Galaxy.Registration = v.(string) },
	},
	{
		Key: "auth.registrations_per_hour", Group: "Sign-in", Label: "New accounts per hour per address", Kind: KindInt, Min: 0, Max: 1000,
		Help: "Limits how many accounts one IP address can create in an hour. 0 closes registration.",
		get:  func(c *config.Config) any { return c.Auth.RegistrationsPerHour },
		set:  func(c *config.Config, v any) { c.Auth.RegistrationsPerHour = v.(int) },
	},
	{
		Key: "auth.passkeys", Group: "Sign-in", Label: "Passkeys", Kind: KindBool,
		Help: "Players can sign in with passkeys on the galaxy's website. Needs a domain name in the public URL, and https.",
		get:  func(c *config.Config) any { return c.Auth.Passkeys },
		set:  func(c *config.Config, v any) { c.Auth.Passkeys = v.(bool) },
	},
	{
		Key: "auth.session_hours", Group: "Sign-in", Label: "Login lasts (hours)", Kind: KindInt, Min: 1, Max: 24 * 90,
		Help: "How long a login stays valid. Applies to new logins.",
		get:  func(c *config.Config) any { return c.Auth.SessionHours },
		set:  func(c *config.Config, v any) { c.Auth.SessionHours = v.(int) },
	},
	{
		Key: "war.turn_hours", Group: "War", Label: "Hours per turn", Kind: KindNumber, Min: 0.05, Max: 24 * 7,
		Help: "How long a turn lasts: the war moves on at the end of each. 0.5 is half an hour.",
		get:  func(c *config.Config) any { return c.War.TurnHours },
		set:  func(c *config.Config, v any) { c.War.TurnHours = v.(float64) },
	},
	{
		Key: "war.war_speed", Group: "War", Label: "War speed", Kind: KindNumber, Min: 0.01, Max: 100,
		Help: "Multiplies how fast liberation changes. 1 is normal.",
		get:  func(c *config.Config) any { return c.War.WarSpeed },
		set:  func(c *config.Config, v any) { c.War.WarSpeed = v.(float64) },
	},
	{
		Key: "war.min_players", Group: "War", Label: "Expected players", Kind: KindInt, Min: 1, Max: 1000000,
		Help: "The player count the war's pacing is tuned for; fewer players don't slow liberation below this.",
		get:  func(c *config.Config) any { return c.War.MinPlayers },
		set:  func(c *config.Config, v any) { c.War.MinPlayers = v.(int) },
	},
}

// DefFor returns the definition of key.
func DefFor(key string) (Def, bool) {
	for _, d := range Defs {
		if d.Key == key {
			return d, true
		}
	}
	return Def{}, false
}

// ErrUnknownKey means the key is not a setting GMs can change.
var ErrUnknownKey = errors.New("unknown setting")

// InvalidError is a value a setting can't take.
type InvalidError struct {
	Key    string
	Reason string
}

func (e *InvalidError) Error() string { return e.Key + ": " + e.Reason }

// Setting is one setting's current state.
type Setting struct {
	Def
	// Value is what the galaxy uses now.
	Value any
	// ConfigValue comes from config.toml and the environment.
	ConfigValue any
	// Overridden is true when a GM set Value in the admin panel.
	Overridden bool
	UpdatedBy  string
	UpdatedAt  time.Time
}

type override struct {
	raw       json.RawMessage
	updatedBy string
	updatedAt time.Time
}

// Service holds the galaxy's live config: the config file and
// environment, with the GM's overrides on top.
type Service struct {
	store *store.Store
	base  config.Config
	now   func() time.Time

	mu        sync.Mutex // serializes changes
	overrides map[string]override
	cur       atomic.Pointer[config.Config]
	// site holds every site setting's current value.
	site atomic.Pointer[map[string]any]
}

// New loads the stored overrides on top of base. An override that is no
// longer valid (for example, a setting a newer version removed) is
// skipped and reported in warnings rather than stopping the server.
func New(ctx context.Context, st *store.Store, base config.Config) (svc *Service, warnings []string, err error) {
	s := &Service{store: st, base: base, now: func() time.Time { return time.Now().UTC() }, overrides: map[string]override{}}
	rows, err := st.ListSettings(ctx)
	if err != nil {
		return nil, nil, fmt.Errorf("read settings: %w", err)
	}
	for _, r := range rows {
		o := override{raw: json.RawMessage(r.Value), updatedBy: r.UpdatedBy, updatedAt: r.UpdatedAt}
		trial := map[string]override{}
		for k, v := range s.overrides {
			trial[k] = v
		}
		trial[r.Key] = o
		if _, err := build(base, trial); err != nil {
			warnings = append(warnings, fmt.Sprintf("ignoring stored setting %s: %v", r.Key, err))
			continue
		}
		s.overrides[r.Key] = o
	}
	cfg, err := build(base, s.overrides)
	if err != nil {
		return nil, nil, err // unreachable: every override was checked above
	}
	s.cur.Store(&cfg)
	s.storeSite()
	return s, warnings, nil
}

// Static returns a Service that always answers cfg, for tests and
// commands that don't change settings.
func Static(cfg config.Config) *Service {
	s := &Service{base: cfg, overrides: map[string]override{}, now: time.Now}
	s.cur.Store(&cfg)
	s.storeSite()
	return s
}

// Site returns every site setting's current value by key. Treat it as
// read-only.
func (s *Service) Site() map[string]any {
	return *s.site.Load()
}

// storeSite works out the site settings' values from the overrides,
// which have all been checked.
func (s *Service) storeSite() {
	site := make(map[string]any, len(siteDefs))
	for _, d := range siteDefs {
		site[d.Key] = d.Default
		if o, ok := s.overrides[d.Key]; ok {
			if v, err := d.parse(o.raw); err == nil {
				site[d.Key] = v
			}
		}
	}
	s.site.Store(&site)
}

// current is d's value now.
func (s *Service) current(d Def) any {
	if d.Site() {
		return s.Site()[d.Key]
	}
	return d.get(s.cur.Load())
}

// Config returns the live config.
func (s *Service) Config() config.Config {
	return *s.cur.Load()
}

// Overridden returns the keys a GM has overridden.
func (s *Service) Overridden() []string {
	s.mu.Lock()
	defer s.mu.Unlock()
	keys := make([]string, 0, len(s.overrides))
	for k := range s.overrides {
		keys = append(keys, k)
	}
	slices.Sort(keys)
	return keys
}

// List returns every setting GMs can change.
func (s *Service) List() []Setting {
	s.mu.Lock()
	defer s.mu.Unlock()
	base := s.base
	out := make([]Setting, len(Defs))
	for i, d := range Defs {
		o, ok := s.overrides[d.Key]
		out[i] = Setting{Def: d, Value: s.current(d), Overridden: ok, UpdatedBy: o.updatedBy, UpdatedAt: o.updatedAt}
		if d.Site() {
			out[i].ConfigValue = d.Default
		} else {
			out[i].ConfigValue = d.get(&base)
		}
	}
	return out
}

// Set overrides key with value (JSON), records who did it, and makes it
// live immediately.
func (s *Service) Set(ctx context.Context, actor, key string, value json.RawMessage) error {
	if _, ok := DefFor(key); !ok {
		return ErrUnknownKey
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	now := s.now()
	trial := make(map[string]override, len(s.overrides)+1)
	for k, v := range s.overrides {
		trial[k] = v
	}
	trial[key] = override{raw: value, updatedBy: actor, updatedAt: now}
	cfg, err := build(s.base, trial)
	if err != nil {
		return err
	}
	d, _ := DefFor(key)
	var after any
	if d.Site() {
		after, _ = d.parse(value) // build checked it
	} else {
		after = d.get(&cfg)
	}
	canonical, err := json.Marshal(after)
	if err != nil {
		return err
	}
	prev := s.current(d)
	err = s.store.InTx(ctx, func(q *db.Queries) error {
		if err := q.UpsertSetting(ctx, db.UpsertSettingParams{Key: key, Value: string(canonical), UpdatedBy: actor, UpdatedAt: now}); err != nil {
			return err
		}
		return audit(ctx, q, actor, "setting.set", map[string]any{"key": key, "before": prev, "after": after})
	})
	if err != nil {
		return err
	}
	trial[key] = override{raw: canonical, updatedBy: actor, updatedAt: now}
	s.overrides = trial
	s.cur.Store(&cfg)
	s.storeSite()
	return nil
}

// Reset removes a GM's override, returning key to the config's value.
func (s *Service) Reset(ctx context.Context, actor, key string) error {
	d, ok := DefFor(key)
	if !ok {
		return ErrUnknownKey
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	if _, ok := s.overrides[key]; !ok {
		return nil
	}
	trial := make(map[string]override, len(s.overrides))
	for k, v := range s.overrides {
		if k != key {
			trial[k] = v
		}
	}
	cfg, err := build(s.base, trial)
	if err != nil {
		return err
	}
	prev := s.current(d)
	after := d.Default
	if !d.Site() {
		after = d.get(&cfg)
	}
	err = s.store.InTx(ctx, func(q *db.Queries) error {
		if err := q.DeleteSetting(ctx, key); err != nil {
			return err
		}
		return audit(ctx, q, actor, "setting.reset", map[string]any{"key": key, "before": prev, "after": after})
	})
	if err != nil {
		return err
	}
	s.overrides = trial
	s.cur.Store(&cfg)
	s.storeSite()
	return nil
}

// build applies overrides to base and validates the result.
func build(base config.Config, overrides map[string]override) (config.Config, error) {
	cfg := base
	for key, o := range overrides {
		d, ok := DefFor(key)
		if !ok {
			return config.Config{}, ErrUnknownKey
		}
		v, err := d.parse(o.raw)
		if err != nil {
			return config.Config{}, &InvalidError{Key: key, Reason: err.Error()}
		}
		if !d.Site() {
			d.set(&cfg, v)
		}
	}
	if err := cfg.Validate(); err != nil {
		return config.Config{}, &InvalidError{Key: "config", Reason: err.Error()}
	}
	return cfg, nil
}

// parse checks a JSON value against the definition.
func (d Def) parse(raw json.RawMessage) (any, error) {
	switch d.Kind {
	case KindString, KindEnum:
		var v string
		if err := json.Unmarshal(raw, &v); err != nil {
			return nil, errors.New("want a string")
		}
		if d.Kind == KindEnum {
			if !slices.Contains(d.Options, v) {
				return nil, fmt.Errorf("want one of %v", d.Options)
			}
			return v, nil
		}
		n := len([]rune(v))
		if float64(n) < d.Min || float64(n) > d.Max {
			return nil, fmt.Errorf("want %g to %g characters", d.Min, d.Max)
		}
		if d.Pattern != nil && v != "" && !d.Pattern.MatchString(v) {
			return nil, errors.New("not in the expected format")
		}
		return v, nil
	case KindBool:
		var b bool
		if err := json.Unmarshal(raw, &b); err != nil {
			return nil, errors.New("want true or false")
		}
		return b, nil
	case KindInt:
		var f float64
		if err := json.Unmarshal(raw, &f); err != nil || f != math.Trunc(f) {
			return nil, errors.New("want a whole number")
		}
		if f < d.Min || f > d.Max {
			return nil, fmt.Errorf("want %g to %g", d.Min, d.Max)
		}
		return int(f), nil
	case KindNumber:
		var f float64
		if err := json.Unmarshal(raw, &f); err != nil || math.IsNaN(f) || math.IsInf(f, 0) {
			return nil, errors.New("want a number")
		}
		if f < d.Min || f > d.Max {
			return nil, fmt.Errorf("want %g to %g", d.Min, d.Max)
		}
		return f, nil
	}
	return d.parseSite(raw)
}

func audit(ctx context.Context, q *db.Queries, actor, action string, details map[string]any) error {
	raw, err := json.Marshal(details)
	if err != nil {
		return err
	}
	return q.InsertAudit(ctx, db.InsertAuditParams{Actor: actor, Action: action, Details: string(raw)})
}
