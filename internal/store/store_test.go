package store

import (
	"context"
	"database/sql"
	"errors"
	"io/fs"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/pressly/goose/v3"

	"github.com/wet-hands/libretroopers-server/internal/config"
	"github.com/wet-hands/libretroopers-server/internal/store/db"
)

func openTest(t *testing.T) (*Store, string) {
	t.Helper()
	dir := t.TempDir()
	path := filepath.Join(dir, "nested", "galaxy.db")
	s, err := Open(context.Background(), config.Database{Driver: config.DriverSQLite, DSN: path})
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = s.Close() })
	return s, dir
}

func TestMigrateIsIdempotent(t *testing.T) {
	ctx := context.Background()
	s, _ := openTest(t)

	n, err := s.Migrate(ctx)
	if err != nil {
		t.Fatal(err)
	}
	if n == 0 {
		t.Fatal("first migrate applied nothing")
	}
	if n, err = s.Migrate(ctx); err != nil || n != 0 {
		t.Fatalf("second migrate: applied %d, err %v", n, err)
	}

	state, err := s.GetWarState(ctx)
	if err != nil {
		t.Fatal(err)
	}
	if state.Tick != 0 || state.Paused {
		t.Errorf("unexpected initial war state %+v", state)
	}
}

func TestMigrateRefusesNewerDatabase(t *testing.T) {
	ctx := context.Background()
	s, _ := openTest(t)
	if _, err := s.Migrate(ctx); err != nil {
		t.Fatal(err)
	}
	if _, err := s.DB.ExecContext(ctx,
		"INSERT INTO goose_db_version (version_id, is_applied) VALUES (99999, 1)"); err != nil {
		t.Fatal(err)
	}
	_, err := s.Migrate(ctx)
	if err == nil || !strings.Contains(err.Error(), "upgrade the server") {
		t.Fatalf("want refusal, got %v", err)
	}
}

// addGM creates a GM account with the ID.
func addGM(ctx context.Context, q *db.Queries, id string) error {
	if err := q.CreatePlayer(ctx, db.CreatePlayerParams{ID: id, Name: "GM " + id, Status: "active", TrustLevel: 1, CreatedAt: time.Now().UTC()}); err != nil {
		return err
	}
	gm, err := q.GetBuiltinRole(ctx, "gamemaster")
	if err != nil {
		return err
	}
	return q.GivePlayerRole(ctx, db.GivePlayerRoleParams{PlayerID: id, RoleID: gm.ID, GivenBy: "cli", GivenAt: time.Now().UTC()})
}

func TestCreatePlayerAndAudit(t *testing.T) {
	ctx := context.Background()
	s, _ := openTest(t)
	if _, err := s.Migrate(ctx); err != nil {
		t.Fatal(err)
	}

	err := s.InTx(ctx, func(q *db.Queries) error {
		if err := addGM(ctx, q, "fp_abc"); err != nil {
			return err
		}
		return q.InsertAudit(ctx, db.InsertAuditParams{Actor: "cli", Action: "gm.add", Details: `{"player":"fp_abc"}`})
	})
	if err != nil {
		t.Fatal(err)
	}

	p, err := s.GetPlayer(ctx, "fp_abc")
	if err != nil {
		t.Fatal(err)
	}
	if p.Name != "GM fp_abc" {
		t.Errorf("name = %q", p.Name)
	}
	held, err := s.ListPlayerRoles(ctx, "fp_abc")
	if err != nil || len(held) != 1 {
		t.Errorf("roles = %v, %v", held, err)
	}
	entries, err := s.ListAudit(ctx, 10)
	if err != nil {
		t.Fatal(err)
	}
	if len(entries) != 1 || entries[0].Action != "gm.add" {
		t.Errorf("audit = %+v", entries)
	}
}

