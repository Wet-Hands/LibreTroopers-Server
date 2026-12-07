// Package admin holds what GMs do to players, bans and invites, with
// the rules that keep a galaxy manageable (a GM can't demote or ban
// themselves, the last GM can't be demoted). The admin panel's API and
// the command-line tools both use it, and everything it changes goes in
// the audit log.
package admin

import (
	"context"
	"crypto/rand"
	"database/sql"
	"encoding/json"
	"errors"
	"fmt"
	"math/big"
	"net/http"
	"regexp"
	"strings"
	"time"

	"github.com/wet-hands/libretroopers-server/internal/players"
	"github.com/wet-hands/libretroopers-server/internal/store"
	"github.com/wet-hands/libretroopers-server/internal/store/db"
)

// ConsoleFingerprint is the account that login links from the command
// line sign in as. It has no key, so no one can log in as it with one.
const ConsoleFingerprint = "console"

// Error is a refused admin action, with the HTTP status and stable code
// the API answers with.
type Error struct {
	Status  int
	Code    string
	Message string
}

func (e *Error) Error() string { return e.Message }

func fail(status int, code, format string, args ...any) *Error {
	return &Error{Status: status, Code: code, Message: fmt.Sprintf(format, args...)}
}

var fingerprintRE = regexp.MustCompile(`^[0-9a-f]{64}$`)

// ValidFingerprint reports whether fp looks like a key fingerprint: 64
// lowercase hex characters.
func ValidFingerprint(fp string) bool {
	return fingerprintRE.MatchString(fp)
}

// Service performs admin actions.
type Service struct {
	store *store.Store
	now   func() time.Time
}

// New returns an admin service.
func New(st *store.Store) *Service {
	return &Service{store: st, now: func() time.Time { return time.Now().UTC() }}
}

// Player is a player as GMs see them.
type Player struct {
	db.Player
	// Ban is the player's active local ban, if any.
	Ban *db.Ban
}

// LoggedIn reports whether the player has ever logged in with their key.
// GMs added by fingerprint haven't until they first do.
func (p Player) LoggedIn() bool { return p.PublicKey != nil }

// ListPlayers returns players, oldest first. status filters by status
// ("pending", "active"); "" returns everyone.
func (s *Service) ListPlayers(ctx context.Context, status string) ([]Player, error) {
	list, err := s.store.ListPlayers(ctx)
	if err != nil {
		return nil, err
	}
	bans, err := s.activeBans(ctx)
	if err != nil {
		return nil, err
	}
	out := make([]Player, 0, len(list))
	for _, p := range list {
		if p.Fingerprint == ConsoleFingerprint || (status != "" && p.Status != status) {
			continue
		}
		out = append(out, Player{Player: p, Ban: bans[p.Fingerprint]})
	}
	return out, nil
}

// GetPlayer returns one player.
func (s *Service) GetPlayer(ctx context.Context, fingerprint string) (Player, error) {
	return s.getPlayer(ctx, s.store.Queries, fingerprint)
}

func (s *Service) getPlayer(ctx context.Context, q *db.Queries, fingerprint string) (Player, error) {
	p, err := q.GetPlayer(ctx, fingerprint)
	if errors.Is(err, sql.ErrNoRows) || fingerprint == ConsoleFingerprint {
		return Player{}, fail(http.StatusNotFound, "not_found", "no player with fingerprint %s", fingerprint)
	}
	if err != nil {
		return Player{}, err
	}
	ban, err := q.ActiveBan(ctx, db.ActiveBanParams{Fingerprint: fingerprint, Now: sql.NullTime{Time: s.now(), Valid: true}})
	switch {
	case errors.Is(err, sql.ErrNoRows):
		return Player{Player: p}, nil
	case err != nil:
		return Player{}, err
	case ban.Source != "local":
		return Player{Player: p}, nil
	}
	return Player{Player: p, Ban: &ban}, nil
}

