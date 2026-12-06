// Command libretroopers-server hosts a LibreTroopers galaxy: the war,
// the players, matchmaking and the web UI.
//
// Usage:
//
//	libretroopers-server serve   [-config file]
//	libretroopers-server migrate [-config file]
//	libretroopers-server gm add  [-config file] <fingerprint>
//	libretroopers-server backup  [-config file] [-o dir]
//	libretroopers-server version
package main

import (
	"context"
	"encoding/json"
	"errors"
	"flag"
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
	"github.com/wet-hands/libretroopers-server/internal/config"
	"github.com/wet-hands/libretroopers-server/internal/serverkey"
	"github.com/wet-hands/libretroopers-server/internal/store"
	"github.com/wet-hands/libretroopers-server/internal/store/db"
	"github.com/wet-hands/libretroopers-server/web"
)

// version is set at build time with -ldflags "-X main.version=...".
var version = "dev"

const defaultConfigPath = "config.toml"

const usage = `Usage: libretroopers-server <command> [flags]

Commands:
  serve              Run the server
  migrate            Bring the database schema up to date and exit
  gm add <fp>        Make the player with key fingerprint <fp> a GM
  backup [-o dir]    Write a database snapshot, server key and config to dir
  version            Print the version

Every command except version takes -config <file> (default config.toml).
Settings can be overridden with LIBRETROOPERS_<SECTION>_<KEY> variables.
`

func main() {
	if err := run(os.Args[1:]); err != nil {
		fmt.Fprintln(os.Stderr, "error:", err)
		os.Exit(1)
	}
}

func run(args []string) error {
	if len(args) == 0 {
		fmt.Fprint(os.Stderr, usage)
		return errors.New("no command given")
	}
	cmd, rest := args[0], args[1:]
	switch cmd {
	case "serve":
		return cmdServe(rest)
	case "migrate":
		return cmdMigrate(rest)
	case "gm":
		if len(rest) == 0 || rest[0] != "add" {
			return errors.New("usage: libretroopers-server gm add [-config file] <fingerprint>")
		}
		return cmdGMAdd(rest[1:])
	case "backup":
		return cmdBackup(rest)
	case "version":
		fmt.Println(version)
		return nil
	case "help", "-h", "-help", "--help":
		fmt.Print(usage)
		return nil
	default:
		fmt.Fprint(os.Stderr, usage)
		return fmt.Errorf("unknown command %q", cmd)
	}
}

// common holds what every command that touches the galaxy needs.
type common struct {
	configPath string
	cfg        config.Config
}

func (c *common) flags(fs *flag.FlagSet) {
	fs.StringVar(&c.configPath, "config", defaultConfigPath, "config file")
}

// load reads the config. A missing default config file means "use
// defaults"; a missing file the user named explicitly is an error.
func (c *common) load(fset *flag.FlagSet) error {
	path := c.configPath
	explicit := false
	fset.Visit(func(f *flag.Flag) { explicit = explicit || f.Name == "config" })
	if !explicit {
		if _, err := os.Stat(path); errors.Is(err, fs.ErrNotExist) {
			path = ""
		}
	}
	cfg, err := config.Load(path, os.Environ())
	if err != nil {
		return err
	}
	c.cfg = cfg
	return nil
}

func (c *common) openStore(ctx context.Context) (*store.Store, error) {
	st, err := store.Open(ctx, c.cfg.Database)
	if err != nil {
		return nil, err
	}
	if _, err := st.Migrate(ctx); err != nil {
		_ = st.Close()
		return nil, err
	}
	return st, nil
}

func cmdServe(args []string) error {
	var c common
	fset := flag.NewFlagSet("serve", flag.ContinueOnError)
	c.flags(fset)
	if err := fset.Parse(args); err != nil {
		return err
	}
	if err := c.load(fset); err != nil {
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

	handler := api.NewHandler(api.Deps{
		Config:  c.cfg,
		Key:     key,
		Store:   st,
		Version: version,
		Log:     log,
		Web:     web.Handler(),
	})
	srv := &http.Server{
		Addr:              c.cfg.Server.Listen,
		Handler:           handler,
		ReadHeaderTimeout: 10 * time.Second,
	}

	errc := make(chan error, 1)
	go func() {
		log.Info("serving", "galaxy", c.cfg.Galaxy.Name, "listen", c.cfg.Server.Listen,
			"version", version, "server_key", key.PublicString())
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
	var c common
	fset := flag.NewFlagSet("migrate", flag.ContinueOnError)
	c.flags(fset)
	if err := fset.Parse(args); err != nil {
		return err
	}
	if err := c.load(fset); err != nil {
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

func cmdGMAdd(args []string) error {
	var c common
	fset := flag.NewFlagSet("gm add", flag.ContinueOnError)
	c.flags(fset)
	if err := fset.Parse(args); err != nil {
		return err
	}
	if fset.NArg() != 1 {
		return errors.New("usage: libretroopers-server gm add [-config file] <fingerprint>")
	}
	fingerprint := fset.Arg(0)
	if err := c.load(fset); err != nil {
		return err
	}

	ctx := context.Background()
	st, err := c.openStore(ctx)
	if err != nil {
		return err
	}
	defer func() { _ = st.Close() }()

	details, err := json.Marshal(map[string]string{"fingerprint": fingerprint})
	if err != nil {
		return err
	}
	err = st.InTx(ctx, func(q *db.Queries) error {
		if err := q.UpsertGM(ctx, fingerprint); err != nil {
			return err
		}
		return q.InsertAudit(ctx, db.InsertAuditParams{Actor: "cli", Action: "gm.add", Details: string(details)})
	})
	if err != nil {
		return err
	}
	fmt.Printf("%s is now a GM\n", fingerprint)
	return nil
}

func cmdBackup(args []string) error {
	var c common
	var out string
	fset := flag.NewFlagSet("backup", flag.ContinueOnError)
	c.flags(fset)
	fset.StringVar(&out, "o", "", "output folder (default backups/<timestamp>)")
	if err := fset.Parse(args); err != nil {
		return err
	}
	if err := c.load(fset); err != nil {
		return err
	}
	if out == "" {
		out = filepath.Join("backups", time.Now().UTC().Format("20060102T150405Z"))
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
