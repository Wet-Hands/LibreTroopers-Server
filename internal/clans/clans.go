// Package clans holds clans: groups of players within the player faction.
// A clan has a name, a tag shown as [TAG], a description, a logo, and
// ranks of its own, from its one leader down to its members. A player is
// in at most one clan.
//
// Players join a clan as it allows: at once (open), by asking and being
// accepted (request), or only with an invite code (invite). Invite codes
// work whatever the join mode.
//
// Ranks work like the galaxy's roles: members with a rank's permissions
// can act on members ranked below them, and only on ranks below their
// own. The leader can do everything, hand the clan to another member, and
// disband it. Moderators (the galaxy's Moderate clans permission) can
// change a clan's details, remove its logo or members, and disband it.
package clans

import (
	"bytes"
	"context"
	"crypto/rand"
	"crypto/sha256"
	"database/sql"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"image"
	_ "image/jpeg" // logo sizes
	_ "image/png"  // logo sizes
	"math/big"
	"net/http"
	"regexp"
	"slices"
	"strings"
	"time"
	"unicode"
	"unicode/utf8"

	"github.com/wet-hands/libretroopers-server/internal/store"
	"github.com/wet-hands/libretroopers-server/internal/store/db"
)

// Permission is something a clan rank lets its members do.
type Permission string

// The clan permissions. The leader has them all.
const (
	EditClan    Permission = "edit_clan"
	Recruit     Permission = "recruit"
	Remove      Permission = "remove_members"
	ManageRanks Permission = "manage_ranks"
)

// Info describes a clan permission.
type Info struct {
	ID    Permission
	Label string
	Help  string
}

// Catalog lists the clan permissions.
var Catalog = []Info{
	{EditClan, "Edit the clan", "Change its name, tag, description, logo and how players join."},
	{Recruit, "Recruit", "Accept and turn down requests to join, and make invite codes."},
	{Remove, "Remove members", "Remove members ranked below them."},
	{ManageRanks, "Manage ranks", "Create and change ranks below their own, and give them to members ranked below them."},
}

// Join modes.
const (
	JoinOpen    = "open"
	JoinRequest = "request"
	JoinInvite  = "invite"
)

// Rank kinds: every clan has one leader rank and one member rank.
const (
	KindLeader = "leader"
	KindMember = "member"
)

// Limits.
const (
	MinNameLength     = 3
	MaxNameLength     = 32
	MaxDescription    = 1000
	MaxRequestMessage = 300
	MaxRanks          = 20
	MaxRankName       = 24
	MaxLogoBytes      = 256 << 10
	MaxLogoSide       = 1024
	MaxInviteUses     = 500
	MaxInviteExpiry   = 30 * 24 * time.Hour
	MaxInvites        = 50
)

var (
	tagRE   = regexp.MustCompile(`^[A-Z0-9]{2,5}$`)
	colorRE = regexp.MustCompile(`^#[0-9a-fA-F]{6}$`)
)

// ErrNotFound means there is no such clan, member, rank, request or code.
var ErrNotFound = errors.New("not found")

// Error is a refused action, with the HTTP status and stable code the API
// answers with.
type Error struct {
	Status  int
	Code    string
	Message string
}

func (e *Error) Error() string { return e.Message }

func fail(status int, code, format string, args ...any) *Error {
	return &Error{Status: status, Code: code, Message: fmt.Sprintf(format, args...)}
}

// Actor is who acts on a clan.
type Actor struct {
	PlayerID string
	// Moderator has the galaxy's Moderate clans permission.
	Moderator bool
}

// Rank is a clan rank with its permissions decoded.
type Rank struct {
	db.ClanRole
	Perms []Permission
}

// Has reports whether the rank grants p. The leader has everything.
func (r Rank) Has(p Permission) bool {
	return r.Kind == KindLeader || slices.Contains(r.Perms, p)
}

// Member is a clan member. ID is the membership's, which is public; the
// player's account ID isn't.
type Member struct {
	ID       int64
	PlayerID string
	Name     string
	RankID   int64
	JoinedAt time.Time
}

// Clan is a clan with its ranks (highest first) and members (oldest first).
type Clan struct {
	db.Clan
	Ranks   []Rank
	Members []Member
}

// Rank returns one of the clan's ranks.
func (c Clan) Rank(id int64) (Rank, bool) {
	for _, r := range c.Ranks {
		if r.ID == id {
			return r, true
		}
	}
	return Rank{}, false
}

// RankOf returns a member's rank.
func (c Clan) RankOf(m Member) Rank {
	r, _ := c.Rank(m.RankID)
	return r
}

// Member returns a member by membership ID.
func (c Clan) Member(id int64) (Member, bool) {
	for _, m := range c.Members {
		if m.ID == id {
			return m, true
		}
	}
	return Member{}, false
}

// MemberByPlayer returns the membership of a player.
func (c Clan) MemberByPlayer(playerID string) (Member, bool) {
	for _, m := range c.Members {
		if m.PlayerID == playerID {
			return m, true
		}
	}
	return Member{}, false
}

func (c Clan) kind(k string) Rank {
	for _, r := range c.Ranks {
		if r.Kind == k {
			return r
		}
	}
	return Rank{}
}