// TestAccountsMigration checks that accounts from before accounts had
// IDs of their own keep their key and can be deleted.
func TestAccountsMigration(t *testing.T) {
	ctx := context.Background()
	s, _ := openTest(t)
	sub, err := fs.Sub(migrations, "migrations")
	if err != nil {
		t.Fatal(err)
	}
	p, err := goose.NewProvider(s.dialect, s.DB, sub)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := p.UpTo(ctx, 3); err != nil {
		t.Fatal(err)
	}
	for _, stmt := range []string{
		`INSERT INTO players (fingerprint, public_key, name, role, status) VALUES ('fp_old', x'0102', 'Old', 'player', 'active')`,
		`INSERT INTO player_progress (fingerprint) VALUES ('fp_old')`,
		`INSERT INTO players (fingerprint, name, role, status) VALUES ('console', 'Server console', 'gm', 'active')`,
		`INSERT INTO bans (fingerprint, category, reason, source) VALUES ('fp_old', 'other', '', 'local')`,
	} {
		if _, err := s.DB.ExecContext(ctx, stmt); err != nil {
			t.Fatalf("%s: %v", stmt, err)
		}
	}
	if _, err := s.Migrate(ctx); err != nil {
		t.Fatal(err)
	}

	keys, err := s.ListPlayerKeys(ctx, "fp_old")
	if err != nil {
		t.Fatal(err)
	}
	if len(keys) != 1 || keys[0].Fingerprint != "fp_old" || string(keys[0].PublicKey) != "\x01\x02" {
		t.Fatalf("keys = %+v", keys)
	}
	if keys, _ := s.ListPlayerKeys(ctx, "console"); len(keys) != 0 {
		t.Errorf("console got keys %+v", keys)
	}
	if _, err := s.ActiveBan(ctx, db.ActiveBanParams{Subjects: []string{"fp_old"}, Now: sql.NullTime{Time: time.Now(), Valid: true}}); err != nil {
		t.Errorf("ban lost: %v", err)
	}
	if n, err := s.DeletePlayer(ctx, "fp_old"); err != nil || n != 1 {
		t.Fatalf("delete: %d, %v", n, err)
	}
	if keys, _ := s.ListPlayerKeys(ctx, "fp_old"); len(keys) != 0 {
		t.Errorf("keys survived the account: %+v", keys)
	}
}

func TestRolesMigration(t *testing.T) {
	ctx := context.Background()
	s, _ := openTest(t)
	sub, err := fs.Sub(migrations, "migrations")
	if err != nil {
		t.Fatal(err)
	}
	p, err := goose.NewProvider(s.dialect, s.DB, sub)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := p.UpTo(ctx, 5); err != nil {
		t.Fatal(err)
	}
	for _, stmt := range []string{
		`INSERT INTO players (id, name, role, status) VALUES ('gm1', 'Old GM', 'gm', 'active')`,
		`INSERT INTO players (id, name, role, status) VALUES ('p1', 'Player', 'player', 'active')`,
		`INSERT INTO players (id, name, role, status) VALUES ('console', 'Server console', 'gm', 'active')`,
	} {
		if _, err := s.DB.ExecContext(ctx, stmt); err != nil {
			t.Fatalf("%s: %v", stmt, err)
		}
	}
	if _, err := s.Migrate(ctx); err != nil {
		t.Fatal(err)
	}
	gm, err := s.GetBuiltinRole(ctx, "gamemaster")
	if err != nil || gm.Name != "Gamemaster" || gm.Permissions != `["administrator"]` {
		t.Fatalf("Gamemaster = %+v, %v", gm, err)
	}
	held, err := s.ListAllPlayerRoles(ctx)
	if err != nil {
		t.Fatal(err)
	}
	if len(held) != 1 || held[0].PlayerID != "gm1" || held[0].RoleID != gm.ID || held[0].ExpiresAt.Valid {
		t.Fatalf("held roles = %+v", held)
	}
	// Going back down puts the GM flag back.
	if _, err := p.DownTo(ctx, 5); err != nil {
		t.Fatal(err)
	}
	var role string
	if err := s.DB.QueryRowContext(ctx, `SELECT role FROM players WHERE id = 'gm1'`).Scan(&role); err != nil || role != "gm" {
		t.Errorf("after going down, gm1 is %q (%v)", role, err)
	}
}

