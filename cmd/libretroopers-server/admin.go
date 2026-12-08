package main

import (
	"context"
	"database/sql"
	"errors"
	"flag"
	"fmt"
	"net/url"
	"os"
	"strconv"
	"strings"
	"text/tabwriter"
	"time"

	"github.com/wet-hands/libretroopers-server/internal/admin"
	"github.com/wet-hands/libretroopers-server/internal/auth"
	"github.com/wet-hands/libretroopers-server/internal/players"
	"github.com/wet-hands/libretroopers-server/internal/settings"
	"github.com/wet-hands/libretroopers-server/internal/store"
	"github.com/wet-hands/libretroopers-server/internal/war"
)

// cliActor is who command-line actions are recorded as in the audit log.
const cliActor = "cli"

func cmdAdminLink(args []string) error {
	c := newCommon("admin link")
	hours := c.fset.Float64("hours", 1, "how long the link's session lasts")
	as := c.fset.String("player", "", "log in as this GM (account ID or key fingerprint) instead of the server console account")
	if err := c.parse(args); err != nil {
		return err
	}
	if *hours <= 0 || *hours > 24*30 {
		return errors.New("-hours must be more than 0 and at most 720")
	}

	ctx := context.Background()
	st, err := c.openStore(ctx)
	if err != nil {
		return err
	}
	defer func() { _ = st.Close() }()

	settingsSvc, _, err := settings.New(ctx, st, c.cfg)
	if err != nil {
		return err
	}
	cfg := settingsSvc.Config()

	id := admin.ConsoleID
	if *as != "" {
		if id, err = resolvePlayer(ctx, st, *as); err != nil {
			return err
		}
	} else if err := admin.New(st).EnsureConsole(ctx); err != nil {
		return err
	}
	// The server key isn't needed to issue a session.
	authSvc := auth.New(st, settingsSvc.Config, "")
	sess, err := authSvc.IssueGMSession(ctx, id, time.Duration(*hours*float64(time.Hour)))
	if err != nil {
		return err
	}
	link := strings.TrimRight(cfg.Galaxy.PublicURL, "/") + "/admin#token=" + url.QueryEscape(sess.Token)
	fmt.Println(link)
	fmt.Fprintf(os.Stderr, "The link logs you in to the admin panel until %s. Anyone with it can, so don't share it.\n",
		sess.ExpiresAt.Local().Format(time.DateTime))
	return nil
}

func cmdGMAdd(args []string) error {
	c := newCommon("gm add")
	if err := c.parse(args); err != nil {
		return err
	}
	if c.fset.NArg() != 1 {
		return errors.New("usage: libretroopers-server gm add [-config file] <fingerprint>")
	}
	fingerprint := strings.ToLower(strings.TrimSpace(c.fset.Arg(0)))
	if !admin.ValidFingerprint(fingerprint) {
		return errors.New("a fingerprint is 64 characters of 0-9 and a-f (the launcher shows yours)")
	}

	ctx := context.Background()
	st, err := c.openStore(ctx)
	if err != nil {
		return err
	}
	defer func() { _ = st.Close() }()

	p, err := admin.New(st).AddGM(ctx, cliActor, fingerprint)
	if err != nil {
		return err
	}
	fmt.Printf("account %s now has the Gamemaster role\n", p.ID)
	return nil
}

// resolvePlayer finds an account by its ID or one of its keys'
// fingerprints.
func resolvePlayer(ctx context.Context, st *store.Store, ref string) (string, error) {
	ref = strings.TrimSpace(ref)
	if _, err := st.GetPlayer(ctx, ref); err == nil {
		return ref, nil
	} else if !errors.Is(err, sql.ErrNoRows) {
		return "", err
	}
	k, err := st.GetKey(ctx, strings.ToLower(ref))
	if errors.Is(err, sql.ErrNoRows) {
		return "", fmt.Errorf("no account with ID or key fingerprint %s", ref)
	}
	if err != nil {
		return "", err
	}
	return k.PlayerID, nil
}