// Leader returns the clan's leader.
func (c Clan) Leader() (Member, bool) {
	leader := c.kind(KindLeader)
	for _, m := range c.Members {
		if m.RankID == leader.ID {
			return m, true
		}
	}
	return Member{}, false
}

// Draft is a clan's details as its leader or a moderator writes them.
type Draft struct {
	Name        string
	Tag         string
	Description string
	JoinMode    string
}

// RankDraft is a rank as written.
type RankDraft struct {
	Name        string
	Color       string
	Permissions []Permission
}

// Service reads and changes clans.
type Service struct {
	store *store.Store
	now   func() time.Time
	// maxMembers is the most members a clan can have (a GM setting).
	maxMembers func() int
}

// New returns a clans service. maxMembers gives the current size limit.
func New(st *store.Store, maxMembers func() int) *Service {
	return &Service{store: st, now: func() time.Time { return time.Now().UTC() }, maxMembers: maxMembers}
}

// --- Reading ------------------------------------------------------------------

// List returns every clan with its member count, by name.
func (s *Service) List(ctx context.Context) ([]db.ListClansRow, error) {
	return s.store.ListClans(ctx)
}

// Get returns a clan with its ranks and members.
func (s *Service) Get(ctx context.Context, id int64) (Clan, error) {
	return load(ctx, s.store.Queries, id)
}

// Of returns the player's clan and membership, if they are in one.
func (s *Service) Of(ctx context.Context, playerID string) (Clan, Member, bool, error) {
	m, err := s.store.GetMembership(ctx, playerID)
	if errors.Is(err, sql.ErrNoRows) {
		return Clan{}, Member{}, false, nil
	}
	if err != nil {
		return Clan{}, Member{}, false, err
	}
	c, err := load(ctx, s.store.Queries, m.ClanID)
	if err != nil {
		return Clan{}, Member{}, false, err
	}
	me, _ := c.MemberByPlayer(playerID)
	return c, me, true, nil
}

// Requests returns the requests to join a clan, for those who recruit.
func (s *Service) Requests(ctx context.Context, actor Actor, id int64) ([]db.ListClanRequestsRow, error) {
	c, err := load(ctx, s.store.Queries, id)
	if err != nil {
		return nil, err
	}
	if _, err := may(c, actor, Recruit, false); err != nil {
		return nil, err
	}
	return s.store.ListClanRequests(ctx, id)
}

// RequestedBy returns the clans a player has asked to join.
func (s *Service) RequestedBy(ctx context.Context, playerID string) ([]db.ClanRequest, error) {
	return s.store.ListPlayerClanRequests(ctx, playerID)
}

// Invites returns a clan's invite codes, for those who recruit.
func (s *Service) Invites(ctx context.Context, actor Actor, id int64) ([]db.ClanInvite, error) {
	c, err := load(ctx, s.store.Queries, id)
	if err != nil {
		return nil, err
	}
	if _, err := may(c, actor, Recruit, false); err != nil {
		return nil, err
	}
	return s.store.ListClanInvites(ctx, id)
}

// Logo returns a clan's logo.
func (s *Service) Logo(ctx context.Context, id int64) (db.ClanLogo, error) {
	l, err := s.store.GetClanLogo(ctx, id)
	if errors.Is(err, sql.ErrNoRows) {
		return db.ClanLogo{}, ErrNotFound
	}
	return l, err
}

// --- Founding and details ---------------------------------------------------------

// Found creates a clan for the player faction, led by the player. The
// caller checks the player may found clans.
func (s *Service) Found(ctx context.Context, playerID, faction string, d Draft) (Clan, error) {
	clean, err := checkDraft(d)
	if err != nil {
		return Clan{}, err
	}
	var out Clan
	err = s.store.InTx(ctx, func(q *db.Queries) error {
		if err := notInClan(ctx, q, playerID); err != nil {
			return err
		}
		now := s.now()
		c, err := q.CreateClan(ctx, db.CreateClanParams{
			Name: clean.Name, Tag: clean.Tag, Faction: faction, Description: clean.Description, JoinMode: clean.JoinMode,
			CreatedBy: playerID, CreatedAt: now, UpdatedAt: now,
		})
		if err != nil {
			return taken(err)
		}
		leader, err := q.CreateClanRole(ctx, db.CreateClanRoleParams{ClanID: c.ID, Name: "Leader", Position: 3, Permissions: "[]", Kind: KindLeader})
		if err != nil {
			return err
		}
		if _, err := q.CreateClanRole(ctx, db.CreateClanRoleParams{ClanID: c.ID, Name: "Officer", Position: 2, Permissions: `["recruit","remove_members"]`}); err != nil {
			return err
		}
		if _, err := q.CreateClanRole(ctx, db.CreateClanRoleParams{ClanID: c.ID, Name: "Member", Position: 1, Permissions: "[]", Kind: KindMember}); err != nil {
			return err
		}
		if err := q.AddClanMember(ctx, db.AddClanMemberParams{PlayerID: playerID, ClanID: c.ID, RoleID: leader.ID, JoinedAt: now}); err != nil {
			return err
		}
		if err := q.DeletePlayerClanRequests(ctx, playerID); err != nil {
			return err
		}
		if out, err = load(ctx, q, c.ID); err != nil {
			return err
		}
		return audit(ctx, q, playerID, "clan.create", map[string]any{"clan": c.ID, "name": c.Name, "tag": c.Tag})
	})
	return out, err
}

