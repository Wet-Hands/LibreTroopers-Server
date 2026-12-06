// Command libretroopers-server hosts a LibreTroopers galaxy: the war,
// the players, matchmaking and the web UI. Run it with no arguments for
// the list of commands.
package main

import (
	"context"
	"encoding/json"
	"errors"
	"flag"
	"fmt"
	"io/fs"
	"os"

	"github.com/wet-hands/libretroopers-server/internal/config"
	"github.com/wet-hands/libretroopers-server/internal/ruleset"
	"github.com/wet-hands/libretroopers-server/internal/store"
	"github.com/wet-hands/libretroopers-server/internal/store/db"
)

// version is set at build time with -ldflags "-X main.version=...".
var version = "dev"

const defaultConfigPath = "config.toml"

const usage = `Usage: libretroopers-server <command> [flags]

Running the galaxy:
  serve                           Run the server
  migrate                         Bring the database schema up to date and exit
  backup [-o dir]                 Write a database snapshot, server key and config to dir
                                  (default: <data_dir>/backups/<time>)
  healthcheck [-url u]            Exit 0 if the running server answers /healthz
  ruleset check [folder]          Validate a ruleset and print its hash
                                  (default: the configured ruleset)

GM tools (until the admin panel exists):
  gm add <fingerprint>            Make a player a GM
  player list [-pending]          List players
  player approve <fingerprint>    Approve a pending player (registration = "approval")
  invite create [-uses n] [-expires d]
                                  Create an invite code (registration = "invite")
  planet set <id> [-owner f] [-liberation n]
                                  Set a planet's owner or liberation

  version                         Print the version

Commands take -config <file> (default config.toml) before their other
arguments. Settings can be overridden with LIBRETROOPERS_<SECTION>_<KEY>
variables.
`

func main() {
	if err := run(os.Args[1:]); err != nil {
		fmt.Fprintln(os.Stderr, "error:", err)
		os.Exit(1)
	}
}

type command func(args []string) error

func run(args []string) error {
	commands := map[string]command{
		"serve":          cmdServe,
		"migrate":        cmdMigrate,
		"backup":         cmdBackup,
		"healthcheck":    cmdHealthcheck,
		"ruleset check":  cmdRulesetCheck,
		"gm add":         cmdGMAdd,
		"player list":    cmdPlayerList,
		"player approve": cmdPlayerApprove,
		"invite create":  cmdInviteCreate,
		"planet set":     cmdPlanetSet,
	}
	if len(args) == 0 {
		fmt.Fprint(os.Stderr, usage)
		return errors.New("no command given")
	}
	switch args[0] {
	case "version":
		fmt.Println(version)
		return nil
	case "help", "-h", "-help", "--help":
		fmt.Print(usage)
		return nil
	}
	if cmd, ok := commands[args[0]]; ok {
		return cmd(args[1:])
	}
	if len(args) >= 2 {
		if cmd, ok := commands[args[0]+" "+args[1]]; ok {
			return cmd(args[2:])
		}
	}
	fmt.Fprint(os.Stderr, usage)
	return fmt.Errorf("unknown command %q", args[0])
}

// common holds what every command that touches the galaxy needs.
type common struct {
	fset       *flag.FlagSet
	configPath string
	cfg        config.Config
}

func newCommon(name string) *common {
	c := &common{fset: flag.NewFlagSet(name, flag.ContinueOnError)}
	c.fset.StringVar(&c.configPath, "config", defaultConfigPath, "config file")
	return c
}

// parse parses flags and reads the config. A missing default config
// file means "use defaults"; a missing file the user named is an error.
func (c *common) parse(args []string) error {
	if err := c.fset.Parse(args); err != nil {
		return err
	}
	path := c.configPath
	explicit := false
	c.fset.Visit(func(f *flag.Flag) { explicit = explicit || f.Name == "config" })
	if !explicit {
		if _, err := os.Stat(path); errors.Is(err, fs.ErrNotExist) {
			path = ""
			c.configPath = ""
		}
	}
	cfg, err := config.Load(path, os.Environ())
	if err != nil {
		return err
	}
	c.cfg = cfg
	return nil
}

// openStore opens and migrates the database.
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

func (c *common) loadRuleset() (*ruleset.Ruleset, error) {
	return ruleset.Load(c.cfg.Ruleset.Path)
}

// audit records a command-line GM action.
func audit(ctx context.Context, q *db.Queries, action string, details map[string]any) error {
	raw, err := json.Marshal(details)
	if err != nil {
		return err
	}
	return q.InsertAudit(ctx, db.InsertAuditParams{Actor: "cli", Action: action, Details: string(raw)})
}
