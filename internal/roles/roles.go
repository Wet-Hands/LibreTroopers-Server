// Package roles holds the galaxy's roles and permissions, which work like
// Discord's. A role has a name, a color, a rank and permissions; a player
// can hold several roles, each until an optional end date, and has the
// permissions of all of them. Every player has the built-in Everyone
// role. The built-in Gamemaster role has Administrator, which allows
// everything but the AI permissions (see ai.go): what a player's AI
// assistant may do is granted on its own, even to administrators.
//
// Roles are ranked: someone with Manage roles can only change roles
// ranked below their own highest role, give them to players ranked below
// them, and grant permissions they have. Administrators can change any
// role. The galaxy always keeps at least one Administrator, and nobody
// can take Administrator away from themselves.
//
// The server console account (see players.ConsoleID) holds no roles: it
// can always do everything, but connect an AI assistant.
package roles

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"fmt"
	"math"
	"net/http"
	"regexp"
	"slices"
	"strings"
	"time"
	"unicode"
	"unicode/utf8"

	"github.com/wet-hands/libretroopers-server/internal/players"
	"github.com/wet-hands/libretroopers-server/internal/store"
	"github.com/wet-hands/libretroopers-server/internal/store/db"
)

// Permission is something a role lets its holders do.
type Permission string

// The permissions.
const (
	Administrator  Permission = "administrator"
	ManageSettings Permission = "manage_settings"
	ManageSignIn   Permission = "manage_signin"
	ManageGalaxy   Permission = "manage_galaxy"
	ManageWar      Permission = "manage_war"
	ViewAudit      Permission = "view_audit"
	ApprovePlayers Permission = "approve_players"
	ManageInvites  Permission = "manage_invites"
	BanPlayers     Permission = "ban_players"
	ManageAccounts Permission = "manage_accounts"
	ManageRoles    Permission = "manage_roles"
	WritePosts     Permission = "write_posts"
	PublishPosts   Permission = "publish_posts"
	ModerateClans  Permission = "moderate_clans"
	FoundClans     Permission = "found_clans"
	ManageAI       Permission = "manage_ai"
)

// Info describes a permission for the admin panel.
type Info struct {
	ID    Permission
	Group string
	Label string
	Help  string
	// Staff permissions open the admin panel.
	Staff bool
	// AIArea and AIMode say which area an AI permission opens to
	// assistants, and how; Needs are the permissions its holder also
	// needs, one of, for it to do anything. Empty for other permissions.
	AIArea string
	AIMode AIMode
	Needs  []Permission
}

// Catalog lists every permission, in the order the admin panel shows them.
var Catalog = append([]Info{
	{ID: Administrator, Group: "Galaxy", Label: "Administrator", Help: "Can do everything, and change any role. Roles with it can't be given until a date.", Staff: true},
	{ID: ManageSettings, Group: "Galaxy", Label: "Change settings", Help: "The Settings page: the galaxy's settings and the website's look.", Staff: true},
	{ID: ManageSignIn, Group: "Galaxy", Label: "Change sign-in", Help: "The Sign-in page: passkeys and sign-in providers.", Staff: true},
	{ID: ManageGalaxy, Group: "Galaxy", Label: "Edit the galaxy", Help: "The Galaxy page: planets, sectors, factions, biomes and the map.", Staff: true},
	{ID: ManageWar, Group: "Galaxy", Label: "Run the war", Help: "Pause and resume the war, and set a planet's owner and control.", Staff: true},
	{ID: ViewAudit, Group: "Galaxy", Label: "View the audit log", Staff: true},
	{ID: ApprovePlayers, Group: "Players", Label: "Approve players", Help: "Let in or turn away players waiting for approval.", Staff: true},
	{ID: ManageInvites, Group: "Players", Label: "Manage invites", Help: "Create and revoke invite codes.", Staff: true},
	{ID: BanPlayers, Group: "Players", Label: "Ban players", Help: "Ban and unban players ranked below them.", Staff: true},
	{ID: ManageAccounts, Group: "Players", Label: "Manage accounts", Help: "Replace the keys of, and delete, accounts ranked below them.", Staff: true},
	{ID: ManageRoles, Group: "Players", Label: "Manage roles", Help: "Create and change roles ranked below their own, and give them to players ranked below them.", Staff: true},
	{ID: WritePosts, Group: "News", Label: "Write posts", Help: "Write news posts and edit their own drafts, without publishing.", Staff: true},
	{ID: PublishPosts, Group: "News", Label: "Publish posts", Help: "Publish, schedule, edit, archive and delete any post.", Staff: true},
	{ID: ModerateClans, Group: "Clans", Label: "Moderate clans", Help: "Rename clans, remove their logos and members, and disband them.", Staff: true},
	{ID: FoundClans, Group: "Clans", Label: "Found a clan", Help: "Create a clan and become its leader."},
	{ID: ManageAI, Group: aiGroup, Label: "Manage AI assistants", Help: "See and revoke every player's AI assistants and tokens.", Staff: true},
}, aiInfos()...)

