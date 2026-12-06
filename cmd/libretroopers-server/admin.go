package main

import (
	"context"
	"crypto/rand"
	"database/sql"
	"errors"
	"flag"
	"fmt"
	"math/big"
	"os"
	"strconv"
	"text/tabwriter"
	"time"

	"github.com/wet-hands/libretroopers-server/internal/players"
	"github.com/wet-hands/libretroopers-server/internal/store/db"
	"github.com/wet-hands/libretroopers-server/internal/war"
)

func cmdGMAdd(args []string) error {
	c := newCommon("gm add")
	if err := c.parse(args); err != nil {
		return err
	}
	if c.fset.NArg() != 1 {
		return errors.New("usage: libretroopers-server gm add [-config file] <fingerprint>")
	}
	fingerprint := c.fset.Arg(0)

	ctx := context.Background()
	st, err := c.openStore(ctx)
	if err != nil {
		return err
	}
	defer func() { _ = st.Close() }()

	err = st.InTx(ctx, func(q *db.Queries) error {
		if err := q.UpsertGM(ctx, fingerprint); err != nil {
			return err
		}
		return audit(ctx, q, "gm.add", map[string]any{"fingerprint": fingerprint})
	})
	if err != nil {
		return err
	}
	fmt.Printf("%s is now a GM\n", fingerprint)
	return nil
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

	list, err := st.ListPlayers(ctx)
	if err != nil {
		return err
	}
	tw := tabwriter.NewWriter(os.Stdout, 0, 4, 2, ' ', 0)
	_, _ = fmt.Fprintln(tw, "FINGERPRINT\tNAME\tROLE\tSTATUS\tTRUST\tCREATED")
	for _, p := range list {
		if *pendingOnly && p.Status != players.StatusPending {
			continue
		}
		name := p.Name
		if p.PublicKey == nil {
			name = "(not logged in yet)"
		}
		_, _ = fmt.Fprintf(tw, "%s\t%s\t%s\t%s\t%d\t%s\n", p.Fingerprint, name, p.Role, p.Status, p.TrustLevel, p.CreatedAt.UTC().Format(time.DateTime))
	}
	return tw.Flush()
}

func cmdPlayerApprove(args []string) error {
	c := newCommon("player approve")
	if err := c.parse(args); err != nil {
		return err
	}
	if c.fset.NArg() != 1 {
		return errors.New("usage: libretroopers-server player approve [-config file] <fingerprint>")
	}
	fingerprint := c.fset.Arg(0)

	ctx := context.Background()
	st, err := c.openStore(ctx)
	if err != nil {
		return err
	}
	defer func() { _ = st.Close() }()

	err = st.InTx(ctx, func(q *db.Queries) error {
		p, err := q.GetPlayer(ctx, fingerprint)
		if errors.Is(err, sql.ErrNoRows) {
			return fmt.Errorf("no player with fingerprint %s", fingerprint)
		}
		if err != nil {
			return err
		}
		if p.Status != players.StatusPending {
			return fmt.Errorf("%s is not waiting for approval (status %s)", fingerprint, p.Status)
		}
		if _, err := q.SetPlayerStatus(ctx, db.SetPlayerStatusParams{Status: players.StatusActive, Fingerprint: fingerprint}); err != nil {
			return err
		}
		return audit(ctx, q, "player.approve", map[string]any{"fingerprint": fingerprint, "name": p.Name})
	})
	if err != nil {
		return err
	}
	fmt.Printf("%s approved\n", fingerprint)
	return nil
}

func cmdInviteCreate(args []string) error {
	c := newCommon("invite create")
	uses := c.fset.Int("uses", 1, "how many players can use the code")
	expires := c.fset.Duration("expires", 7*24*time.Hour, "how long the code is valid (0 for never)")
	if err := c.parse(args); err != nil {
		return err
	}
	if *uses < 1 {
		return errors.New("-uses must be at least 1")
	}
	code, err := inviteCode()
	if err != nil {
		return err
	}

	ctx := context.Background()
	st, err := c.openStore(ctx)
	if err != nil {
		return err
	}
	defer func() { _ = st.Close() }()

	now := time.Now().UTC()
	var exp sql.NullTime
	if *expires > 0 {
		exp = sql.NullTime{Time: now.Add(*expires), Valid: true}
	}
	err = st.InTx(ctx, func(q *db.Queries) error {
		if err := q.CreateInvite(ctx, db.CreateInviteParams{Code: code, CreatedBy: "cli", UsesLeft: int64(*uses), ExpiresAt: exp, CreatedAt: now}); err != nil {
			return err
		}
		details := map[string]any{"code": code, "uses": *uses}
		if exp.Valid {
			details["expires_at"] = exp.Time.Format(time.RFC3339)
		}
		return audit(ctx, q, "invite.create", details)
	})
	if err != nil {
		return err
	}
	fmt.Println(code)
	return nil
}

// inviteCode makes a code like K7QM-WX3R, avoiding look-alike characters.
func inviteCode() (string, error) {
	const alphabet = "ABCDEFGHJKLMNPQRSTUVWXYZ23456789"
	b := make([]byte, 0, 9)
	for i := range 8 {
		if i == 4 {
			b = append(b, '-')
		}
		n, err := rand.Int(rand.Reader, big.NewInt(int64(len(alphabet))))
		if err != nil {
			return "", err
		}
		b = append(b, alphabet[n.Int64()])
	}
	return string(b), nil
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

	rs, err := c.loadRuleset()
	if err != nil {
		return err
	}
	ctx := context.Background()
	st, err := c.openStore(ctx)
	if err != nil {
		return err
	}
	defer func() { _ = st.Close() }()

	p, err := war.New(st, rs).SetPlanet(ctx, "cli", planetID, change)
	if err != nil {
		return err
	}
	fmt.Printf("%s: owner %s, liberation %g\n", p.ID, p.OwnerFaction, p.Liberation)
	return nil
}
