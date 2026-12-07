package settings

import (
	"context"
	"encoding/json"
	"errors"
	"path/filepath"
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