// Known reports whether p is a permission.
func Known(p Permission) bool {
	return slices.ContainsFunc(Catalog, func(i Info) bool { return i.ID == p })
}

// ConsoleID is the server console's account: it can always do everything.
const ConsoleID = players.ConsoleID

// CommandLine is who the server's command-line tools act as. It is no
// account (account IDs are hex), and can always do everything: it is how
// the server's operator recovers a galaxy, such as replacing the last
// administrator's lost key.
const CommandLine = "cli"

// Built-in roles.
const (
	BuiltinEveryone   = "everyone"
	BuiltinGamemaster = "gamemaster"
)

// Role is a role with its permissions decoded.
type Role struct {
	db.Role
	Perms []Permission
}

// Builtin reports whether the role is Everyone or Gamemaster.
func (r Role) Builtin() bool { return r.Role.Builtin != "" }

// Has reports whether the role grants p. Administrator grants
// everything but the AI permissions, which a role must list.
func (r Role) Has(p Permission) bool {
	return !IsAI(p) && slices.Contains(r.Perms, Administrator) || slices.Contains(r.Perms, p)
}

func decode(r db.Role) Role {
	var perms []Permission
	if err := json.Unmarshal([]byte(r.Permissions), &perms); err != nil {
		perms = nil // A broken list grants nothing.
	}
	return Role{Role: r, Perms: perms}
}

// Held is a role a player holds.
type Held struct {
	Role
	ExpiresAt sql.NullTime
	GivenBy   string
	GivenAt   time.Time
}

// Active reports whether the role is still held at now.
func (h Held) Active(now time.Time) bool {
	return !h.ExpiresAt.Valid || h.ExpiresAt.Time.After(now)
}

// Access is what a player may do: their permissions and rank.
type Access struct {
	Console bool
	perms   map[Permission]bool
	// Rank is the position of the player's highest role; 0 for Everyone.
	Rank int64
	// Roles are the roles the player holds now, highest first, without
	// Everyone.
	Roles []Held
}

// Has reports whether the player may do p. Console and Administrator
// may do everything, but hold no AI permissions unless a role gives
// them: see Access.AI.
func (a Access) Has(p Permission) bool {
	if IsAI(p) {
		return a.perms[p]
	}
	return a.Console || a.perms[Administrator] || a.perms[p]
}

// Admin reports whether the player has Administrator.
func (a Access) Admin() bool { return a.Console || a.perms[Administrator] }

// Staff reports whether the player can open the admin panel.
func (a Access) Staff() bool {
	for _, i := range Catalog {
		if i.Staff && a.Has(i.ID) {
			return true
		}
	}
	return false
}

// Permissions lists the player's permissions, in catalog order. Console
// and Administrator holders get every permission.
func (a Access) Permissions() []Permission {
	out := []Permission{}
	for _, i := range Catalog {
		if a.Has(i.ID) {
			out = append(out, i.ID)
		}
	}
	return out
}

// Outranks reports whether the player may act on the target as a
// moderator (ban, replace keys, delete, give roles): administrators can
// act on anyone without Administrator, and others on players ranked
// below them.
func (a Access) Outranks(target Access) bool {
	if target.Console || target.Admin() {
		return a.Console
	}
	return a.Admin() || a.Rank > target.Rank
}

// ConsoleAccess is the server console's access.
func ConsoleAccess() Access {
	return Access{Console: true, Rank: math.MaxInt64}
}