// signInSummary describes an account's ways to log in, for the player
// list.
func signInSummary(p admin.Player) string {
	var parts []string
	plural := func(n int, one string) {
		switch {
		case n == 1:
			parts = append(parts, "1 "+one)
		case n > 1:
			parts = append(parts, fmt.Sprintf("%d %ss", n, one))
		}
	}
	plural(len(p.Credentials.Keys), "key")
	plural(len(p.Credentials.Passkeys), "passkey")
	for _, i := range p.Credentials.Identities {
		parts = append(parts, i.Provider)
	}
	if len(parts) == 0 {
		return "-"
	}
	return strings.Join(parts, ", ")
}

func cmdPlayerList(args []string) error {
	c := newCommon("player list")
	pendingOnly := c.fset.Bool("pending", false, "only players waiting for approval")
	if err := c.parse(args); err != nil {
		return err
	}
	ctx := context.Background()
	st, err := c.openStore(ctx)
	if err != nil {
		return err
	}
	defer func() { _ = st.Close() }()

	status := ""
	if *pendingOnly {
		status = players.StatusPending
	}
	list, err := admin.New(st).ListPlayers(ctx, status)
	if err != nil {
		return err
	}
	tw := tabwriter.NewWriter(os.Stdout, 0, 4, 2, ' ', 0)
	_, _ = fmt.Fprintln(tw, "ID\tNAME\tROLES\tSTATUS\tTRUST\tSIGN-IN\tCREATED")
	now := time.Now()
	for _, p := range list {
		name := p.Name
		if !p.LoggedIn() {
			name = "(not logged in yet)"
		}
		status := p.Status
		if p.Ban != nil {
			status += ", banned"
		}
		var held []string
		for _, h := range p.Roles {
			if h.Active(now) {
				held = append(held, h.Name)
			}
		}
		roleNames := strings.Join(held, ", ")
		if roleNames == "" {
			roleNames = "-"
		}
		_, _ = fmt.Fprintf(tw, "%s\t%s\t%s\t%s\t%d\t%s\t%s\n", p.ID, name, roleNames, status, p.TrustLevel, signInSummary(p), p.CreatedAt.UTC().Format(time.DateTime))
	}
	return tw.Flush()
}

func cmdPlayerApprove(args []string) error {
	c := newCommon("player approve")
	if err := c.parse(args); err != nil {
		return err
	}
	if c.fset.NArg() != 1 {
		return errors.New("usage: libretroopers-server player approve [-config file] <id or fingerprint>")
	}

	ctx := context.Background()
	st, err := c.openStore(ctx)
	if err != nil {
		return err
	}
	defer func() { _ = st.Close() }()

	id, err := resolvePlayer(ctx, st, c.fset.Arg(0))
	if err != nil {
		return err
	}
	p, err := admin.New(st).Approve(ctx, cliActor, id)
	if err != nil {
		return err
	}
	fmt.Printf("%s (%s) approved\n", p.Name, p.ID)
	return nil
}

func cmdPlayerDelete(args []string) error {
	c := newCommon("player delete")
	yes := c.fset.Bool("yes", false, "don't ask for confirmation")
	if err := c.parse(args); err != nil {
		return err
	}
	if c.fset.NArg() != 1 {
		return errors.New("usage: libretroopers-server player delete [-config file] [-yes] <id or fingerprint>")
	}

	ctx := context.Background()
	st, err := c.openStore(ctx)
	if err != nil {
		return err
	}
	defer func() { _ = st.Close() }()

	id, err := resolvePlayer(ctx, st, c.fset.Arg(0))
	if err != nil {
		return err
	}
	svc := admin.New(st)
	p, err := svc.GetPlayer(ctx, id)
	if err != nil {
		return err
	}
	if !*yes && !confirm(fmt.Sprintf("Delete %s's account (%s) and all their progress?", displayOr(p.Name, "(no name)"), p.ID)) {
		return errors.New("not deleted")
	}
	if err := svc.DeleteAccount(ctx, cliActor, id); err != nil {
		return err
	}
	fmt.Printf("deleted %s\n", p.ID)
	return nil
}

