package settings

import (
	"context"
	"encoding/json"
	"errors"
	"os"
	"path/filepath"
	"regexp"
	"slices"
	"testing"

	"github.com/wet-hands/libretroopers-server/internal/config"
	"github.com/wet-hands/libretroopers-server/internal/store"
)

func newStore(t *testing.T) *store.Store {
	t.Helper()
	st, err := store.Open(context.Background(), config.Database{Driver: config.DriverSQLite, DSN: filepath.Join(t.TempDir(), "galaxy.db")})
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = st.Close() })
	if _, err := st.Migrate(context.Background()); err != nil {
		t.Fatal(err)
	}
	return st
}

func TestSetResetAndReload(t *testing.T) {
	ctx := context.Background()
	st := newStore(t)
	base := config.Default()

	svc, warnings, err := New(ctx, st, base)
	if err != nil || len(warnings) > 0 {
		t.Fatal(err, warnings)
	}
	if err := svc.Set(ctx, "gm1", "galaxy.name", json.RawMessage(`"Orion Front"`)); err != nil {
		t.Fatal(err)
	}
	if err := svc.Set(ctx, "gm1", "auth.registrations_per_hour", json.RawMessage(`0`)); err != nil {
		t.Fatal(err)
	}
	if got := svc.Config().Galaxy.Name; got != "Orion Front" {
		t.Fatalf("name = %q", got)
	}

	// A new service (a restart) reads the overrides back.
	again, _, err := New(ctx, st, base)
	if err != nil {
		t.Fatal(err)
	}
	if got := again.Config(); got.Galaxy.Name != "Orion Front" || got.Auth.RegistrationsPerHour != 0 {
		t.Fatalf("after reload: %+v", got)
	}
	for _, s := range again.List() {
		if s.Key == "galaxy.name" && (!s.Overridden || s.ConfigValue != base.Galaxy.Name || s.UpdatedBy != "gm1") {
			t.Fatalf("galaxy.name listed as %+v", s)
		}
	}

	if err := again.Reset(ctx, "gm2", "galaxy.name"); err != nil {
		t.Fatal(err)
	}
	if got := again.Config().Galaxy.Name; got != base.Galaxy.Name {
		t.Fatalf("after reset: %q", got)
	}
	if got := again.Overridden(); len(got) != 1 || got[0] != "auth.registrations_per_hour" {
		t.Fatalf("overridden = %v", got)
	}

	entries, err := st.ListAudit(ctx, 10)
	if err != nil {
		t.Fatal(err)
	}
	if len(entries) != 3 || entries[0].Action != "setting.reset" || entries[0].Actor != "gm2" {
		t.Fatalf("audit = %+v", entries)
	}
}

func TestSetRejectsBadValues(t *testing.T) {
	ctx := context.Background()
	svc, _, err := New(ctx, newStore(t), config.Default())
	if err != nil {
		t.Fatal(err)
	}
	cases := map[string]string{
		"galaxy.registration":         `"closed"`,
		"auth.passkeys":               `"yes"`,
		"galaxy.name":                 `""`,
		"auth.session_hours":          `0`,
		"war.tick_minutes":            `1.5`,
		"war.war_speed":               `"fast"`,
		"auth.registrations_per_hour": `-1`,
	}
	for key, value := range cases {
		var invalid *InvalidError
		if err := svc.Set(ctx, "gm", key, json.RawMessage(value)); !errors.As(err, &invalid) {
			t.Errorf("%s = %s: err = %v, want InvalidError", key, value, err)
		}
	}
	if err := svc.Set(ctx, "gm", "server.listen", json.RawMessage(`":9000"`)); !errors.Is(err, ErrUnknownKey) {
		t.Errorf("server.listen: err = %v, want ErrUnknownKey", err)
	}
	if got := svc.Config(); got.Galaxy != config.Default().Galaxy {
		t.Fatalf("a rejected value changed the config: %+v", got.Galaxy)
	}
}

func TestBadStoredOverrideIsSkipped(t *testing.T) {
	ctx := context.Background()
	st := newStore(t)
	if _, err := st.DB.ExecContext(ctx, `INSERT INTO settings (key, value, updated_by, updated_at) VALUES ('galaxy.registration', '"carrier-pigeon"', 'gm', CURRENT_TIMESTAMP), ('war.war_speed', '2', 'gm', CURRENT_TIMESTAMP)`); err != nil {
		t.Fatal(err)
	}
	svc, warnings, err := New(ctx, st, config.Default())
	if err != nil {
		t.Fatal(err)
	}
	if len(warnings) != 1 {
		t.Fatalf("warnings = %v", warnings)
	}
	if got := svc.Config(); got.Galaxy.Registration != config.RegistrationApproval || got.War.WarSpeed != 2 {
		t.Fatalf("config = %+v", got)
	}
}