// Update changes a clan's name, tag, description and join mode.
func (s *Service) Update(ctx context.Context, actor Actor, id int64, d Draft) (Clan, error) {
	clean, err := checkDraft(d)
	if err != nil {
		return Clan{}, err
	}
	var out Clan
	err = s.store.InTx(ctx, func(q *db.Queries) error {
		c, err := load(ctx, q, id)
		if err != nil {
			return err
		}
		asMod, err := may(c, actor, EditClan, true)
		if err != nil {
			return err
		}
		if err := q.UpdateClan(ctx, db.UpdateClanParams{ID: id, Name: clean.Name, Tag: clean.Tag, Description: clean.Description, JoinMode: clean.JoinMode, UpdatedAt: s.now()}); err != nil {
			return taken(err)
		}
		if asMod {
			if err := audit(ctx, q, actor.PlayerID, "clan.moderate.update", map[string]any{"clan": id, "name": clean.Name, "tag": clean.Tag, "was": c.Name}); err != nil {
				return err
			}
		}
		out, err = load(ctx, q, id)
		return err
	})
	return out, err
}

// SetLogo replaces a clan's logo: a PNG, JPEG or WebP image.
func (s *Service) SetLogo(ctx context.Context, actor Actor, id int64, data []byte) error {
	contentType, err := checkLogo(data)
	if err != nil {
		return err
	}
	return s.store.InTx(ctx, func(q *db.Queries) error {
		c, err := load(ctx, q, id)
		if err != nil {
			return err
		}
		if _, err := may(c, actor, EditClan, false); err != nil {
			return err
		}
		if err := q.PutClanLogo(ctx, db.PutClanLogoParams{ClanID: id, ContentType: contentType, Data: data}); err != nil {
			return err
		}
		sum := sha256.Sum256(data)
		return q.SetClanLogoHash(ctx, db.SetClanLogoHashParams{ID: id, LogoHash: hex.EncodeToString(sum[:8]), UpdatedAt: s.now()})
	})
}

// RemoveLogo removes a clan's logo.
func (s *Service) RemoveLogo(ctx context.Context, actor Actor, id int64) error {
	return s.store.InTx(ctx, func(q *db.Queries) error {
		c, err := load(ctx, q, id)
		if err != nil {
			return err
		}
		asMod, err := may(c, actor, EditClan, true)
		if err != nil {
			return err
		}
		if err := q.DeleteClanLogo(ctx, id); err != nil {
			return err
		}
		if err := q.SetClanLogoHash(ctx, db.SetClanLogoHashParams{ID: id, LogoHash: "", UpdatedAt: s.now()}); err != nil {
			return err
		}
		if asMod {
			return audit(ctx, q, actor.PlayerID, "clan.moderate.logo", map[string]any{"clan": id, "name": c.Name})
		}
		return nil
	})
}

// Disband deletes a clan. Its leader or a moderator can.
func (s *Service) Disband(ctx context.Context, actor Actor, id int64) error {
	return s.store.InTx(ctx, func(q *db.Queries) error {
		c, err := load(ctx, q, id)
		if err != nil {
			return err
		}
		leader, _ := c.Leader()
		if leader.PlayerID != actor.PlayerID && !actor.Moderator {
			return fail(http.StatusForbidden, "forbidden", "only the leader can disband the clan")
		}
		if err := q.DeleteClan(ctx, id); err != nil {
			return err
		}
		return audit(ctx, q, actor.PlayerID, "clan.disband", map[string]any{"clan": id, "name": c.Name, "tag": c.Tag, "members": len(c.Members)})
	})
}

// --- Joining and leaving ----------------------------------------------------------

// Join joins an open clan, or asks to join one that takes requests. It
// reports whether the player joined (rather than asked).
func (s *Service) Join(ctx context.Context, playerID string, id int64, message string) (bool, error) {
	message = strings.TrimSpace(message)
	if utf8.RuneCountInString(message) > MaxRequestMessage {
		return false, fail(http.StatusBadRequest, "invalid_request", "the message can be at most %d characters", MaxRequestMessage)
	}
	joined := false
	err := s.store.InTx(ctx, func(q *db.Queries) error {
		c, err := load(ctx, q, id)
		if err != nil {
			return err
		}
		if err := notInClan(ctx, q, playerID); err != nil {
			return err
		}
		switch c.JoinMode {
		case JoinOpen:
			joined = true
			return s.add(ctx, q, c, playerID)
		case JoinRequest:
			return q.CreateClanRequest(ctx, db.CreateClanRequestParams{ClanID: id, PlayerID: playerID, Message: message, CreatedAt: s.now()})
		}
		return fail(http.StatusForbidden, "invite_only", "%s only takes players with an invite code", c.Name)
	})
	return joined, err
}

