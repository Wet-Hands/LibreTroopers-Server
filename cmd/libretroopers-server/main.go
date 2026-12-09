// Command libretroopers-server hosts a LibreTroopers galaxy: the war,
// the players, matchmaking and the web UI. Run it with no arguments for
// the list of commands.
package main

import (
	"context"
	"errors"
	"flag"
	"fmt"
	"io/fs"
	"os"

	"github.com/wet-hands/libretroopers-server/internal/config"
	"github.com/wet-hands/libretroopers-server/internal/ruleset"
	"github.com/wet-hands/libretroopers-server/internal/rulesetstore"
	"github.com/wet-hands/libretroopers-server/internal/store"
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

GM tools (the admin panel at <public_url>/admin does all this and more):
  admin link [-hours n] [-player id]
                                  Print a link that logs you in to the
                                  admin panel (default: as the server console, 1 hour)
  gm add <fingerprint>            Give a key's owner the Gamemaster role, or
                                  make a Gamemaster account for the key
  player list [-pending]          List players
  player approve <player>         Approve a pending player (registration = "approval")
  player replace-key <player> <fingerprint>
                                  Give a player who lost their key a new one
  player delete [-yes] <player>   Delete an account
                                  (<player> is an account ID or a key fingerprint)
  invite create [-uses n] [-expires d]
                                  Create an invite code (registration = "invite")
  planet set <id> [-owner f] [-liberation n]
                                  Set a planet's owner or liberation
  simulate <planet> [-missions n] [-type t] [-difficulty n] [-objectives 0-1]
                                  Queue made-up mission results for the next
                                  turn, to test and tune the war (the war
                                  must be running)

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
		"serve":              cmdServe,
		"migrate":            cmdMigrate,
		"backup":             cmdBackup,
		"healthcheck":        cmdHealthcheck,
		"ruleset check":      cmdRulesetCheck,
		"admin link":         cmdAdminLink,
		"gm add":             cmdGMAdd,
		"player list":        cmdPlayerList,
		"player approve":     cmdPlayerApprove,
		"player delete":      cmdPlayerDelete,
		"player replace-key": cmdPlayerReplaceKey,
		"invite create":      cmdInviteCreate,
		"planet set":         cmdPlanetSet,
		"simulate":           cmdSimulate,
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
	// configWarnings are about keys the config sets that are no longer used.
	configWarnings []string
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
	cfg, warnings, err := config.LoadWithWarnings(path, os.Environ())
	if err != nil {
		return err
	}
	c.cfg, c.configWarnings = cfg, warnings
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

// openRuleset returns the ruleset the galaxy plays: the configured one,
// or the copy GMs edited in the admin panel if there is one.
func (c *common) openRuleset() (*rulesetstore.Store, *ruleset.Ruleset, []string, error) {
	return rulesetstore.Open(c.cfg.Server.DataDir, c.cfg.Ruleset.Path)
}
