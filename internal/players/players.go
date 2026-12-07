// Package players owns profiles, progression (XP, level, currency,
// unlocks) and trust levels. New accounts start on probation (trust
// level 0): they can't host, and their contribution counts at a reduced
// rate up to an hourly cap, until they graduate after enough accepted
// missions and account age.
package players

import (
	"context"
	"crypto/rand"
	"database/sql"
	"encoding/hex"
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

// ConsoleID is the account that command-line login links sign in as. It
// has no way to log in of its own.
const ConsoleID = "console"

// Name length limits, in characters.
const (
	MinNameLen = 2
	MaxNameLen = 32
)

// ErrNotFound means no player has the ID.
var ErrNotFound = errors.New("player not found")

// NewID returns a random account ID: 32 hex characters, unlike the 64 of
// a key fingerprint. Accounts made before accounts had IDs of their own
// keep their first key's fingerprint as their ID.
func NewID() (string, error) {
	b := make([]byte, 16)
	if _, err := rand.Read(b); err != nil {
		return "", err
	}
	return hex.EncodeToString(b), nil
}

// Profile is what a player sees about themselves.
type Profile struct {
	ID                string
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
func GetProfile(ctx context.Context, st *store.Store, id string) (Profile, error) {
	p, err := st.GetPlayer(ctx, id)
	if errors.Is(err, sql.ErrNoRows) {
		return Profile{}, ErrNotFound
	}
	if err != nil {
		return Profile{}, err
	}
	prof := Profile{
		ID:                p.ID,
		Name:              p.Name,
		Role:              p.Role,
		Status:            p.Status,
		TrustLevel:        p.TrustLevel,
		MissionsCompleted: p.MissionsCompleted,
		CreatedAt:         p.CreatedAt,
		Level:             1,
		Unlocks:           []string{},
	}
	prog, err := st.GetProgress(ctx, id)
	switch {
	case errors.Is(err, sql.ErrNoRows):
		// GMs added by fingerprint have no progress until their first login.
	case err != nil:
		return Profile{}, err
	default:
		prof.XP, prof.Level, prof.Currency = prog.Xp, prog.Level, prog.Currency
		if err := json.Unmarshal([]byte(prog.Unlocks), &prof.Unlocks); err != nil {
			return Profile{}, fmt.Errorf("player %s unlocks: %w", id, err)
		}
	}
	return prof, nil
}

// NewPlayer describes an account to create.
type NewPlayer struct {
	// ID is the account's ID; "" makes a new random one.
	ID     string
	Name   string
	Role   string // RolePlayer if empty
	Status string
	Now    time.Time
}

// Create adds an account with empty progress, and
// returns the ID. Players start on probation; GMs don't.
func Create(ctx context.Context, q *db.Queries, np NewPlayer) (string, error) {
	id := np.ID
	if id == "" {
		var err error
		if id, err = NewID(); err != nil {
			return "", err
		}
	}
	role, trust := np.Role, int64(0)
	if role == "" {
		role = RolePlayer
	}
	if role == RoleGM {
		trust = 1
	}
	if err := q.CreatePlayer(ctx, db.CreatePlayerParams{
		ID:         id,
		Name:       np.Name,
		Role:       role,
		Status:     np.Status,
		TrustLevel: trust,
		CreatedAt:  np.Now,
	}); err != nil {
		return "", err
	}
	return id, q.CreateProgress(ctx, id)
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

// Credentials are an account's ways to log in.
type Credentials struct {
	Keys       []db.PlayerKey
	Identities []db.PlayerIdentity
	Passkeys   []db.Passkey
}

// Count is how many ways to log in the account has.
func (c Credentials) Count() int {
	return len(c.Keys) + len(c.Identities) + len(c.Passkeys)
}

// BanSubjects are the ban subjects a ban on the account also covers:
// its key fingerprints and provider identities. Passkeys are left out;
// a new one costs nothing.
func (c Credentials) BanSubjects() []string {
	out := make([]string, 0, len(c.Keys)+len(c.Identities))
	for _, k := range c.Keys {
		out = append(out, k.Fingerprint)
	}
	for _, i := range c.Identities {
		out = append(out, IdentitySubject(i.Issuer, i.Subject))
	}
	return out
}

// IdentitySubject is a provider identity's ban subject.
func IdentitySubject(issuer, subject string) string {
	return issuer + "#" + subject
}

// ListCredentials returns an account's ways to log in.
func ListCredentials(ctx context.Context, q *db.Queries, id string) (Credentials, error) {
	var c Credentials
	var err error
	if c.Keys, err = q.ListPlayerKeys(ctx, id); err != nil {
		return c, err
	}
	if c.Identities, err = q.ListPlayerIdentities(ctx, id); err != nil {
		return c, err
	}
	c.Passkeys, err = q.ListPlayerPasskeys(ctx, id)
	return c, err
}