// Load reads what a player may do at now.
func Load(ctx context.Context, q *db.Queries, playerID string, now time.Time) (Access, error) {
	if playerID == ConsoleID || playerID == CommandLine {
		return ConsoleAccess(), nil
	}
	all, err := q.ListRoles(ctx)
	if err != nil {
		return Access{}, err
	}
	held, err := q.ListPlayerRoles(ctx, playerID)
	if err != nil {
		return Access{}, err
	}
	return accessFrom(all, held, now), nil
}

func accessFrom(all []db.Role, held []db.PlayerRole, now time.Time) Access {
	byID := make(map[int64]Role, len(all))
	a := Access{perms: map[Permission]bool{}}
	for _, r := range all {
		role := decode(r)
		byID[r.ID] = role
		if r.Builtin == BuiltinEveryone {
			for _, p := range role.Perms {
				a.perms[p] = true
			}
		}
	}
	for _, h := range held {
		role, ok := byID[h.RoleID]
		if !ok {
			continue
		}
		hr := Held{Role: role, ExpiresAt: h.ExpiresAt, GivenBy: h.GivenBy, GivenAt: h.GivenAt}
		if !hr.Active(now) {
			continue
		}
		a.Roles = append(a.Roles, hr)
		a.Rank = max(a.Rank, role.Position)
		for _, p := range role.Perms {
			a.perms[p] = true
		}
	}
	slices.SortFunc(a.Roles, func(x, y Held) int { return int(y.Position - x.Position) })
	return a
}

// Error is a refused change, with the HTTP status and stable code the API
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

// ErrNotFound means there is no such role.
var ErrNotFound = errors.New("no such role")

// Limits.
const (
	MaxNameLength = 32
	MaxRoles      = 100
	// MaxTerm is how far ahead a role can end.
	MaxTerm = 10 * 365 * 24 * time.Hour
)

var colorRE = regexp.MustCompile(`^#[0-9a-fA-F]{6}$`)

// Draft is a role as a GM writes it.
type Draft struct {
	Name        string
	Color       string
	Permissions []Permission
	Public      bool
}

// Service reads and changes roles.
type Service struct {
	store *store.Store
	now   func() time.Time
}

// New returns a roles service.
func New(st *store.Store) *Service {
	return &Service{store: st, now: func() time.Time { return time.Now().UTC() }}
}

// Now is the service's clock.
func (s *Service) Now() time.Time { return s.now() }

// Access reads what a player may do now.
func (s *Service) Access(ctx context.Context, playerID string) (Access, error) {
	return Load(ctx, s.store.Queries, playerID, s.now())
}

// List returns every role, highest first, with how many players hold
// each now.
func (s *Service) List(ctx context.Context) ([]Role, map[int64]int, error) {
	all, err := s.store.ListRoles(ctx)
	if err != nil {
		return nil, nil, err
	}
	held, err := s.store.ListAllPlayerRoles(ctx)
	if err != nil {
		return nil, nil, err
	}
	now := s.now()
	counts := map[int64]int{}
	for _, h := range held {
		if !h.ExpiresAt.Valid || h.ExpiresAt.Time.After(now) {
			counts[h.RoleID]++
		}
	}
	out := make([]Role, len(all))
	for i, r := range all {
		out[i] = decode(r)
	}
	return out, counts, nil
}

// HeldByAll returns the roles every player holds, ended ones included,
// highest first, by player ID.
func (s *Service) HeldByAll(ctx context.Context) (map[string][]Held, error) {
	return HeldByAll(ctx, s.store.Queries)
}

// HeldByAll returns the roles every player holds, ended ones included,
// highest first, by player ID.
func HeldByAll(ctx context.Context, q *db.Queries) (map[string][]Held, error) {
	all, err := q.ListRoles(ctx)
	if err != nil {
		return nil, err
	}
	byID := map[int64]Role{}
	for _, r := range all {
		byID[r.ID] = decode(r)
	}
	held, err := q.ListAllPlayerRoles(ctx)
	if err != nil {
		return nil, err
	}
	out := map[string][]Held{}
	for _, h := range held {
		if role, ok := byID[h.RoleID]; ok {
			out[h.PlayerID] = append(out[h.PlayerID], Held{Role: role, ExpiresAt: h.ExpiresAt, GivenBy: h.GivenBy, GivenAt: h.GivenAt})
		}
	}
	for id := range out {
		slices.SortFunc(out[id], func(x, y Held) int { return int(y.Position - x.Position) })
	}
	return out, nil
}