// TestAISignInMigration checks that tokens made before sign-ins keep
// working, and that going back down keeps them but drops sign-ins.
func TestAISignInMigration(t *testing.T) {
	ctx := context.Background()
	s, _ := openTest(t)
	sub, err := fs.Sub(migrations, "migrations")
	if err != nil {
		t.Fatal(err)
	}
	p, err := goose.NewProvider(s.dialect, s.DB, sub)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := p.UpTo(ctx, 8); err != nil {
		t.Fatal(err)
	}
	for _, stmt := range []string{
		`INSERT INTO players (id, name, status) VALUES ('p1', 'Player', 'active')`,
		`INSERT INTO ai_tokens (id, player_id, name, token_hash, created_at) VALUES ('t1', 'p1', 'Old', x'01', CURRENT_TIMESTAMP)`,
	} {
		if _, err := s.DB.ExecContext(ctx, stmt); err != nil {
			t.Fatalf("%s: %v", stmt, err)
		}
	}
	if _, err := s.Migrate(ctx); err != nil {
		t.Fatal(err)
	}
	now := sql.NullTime{Time: time.Now(), Valid: true}
	old, err := s.GetAIToken(ctx, db.GetAITokenParams{TokenHash: []byte{1}, Now: now})
	if err != nil || old.ID != "t1" || old.ClientID.Valid {
		t.Fatalf("old token = %+v, %v", old, err)
	}
	if err := s.CreateAIClient(ctx, db.CreateAIClientParams{ID: "c1", Name: "Assistant", RedirectUris: `["https://example.net/cb"]`, CreatedAt: time.Now()}); err != nil {
		t.Fatal(err)
	}
	if err := s.CreateAIToken(ctx, db.CreateAITokenParams{
		ID: "t2", PlayerID: "p1", Name: "Assistant", Scope: "read", TokenHash: []byte{2}, CreatedAt: time.Now(),
		ClientID: sql.NullString{String: "c1", Valid: true}, RefreshHash: []byte{3}, RefreshExpiresAt: now,
	}); err != nil {
		t.Fatal(err)
	}
	// Two sign-ins can't share a refresh token.
	if err := s.CreateAIToken(ctx, db.CreateAITokenParams{
		ID: "t3", PlayerID: "p1", Name: "Assistant", Scope: "read", TokenHash: []byte{4}, CreatedAt: time.Now(),
		ClientID: sql.NullString{String: "c1", Valid: true}, RefreshHash: []byte{3},
	}); err == nil {
		t.Fatal("refresh hash reused")
	}

	if _, err := p.DownTo(ctx, 8); err != nil {
		t.Fatal(err)
	}
	var ids string
	if err := s.DB.QueryRowContext(ctx, `SELECT group_concat(id) FROM ai_tokens`).Scan(&ids); err != nil || ids != "t1" {
		t.Errorf("after going down, tokens are %q (%v)", ids, err)
	}
	if _, err := s.Migrate(ctx); err != nil {
		t.Fatalf("up again: %v", err)
	}
}

func TestAIPermissionsMigration(t *testing.T) {
	ctx := context.Background()
	s, _ := openTest(t)
	sub, err := fs.Sub(migrations, "migrations")
	if err != nil {
		t.Fatal(err)
	}
	p, err := goose.NewProvider(s.dialect, s.DB, sub)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := p.UpTo(ctx, 9); err != nil {
		t.Fatal(err)
	}
	for _, stmt := range []string{
		`INSERT INTO players (id, name, status) VALUES ('p1', 'Player', 'active')`,
		`INSERT INTO ai_tokens (id, player_id, name, scope, token_hash, created_at) VALUES ('t1', 'p1', 'Old', 'read', x'01', CURRENT_TIMESTAMP)`,
	} {
		if _, err := s.DB.ExecContext(ctx, stmt); err != nil {
			t.Fatalf("%s: %v", stmt, err)
		}
	}
	if _, err := p.UpTo(ctx, 10); err != nil {
		t.Fatal(err)
	}
	scan := func(query string) string {
		t.Helper()
		var out string
		if err := s.DB.QueryRowContext(ctx, query).Scan(&out); err != nil {
			t.Fatalf("%s: %v", query, err)
		}
		return out
	}
	if got := scan(`SELECT scope FROM ai_tokens WHERE id = 't1'`); got != "war_map:read account:read war:read galaxy:read news:read players:read audit:read" {
		t.Errorf("old token's scope = %q", got)
	}
	if got := scan(`SELECT permissions FROM roles WHERE builtin = 'everyone'`); !strings.Contains(got, `"ai_read_war_map","ai_read_account"`) {
		t.Errorf("Everyone = %s", got)
	}
	if got := scan(`SELECT permissions FROM roles WHERE builtin = 'gamemaster'`); strings.Contains(got, "ai_") {
		t.Errorf("Gamemaster = %s", got)
	}
	if _, err := s.DB.ExecContext(ctx, `UPDATE roles SET permissions = '["administrator","ai_read_audit","manage_ai"]' WHERE builtin = 'gamemaster'`); err != nil {
		t.Fatal(err)
	}

	if _, err := p.DownTo(ctx, 9); err != nil {
		t.Fatal(err)
	}
	if got := scan(`SELECT scope FROM ai_tokens WHERE id = 't1'`); got != "read" {
		t.Errorf("after going down, scope = %q", got)
	}
	if got := scan(`SELECT group_concat(permissions, ' ') FROM roles`); strings.Contains(got, "ai_") || !strings.Contains(got, "administrator") {
		t.Errorf("after going down, roles = %s", got)
	}
	if _, err := s.Migrate(ctx); err != nil {
		t.Fatalf("up again: %v", err)
	}
}