// JoinWithCode joins the clan an invite code belongs to.
func (s *Service) JoinWithCode(ctx context.Context, playerID, code string) (Clan, error) {
	code = strings.ToUpper(strings.TrimSpace(code))
	var out Clan
	err := s.store.InTx(ctx, func(q *db.Queries) error {
		inv, err := q.GetClanInvite(ctx, code)
		if errors.Is(err, sql.ErrNoRows) {
			return fail(http.StatusNotFound, "invite_invalid", "that invite code isn't valid")
		}
		if err != nil {
			return err
		}
		if err := notInClan(ctx, q, playerID); err != nil {
			return err
		}
		n, err := q.UseClanInvite(ctx, db.UseClanInviteParams{Code: code, Now: sql.NullTime{Time: s.now(), Valid: true}})
		if err != nil {
			return err
		}
		if n == 0 {
			return fail(http.StatusGone, "invite_invalid", "that invite code is used up or expired")
		}
		c, err := load(ctx, q, inv.ClanID)
		if err != nil {
			return err
		}
		if err := s.add(ctx, q, c, playerID); err != nil {
			return err
		}
		out, err = load(ctx, q, c.ID)
		return err
	})
	return out, err
}

// CancelRequest withdraws a player's request to join a clan.
func (s *Service) CancelRequest(ctx context.Context, playerID string, id int64) error {
	return s.store.DeleteClanRequest(ctx, db.DeleteClanRequestParams{ClanID: id, PlayerID: playerID})
}

// Accept takes a player who asked to join into the clan.
func (s *Service) Accept(ctx context.Context, actor Actor, id, requestID int64) error {
	return s.store.InTx(ctx, func(q *db.Queries) error {
		c, req, err := s.request(ctx, q, actor, id, requestID)
		if err != nil {
			return err
		}
		if err := notInClan(ctx, q, req.PlayerID); err != nil {
			// They joined another clan meanwhile.
			_ = q.DeleteClanRequest(ctx, db.DeleteClanRequestParams{ClanID: id, PlayerID: req.PlayerID})
			return err
		}
		return s.add(ctx, q, c, req.PlayerID)
	})
}

// Decline turns down a request to join.
func (s *Service) Decline(ctx context.Context, actor Actor, id, requestID int64) error {
	return s.store.InTx(ctx, func(q *db.Queries) error {
		_, req, err := s.request(ctx, q, actor, id, requestID)
		if err != nil {
			return err
		}
		return q.DeleteClanRequest(ctx, db.DeleteClanRequestParams{ClanID: id, PlayerID: req.PlayerID})
	})
}

func (s *Service) request(ctx context.Context, q *db.Queries, actor Actor, id, requestID int64) (Clan, db.ClanRequest, error) {
	c, err := load(ctx, q, id)
	if err != nil {
		return Clan{}, db.ClanRequest{}, err
	}
	if _, err := may(c, actor, Recruit, false); err != nil {
		return Clan{}, db.ClanRequest{}, err
	}
	req, err := q.GetClanRequest(ctx, db.GetClanRequestParams{ID: requestID, ClanID: id})
	if errors.Is(err, sql.ErrNoRows) {
		return Clan{}, db.ClanRequest{}, ErrNotFound
	}
	return c, req, err
}

// add makes a player a member, if the clan has room.
func (s *Service) add(ctx context.Context, q *db.Queries, c Clan, playerID string) error {
	if max := s.maxMembers(); len(c.Members) >= max {
		return fail(http.StatusConflict, "clan_full", "%s is full: a clan can have at most %d members", c.Name, max)
	}
	if err := q.AddClanMember(ctx, db.AddClanMemberParams{PlayerID: playerID, ClanID: c.ID, RoleID: c.kind(KindMember).ID, JoinedAt: s.now()}); err != nil {
		return err
	}
	return q.DeletePlayerClanRequests(ctx, playerID)
}

// Leave takes a player out of their clan. The leader must hand the clan
// over first, unless they are its last member: then it is disbanded.
func (s *Service) Leave(ctx context.Context, playerID string) error {
	return s.store.InTx(ctx, func(q *db.Queries) error {
		m, err := q.GetMembership(ctx, playerID)
		if errors.Is(err, sql.ErrNoRows) {
			return fail(http.StatusNotFound, "not_in_clan", "you aren't in a clan")
		}
		if err != nil {
			return err
		}
		c, err := load(ctx, q, m.ClanID)
		if err != nil {
			return err
		}
		if c.RankOf(Member{RankID: m.RoleID}).Kind == KindLeader {
			if len(c.Members) > 1 {
				return fail(http.StatusConflict, "leader", "hand the clan to another member before leaving, or disband it")
			}
			if err := q.DeleteClan(ctx, c.ID); err != nil {
				return err
			}
			return audit(ctx, q, playerID, "clan.disband", map[string]any{"clan": c.ID, "name": c.Name, "tag": c.Tag, "members": 1})
		}
		return q.RemoveClanMember(ctx, db.RemoveClanMemberParams{ID: m.ID, ClanID: c.ID})
	})
}

// --- Members and ranks --------------------------------------------------------------