// Create adds a role, ranked just above Everyone.
func (s *Service) Create(ctx context.Context, actorID string, d Draft) (Role, error) {
	var out Role
	err := s.store.InTx(ctx, func(q *db.Queries) error {
		now := s.now()
		actor, err := Load(ctx, q, actorID, now)
		if err != nil {
			return err
		}
		if !actor.Has(ManageRoles) {
			return fail(http.StatusForbidden, "forbidden", "you can't manage roles")
		}
		all, err := q.ListRoles(ctx)
		if err != nil {
			return err
		}
		if len(all) >= MaxRoles {
			return fail(http.StatusConflict, "too_many_roles", "a galaxy can have at most %d roles", MaxRoles)
		}
		clean, perms, err := checkDraft(d, actor, nil)
		if err != nil {
			return err
		}
		if err := q.MakeRoomForRole(ctx); err != nil {
			return err
		}
		r, err := q.CreateRole(ctx, db.CreateRoleParams{
			Name: clean.Name, Color: clean.Color, Position: 1, Permissions: perms, Public: boolInt(clean.Public),
			CreatedAt: now, UpdatedAt: now,
		})
		if err != nil {
			return nameTaken(err, clean.Name)
		}
		out = decode(r)
		return audit(ctx, q, actorID, "role.create", roleDetails(out))
	})
	return out, err
}

// Update changes a role's name, color, permissions and whether it shows.
// Everyone only takes permissions.
func (s *Service) Update(ctx context.Context, actorID string, id int64, d Draft) (Role, error) {
	var out Role
	err := s.store.InTx(ctx, func(q *db.Queries) error {
		now := s.now()
		actor, old, err := s.manageable(ctx, q, actorID, id, now)
		if err != nil {
			return err
		}
		adminsBefore, err := CountAdministrators(ctx, q, now)
		if err != nil {
			return err
		}
		if old.Role.Builtin == BuiltinEveryone {
			d.Name, d.Color, d.Public = old.Name, "", false
			if slices.Contains(d.Permissions, Administrator) {
				return fail(http.StatusBadRequest, "invalid_request", "Everyone can't have Administrator")
			}
		}
		if old.Role.Builtin == BuiltinGamemaster && !slices.Contains(d.Permissions, Administrator) {
			return fail(http.StatusBadRequest, "invalid_request", "Gamemaster always has Administrator")
		}
		clean, perms, err := checkDraft(d, actor, &old)
		if err != nil {
			return err
		}
		r, err := q.UpdateRole(ctx, db.UpdateRoleParams{
			ID: id, Name: clean.Name, Color: clean.Color, Permissions: perms, Public: boolInt(clean.Public), UpdatedAt: now,
		})
		if err != nil {
			return nameTaken(err, clean.Name)
		}
		out = decode(r)
		if err := keepAdministrators(ctx, q, actorID, actor, adminsBefore, now); err != nil {
			return err
		}
		return audit(ctx, q, actorID, "role.update", roleDetails(out))
	})
	return out, err
}

// Delete removes a role and takes it from everyone holding it.
func (s *Service) Delete(ctx context.Context, actorID string, id int64) error {
	return s.store.InTx(ctx, func(q *db.Queries) error {
		now := s.now()
		actor, old, err := s.manageable(ctx, q, actorID, id, now)
		if err != nil {
			return err
		}
		adminsBefore, err := CountAdministrators(ctx, q, now)
		if err != nil {
			return err
		}
		if old.Builtin() {
			return fail(http.StatusConflict, "builtin", "%s is built in and can't be deleted", old.Name)
		}
		if _, err := q.DeleteRole(ctx, id); err != nil {
			return err
		}
		if err := keepAdministrators(ctx, q, actorID, actor, adminsBefore, now); err != nil {
			return err
		}
		return audit(ctx, q, actorID, "role.delete", map[string]any{"role": old.ID, "name": old.Name})
	})
}