func cmdPlayerReplaceKey(args []string) error {
	c := newCommon("player replace-key")
	if err := c.parse(args); err != nil {
		return err
	}
	if c.fset.NArg() != 2 {
		return errors.New("usage: libretroopers-server player replace-key [-config file] <id or old fingerprint> <new fingerprint>")
	}

	ctx := context.Background()
	st, err := c.openStore(ctx)
	if err != nil {
		return err
	}
	defer func() { _ = st.Close() }()

	id, err := resolvePlayer(ctx, st, c.fset.Arg(0))
	if err != nil {
		return err
	}
	p, err := admin.New(st).ReplaceKey(ctx, cliActor, id, c.fset.Arg(1))
	if err != nil {
		return err
	}
	fmt.Printf("%s's account now logs in with key %s\n", displayOr(p.Name, p.ID), strings.ToLower(strings.TrimSpace(c.fset.Arg(1))))
	return nil
}

func displayOr(s, fallback string) string {
	if s == "" {
		return fallback
	}
	return s
}

// confirm asks a yes/no question on the terminal.
func confirm(question string) bool {
	fmt.Fprintf(os.Stderr, "%s [y/N] ", question)
	var answer string
	_, _ = fmt.Fscanln(os.Stdin, &answer)
	answer = strings.ToLower(strings.TrimSpace(answer))
	return answer == "y" || answer == "yes"
}

func cmdInviteCreate(args []string) error {
	c := newCommon("invite create")
	uses := c.fset.Int("uses", 1, "how many players can use the code")
	expires := c.fset.Duration("expires", 7*24*time.Hour, "how long the code is valid (0 for never)")
	if err := c.parse(args); err != nil {
		return err
	}

	ctx := context.Background()
	st, err := c.openStore(ctx)
	if err != nil {
		return err
	}
	defer func() { _ = st.Close() }()

	inv, err := admin.New(st).CreateInvite(ctx, cliActor, *uses, *expires)
	if err != nil {
		return err
	}
	fmt.Println(inv.Code)
	return nil
}

func cmdPlanetSet(args []string) error {
	c := newCommon("planet set")
	if err := c.parse(args); err != nil {
		return err
	}
	// The planet ID comes first, then its own flags.
	if c.fset.NArg() < 1 {
		return errors.New("usage: libretroopers-server planet set [-config file] <id> [-owner faction] [-liberation 0-100]")
	}
	planetID := c.fset.Arg(0)
	pf := flag.NewFlagSet("planet set "+planetID, flag.ContinueOnError)
	owner := pf.String("owner", "", "new owner faction ID")
	liberation := pf.String("liberation", "", "new liberation, 0 to 100")
	if err := pf.Parse(c.fset.Args()[1:]); err != nil {
		return err
	}

	var change war.PlanetChange
	if *owner != "" {
		change.Owner = owner
	}
	if *liberation != "" {
		v, err := strconv.ParseFloat(*liberation, 64)
		if err != nil {
			return fmt.Errorf("-liberation: %w", err)
		}
		change.Liberation = &v
	}
	if change.Owner == nil && change.Liberation == nil {
		return errors.New("nothing to change: give -owner and/or -liberation")
	}

	_, rs, _, err := c.openRuleset()
	if err != nil {
		return err
	}
	ctx := context.Background()
	st, err := c.openStore(ctx)
	if err != nil {
		return err
	}
	defer func() { _ = st.Close() }()

	p, err := war.New(st, rs).SetPlanet(ctx, cliActor, planetID, change)
	if err != nil {
		return err
	}
	fmt.Printf("%s: owner %s, liberation %g\n", p.ID, p.OwnerFaction, p.Liberation)
	return nil
}
