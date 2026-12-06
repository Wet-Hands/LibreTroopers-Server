// Package players owns profiles, progression (XP, level, currency,
// unlocks) and trust levels. New accounts start on probation (trust
// level 0): they can't host, and their contribution counts at a reduced
// rate up to an hourly cap, until they graduate after enough accepted
// missions and account age.
package players

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"fmt"
	"strings"
	"time"
	"unicode"
	"unicode/utf8"

	"github.com/wet-hands/libretroopers-server/internal/store"
	"github.com/wet-hands/libretroopers-server/internal/store/db"
)

// Player statuses and roles, as stored in the players table.
const (
	StatusActive  = "active"
	StatusPending = "pending"

	RolePlayer = "player"
	RoleGM     = "gm"
)

// Name length limits, in characters.
const (
	MinNameLen = 2
	MaxNameLen = 32
)

// ErrNotFound means no player has the fingerprint.
var ErrNotFound = errors.New("player not found")

// Profile is what a player sees about themselves.
type Profile struct {
	Fingerprint       string
	Name              string
	Role              string
	Status            string
	TrustLevel        int64
	MissionsCompleted int64
	CreatedAt         time.Time
	XP                int64
	Level             int64
	Currency          int64
	Unlocks           []string
}

// OnProbation reports whether the player is still on probation.
func (p Profile) OnProbation() bool {
	return p.TrustLevel == 0 && p.Role != RoleGM
}

// GetProfile reads a player's profile and progress.
func GetProfile(ctx context.Context, st *store.Store, fingerprint string) (Profile, error) {
	p, err := st.GetPlayer(ctx, fingerprint)
	if errors.Is(err, sql.ErrNoRows) {
		return Profile{}, ErrNotFound
	}
	if err != nil {
		return Profile{}, err
	}
	prof := Profile{
		Fingerprint:       p.Fingerprint,
		Name:              p.Name,
		Role:              p.Role,
		Status:            p.Status,
		TrustLevel:        p.TrustLevel,
		MissionsCompleted: p.MissionsCompleted,
		CreatedAt:         p.CreatedAt,
		Level:             1,
		Unlocks:           []string{},
	}
	prog, err := st.GetProgress(ctx, fingerprint)
	switch {
	case errors.Is(err, sql.ErrNoRows):
		// Players added with `gm add` have no progress until first login.
	case err != nil:
		return Profile{}, err
	default:
		prof.XP, prof.Level, prof.Currency = prog.Xp, prog.Level, prog.Currency
		if err := json.Unmarshal([]byte(prog.Unlocks), &prof.Unlocks); err != nil {
			return Profile{}, fmt.Errorf("player %s unlocks: %w", fingerprint, err)
		}
	}
	return prof, nil
}

// Create adds a new player, on probation, with empty progress.
func Create(ctx context.Context, q *db.Queries, fingerprint string, publicKey []byte, name, status string, now time.Time) error {
	if err := q.CreatePlayer(ctx, db.CreatePlayerParams{
		Fingerprint: fingerprint,
		PublicKey:   publicKey,
		Name:        name,
		Status:      status,
		CreatedAt:   now,
	}); err != nil {
		return err
	}
	return q.CreateProgress(ctx, fingerprint)
}

// CleanName trims a requested player name and checks it is acceptable:
// 2 to 32 characters, no control or invisible formatting characters.
func CleanName(name string) (string, error) {
	name = strings.TrimSpace(name)
	n := utf8.RuneCountInString(name)
	if n < MinNameLen || n > MaxNameLen {
		return "", fmt.Errorf("name must be %d to %d characters", MinNameLen, MaxNameLen)
	}
	for _, r := range name {
		if unicode.IsControl(r) || unicode.Is(unicode.Cf, r) {
			return "", errors.New("name contains control characters")
		}
	}
	return name, nil
}
