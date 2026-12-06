package main

import (
	"context"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"log/slog"
	"net/http"
	"os"
	"os/signal"
	"path/filepath"
	"syscall"
	"time"

	"github.com/wet-hands/libretroopers-server/internal/api"
	"github.com/wet-hands/libretroopers-server/internal/auth"
	"github.com/wet-hands/libretroopers-server/internal/ruleset"
	"github.com/wet-hands/libretroopers-server/internal/serverkey"
	"github.com/wet-hands/libretroopers-server/internal/store"
	"github.com/wet-hands/libretroopers-server/internal/war"
	"github.com/wet-hands/libretroopers-server/web"
)

func cmdServe(args []string) error {
	c := newCommon("serve")
	if err := c.parse(args); err != nil {
		return err
	}

	log := slog.New(slog.NewJSONHandler(os.Stderr, nil))
	slog.SetDefault(log)

	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	defer stop()

	key, created, err := serverkey.LoadOrCreate(c.cfg.Server.DataDir)
	if err != nil {
		return err
	}
	if created {
		log.Warn("generated a new server key: back it up, losing it makes every player see a changed-key warning",
			"path", filepath.Join(c.cfg.Server.DataDir, serverkey.FileName))
	}

	rs, err := c.loadRuleset()
	if err != nil {
		return err
	}

	st, err := store.Open(ctx, c.cfg.Database)
	if err != nil {
		return err
	}
	defer func() { _ = st.Close() }()
	applied, err := st.Migrate(ctx)
	if err != nil {
		return err
	}
	if applied > 0 {
		log.Info("applied database migrations", "count", applied)
	}

	warSvc := war.New(st, rs)
	loaded, err := warSvc.LoadRuleset(ctx)
	if err != nil {
		return fmt.Errorf("load ruleset into the galaxy: %w", err)
	}
	switch {
	case loaded.FirstLoad:
		log.Info("galaxy created from ruleset", "ruleset", rs.Info.ID, "version", rs.Info.Version, "planets", len(rs.Planets))
	case loaded.Changed:
		log.Info("ruleset changed", "from", loaded.PreviousVersion, "to", rs.Info.Version, "retired_planets", loaded.Retired)
	}

	authSvc := auth.New(st, c.cfg, key.PublicString())
	go authSvc.RunJanitor(ctx, 10*time.Minute, log)

	handler := api.NewHandler(api.Deps{
		Config:  c.cfg,
		Key:     key,
		Store:   st,
		Auth:    authSvc,
		War:     warSvc,
		Version: version,
		Log:     log,
		Web:     web.Handler(),
	})
	srv := &http.Server{
		Addr:              c.cfg.Server.Listen,
		Handler:           handler,
		ReadHeaderTimeout: 10 * time.Second,
		ReadTimeout:       30 * time.Second,
		IdleTimeout:       2 * time.Minute,
	}

	errc := make(chan error, 1)
	go func() {
		log.Info("serving",
			"galaxy", c.cfg.Galaxy.Name,
			"listen", c.cfg.Server.Listen,
			"version", version,
			"registration", c.cfg.Galaxy.Registration,
			"ruleset", rs.Info.Version,
			"ruleset_sha256", rs.SHA256,
			"server_key", key.PublicString())
		errc <- srv.ListenAndServe()
	}()

	select {
	case err := <-errc:
		return err
	case <-ctx.Done():
	}
	log.Info("shutting down")
	shutdownCtx, cancel := context.WithTimeout(context.Background(), 15*time.Second)
	defer cancel()
	return srv.Shutdown(shutdownCtx)
}

func cmdMigrate(args []string) error {
	c := newCommon("migrate")
	if err := c.parse(args); err != nil {
		return err
	}
	ctx := context.Background()
	st, err := store.Open(ctx, c.cfg.Database)
	if err != nil {
		return err
	}
	defer func() { _ = st.Close() }()
	applied, err := st.Migrate(ctx)
	if err != nil {
		return err
	}
	fmt.Printf("applied %d migration(s)\n", applied)
	return nil
}

func cmdRulesetCheck(args []string) error {
	c := newCommon("ruleset check")
	if err := c.parse(args); err != nil {
		return err
	}
	dir := c.cfg.Ruleset.Path
	if c.fset.NArg() > 0 {
		dir = c.fset.Arg(0)
	}
	rs, err := ruleset.Load(dir)
	if err != nil {
		return err
	}
	fmt.Printf("%s %s (%s): ok\n", rs.Info.ID, rs.Info.Version, rs.Info.Name)
	fmt.Printf("  %d factions, %d sectors, %d planets, %d supply lines, %d mission types, %d difficulties\n",
		len(rs.Factions), len(rs.Sectors), len(rs.Planets), len(rs.SupplyLines), len(rs.MissionTypes), len(rs.Difficulties))
	fmt.Printf("  archive %d bytes, sha256 %s\n", len(rs.Archive), rs.SHA256)
	return nil
}

func cmdBackup(args []string) error {
	c := newCommon("backup")
	var out string
	c.fset.StringVar(&out, "o", "", "output folder (default <data_dir>/backups/<timestamp>)")
	if err := c.parse(args); err != nil {
		return err
	}
	if out == "" {
		// Inside the data folder, so in a container it lands on the volume.
		out = filepath.Join(c.cfg.Server.DataDir, "backups", time.Now().UTC().Format("20060102T150405Z"))
	}
	if err := os.MkdirAll(out, 0o700); err != nil {
		return err
	}

	ctx := context.Background()
	st, err := c.openStore(ctx)
	if err != nil {
		return err
	}
	defer func() { _ = st.Close() }()
	if err := st.Backup(ctx, filepath.Join(out, "galaxy.db")); err != nil {
		return fmt.Errorf("database snapshot: %w", err)
	}

	keyPath := filepath.Join(c.cfg.Server.DataDir, serverkey.FileName)
	if err := copyFile(keyPath, filepath.Join(out, serverkey.FileName)); err != nil {
		if !errors.Is(err, fs.ErrNotExist) {
			return fmt.Errorf("server key: %w", err)
		}
		fmt.Fprintln(os.Stderr, "warning: no server key yet; start the server once to create it")
	}
	if c.configPath != "" {
		if err := copyFile(c.configPath, filepath.Join(out, filepath.Base(c.configPath))); err != nil && !errors.Is(err, fs.ErrNotExist) {
			return fmt.Errorf("config: %w", err)
		}
	}
	fmt.Printf("backup written to %s\n", out)
	return nil
}

func copyFile(src, dst string) error {
	in, err := os.Open(src)
	if err != nil {
		return err
	}
	defer func() { _ = in.Close() }()
	out, err := os.OpenFile(dst, os.O_WRONLY|os.O_CREATE|os.O_EXCL, 0o600)
	if err != nil {
		return err
	}
	if _, err := io.Copy(out, in); err != nil {
		_ = out.Close()
		return err
	}
	return out.Close()
}