// Reorder ranks the roles in the given order, highest first. It lists
// every role but Everyone. Roles the actor can't manage keep their places.
func (s *Service) Reorder(ctx context.Context, actorID string, ids []int64) error {
	return s.store.InTx(ctx, func(q *db.Queries) error {
		now := s.now()
		actor, err := Load(ctx, q, actorID, now)
		if err != nil {
			return err
		}
		if !actor.Has(ManageRoles) {
			return fail(http.StatusForbidden, "forbidden", "you can't manage roles")
		}
		all, err := q.ListRoles(ctx) // highest first
		if err != nil {
			return err
		}
		var current []db.Role
		for _, r := range all {
			if r.Builtin != BuiltinEveryone {
				current = append(current, r)
			}
		}
		if len(ids) != len(current) {
			return fail(http.StatusBadRequest, "invalid_request", "list every role but Everyone, once each")
		}
		byID := map[int64]db.Role{}
		for _, r := range current {
			byID[r.ID] = r
		}
		seen := map[int64]bool{}
		for i, id := range ids {
			r, ok := byID[id]
			if !ok || seen[id] {
				return fail(http.StatusBadRequest, "invalid_request", "list every role but Everyone, once each")
			}
			seen[id] = true
			if !canManage(actor, r) && current[i].ID != id {
				return fail(http.StatusForbidden, "outranked", "%s is ranked at or above your highest role, so it can't move", r.Name)
			}
		}
		for i, id := range ids {
			if err := q.SetRolePosition(ctx, db.SetRolePositionParams{ID: id, Position: int64(len(ids) - i)}); err != nil {
				return err
			}
		}
		return audit(ctx, q, actorID, "role.order", map[string]any{"roles": ids})
	})
}

// Give gives a player a role, until expires if it isn't nil. Giving a role
// the player holds sets its end date again.
func (s *Service) Give(ctx context.Context, actorID, playerID string, roleID int64, expires *time.Time) error {
	return s.store.InTx(ctx, func(q *db.Queries) error {
		now := s.now()
		actor, role, err := s.manageable(ctx, q, actorID, roleID, now)
		if err != nil {
			return err
		}
		if role.Role.Builtin == BuiltinEveryone {
			return fail(http.StatusBadRequest, "invalid_request", "every player has Everyone")
		}
		// Otherwise a role ranked below someone could hand them, or a
		// friend, permissions they don't have. Administrators may give
		// any, AI permissions included, as they may grant them.
		for _, p := range role.Perms {
			if !actor.Admin() && !actor.Has(p) {
				return fail(http.StatusForbidden, "forbidden", "%s has permissions you don't have, so you can't give it", role.Name)
			}
		}
		if err := s.checkTarget(ctx, q, actor, actorID, playerID, now); err != nil {
			return err
		}
		until := sql.NullTime{}
		if expires != nil {
			if role.Has(Administrator) {
				return fail(http.StatusBadRequest, "invalid_request", "a role with Administrator can't be given until a date")
			}
			t := expires.UTC().Truncate(time.Second)
			if !t.After(now) || t.After(now.Add(MaxTerm)) {
				return fail(http.StatusBadRequest, "invalid_request", "the end date must be in the next %d years", int(MaxTerm.Hours()/24/365))
			}
			until = sql.NullTime{Time: t, Valid: true}
		}
		if err := q.GivePlayerRole(ctx, db.GivePlayerRoleParams{PlayerID: playerID, RoleID: roleID, ExpiresAt: until, GivenBy: actorID, GivenAt: now}); err != nil {
			return err
		}
		details := map[string]any{"player": playerID, "role": role.ID, "name": role.Name}
		if until.Valid {
			details["until"] = until.Time.Format(time.RFC3339)
		}
		return audit(ctx, q, actorID, "player.role.give", details)
	})
}

