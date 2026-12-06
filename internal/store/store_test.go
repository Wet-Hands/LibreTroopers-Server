package store

import (
	"context"
	"database/sql"
	"errors"
	"path/filepath"
	"strings"
	"testing"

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

func TestUpsertGMAndAudit(t *testing.T) {
	ctx := context.Background()
	s, _ := openTest(t)
	if _, err := s.Migrate(ctx); err != nil {
		t.Fatal(err)
	}

	err := s.InTx(ctx, func(q *db.Queries) error {
		if err := q.UpsertGM(ctx, "fp_abc"); err != nil {
			return err
		}
		return q.InsertAudit(ctx, db.InsertAuditParams{Actor: "cli", Action: "gm.add", Details: `{"fingerprint":"fp_abc"}`})
	})
	if err != nil {
		t.Fatal(err)
	}
	// Running it again must not fail on the existing row.
	if err := s.UpsertGM(ctx, "fp_abc"); err != nil {
		t.Fatal(err)
	}

	p, err := s.GetPlayer(ctx, "fp_abc")
	if err != nil {
		t.Fatal(err)
	}
	if p.Role != "gm" {
		t.Errorf("role = %q", p.Role)
	}
	entries, err := s.ListAudit(ctx, 10)
	if err != nil {
		t.Fatal(err)
	}
	if len(entries) != 1 || entries[0].Action != "gm.add" {
		t.Errorf("audit = %+v", entries)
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
		if err := q.UpsertGM(ctx, "fp_rolled_back"); err != nil {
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
	if err := s.UpsertGM(ctx, "fp_backup"); err != nil {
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
