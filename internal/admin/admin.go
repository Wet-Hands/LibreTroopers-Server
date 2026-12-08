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

	"github.com/wet-hands/libretroopers-server/internal/clans"
	"github.com/wet-hands/libretroopers-server/internal/players"
	"github.com/wet-hands/libretroopers-server/internal/roles"
	"github.com/wet-hands/libretroopers-server/internal/store"
	"github.com/wet-hands/libretroopers-server/internal/store/db"
)

// ConsoleID is the account that login links from the command line sign
// in as.
const ConsoleID = players.ConsoleID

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
	Credentials players.Credentials
	// Ban is the player's active local ban, if any.
	Ban *db.Ban
	// Roles are the roles the player holds, ended ones included, highest
	// first.
	Roles []roles.Held
}

// LoggedIn reports whether the player has ever logged in. A GM added by
// fingerprint hasn't until that key first does: until then the account
// has no name.
func (p Player) LoggedIn() bool {
	if p.Name != "" || len(p.Credentials.Identities) > 0 || len(p.Credentials.Passkeys) > 0 {
		return true
	}
	for _, k := range p.Credentials.Keys {
		if k.PublicKey != nil {
			return true
		}
	}
	return false
}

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
	creds := map[string]*players.Credentials{}
	cred := func(id string) *players.Credentials {
		if creds[id] == nil {
			creds[id] = &players.Credentials{}
		}
		return creds[id]
	}
	keys, err := s.store.ListAllKeys(ctx)
	if err != nil {
		return nil, err
	}
	for _, k := range keys {
		c := cred(k.PlayerID)
		c.Keys = append(c.Keys, k)
	}
	ids, err := s.store.ListAllIdentities(ctx)
	if err != nil {
		return nil, err
	}
	for _, i := range ids {
		c := cred(i.PlayerID)
		c.Identities = append(c.Identities, i)
	}
	pks, err := s.store.ListAllPasskeys(ctx)
	if err != nil {
		return nil, err
	}
	for _, pk := range pks {
		c := cred(pk.PlayerID)
		c.Passkeys = append(c.Passkeys, pk)
	}
	held, err := roles.HeldByAll(ctx, s.store.Queries)
	if err != nil {
		return nil, err
	}

	out := make([]Player, 0, len(list))
	for _, p := range list {
		if p.ID == ConsoleID || (status != "" && p.Status != status) {
			continue
		}
		pl := Player{Player: p, Ban: bans[p.ID], Roles: held[p.ID]}
		if c := creds[p.ID]; c != nil {
			pl.Credentials = *c
		}
		out = append(out, pl)
	}
	return out, nil
}

// GetPlayer returns one player.
func (s *Service) GetPlayer(ctx context.Context, id string) (Player, error) {
	return s.getPlayer(ctx, s.store.Queries, id)
}