// RemoveMember removes a member ranked below the actor. A moderator can
// remove anyone; a removed leader's place goes to the next in rank.
func (s *Service) RemoveMember(ctx context.Context, actor Actor, id, memberID int64) error {
	return s.store.InTx(ctx, func(q *db.Queries) error {
		c, err := load(ctx, q, id)
		if err != nil {
			return err
		}
		target, ok := c.Member(memberID)
		if !ok {
			return ErrNotFound
		}
		asMod, err := outranks(c, actor, Remove, target)
		if err != nil {
			return err
		}
		if err := s.removeMember(ctx, q, c, target); err != nil {
			return err
		}
		if asMod {
			return audit(ctx, q, actor.PlayerID, "clan.moderate.remove", map[string]any{"clan": id, "name": c.Name, "player": target.PlayerID, "player_name": target.Name})
		}
		return nil
	})
}

// removeMember removes a member, passing on the leadership or deleting an
// emptied clan.
func (s *Service) removeMember(ctx context.Context, q *db.Queries, c Clan, target Member) error {
	if c.RankOf(target).Kind == KindLeader {
		next, ok := successor(c, target.ID)
		if !ok {
			return q.DeleteClan(ctx, c.ID)
		}
		if err := q.SetClanMemberRole(ctx, db.SetClanMemberRoleParams{ID: next.ID, ClanID: c.ID, RoleID: target.RankID}); err != nil {
			return err
		}
	}
	return q.RemoveClanMember(ctx, db.RemoveClanMemberParams{ID: target.ID, ClanID: c.ID})
}

// successor is who leads after a leader: the highest-ranked member, the
// longest in the clan among equals.
func successor(c Clan, leaving int64) (Member, bool) {
	var best Member
	found := false
	for _, m := range c.Members { // oldest first
		if m.ID == leaving {
			continue
		}
		if !found || c.RankOf(m).Position > c.RankOf(best).Position {
			best, found = m, true
		}
	}
	return best, found
}

// AccountDeleted removes a player from their clan before their account is
// deleted, passing on the leadership or deleting an emptied clan.
func AccountDeleted(ctx context.Context, q *db.Queries, playerID string) error {
	m, err := q.GetMembership(ctx, playerID)
	if errors.Is(err, sql.ErrNoRows) {
		return nil
	}
	if err != nil {
		return err
	}
	c, err := load(ctx, q, m.ClanID)
	if err != nil {
		return err
	}
	me, _ := c.MemberByPlayer(playerID)
	return (&Service{}).removeMember(ctx, q, c, me)
}

// SetMemberRank gives a member a rank. Both the member's rank and the new
// one must be below the actor's. The leader rank moves only by handing
// the clan over.
func (s *Service) SetMemberRank(ctx context.Context, actor Actor, id, memberID, rankID int64) error {
	return s.store.InTx(ctx, func(q *db.Queries) error {
		c, err := load(ctx, q, id)
		if err != nil {
			return err
		}
		target, ok := c.Member(memberID)
		if !ok {
			return ErrNotFound
		}
		rank, ok := c.Rank(rankID)
		if !ok {
			return ErrNotFound
		}
		if rank.Kind == KindLeader {
			return fail(http.StatusBadRequest, "invalid_request", "hand the clan over to make someone its leader")
		}
		me, err := memberWith(c, actor.PlayerID, ManageRanks)
		if err != nil {
			return err
		}
		mine := c.RankOf(me)
		if c.RankOf(target).Position >= mine.Position || rank.Position >= mine.Position {
			return fail(http.StatusForbidden, "outranked", "you can only give ranks below yours, to members ranked below you")
		}
		return q.SetClanMemberRole(ctx, db.SetClanMemberRoleParams{ID: memberID, ClanID: id, RoleID: rankID})
	})
}

// HandOver makes another member the clan's leader. The old leader takes
// the new leader's rank.
func (s *Service) HandOver(ctx context.Context, actor Actor, id, memberID int64) error {
	return s.store.InTx(ctx, func(q *db.Queries) error {
		c, err := load(ctx, q, id)
		if err != nil {
			return err
		}
		leader, ok := c.Leader()
		if !ok || leader.PlayerID != actor.PlayerID {
			return fail(http.StatusForbidden, "forbidden", "only the leader can hand the clan over")
		}
		target, ok := c.Member(memberID)
		if !ok || target.ID == leader.ID {
			return fail(http.StatusBadRequest, "invalid_request", "choose another member of the clan")
		}
		if err := q.SetClanMemberRole(ctx, db.SetClanMemberRoleParams{ID: leader.ID, ClanID: id, RoleID: target.RankID}); err != nil {
			return err
		}
		return q.SetClanMemberRole(ctx, db.SetClanMemberRoleParams{ID: target.ID, ClanID: id, RoleID: leader.RankID})
	})
}

// CreateRank adds a rank just above the member rank.
func (s *Service) CreateRank(ctx context.Context, actor Actor, id int64, d RankDraft) error {
	return s.store.InTx(ctx, func(q *db.Queries) error {
		c, err := load(ctx, q, id)
		if err != nil {
			return err
		}
		me, err := memberWith(c, actor.PlayerID, ManageRanks)
		if err != nil {
			return err
		}
		if len(c.Ranks) >= MaxRanks {
			return fail(http.StatusConflict, "too_many_ranks", "a clan can have at most %d ranks", MaxRanks)
		}
		clean, perms, err := checkRank(d, c.RankOf(me), nil)
		if err != nil {
			return err
		}
		member := c.kind(KindMember)
		for _, r := range c.Ranks {
			if r.Position > member.Position {
				if err := q.SetClanRolePosition(ctx, db.SetClanRolePositionParams{ID: r.ID, ClanID: id, Position: r.Position + 1}); err != nil {
					return err
				}
			}
		}
		_, err = q.CreateClanRole(ctx, db.CreateClanRoleParams{ClanID: id, Name: clean.Name, Color: clean.Color, Position: member.Position + 1, Permissions: perms})
		return rankTaken(err)
	})
}