func (s *Service) activeBans(ctx context.Context) (map[string]*db.Ban, error) {
	bans, err := s.store.ListLocalBans(ctx)
	if err != nil {
		return nil, err
	}
	now := s.now()
	out := map[string]*db.Ban{}
	for i := range bans {
		b := &bans[i]
		if !b.ExpiresAt.Valid || b.ExpiresAt.Time.After(now) {
			out[b.Fingerprint] = b
		}
	}
	return out, nil
}

// CountPlayers returns how many players have each status.
func (s *Service) CountPlayers(ctx context.Context) (map[string]int64, error) {
	rows, err := s.store.CountPlayersByStatus(ctx)
	if err != nil {
		return nil, err
	}
	out := map[string]int64{}
	for _, r := range rows {
		out[r.Status] = r.N
	}
	return out, nil
}

// EnsureConsole creates the account that command-line login links sign
// in as, or makes it an active GM again.
func (s *Service) EnsureConsole(ctx context.Context) error {
	return s.store.UpsertConsole(ctx)
}

// Approve lets a pending player in.
func (s *Service) Approve(ctx context.Context, actor, fingerprint string) (Player, error) {
	var out Player
	err := s.store.InTx(ctx, func(q *db.Queries) error {
		p, err := s.getPlayer(ctx, q, fingerprint)
		if err != nil {
			return err
		}
		if p.Status != players.StatusPending {
			return fail(http.StatusConflict, "not_pending", "%s is not waiting for approval", displayName(p.Player))
		}
		if _, err := q.SetPlayerStatus(ctx, db.SetPlayerStatusParams{Status: players.StatusActive, Fingerprint: fingerprint}); err != nil {
			return err
		}
		p.Status = players.StatusActive
		out = p
		return Audit(ctx, q, actor, "player.approve", map[string]any{"fingerprint": fingerprint, "name": p.Name})
	})
	return out, err
}

// Reject deletes a pending player's account. They can register again,
// unless they are also banned.
func (s *Service) Reject(ctx context.Context, actor, fingerprint string) error {
	return s.store.InTx(ctx, func(q *db.Queries) error {
		p, err := s.getPlayer(ctx, q, fingerprint)
		if err != nil {
			return err
		}
		if p.Status != players.StatusPending {
			return fail(http.StatusConflict, "not_pending", "only accounts waiting for approval can be rejected; ban %s instead", displayName(p.Player))
		}
		if _, err := q.DeletePendingPlayer(ctx, fingerprint); err != nil {
			return err
		}
		return Audit(ctx, q, actor, "player.reject", map[string]any{"fingerprint": fingerprint, "name": p.Name})
	})
}

// SetRole makes a player a GM or an ordinary player. Making an unknown
// fingerprint a GM creates the account, ready for that key's first login.
func (s *Service) SetRole(ctx context.Context, actor, fingerprint, role string) (Player, error) {
	if role != players.RoleGM && role != players.RolePlayer {
		return Player{}, fail(http.StatusBadRequest, "invalid_request", "role must be %q or %q", players.RoleGM, players.RolePlayer)
	}
	if fingerprint == actor {
		return Player{}, fail(http.StatusConflict, "own_account", "you can't change your own role")
	}
	var out Player
	err := s.store.InTx(ctx, func(q *db.Queries) error {
		p, err := s.getPlayer(ctx, q, fingerprint)
		var adminErr *Error
		switch {
		case errors.As(err, &adminErr) && adminErr.Status == http.StatusNotFound && role == players.RoleGM && fingerprint != ConsoleFingerprint:
			if !ValidFingerprint(fingerprint) {
				return fail(http.StatusBadRequest, "invalid_fingerprint", "a fingerprint is 64 characters of 0-9 and a-f")
			}
			if err := q.UpsertGM(ctx, fingerprint); err != nil {
				return err
			}
			if out, err = s.getPlayer(ctx, q, fingerprint); err != nil {
				return err
			}
			return Audit(ctx, q, actor, "gm.add", map[string]any{"fingerprint": fingerprint})
		case err != nil:
			return err
		}
		if role == players.RoleGM && p.Status == players.StatusPending {
			// Making someone a GM vouches for them.
			if _, err := q.SetPlayerStatus(ctx, db.SetPlayerStatusParams{Status: players.StatusActive, Fingerprint: fingerprint}); err != nil {
				return err
			}
			p.Status = players.StatusActive
			if err := Audit(ctx, q, actor, "player.approve", map[string]any{"fingerprint": fingerprint, "name": p.Name}); err != nil {
				return err
			}
		}
		if p.Role == role {
			out = p
			return nil
		}
		if role == players.RolePlayer {
			gms, err := q.CountGMs(ctx)
			if err != nil {
				return err
			}
			if gms <= 1 {
				return fail(http.StatusConflict, "last_gm", "%s is the galaxy's last GM", displayName(p.Player))
			}
		}
		if _, err := q.SetPlayerRole(ctx, db.SetPlayerRoleParams{Role: role, Fingerprint: fingerprint}); err != nil {
			return err
		}
		p.Role = role
		out = p
		return Audit(ctx, q, actor, "player.role", map[string]any{"fingerprint": fingerprint, "name": p.Name, "role": role})
	})
	return out, err
}