func TestInTxRollsBack(t *testing.T) {
	ctx := context.Background()
	s, _ := openTest(t)
	if _, err := s.Migrate(ctx); err != nil {
		t.Fatal(err)
	}
	boom := errors.New("boom")
	err := s.InTx(ctx, func(q *db.Queries) error {
		if err := addGM(ctx, q, "fp_rolled_back"); err != nil {
			return err
		}
		return boom
	})
	if !errors.Is(err, boom) {
		t.Fatalf("err = %v", err)
	}
	if _, err := s.GetPlayer(ctx, "fp_rolled_back"); !errors.Is(err, sql.ErrNoRows) {
		t.Fatalf("row survived rollback: %v", err)
	}
}

func TestBackup(t *testing.T) {
	ctx := context.Background()
	s, dir := openTest(t)
	if _, err := s.Migrate(ctx); err != nil {
		t.Fatal(err)
	}
	if err := addGM(ctx, s.Queries, "fp_backup"); err != nil {
		t.Fatal(err)
	}

	out := filepath.Join(dir, "backup.db")
	if err := s.Backup(ctx, out); err != nil {
		t.Fatal(err)
	}
	copyStore, err := Open(ctx, config.Database{Driver: config.DriverSQLite, DSN: out})
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = copyStore.Close() }()
	if _, err := copyStore.GetPlayer(ctx, "fp_backup"); err != nil {
		t.Fatalf("backup missing data: %v", err)
	}
}

func TestOpenRejectsUnknownDriver(t *testing.T) {
	_, err := Open(context.Background(), config.Database{Driver: "postgres", DSN: "x"})
	if err == nil {
		t.Fatal("want error")
	}
}

func TestWarTurnsMigration(t *testing.T) {
	ctx := context.Background()
	s, _ := openTest(t)
	sub, err := fs.Sub(migrations, "migrations")
	if err != nil {
		t.Fatal(err)
	}
	p, err := goose.NewProvider(s.dialect, s.DB, sub)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := p.UpTo(ctx, 11); err != nil {
		t.Fatal(err)
	}
	var status, rules string
	if err := s.DB.QueryRowContext(ctx, `SELECT status FROM war_state`).Scan(&status); err != nil || status != "preparing" {
		t.Errorf("status = %q, %v", status, err)
	}
	if err := s.DB.QueryRowContext(ctx, `SELECT rules FROM war_rules`).Scan(&rules); err != nil || rules != "{}" {
		t.Errorf("rules = %q, %v", rules, err)
	}
	if _, err := s.DB.ExecContext(ctx, `UPDATE war_state SET status = 'won'`); err == nil {
		t.Error("an unknown status was accepted")
	}
	if _, err := p.DownTo(ctx, 10); err != nil {
		t.Fatal(err)
	}
	if _, err := s.Migrate(ctx); err != nil {
		t.Fatalf("up again: %v", err)
	}
}

func TestTurnHoursMigration(t *testing.T) {
	ctx := context.Background()
	s, _ := openTest(t)
	sub, err := fs.Sub(migrations, "migrations")
	if err != nil {
		t.Fatal(err)
	}
	p, err := goose.NewProvider(s.dialect, s.DB, sub)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := p.UpTo(ctx, 11); err != nil {
		t.Fatal(err)
	}
	if _, err := s.DB.ExecContext(ctx, `INSERT INTO settings (key, value, updated_by, updated_at) VALUES ('war.tick_minutes', '90', 'gm', CURRENT_TIMESTAMP)`); err != nil {
		t.Fatal(err)
	}
	if _, err := p.UpTo(ctx, 12); err != nil {
		t.Fatal(err)
	}
	var key, value string
	if err := s.DB.QueryRowContext(ctx, `SELECT key, value FROM settings`).Scan(&key, &value); err != nil || key != "war.turn_hours" || value != "1.5" {
		t.Errorf("setting = %s %s, %v", key, value, err)
	}
	if _, err := p.DownTo(ctx, 11); err != nil {
		t.Fatal(err)
	}
	if err := s.DB.QueryRowContext(ctx, `SELECT key, value FROM settings`).Scan(&key, &value); err != nil || key != "war.tick_minutes" || value != "90" {
		t.Errorf("after going down = %s %s, %v", key, value, err)
	}
}