// Take takes a role from a player.
func (s *Service) Take(ctx context.Context, actorID, playerID string, roleID int64) error {
	return s.store.InTx(ctx, func(q *db.Queries) error {
		now := s.now()
		actor, role, err := s.manageable(ctx, q, actorID, roleID, now)
		if err != nil {
			return err
		}
		if playerID != actorID {
			if err := s.checkTarget(ctx, q, actor, actorID, playerID, now); err != nil {
				return err
			}
		}
		adminsBefore, err := CountAdministrators(ctx, q, now)
		if err != nil {
			return err
		}
		n, err := q.TakePlayerRole(ctx, db.TakePlayerRoleParams{PlayerID: playerID, RoleID: roleID})
		if err != nil {
			return err
		}
		if n == 0 {
			return fail(http.StatusNotFound, "not_found", "the player doesn't have %s", role.Name)
		}
		if err := keepAdministrators(ctx, q, actorID, actor, adminsBefore, now); err != nil {
			return err
		}
		return audit(ctx, q, actorID, "player.role.take", map[string]any{"player": playerID, "role": role.ID, "name": role.Name})
	})
}

// GiveGamemaster gives a player the Gamemaster role, for the command line
// and for adding a GM by key fingerprint, which only administrators can.
func GiveGamemaster(ctx context.Context, q *db.Queries, actorID, playerID string, now time.Time) error {
	gm, err := q.GetBuiltinRole(ctx, BuiltinGamemaster)
	if err != nil {
		return err
	}
	if err := q.GivePlayerRole(ctx, db.GivePlayerRoleParams{PlayerID: playerID, RoleID: gm.ID, GivenBy: actorID, GivenAt: now}); err != nil {
		return err
	}
	return audit(ctx, q, actorID, "player.role.give", map[string]any{"player": playerID, "role": gm.ID, "name": gm.Name})
}

// CountAdministrators counts active players, other than the console,
// holding a role with Administrator at now.
func CountAdministrators(ctx context.Context, q *db.Queries, now time.Time) (int, error) {
	all, err := q.ListRoles(ctx)
	if err != nil {
		return 0, err
	}
	admin := map[int64]bool{}
	for _, r := range all {
		if decode(r).Has(Administrator) {
			admin[r.ID] = true
		}
	}
	held, err := q.ListAllPlayerRoles(ctx)
	if err != nil {
		return 0, err
	}
	holders := map[string]bool{}
	for _, h := range held {
		if !admin[h.RoleID] || h.PlayerID == ConsoleID || (h.ExpiresAt.Valid && !h.ExpiresAt.Time.After(now)) {
			continue
		}
		p, err := q.GetPlayer(ctx, h.PlayerID)
		if err != nil {
			return 0, err
		}
		if p.Status == players.StatusActive {
			holders[h.PlayerID] = true
		}
	}
	return len(holders), nil
}

// keepAdministrators refuses a change that takes away the galaxy's last
// administrator (a new galaxy, run from the console, may have none yet),
// or takes Administrator from the one making it. adminsBefore is how many
// there were before the change.
func keepAdministrators(ctx context.Context, q *db.Queries, actorID string, before Access, adminsBefore int, now time.Time) error {
	n, err := CountAdministrators(ctx, q, now)
	if err != nil {
		return err
	}
	if n == 0 && adminsBefore > 0 {
		return fail(http.StatusConflict, "last_administrator", "that would leave the galaxy without an administrator")
	}
	if before.Admin() && !before.Console {
		after, err := Load(ctx, q, actorID, now)
		if err != nil {
			return err
		}
		if !after.Admin() {
			return fail(http.StatusConflict, "own_account", "you can't take Administrator away from yourself; ask another administrator")
		}
	}
	return nil
}

// manageable loads the actor and a role they may manage.
func (s *Service) manageable(ctx context.Context, q *db.Queries, actorID string, id int64, now time.Time) (Access, Role, error) {
	actor, err := Load(ctx, q, actorID, now)
	if err != nil {
		return Access{}, Role{}, err
	}
	if !actor.Has(ManageRoles) {
		return Access{}, Role{}, fail(http.StatusForbidden, "forbidden", "you can't manage roles")
	}
	r, err := q.GetRole(ctx, id)
	if errors.Is(err, sql.ErrNoRows) {
		return Access{}, Role{}, ErrNotFound
	}
	if err != nil {
		return Access{}, Role{}, err
	}
	if !canManage(actor, r) {
		return Access{}, Role{}, fail(http.StatusForbidden, "outranked", "%s is ranked at or above your highest role", r.Name)
	}
	return actor, decode(r), nil
}