// UpdateRank changes a rank below the actor's. The leader rank keeps every
// permission; the leader can rename it.
func (s *Service) UpdateRank(ctx context.Context, actor Actor, id, rankID int64, d RankDraft) error {
	return s.store.InTx(ctx, func(q *db.Queries) error {
		c, err := load(ctx, q, id)
		if err != nil {
			return err
		}
		me, err := memberWith(c, actor.PlayerID, ManageRanks)
		if err != nil {
			return err
		}
		mine := c.RankOf(me)
		rank, ok := c.Rank(rankID)
		if !ok {
			return ErrNotFound
		}
		if rank.Position >= mine.Position && mine.Kind != KindLeader {
			return fail(http.StatusForbidden, "outranked", "you can only change ranks below yours")
		}
		if rank.Kind == KindLeader {
			d.Permissions = nil
		}
		clean, perms, err := checkRank(d, mine, &rank)
		if err != nil {
			return err
		}
		return rankTaken(q.UpdateClanRole(ctx, db.UpdateClanRoleParams{ID: rankID, ClanID: id, Name: clean.Name, Color: clean.Color, Permissions: perms}))
	})
}

// DeleteRank deletes a rank below the actor's; its members get the member
// rank. The leader and member ranks stay.
func (s *Service) DeleteRank(ctx context.Context, actor Actor, id, rankID int64) error {
	return s.store.InTx(ctx, func(q *db.Queries) error {
		c, err := load(ctx, q, id)
		if err != nil {
			return err
		}
		me, err := memberWith(c, actor.PlayerID, ManageRanks)
		if err != nil {
			return err
		}
		rank, ok := c.Rank(rankID)
		if !ok {
			return ErrNotFound
		}
		if rank.Kind != "" {
			return fail(http.StatusConflict, "builtin", "every clan keeps its %s rank", rank.Name)
		}
		if rank.Position >= c.RankOf(me).Position {
			return fail(http.StatusForbidden, "outranked", "you can only delete ranks below yours")
		}
		if err := q.MoveClanMembersToRole(ctx, db.MoveClanMembersToRoleParams{ClanID: id, FromRole: rankID, ToRole: c.kind(KindMember).ID}); err != nil {
			return err
		}
		return q.DeleteClanRole(ctx, db.DeleteClanRoleParams{ID: rankID, ClanID: id})
	})
}

// ReorderRanks ranks the clan's ranks between leader and member, highest
// first. Ranks at or above the actor's keep their places.
func (s *Service) ReorderRanks(ctx context.Context, actor Actor, id int64, ids []int64) error {
	return s.store.InTx(ctx, func(q *db.Queries) error {
		c, err := load(ctx, q, id)
		if err != nil {
			return err
		}
		me, err := memberWith(c, actor.PlayerID, ManageRanks)
		if err != nil {
			return err
		}
		mine := c.RankOf(me)
		var middle []Rank
		for _, r := range c.Ranks {
			if r.Kind == "" {
				middle = append(middle, r)
			}
		}
		if len(ids) != len(middle) {
			return fail(http.StatusBadRequest, "invalid_request", "list every rank but the leader and member ranks, once each")
		}
		seen := map[int64]bool{}
		for i, rid := range ids {
			r, ok := c.Rank(rid)
			if !ok || r.Kind != "" || seen[rid] {
				return fail(http.StatusBadRequest, "invalid_request", "list every rank but the leader and member ranks, once each")
			}
			seen[rid] = true
			if r.Position >= mine.Position && mine.Kind != KindLeader && middle[i].ID != rid {
				return fail(http.StatusForbidden, "outranked", "%s is ranked at or above you, so it can't move", r.Name)
			}
		}
		base := c.kind(KindMember).Position
		for i, rid := range ids {
			if err := q.SetClanRolePosition(ctx, db.SetClanRolePositionParams{ID: rid, ClanID: id, Position: base + int64(len(ids)-i)}); err != nil {
				return err
			}
		}
		return nil
	})
}

// --- Invite codes -----------------------------------------------------------------

