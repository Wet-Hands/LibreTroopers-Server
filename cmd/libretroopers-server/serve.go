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
	"strings"
	"syscall"
	"time"

	"github.com/wet-hands/libretroopers-server/internal/admin"
	"github.com/wet-hands/libretroopers-server/internal/api"
	"github.com/wet-hands/libretroopers-server/internal/auth"
	"github.com/wet-hands/libretroopers-server/internal/config"
	"github.com/wet-hands/libretroopers-server/internal/news"
	"github.com/wet-hands/libretroopers-server/internal/ruleset"
	"github.com/wet-hands/libretroopers-server/internal/rulesetstore"
	"github.com/wet-hands/libretroopers-server/internal/serverkey"
	"github.com/wet-hands/libretroopers-server/internal/settings"
	"github.com/wet-hands/libretroopers-server/internal/siteassets"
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

	files, rs, warnings, err := c.openRuleset()
	if err != nil {
		return err
	}
	warnings = append(c.configWarnings, warnings...)
	for _, w := range warnings {
		log.Warn(w)
	}
	if files.Edited() {
		log.Info("playing the ruleset edited in the admin panel", "version", rs.Info.Version, "base", files.BaseVersion())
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

	settingsSvc, settingWarnings, err := settings.New(ctx, st, c.cfg)
	if err != nil {
		return err
	}
	for _, w := range settingWarnings {
		log.Warn(w)
	}
	warnings = append(warnings, settingWarnings...)
	if keys := settingsSvc.Overridden(); len(keys) > 0 {
		log.Info("settings changed in the admin panel override the config", "keys", keys)
	}
	cfg := settingsSvc.Config()

	warSvc := war.New(st, rs)
	warSvc.UseRulesetStore(files)
	warSvc.UseConfig(func() config.War { return settingsSvc.Config().War })
	warSvc.UseLogger(log)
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

	assets, err := siteassets.Open(c.cfg.Server.DataDir)
	if err != nil {
		return err
	}

	go warSvc.Run(ctx)

	authSvc := auth.New(st, settingsSvc.Config, key.PublicString())
	authSvc.SetLogger(log)
	go authSvc.RunJanitor(ctx, 10*time.Minute, log)

	handler := api.NewHandler(api.Deps{
		Settings: settingsSvc,
		Key:      key,
		Store:    st,
		Auth:     authSvc,
		War:      warSvc,
		Admin:    admin.New(st),
		News:     news.New(st),
		Version:  version,
		Log:      log,
		Web:      web.Handler(),
		Assets:   assets,
		Warnings: warnings,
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
			"galaxy", cfg.Galaxy.Name,
			"listen", c.cfg.Server.Listen,
			"version", version,
			"registration", cfg.Galaxy.Registration,
			"admin_panel", strings.TrimRight(cfg.Galaxy.PublicURL, "/")+"/admin",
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
	var rs *ruleset.Ruleset
	if c.fset.NArg() > 0 {
		loaded, err := ruleset.Load(c.fset.Arg(0))
		if err != nil {
			return err
		}
		rs = loaded
	} else {
		files, active, warnings, err := c.openRuleset()
		if err != nil {
			return err
		}
		for _, w := range warnings {
			fmt.Fprintln(os.Stderr, "warning:", w)
		}
		if files.Edited() {
			fmt.Printf("the galaxy plays the copy edited in the admin panel, based on %s\n", files.BaseVersion())
		}
		rs = active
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
	// The ruleset GMs edited in the admin panel, if any.
	edited := filepath.Join(c.cfg.Server.DataDir, rulesetstore.DirName)
	if _, err := os.Stat(edited); err == nil {
		if err := copyDir(edited, filepath.Join(out, rulesetstore.DirName)); err != nil {
			return fmt.Errorf("edited ruleset: %w", err)
		}
	}
	// Images and fonts uploaded in Settings.
	uploads := filepath.Join(c.cfg.Server.DataDir, siteassets.DirName)
	if _, err := os.Stat(uploads); err == nil {
		if err := copyDir(uploads, filepath.Join(out, siteassets.DirName)); err != nil {
			return fmt.Errorf("uploaded files: %w", err)
		}
	}
	if c.configPath != "" {
		if err := copyFile(c.configPath, filepath.Join(out, filepath.Base(c.configPath))); err != nil && !errors.Is(err, fs.ErrNotExist) {
			return fmt.Errorf("config: %w", err)
		}
	}
	fmt.Printf("backup written to %s\n", out)
	return nil
}

// copyDir copies the regular files under src to dst.
func copyDir(src, dst string) error {
	return filepath.WalkDir(src, func(path string, d fs.DirEntry, err error) error {
		if err != nil {
			return err
		}
		rel, err := filepath.Rel(src, path)
		if err != nil {
			return err
		}
		target := filepath.Join(dst, rel)
		if d.IsDir() {
			return os.MkdirAll(target, 0o700)
		}
		if !d.Type().IsRegular() {
			return nil
		}
		return copyFile(path, target)
	})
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