// Ban categories, as stored.
var BanCategories = []string{"cheating", "harassment", "griefing", "other"}

// BanInput describes a ban.
type BanInput struct {
	Category string
	// Reason is private to GMs.
	Reason string
	// ExpiresAt ends the ban; the zero time means never.
	ExpiresAt time.Time
}

// Ban bans a player from the galaxy and ends their sessions. Banning
// again replaces the ban.
func (s *Service) Ban(ctx context.Context, actor, fingerprint string, in BanInput) (Player, error) {
	if !contains(BanCategories, in.Category) {
		return Player{}, fail(http.StatusBadRequest, "invalid_request", "category must be one of %s", strings.Join(BanCategories, ", "))
	}
	if len(in.Reason) > 1000 {
		return Player{}, fail(http.StatusBadRequest, "invalid_request", "reason is longer than 1000 characters")
	}
	now := s.now()
	if !in.ExpiresAt.IsZero() && !in.ExpiresAt.After(now) {
		return Player{}, fail(http.StatusBadRequest, "invalid_request", "expires_at is in the past")
	}
	if fingerprint == actor {
		return Player{}, fail(http.StatusConflict, "own_account", "you can't ban yourself")
	}
	var out Player
	err := s.store.InTx(ctx, func(q *db.Queries) error {
		p, err := s.getPlayer(ctx, q, fingerprint)
		if err != nil {
			return err
		}
		if p.Role == players.RoleGM {
			return fail(http.StatusConflict, "is_gm", "%s is a GM; make them a player first", displayName(p.Player))
		}
		exp := sql.NullTime{Time: in.ExpiresAt.UTC(), Valid: !in.ExpiresAt.IsZero()}
		if err := q.CreateBan(ctx, db.CreateBanParams{Fingerprint: fingerprint, Source: "local", Category: in.Category, Reason: in.Reason, ExpiresAt: exp, CreatedAt: now}); err != nil {
			return err
		}
		if err := q.DeletePlayerSessions(ctx, fingerprint); err != nil {
			return err
		}
		if out, err = s.getPlayer(ctx, q, fingerprint); err != nil {
			return err
		}
		details := map[string]any{"fingerprint": fingerprint, "name": p.Name, "category": in.Category}
		if exp.Valid {
			details["expires_at"] = exp.Time.Format(time.RFC3339)
		}
		return Audit(ctx, q, actor, "player.ban", details)
	})
	return out, err
}