// CreateInvite makes an invite code for uses players, valid for expires
// (at most 30 days).
func (s *Service) CreateInvite(ctx context.Context, actor Actor, id int64, uses int, expires time.Duration) (db.ClanInvite, error) {
	if uses < 1 || uses > MaxInviteUses {
		return db.ClanInvite{}, fail(http.StatusBadRequest, "invalid_request", "uses must be 1 to %d", MaxInviteUses)
	}
	if expires <= 0 || expires > MaxInviteExpiry {
		return db.ClanInvite{}, fail(http.StatusBadRequest, "invalid_request", "a code lasts up to %d days", int(MaxInviteExpiry.Hours()/24))
	}
	var out db.ClanInvite
	err := s.store.InTx(ctx, func(q *db.Queries) error {
		c, err := load(ctx, q, id)
		if err != nil {
			return err
		}
		if _, err := may(c, actor, Recruit, false); err != nil {
			return err
		}
		existing, err := q.ListClanInvites(ctx, id)
		if err != nil {
			return err
		}
		if len(existing) >= MaxInvites {
			return fail(http.StatusConflict, "too_many_invites", "a clan can have at most %d invite codes; revoke some first", MaxInvites)
		}
		code, err := inviteCode()
		if err != nil {
			return err
		}
		now := s.now()
		out = db.ClanInvite{Code: code, ClanID: id, CreatedBy: actor.PlayerID, UsesLeft: int64(uses), ExpiresAt: sql.NullTime{Time: now.Add(expires), Valid: true}, CreatedAt: now}
		return q.CreateClanInvite(ctx, db.CreateClanInviteParams(out))
	})
	return out, err
}

// RevokeInvite deletes an invite code.
func (s *Service) RevokeInvite(ctx context.Context, actor Actor, id int64, code string) error {
	return s.store.InTx(ctx, func(q *db.Queries) error {
		c, err := load(ctx, q, id)
		if err != nil {
			return err
		}
		if _, err := may(c, actor, Recruit, false); err != nil {
			return err
		}
		n, err := q.DeleteClanInvite(ctx, db.DeleteClanInviteParams{Code: code, ClanID: id})
		if err != nil {
			return err
		}
		if n == 0 {
			return ErrNotFound
		}
		return nil
	})
}

// inviteCode returns a random code such as "C-K7QMWX3R".
func inviteCode() (string, error) {
	const letters = "ABCDEFGHJKLMNPQRSTUVWXYZ23456789"
	b := []byte("C-")
	for range 8 {
		n, err := rand.Int(rand.Reader, big.NewInt(int64(len(letters))))
		if err != nil {
			return "", err
		}
		b = append(b, letters[n.Int64()])
	}
	return string(b), nil
}

// --- Rules --------------------------------------------------------------------------

func load(ctx context.Context, q *db.Queries, id int64) (Clan, error) {
	c, err := q.GetClan(ctx, id)
	if errors.Is(err, sql.ErrNoRows) {
		return Clan{}, ErrNotFound
	}
	if err != nil {
		return Clan{}, err
	}
	out := Clan{Clan: c}
	ranks, err := q.ListClanRoles(ctx, id)
	if err != nil {
		return Clan{}, err
	}
	for _, r := range ranks {
		var perms []Permission
		if err := json.Unmarshal([]byte(r.Permissions), &perms); err != nil {
			perms = nil
		}
		out.Ranks = append(out.Ranks, Rank{ClanRole: r, Perms: perms})
	}
	members, err := q.ListClanMembers(ctx, id)
	if err != nil {
		return Clan{}, err
	}
	for _, m := range members {
		out.Members = append(out.Members, Member{ID: m.ID, PlayerID: m.PlayerID, Name: m.Name, RankID: m.RoleID, JoinedAt: m.JoinedAt})
	}
	return out, nil
}

// may checks the actor may do p in the clan: as a member whose rank has
// it, or, where moderators may (moderated), as a moderator. It reports
// whether the actor acts as a moderator.
func may(c Clan, actor Actor, p Permission, moderated bool) (bool, error) {
	if m, ok := c.MemberByPlayer(actor.PlayerID); ok && c.RankOf(m).Has(p) {
		return false, nil
	}
	if moderated && actor.Moderator {
		return true, nil
	}
	return false, fail(http.StatusForbidden, "forbidden", "your rank in %s doesn't allow that", c.Name)
}

// memberWith returns the actor's membership if their rank has p.
func memberWith(c Clan, playerID string, p Permission) (Member, error) {
	m, ok := c.MemberByPlayer(playerID)
	if !ok || !c.RankOf(m).Has(p) {
		return Member{}, fail(http.StatusForbidden, "forbidden", "your rank in %s doesn't allow that", c.Name)
	}
	return m, nil
}

// outranks checks the actor may act on a member with p: ranked above them,
// or as a moderator. It reports whether the actor acts as a moderator.
func outranks(c Clan, actor Actor, p Permission, target Member) (bool, error) {
	if m, ok := c.MemberByPlayer(actor.PlayerID); ok && c.RankOf(m).Has(p) && c.RankOf(m).Position > c.RankOf(target).Position {
		return false, nil
	}
	if actor.Moderator {
		return true, nil
	}
	return false, fail(http.StatusForbidden, "outranked", "you can only do that to members ranked below you")
}

func notInClan(ctx context.Context, q *db.Queries, playerID string) error {
	_, err := q.GetMembership(ctx, playerID)
	if err == nil {
		return fail(http.StatusConflict, "in_clan", "leave your clan first")
	}
	if errors.Is(err, sql.ErrNoRows) {
		return nil
	}
	return err
}

