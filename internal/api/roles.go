package api

import (
	"net/http"
	"time"

	"github.com/wet-hands/libretroopers-server/internal/roles"
)

// AdminListRoles implements ServerInterface.
func (s *Server) AdminListRoles(w http.ResponseWriter, r *http.Request) {
	_, access, ok := s.require(w, r, roles.ManageRoles, roles.ApprovePlayers, roles.BanPlayers, roles.ManageAccounts)
	if !ok {
		return
	}
	s.writeRoles(w, r, http.StatusOK, access)
}

// AdminCreateRole implements ServerInterface.
func (s *Server) AdminCreateRole(w http.ResponseWriter, r *http.Request) {
	p, _, ok := s.require(w, r, roles.ManageRoles)
	if !ok {
		return
	}
	var req RoleDraft
	if !s.decode(w, r, &req) {
		return
	}
	if _, err := s.deps.Roles.Create(r.Context(), p.PlayerID, roleDraft(req)); err != nil {
		s.fail(w, r, err)
		return
	}
	s.writeRolesFor(w, r, http.StatusCreated, p.PlayerID)
}

// AdminUpdateRole implements ServerInterface.
func (s *Server) AdminUpdateRole(w http.ResponseWriter, r *http.Request, role int64) {
	p, _, ok := s.require(w, r, roles.ManageRoles)
	if !ok {
		return
	}
	var req RoleDraft
	if !s.decode(w, r, &req) {
		return
	}
	if _, err := s.deps.Roles.Update(r.Context(), p.PlayerID, role, roleDraft(req)); err != nil {
		s.fail(w, r, err)
		return
	}
	s.writeRolesFor(w, r, http.StatusOK, p.PlayerID)
}

// AdminDeleteRole implements ServerInterface.
func (s *Server) AdminDeleteRole(w http.ResponseWriter, r *http.Request, role int64) {
	p, _, ok := s.require(w, r, roles.ManageRoles)
	if !ok {
		return
	}
	if err := s.deps.Roles.Delete(r.Context(), p.PlayerID, role); err != nil {
		s.fail(w, r, err)
		return
	}
	s.writeRolesFor(w, r, http.StatusOK, p.PlayerID)
}

// AdminOrderRoles implements ServerInterface.
func (s *Server) AdminOrderRoles(w http.ResponseWriter, r *http.Request) {
	p, _, ok := s.require(w, r, roles.ManageRoles)
	if !ok {
		return
	}
	var req RoleOrder
	if !s.decode(w, r, &req) {
		return
	}
	if err := s.deps.Roles.Reorder(r.Context(), p.PlayerID, req.Ids); err != nil {
		s.fail(w, r, err)
		return
	}
	s.writeRolesFor(w, r, http.StatusOK, p.PlayerID)
}

// AdminGivePlayerRole implements ServerInterface.
func (s *Server) AdminGivePlayerRole(w http.ResponseWriter, r *http.Request, player PlayerID, role int64) {
	p, _, ok := s.require(w, r, roles.ManageRoles)
	if !ok {
		return
	}
	var req GiveRoleRequest
	if !s.decode(w, r, &req) {
		return
	}
	if err := s.deps.Roles.Give(r.Context(), p.PlayerID, player, role, req.ExpiresAt); err != nil {
		s.fail(w, r, err)
		return
	}
	s.writePlayerByID(w, r, player)
}

// AdminTakePlayerRole implements ServerInterface.
func (s *Server) AdminTakePlayerRole(w http.ResponseWriter, r *http.Request, player PlayerID, role int64) {
	p, _, ok := s.require(w, r, roles.ManageRoles)
	if !ok {
		return
	}
	if err := s.deps.Roles.Take(r.Context(), p.PlayerID, player, role); err != nil {
		s.fail(w, r, err)
		return
	}
	s.writePlayerByID(w, r, player)
}

func (s *Server) writePlayerByID(w http.ResponseWriter, r *http.Request, id string) {
	pl, err := s.deps.Admin.GetPlayer(r.Context(), id)
	if err != nil {
		s.fail(w, r, err)
		return
	}
	s.writeAdminPlayer(w, r, pl)
}

// writeRolesFor answers with the roles as the caller now sees them: a
// change can change what they may manage.
func (s *Server) writeRolesFor(w http.ResponseWriter, r *http.Request, status int, playerID string) {
	access, err := s.deps.Roles.Access(r.Context(), playerID)
	if err != nil {
		s.fail(w, r, err)
		return
	}
	s.writeRoles(w, r, status, access)
}

func (s *Server) writeRoles(w http.ResponseWriter, r *http.Request, status int, access roles.Access) {
	list, holders, err := s.deps.Roles.List(r.Context())
	if err != nil {
		s.fail(w, r, err)
		return
	}
	out := RoleList{Roles: make([]AdminRole, len(list)), Permissions: make([]PermissionInfo, len(roles.Catalog))}
	for i, role := range list {
		out.Roles[i] = AdminRole{
			Id:          role.ID,
			Name:        role.Name,
			Color:       role.Color,
			Position:    role.Position,
			Permissions: permissionNames(role.Perms),
			Public:      role.Public == 1,
			Builtin:     AdminRoleBuiltin(role.Role.Builtin),
			Holders:     holders[role.ID],
			CanManage:   access.Has(roles.ManageRoles) && (access.Admin() || role.Position < access.Rank),
		}
	}
	for i, info := range roles.Catalog {
		pi := PermissionInfo{Id: string(info.ID), Group: info.Group, Label: info.Label, Help: info.Help, Staff: info.Staff}
		if info.AIArea != "" {
			mode, tools := PermissionInfoAiMode(info.AIMode), aiTools(info)
			pi.AiArea, pi.AiMode, pi.AiTools = &info.AIArea, &mode, &tools
			needs := permissionNames(info.Needs)
			pi.Needs = &needs
		}
		out.Permissions[i] = pi
	}
	writeJSON(w, status, out)
}

func roleDraft(req RoleDraft) roles.Draft {
	d := roles.Draft{Name: req.Name, Public: true}
	if req.Color != nil {
		d.Color = *req.Color
	}
	if req.Public != nil {
		d.Public = *req.Public
	}
	for _, p := range req.Permissions {
		d.Permissions = append(d.Permissions, roles.Permission(p))
	}
	return d
}

func permissionNames(perms []roles.Permission) []string {
	out := make([]string, len(perms))
	for i, p := range perms {
		out[i] = string(p)
	}
	return out
}

// heldRoles converts held roles, leaving out ended ones unless all.
func heldRoles(held []roles.Held, now time.Time, all bool) []HeldRole {
	out := []HeldRole{}
	for _, h := range held {
		if !all && !h.Active(now) {
			continue
		}
		hr := HeldRole{Id: h.ID, Name: h.Name, Color: h.Color, Public: h.Public == 1}
		if h.ExpiresAt.Valid {
			t := h.ExpiresAt.Time.UTC()
			hr.ExpiresAt = &t
		}
		out = append(out, hr)
	}
	return out
}