func TestSiteSettings(t *testing.T) {
	ctx := context.Background()
	st := newStore(t)
	svc, _, err := New(ctx, st, config.Default())
	if err != nil {
		t.Fatal(err)
	}
	site := svc.Site()
	if site["theme.dark.accent"] != "#4ea1ff" || site["terms.planet"] != (Term{"planet", "planets"}) || site["font.size"] != 15 || site["theme.scheme"] != "dark" {
		t.Fatalf("defaults = %v", site)
	}

	good := map[string]string{
		"theme.dark.accent":            `"#FFAA00"`,
		"terms.planet":                 `{"one": " world ", "other": "worlds"}`,
		"terms.war":                    `"campaign"`,
		"font.body":                    `"orbitron"`,
		"font.headings":                `"file:0123456789abcdef.woff2"`,
		"site.logo":                    `"0123456789abcdef.png"`,
		"site.footer_links":            `[{"label": "Discord", "url": "https://discord.gg/example"}, {"label": "Rules", "url": "/rules"}]`,
		"home.sections":                `["fronts", "control"]`,
		"format.locale":                `"en-GB"`,
		"theme.custom_css":             `"body { letter-spacing: 0.01em }"`,
		"font.sector_labels_uppercase": `false`,
	}
	for key, value := range good {
		if err := svc.Set(ctx, "gm", key, json.RawMessage(value)); err != nil {
			t.Errorf("%s = %s: %v", key, value, err)
		}
	}
	site = svc.Site()
	if site["theme.dark.accent"] != "#ffaa00" || site["terms.planet"] != (Term{"world", "worlds"}) || site["terms.war"] != "campaign" {
		t.Errorf("after set: %v %v %v", site["theme.dark.accent"], site["terms.planet"], site["terms.war"])
	}
	if got := svc.FilesInUse(); len(got) != 2 || !got["0123456789abcdef.png"] || !got["0123456789abcdef.woff2"] {
		t.Errorf("files in use = %v", got)
	}
	// Site settings don't touch the config.
	if svc.Config().Galaxy != config.Default().Galaxy {
		t.Error("a site setting changed the config")
	}

	// They survive a restart and list their default.
	again, warnings, err := New(ctx, st, config.Default())
	if err != nil || len(warnings) > 0 {
		t.Fatal(err, warnings)
	}
	if again.Site()["font.body"] != "orbitron" {
		t.Errorf("after reload: %v", again.Site()["font.body"])
	}
	for _, s := range again.List() {
		if s.Key == "terms.planet" && (!s.Overridden || s.ConfigValue != (Term{"planet", "planets"}) || s.Group != "Names") {
			t.Errorf("terms.planet listed as %+v", s)
		}
	}
	if err := again.Reset(ctx, "gm", "terms.planet"); err != nil || again.Site()["terms.planet"] != (Term{"planet", "planets"}) {
		t.Errorf("reset: %v %v", err, again.Site()["terms.planet"])
	}

	bad := map[string]string{
		"theme.dark.accent": `"blue"`,
		"theme.dark.text":   `""`,
		"terms.planet":      `{"one": "world", "other": ""}`,
		"terms.war":         `""`,
		"font.body":         `"comic-sans"`,
		"font.mono":         `"file:../../etc/passwd"`,
		"site.logo":         `"logo.svg"`,
		"site.footer_links": `[{"label": "Evil", "url": "javascript:alert(1)"}]`,
		"home.sections":     `["fronts", "fronts"]`,
		"format.locale":     `"english please"`,
		"font.size":         `40`,
		"home.join_text":    `""`,
	}
	for key, value := range bad {
		var invalid *InvalidError
		if err := svc.Set(ctx, "gm", key, json.RawMessage(value)); !errors.As(err, &invalid) {
			t.Errorf("%s = %s: err = %v, want InvalidError", key, value, err)
		}
	}
}

func TestEveryDefIsValid(t *testing.T) {
	seen := map[string]bool{}
	for _, d := range Defs {
		if seen[d.Key] {
			t.Errorf("%s is defined twice", d.Key)
		}
		seen[d.Key] = true
		if d.Group == "" || d.Label == "" {
			t.Errorf("%s has no group or label", d.Key)
		}
		if !d.Site() {
			continue
		}
		raw, err := json.Marshal(d.Default)
		if err != nil {
			t.Fatal(err)
		}
		if _, err := d.parse(raw); err != nil {
			t.Errorf("%s's default %s is invalid: %v", d.Key, raw, err)
		}
	}
}

// The website registers the bundled fonts; the server only knows their IDs.
func TestFontIDsMatchTheWebsite(t *testing.T) {
	src, err := os.ReadFile("../../web/src/lib/fonts.ts")
	if err != nil {
		t.Fatal(err)
	}
	var web []string
	for _, m := range regexp.MustCompile(`id: '([a-z0-9-]+)'`).FindAllStringSubmatch(string(src), -1) {
		web = append(web, m[1])
	}
	if !slices.Equal(web, FontIDs) {
		t.Errorf("fonts.ts has %v, FontIDs has %v", web, FontIDs)
	}
	stacks := regexp.MustCompile(`id: '([a-z0-9-]+)',[\s\S]*?stack: (?:"([^"]*)"|'([^']*)')`).FindAllStringSubmatch(string(src), -1)
	if len(stacks) != len(FontIDs) {
		t.Fatalf("found %d stacks in fonts.ts", len(stacks))
	}
	for _, m := range stacks {
		if stack := m[2] + m[3]; FontStacks[m[1]] != stack {
			t.Errorf("%s: fonts.ts stack %q, FontStacks %q", m[1], stack, FontStacks[m[1]])
		}
	}
}