func checkDraft(d Draft) (Draft, error) {
	d.Name = strings.Join(strings.Fields(d.Name), " ")
	switch n := utf8.RuneCountInString(d.Name); {
	case n < MinNameLength || n > MaxNameLength:
		return d, fail(http.StatusBadRequest, "invalid_request", "a clan's name must be %d to %d characters", MinNameLength, MaxNameLength)
	case strings.ContainsFunc(d.Name, func(r rune) bool { return unicode.IsControl(r) || unicode.Is(unicode.Cf, r) }):
		return d, fail(http.StatusBadRequest, "invalid_request", "a clan's name can't contain control characters")
	}
	d.Tag = strings.ToUpper(strings.TrimSpace(d.Tag))
	if !tagRE.MatchString(d.Tag) {
		return d, fail(http.StatusBadRequest, "invalid_request", "a tag is 2 to 5 letters (A to Z) and digits")
	}
	d.Description = strings.TrimSpace(d.Description)
	if utf8.RuneCountInString(d.Description) > MaxDescription || !utf8.ValidString(d.Description) {
		return d, fail(http.StatusBadRequest, "invalid_request", "the description can be at most %d characters", MaxDescription)
	}
	switch d.JoinMode {
	case JoinOpen, JoinRequest, JoinInvite:
	default:
		return d, fail(http.StatusBadRequest, "invalid_request", "join_mode must be open, request or invite")
	}
	return d, nil
}

// checkRank validates a rank. Members who aren't the leader can only grant
// or take away permissions their own rank has.
func checkRank(d RankDraft, mine Rank, old *Rank) (RankDraft, string, error) {
	d.Name = strings.TrimSpace(d.Name)
	if n := utf8.RuneCountInString(d.Name); n == 0 || n > MaxRankName || strings.ContainsFunc(d.Name, unicode.IsControl) {
		return d, "", fail(http.StatusBadRequest, "invalid_request", "a rank's name must be 1 to %d characters", MaxRankName)
	}
	if d.Color != "" && !colorRE.MatchString(d.Color) {
		return d, "", fail(http.StatusBadRequest, "invalid_request", `color must be "#rrggbb" or empty`)
	}
	d.Color = strings.ToLower(d.Color)
	perms := []Permission{}
	for _, p := range d.Permissions {
		if !slices.ContainsFunc(Catalog, func(i Info) bool { return i.ID == p }) {
			return d, "", fail(http.StatusBadRequest, "invalid_request", "unknown clan permission %q", p)
		}
		if slices.Contains(perms, p) {
			continue
		}
		had := old != nil && slices.Contains(old.Perms, p)
		if !had && !mine.Has(p) {
			return d, "", fail(http.StatusForbidden, "forbidden", "you can only grant permissions your rank has")
		}
		perms = append(perms, p)
	}
	if old != nil {
		for _, p := range old.Perms {
			if !slices.Contains(perms, p) && !mine.Has(p) {
				return d, "", fail(http.StatusForbidden, "forbidden", "you can only take away permissions your rank has")
			}
		}
	}
	raw, err := json.Marshal(perms)
	return d, string(raw), err
}

// checkLogo checks a logo is a PNG, JPEG or WebP image of a sensible size,
// and returns its content type.
func checkLogo(data []byte) (string, error) {
	if len(data) > MaxLogoBytes {
		return "", fail(http.StatusRequestEntityTooLarge, "too_large", "a logo can be at most %d KiB", MaxLogoBytes>>10)
	}
	var contentType string
	switch {
	case bytes.HasPrefix(data, []byte("\x89PNG\r\n\x1a\n")):
		contentType = "image/png"
	case bytes.HasPrefix(data, []byte{0xff, 0xd8, 0xff}):
		contentType = "image/jpeg"
	case len(data) >= 12 && string(data[:4]) == "RIFF" && string(data[8:12]) == "WEBP":
		// Go has no WebP reader; the size limit keeps these small.
		return "image/webp", nil
	default:
		return "", fail(http.StatusUnsupportedMediaType, "wrong_type", "a logo must be a PNG, JPEG or WebP image")
	}
	cfg, _, err := image.DecodeConfig(bytes.NewReader(data))
	if err != nil {
		return "", fail(http.StatusBadRequest, "invalid_image", "the image can't be read")
	}
	if cfg.Width > MaxLogoSide || cfg.Height > MaxLogoSide || cfg.Width < 16 || cfg.Height < 16 {
		return "", fail(http.StatusBadRequest, "invalid_image", "a logo must be 16 to %d pixels on each side", MaxLogoSide)
	}
	return contentType, nil
}

func taken(err error) error {
	if err == nil || !strings.Contains(err.Error(), "UNIQUE") {
		return err
	}
	if strings.Contains(err.Error(), "tag") {
		return fail(http.StatusConflict, "tag_taken", "another clan has that tag")
	}
	return fail(http.StatusConflict, "name_taken", "another clan has that name")
}

func rankTaken(err error) error {
	if err != nil && strings.Contains(err.Error(), "UNIQUE") {
		return fail(http.StatusConflict, "name_taken", "the clan already has a rank with that name")
	}
	return err
}

func audit(ctx context.Context, q *db.Queries, actor, action string, details map[string]any) error {
	raw, err := json.Marshal(details)
	if err != nil {
		return err
	}
	return q.InsertAudit(ctx, db.InsertAuditParams{Actor: actor, Action: action, Details: string(raw)})
}