// Unban lifts a player's local ban.
func (s *Service) Unban(ctx context.Context, actor, fingerprint string) error {
	return s.store.InTx(ctx, func(q *db.Queries) error {
		n, err := q.DeleteLocalBan(ctx, fingerprint)
		if err != nil {
			return err
		}
		if n == 0 {
			return fail(http.StatusNotFound, "not_found", "%s is not banned", fingerprint)
		}
		return Audit(ctx, q, actor, "player.unban", map[string]any{"fingerprint": fingerprint})
	})
}

// Invite limits.
const (
	MaxInviteUses   = 10000
	MaxInviteExpiry = 365 * 24 * time.Hour
)

// CreateInvite makes an invite code for uses players, valid for expires
// (0 for never).
func (s *Service) CreateInvite(ctx context.Context, actor string, uses int, expires time.Duration) (db.Invite, error) {
	if uses < 1 || uses > MaxInviteUses {
		return db.Invite{}, fail(http.StatusBadRequest, "invalid_request", "uses must be 1 to %d", MaxInviteUses)
	}
	if expires < 0 || expires > MaxInviteExpiry {
		return db.Invite{}, fail(http.StatusBadRequest, "invalid_request", "an invite can last at most %d days", int(MaxInviteExpiry.Hours()/24))
	}
	code, err := InviteCode()
	if err != nil {
		return db.Invite{}, err
	}
	now := s.now()
	inv := db.Invite{Code: code, CreatedBy: actor, UsesLeft: int64(uses), CreatedAt: now}
	if expires > 0 {
		inv.ExpiresAt = sql.NullTime{Time: now.Add(expires), Valid: true}
	}
	err = s.store.InTx(ctx, func(q *db.Queries) error {
		if err := q.CreateInvite(ctx, db.CreateInviteParams{Code: code, CreatedBy: actor, UsesLeft: inv.UsesLeft, ExpiresAt: inv.ExpiresAt, CreatedAt: now}); err != nil {
			return err
		}
		details := map[string]any{"code": code, "uses": uses}
		if inv.ExpiresAt.Valid {
			details["expires_at"] = inv.ExpiresAt.Time.Format(time.RFC3339)
		}
		return Audit(ctx, q, actor, "invite.create", details)
	})
	return inv, err
}

// ListInvites returns invites, newest first.
func (s *Service) ListInvites(ctx context.Context) ([]db.Invite, error) {
	return s.store.ListInvites(ctx)
}

// DeleteInvite revokes an invite code.
func (s *Service) DeleteInvite(ctx context.Context, actor, code string) error {
	return s.store.InTx(ctx, func(q *db.Queries) error {
		n, err := q.DeleteInvite(ctx, code)
		if err != nil {
			return err
		}
		if n == 0 {
			return fail(http.StatusNotFound, "not_found", "no invite %s", code)
		}
		return Audit(ctx, q, actor, "invite.delete", map[string]any{"code": code})
	})
}

// MaxAuditPage caps one page of the audit log.
const MaxAuditPage = 500

// AuditLog returns up to limit entries older than before (0 for the
// newest), newest first.
func (s *Service) AuditLog(ctx context.Context, before int64, limit int) ([]db.AuditLog, error) {
	limit = min(max(limit, 1), MaxAuditPage)
	if before <= 0 {
		return s.store.ListAudit(ctx, int64(limit))
	}
	return s.store.ListAuditBefore(ctx, db.ListAuditBeforeParams{BeforeID: before, MaxRows: int64(limit)})
}

// InviteCode makes a code like K7QM-WX3R, avoiding look-alike characters.
func InviteCode() (string, error) {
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

// Audit records an action in the audit log.
func Audit(ctx context.Context, q *db.Queries, actor, action string, details map[string]any) error {
	raw, err := json.Marshal(details)
	if err != nil {
		return err
	}
	return q.InsertAudit(ctx, db.InsertAuditParams{Actor: actor, Action: action, Details: string(raw)})
}

func displayName(p db.Player) string {
	if p.Name != "" {
		return p.Name
	}
	return p.Fingerprint
}

func contains(list []string, s string) bool {
	for _, v := range list {
		if v == s {
			return true
		}
	}
	return false
}