// checkTarget refuses to change the roles of a player the actor doesn't
// outrank, or of the console.
func (s *Service) checkTarget(ctx context.Context, q *db.Queries, actor Access, actorID, playerID string, now time.Time) error {
	if playerID == ConsoleID {
		return fail(http.StatusConflict, "console", "the server console needs no roles")
	}
	if _, err := q.GetPlayer(ctx, playerID); errors.Is(err, sql.ErrNoRows) {
		return fail(http.StatusNotFound, "not_found", "no such player")
	} else if err != nil {
		return err
	}
	if actor.Admin() || playerID == actorID {
		return nil
	}
	target, err := Load(ctx, q, playerID, now)
	if err != nil {
		return err
	}
	if !actor.Outranks(target) {
		return fail(http.StatusForbidden, "outranked", "that player is ranked at or above you")
	}
	return nil
}

// canManage reports whether the actor may change a role.
func canManage(actor Access, r db.Role) bool {
	return actor.Admin() || r.Position < actor.Rank
}

// checkDraft validates a role and encodes its permissions. Others than
// administrators can only grant permissions they have, and never
// Administrator; permissions they lack that the role already had stay.
func checkDraft(d Draft, actor Access, old *Role) (Draft, string, error) {
	d.Name = strings.TrimSpace(d.Name)
	switch n := utf8.RuneCountInString(d.Name); {
	case n == 0:
		return d, "", fail(http.StatusBadRequest, "invalid_request", "a role needs a name")
	case n > MaxNameLength:
		return d, "", fail(http.StatusBadRequest, "invalid_request", "a role's name can be at most %d characters", MaxNameLength)
	case strings.ContainsFunc(d.Name, unicode.IsControl):
		return d, "", fail(http.StatusBadRequest, "invalid_request", "a role's name must be one line")
	}
	if d.Color != "" && !colorRE.MatchString(d.Color) {
		return d, "", fail(http.StatusBadRequest, "invalid_request", `color must be "#rrggbb" or empty`)
	}
	d.Color = strings.ToLower(d.Color)
	var perms []Permission
	for _, p := range d.Permissions {
		if !Known(p) {
			return d, "", fail(http.StatusBadRequest, "invalid_request", "unknown permission %q", p)
		}
		if slices.Contains(perms, p) {
			continue
		}
		had := old != nil && slices.Contains(old.Perms, p)
		if !actor.Admin() && !had && (p == Administrator || !actor.Has(p)) {
			return d, "", fail(http.StatusForbidden, "forbidden", "you can only grant permissions you have")
		}
		perms = append(perms, p)
	}
	if old != nil && !actor.Admin() {
		// Permissions the actor lacks can't be taken away by them either.
		for _, p := range old.Perms {
			if !slices.Contains(perms, p) && (p == Administrator || !actor.Has(p)) {
				return d, "", fail(http.StatusForbidden, "forbidden", "you can only take away permissions you have")
			}
		}
	}
	slices.SortFunc(perms, func(a, b Permission) int { return catalogIndex(a) - catalogIndex(b) })
	raw, err := json.Marshal(perms)
	if err != nil {
		return d, "", err
	}
	if perms == nil {
		raw = []byte("[]")
	}
	d.Permissions = perms
	return d, string(raw), nil
}

func catalogIndex(p Permission) int {
	return slices.IndexFunc(Catalog, func(i Info) bool { return i.ID == p })
}

func nameTaken(err error, name string) error {
	if err != nil && strings.Contains(err.Error(), "UNIQUE") {
		return fail(http.StatusConflict, "name_taken", "there is already a role called %s", name)
	}
	return err
}

func roleDetails(r Role) map[string]any {
	return map[string]any{"role": r.ID, "name": r.Name, "permissions": r.Perms, "public": r.Public == 1}
}

func audit(ctx context.Context, q *db.Queries, actor, action string, details map[string]any) error {
	raw, err := json.Marshal(details)
	if err != nil {
		return err
	}
	return q.InsertAudit(ctx, db.InsertAuditParams{Actor: actor, Action: action, Details: string(raw)})
}

func boolInt(b bool) int64 {
	if b {
		return 1
	}
	return 0
}
