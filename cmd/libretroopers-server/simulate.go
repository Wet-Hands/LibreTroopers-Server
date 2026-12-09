package main

import (
	"context"
	"errors"
	"flag"
	"fmt"

	"github.com/wet-hands/libretroopers-server/internal/config"
	"github.com/wet-hands/libretroopers-server/internal/settings"
	"github.com/wet-hands/libretroopers-server/internal/war"
)

// cmdSimulate queues made-up mission results, so GMs can see the war
// move and tune its pace before the game can play missions.
func cmdSimulate(args []string) error {
	c := newCommon("simulate")
	if err := c.parse(args); err != nil {
		return err
	}
	const usageLine = "usage: libretroopers-server simulate [-config file] <planet> [-missions n] [-type mission-type] [-difficulty n] [-objectives 0-1]"
	if c.fset.NArg() < 1 {
		return errors.New(usageLine)
	}
	planetID := c.fset.Arg(0)
	pf := flag.NewFlagSet("simulate "+planetID, flag.ContinueOnError)
	missions := pf.Int("missions", 1, "how many missions to simulate")
	missionType := pf.String("type", "", "mission type (default: the planet's first)")
	difficulty := pf.Int("difficulty", 1, "difficulty level")
	objectives := pf.Float64("objectives", 1, "share of objectives completed, 0 to 1")
	if err := pf.Parse(c.fset.Args()[1:]); err != nil {
		return err
	}
	if *missions < 1 || *missions > 100000 {
		return errors.New("-missions must be 1 to 100,000")
	}

	_, rs, _, err := c.openRuleset()
	if err != nil {
		return err
	}
	rp, ok := rs.Planet(planetID)
	if !ok {
		return fmt.Errorf("no planet %q", planetID)
	}
	if *missionType == "" {
		switch {
		case len(rp.MissionTypes) > 0:
			*missionType = rp.MissionTypes[0]
		case len(rs.MissionTypes) > 0:
			*missionType = rs.MissionTypes[0].ID
		}
	}
	each, err := war.Contribution(rs, *missionType, *difficulty, *objectives)
	if err != nil {
		return err
	}

	ctx := context.Background()
	st, err := c.openStore(ctx)
	if err != nil {
		return err
	}
	defer func() { _ = st.Close() }()
	live, _, err := settings.New(ctx, st, c.cfg)
	if err != nil {
		return err
	}
	cfg := live.Config().War
	svc := war.New(st, rs)
	svc.UseConfig(func() config.War { return cfg })

	amounts := make([]float64, *missions)
	for i := range amounts {
		amounts[i] = each
	}
	if err := svc.AddContributions(ctx, planetID, war.SourceSimulator, "", amounts); err != nil {
		return err
	}
	total := each * float64(*missions)
	fmt.Printf("queued %d simulated %s mission(s) on %s, difficulty %d, %g%% of objectives: %g each, %g in all\n",
		*missions, *missionType, rp.Name, *difficulty, *objectives*100, each, total)

	// What the next turn will make of them.
	snap, err := svc.Snapshot(ctx)
	if err != nil {
		return err
	}
	active, _, err := svc.Activity(ctx)
	if err != nil {
		return err
	}
	n := max(active, cfg.MinPlayers, 1)
	move := cfg.WarSpeed / float64(n) * total
	var planet, owner string
	var liberation, resistance float64
	for _, p := range snap.Planets {
		if p.ID == planetID {
			planet, owner, liberation, resistance = p.Name, p.OwnerFaction, p.Liberation, p.Resistance
		}
	}
	turnHours := float64(cfg.TickMinutes) / 60
	scale := fmt.Sprintf("war speed %g ÷ %d players", cfg.WarSpeed, n)
	switch {
	case owner == rs.PlayerFaction().ID:
		for _, a := range snap.DefenseEvents {
			if a.PlanetID == planetID {
				fmt.Printf("next turn: the defense of %s gains about %.2f (%s), toward %g; it has %.2f\n", planet, move, scale, a.TargetProgress, a.Progress)
				return nil
			}
		}
		fmt.Printf("note: the players hold %s and it isn't under attack, so these missions will have no effect\n", planet)
	case !snap.Attackable[planetID]:
		why := "it isn't on the front line"
		if snap.Rules.AttackScope == war.ScopeAny {
			why = "it can't be attacked"
		}
		fmt.Printf("note: players can't attack %s now (%s), so these missions will have no effect\n", planet, why)
	default:
		net := move - resistance*turnHours
		fmt.Printf("next turn: %s's liberation moves about %+.2f%% (%.2f from missions with %s, less %.2f resistance a turn), from %.2f%%\n",
			planet, net, move, scale, resistance*turnHours, liberation)
	}
	if snap.State.Paused {
		fmt.Println("the war is paused: the next turn comes when a GM resumes it or plays a turn")
	} else if snap.NextTurnAt != nil {
		fmt.Printf("the next turn is due at %s\n", snap.NextTurnAt.Format("2006-01-02 15:04:05 MST"))
	}
	return nil
}