func (s *Service) getPlayer(ctx context.Context, q *db.Queries, id string) (Player, error) {
	p, err := q.GetPlayer(ctx, id)
	if errors.Is(err, sql.ErrNoRows) || id == ConsoleID {
		return Player{}, fail(http.StatusNotFound, "not_found", "no player with ID %s", id)
	}
	if err != nil {
		return Player{}, err
	}
	creds, err := players.ListCredentials(ctx, q, id)
	if err != nil {
		return Player{}, err
	}
	held, err := roles.HeldByAll(ctx, q)
	if err != nil {
		return Player{}, err
	}
	out := Player{Player: p, Credentials: creds, Roles: held[id]}
	ban, err := q.ActiveBan(ctx, db.ActiveBanParams{Subjects: []string{id}, Now: sql.NullTime{Time: s.now(), Valid: true}})
	switch {
	case errors.Is(err, sql.ErrNoRows):
	case err != nil:
		return Player{}, err
	case ban.Source == "local":
		out.Ban = &ban
	}
	return out, nil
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
			out[b.Subject] = b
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
func (s *Service) Approve(ctx context.Context, actor, id string) (Player, error) {
	var out Player
	err := s.store.InTx(ctx, func(q *db.Queries) error {
		p, err := s.getPlayer(ctx, q, id)
		if err != nil {
			return err
		}
		if p.Status != players.StatusPending {
			return fail(http.StatusConflict, "not_pending", "%s is not waiting for approval", displayName(p.Player))
		}
		if _, err := q.SetPlayerStatus(ctx, db.SetPlayerStatusParams{Status: players.StatusActive, ID: id}); err != nil {
			return err
		}
		p.Status = players.StatusActive
		out = p
		return Audit(ctx, q, actor, "player.approve", map[string]any{"player": id, "name": p.Name})
	})
	return out, err
}

// Reject deletes a pending player's account. They can register again,
// unless they are also banned.
func (s *Service) Reject(ctx context.Context, actor, id string) error {
	return s.store.InTx(ctx, func(q *db.Queries) error {
		p, err := s.getPlayer(ctx, q, id)
		if err != nil {
			return err
		}
		if p.Status != players.StatusPending {
			return fail(http.StatusConflict, "not_pending", "only accounts waiting for approval can be rejected; ban %s instead", displayName(p.Player))
		}
		if _, err := q.DeletePendingPlayer(ctx, id); err != nil {
			return err
		}
		return Audit(ctx, q, actor, "player.reject", map[string]any{"player": id, "name": p.Name})
	})
}

// AddGM makes the owner of a key a GM, by the key's fingerprint. For a key
// that has no account yet, it creates one, ready for that key's first
// login.
func (s *Service) AddGM(ctx context.Context, actor, fingerprint string) (Player, error) {
	if !ValidFingerprint(fingerprint) {
		return Player{}, fail(http.StatusBadRequest, "invalid_fingerprint", "a fingerprint is 64 characters of 0-9 and a-f")
	}
	var out Player
	err := s.store.InTx(ctx, func(q *db.Queries) error {
		k, err := q.GetKey(ctx, fingerprint)
		switch {
		case err == nil:
			if k.PlayerID == actor {
				return fail(http.StatusConflict, "own_account", "that is your own key")
			}
			p, err := s.getPlayer(ctx, q, k.PlayerID)
			if err != nil {
				return err
			}
			if p.Status == players.StatusPending {
				// Making someone a GM vouches for them.
				if _, err := q.SetPlayerStatus(ctx, db.SetPlayerStatusParams{Status: players.StatusActive, ID: p.ID}); err != nil {
					return err
				}
				if err := Audit(ctx, q, actor, "player.approve", map[string]any{"player": p.ID, "name": p.Name}); err != nil {
					return err
				}
			}
			if err := roles.GiveGamemaster(ctx, q, actor, p.ID, s.now()); err != nil {
				return err
			}
			out, err = s.getPlayer(ctx, q, p.ID)
			return err
		case !errors.Is(err, sql.ErrNoRows):
			return err
		}
		now := s.now()
		id, err := players.Create(ctx, q, players.NewPlayer{Trusted: true, Status: players.StatusActive, Now: now})
		if err != nil {
			return err
		}
		if err := q.AddKey(ctx, db.AddKeyParams{Fingerprint: fingerprint, PlayerID: id, AddedAt: now}); err != nil {
			return err
		}
		if err := roles.GiveGamemaster(ctx, q, actor, id, now); err != nil {
			return err
		}
		if out, err = s.getPlayer(ctx, q, id); err != nil {
			return err
		}
		return Audit(ctx, q, actor, "gm.add", map[string]any{"player": id, "fingerprint": fingerprint})
	})
	return out, err
}

// ReplaceKey gives a player a new key in place of all their keys, for a
// player who lost theirs. The new key is known by its fingerprint until
// it first logs in. The player's sessions end.
func (s *Service) ReplaceKey(ctx context.Context, actor, id, fingerprint string) (Player, error) {
	fingerprint = strings.ToLower(strings.TrimSpace(fingerprint))
	if !ValidFingerprint(fingerprint) {
		return Player{}, fail(http.StatusBadRequest, "invalid_fingerprint", "a fingerprint is 64 characters of 0-9 and a-f")
	}
	var out Player
	err := s.store.InTx(ctx, func(q *db.Queries) error {
		p, err := s.getPlayer(ctx, q, id)
		if err != nil {
			return err
		}
		if err := s.outranks(ctx, q, actor, id); err != nil {
			return err
		}
		k, err := q.GetKey(ctx, fingerprint)
		switch {
		case err == nil && k.PlayerID != id:
			return fail(http.StatusConflict, "key_in_use", "that key belongs to another account")
		case err != nil && !errors.Is(err, sql.ErrNoRows):
			return err
		}
		if err := q.DeletePlayerKeys(ctx, id); err != nil {
			return err
		}
		if err := q.AddKey(ctx, db.AddKeyParams{Fingerprint: fingerprint, PlayerID: id, AddedAt: s.now()}); err != nil {
			return err
		}
		if err := q.DeletePlayerSessions(ctx, id); err != nil {
			return err
		}
		old := make([]string, 0, len(p.Credentials.Keys))
		for _, k := range p.Credentials.Keys {
			old = append(old, k.Fingerprint)
		}
		if out, err = s.getPlayer(ctx, q, id); err != nil {
			return err
		}
		return Audit(ctx, q, actor, "player.key.replace", map[string]any{"player": id, "name": p.Name, "fingerprint": fingerprint, "old": old})
	})
	return out, err
}

// DeleteAccount deletes a player's account: their progress, sessions and
// ways to log in. Their bans stay, so a banned player can't come back by
// signing up again with the same key or provider account.
func (s *Service) DeleteAccount(ctx context.Context, actor, id string) error {
	if id == actor {
		return fail(http.StatusConflict, "own_account", "delete your own account from your account page")
	}
	return s.store.InTx(ctx, func(q *db.Queries) error {
		p, err := s.getPlayer(ctx, q, id)
		if err != nil {
			return err
		}
		if err := s.outranks(ctx, q, actor, id); err != nil {
			return err
		}
		if err := DeleteAccount(ctx, q, p.Player); err != nil {
			return err
		}
		return Audit(ctx, q, actor, "player.delete", map[string]any{"player": id, "name": p.Name})
	})
}

// DeleteAccount deletes an account, unless it is the console or the
// galaxy's last administrator.
func DeleteAccount(ctx context.Context, q *db.Queries, p db.Player) error {
	if p.ID == ConsoleID {
		return fail(http.StatusConflict, "console", "the server console account can't be deleted")
	}
	now := time.Now().UTC()
	access, err := roles.Load(ctx, q, p.ID, now)
	if err != nil {
		return err
	}
	if access.Admin() {
		n, err := roles.CountAdministrators(ctx, q, now)
		if err != nil {
			return err
		}
		if n <= 1 {
			return fail(http.StatusConflict, "last_administrator", "%s is the galaxy's last administrator", displayName(p))
		}
	}
	if err := clans.AccountDeleted(ctx, q, p.ID); err != nil {
		return err
	}
	_, err = q.DeletePlayer(ctx, p.ID)
	return err
}

// outranks refuses to act on a player the actor doesn't outrank: anyone
// with Administrator, or anyone ranked at or above the actor.
func (s *Service) outranks(ctx context.Context, q *db.Queries, actorID, targetID string) error {
	now := s.now()
	actor, err := roles.Load(ctx, q, actorID, now)
	if err != nil {
		return err
	}
	target, err := roles.Load(ctx, q, targetID, now)
	if err != nil {
		return err
	}
	if actor.Outranks(target) {
		return nil
	}
	if target.Admin() {
		return fail(http.StatusConflict, "is_administrator", "that player has Administrator; take it away first")
	}
	return fail(http.StatusForbidden, "outranked", "that player is ranked at or above you")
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

// Ban bans a player from the galaxy and ends their sessions. The ban
// covers the account and its keys and provider identities. Banning again
// replaces the ban.
func (s *Service) Ban(ctx context.Context, actor, id string, in BanInput) (Player, error) {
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
	if id == actor {
		return Player{}, fail(http.StatusConflict, "own_account", "you can't ban yourself")
	}
	var out Player
	err := s.store.InTx(ctx, func(q *db.Queries) error {
		p, err := s.getPlayer(ctx, q, id)
		if err != nil {
			return err
		}
		if err := s.outranks(ctx, q, actor, id); err != nil {
			return err
		}
		exp := sql.NullTime{Time: in.ExpiresAt.UTC(), Valid: !in.ExpiresAt.IsZero()}
		for _, subject := range append([]string{id}, p.Credentials.BanSubjects()...) {
			if err := q.CreateBan(ctx, db.CreateBanParams{Subject: subject, Source: "local", Category: in.Category, Reason: in.Reason, ExpiresAt: exp, CreatedAt: now}); err != nil {
				return err
			}
		}
		if err := q.DeletePlayerSessions(ctx, id); err != nil {
			return err
		}
		if out, err = s.getPlayer(ctx, q, id); err != nil {
			return err
		}
		details := map[string]any{"player": id, "name": p.Name, "category": in.Category}
		if exp.Valid {
			details["expires_at"] = exp.Time.Format(time.RFC3339)
		}
		return Audit(ctx, q, actor, "player.ban", details)
	})
	return out, err
}

// Unban lifts a player's local ban, from the account and its keys and
// provider identities.
func (s *Service) Unban(ctx context.Context, actor, id string) error {
	return s.store.InTx(ctx, func(q *db.Queries) error {
		creds, err := players.ListCredentials(ctx, q, id)
		if err != nil {
			return err
		}
		n, err := q.DeleteLocalBan(ctx, id)
		if err != nil {
			return err
		}
		if n == 0 {
			return fail(http.StatusNotFound, "not_found", "%s is not banned", id)
		}
		for _, subject := range creds.BanSubjects() {
			if _, err := q.DeleteLocalBan(ctx, subject); err != nil {
				return err
			}
		}
		return Audit(ctx, q, actor, "player.unban", map[string]any{"player": id})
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
	return p.ID
}

func contains(list []string, s string) bool {
	for _, v := range list {
		if v == s {
			return true
		}
	}
	return false
}
