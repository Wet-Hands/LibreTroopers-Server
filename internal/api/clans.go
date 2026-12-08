package api

import (
	"bytes"
	"context"
	"crypto/sha256"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"slices"
	"time"

	"github.com/wet-hands/libretroopers-server/internal/auth"
	"github.com/wet-hands/libretroopers-server/internal/clans"
	"github.com/wet-hands/libretroopers-server/internal/roles"
	"github.com/wet-hands/libretroopers-server/internal/store/db"
)

// ListClans implements ServerInterface.
func (s *Server) ListClans(w http.ResponseWriter, r *http.Request) {
	list, err := s.deps.Clans.List(r.Context())
	if err != nil {
		s.fail(w, r, err)
		return
	}
	out := ClanList{Clans: make([]ClanSummary, len(list)), MaxMembers: s.maxClanMembers()}
	for i, c := range list {
		out.Clans[i] = ClanSummary{
			Id: c.ID, Name: c.Name, Tag: c.Tag, Faction: c.Faction, JoinMode: ClanSummaryJoinMode(c.JoinMode),
			Members: int(c.Members), LogoUrl: logoURL(c.ID, c.LogoHash),
		}
	}
	writeJSON(w, http.StatusOK, out)
}

// GetClan implements ServerInterface.
func (s *Server) GetClan(w http.ResponseWriter, r *http.Request, clan int64) {
	viewer := ""
	if token := bearerToken(r); token != "" {
		// A stale session just sees the public page.
		if p, err := s.deps.Auth.Authenticate(r.Context(), token); err == nil {
			viewer = p.PlayerID
		}
	}
	s.writeClan(w, r, http.StatusOK, clan, viewer)
}

// FoundClan implements ServerInterface.
func (s *Server) FoundClan(w http.ResponseWriter, r *http.Request) {
	p, access, ok := s.player(w, r)
	if !ok {
		return
	}
	if !access.Has(roles.FoundClans) {
		writeError(w, http.StatusForbidden, "forbidden", "your roles don't let you found a clan")
		return
	}
	var req ClanDraft
	if !s.decode(w, r, &req) {
		return
	}
	faction := ""
	for _, f := range s.deps.War.Ruleset().Factions {
		if f.Kind == "player" {
			faction = f.ID
			break
		}
	}
	c, err := s.deps.Clans.Found(r.Context(), p.PlayerID, faction, clanDraft(req))
	if err != nil {
		s.fail(w, r, err)
		return
	}
	s.writeClan(w, r, http.StatusCreated, c.ID, p.PlayerID)
}

// UpdateClan implements ServerInterface.
func (s *Server) UpdateClan(w http.ResponseWriter, r *http.Request, clan int64) {
	s.clanAction(w, r, clan, func(ctx context.Context, actor clans.Actor) error {
		var req ClanDraft
		if err := decodeJSON(r, &req); err != nil {
			return err
		}
		_, err := s.deps.Clans.Update(ctx, actor, clan, clanDraft(req))
		return err
	})
}

// DisbandClan implements ServerInterface.
func (s *Server) DisbandClan(w http.ResponseWriter, r *http.Request, clan int64) {
	p, access, ok := s.player(w, r)
	if !ok {
		return
	}
	if err := s.deps.Clans.Disband(r.Context(), clanActor(p, access), clan); err != nil {
		s.fail(w, r, err)
		return
	}
	w.WriteHeader(http.StatusNoContent)
}

// GetClanLogo implements ServerInterface.
func (s *Server) GetClanLogo(w http.ResponseWriter, r *http.Request, clan int64) {
	logo, err := s.deps.Clans.Logo(r.Context(), clan)
	if err != nil {
		s.fail(w, r, err)
		return
	}
	sum := sha256.Sum256(logo.Data)
	w.Header().Set("Content-Type", logo.ContentType)
	w.Header().Set("X-Content-Type-Options", "nosniff")
	w.Header().Set("Content-Security-Policy", "default-src 'none'; sandbox")
	// The page asks with ?v=<hash>, so a new logo has a new address.
	w.Header().Set("Cache-Control", "public, max-age=86400")
	w.Header().Set("ETag", fmt.Sprintf(`"%x"`, sum[:8]))
	http.ServeContent(w, r, "", time.Time{}, bytes.NewReader(logo.Data))
}

// SetClanLogo implements ServerInterface.
func (s *Server) SetClanLogo(w http.ResponseWriter, r *http.Request, clan int64) {
	s.clanAction(w, r, clan, func(ctx context.Context, actor clans.Actor) error {
		data, err := io.ReadAll(r.Body)
		var tooBig *http.MaxBytesError
		if errors.As(err, &tooBig) {
			return &clans.Error{Status: http.StatusRequestEntityTooLarge, Code: "too_large", Message: fmt.Sprintf("a logo can be at most %d KiB", clans.MaxLogoBytes>>10)}
		}
		if err != nil {
			return &clans.Error{Status: http.StatusBadRequest, Code: "invalid_request", Message: "can't read the image: " + err.Error()}
		}
		return s.deps.Clans.SetLogo(ctx, actor, clan, data)
	})
}

// RemoveClanLogo implements ServerInterface.
func (s *Server) RemoveClanLogo(w http.ResponseWriter, r *http.Request, clan int64) {
	s.clanAction(w, r, clan, func(ctx context.Context, actor clans.Actor) error {
		return s.deps.Clans.RemoveLogo(ctx, actor, clan)
	})
}

// JoinClan implements ServerInterface.
func (s *Server) JoinClan(w http.ResponseWriter, r *http.Request, clan int64) {
	p, _, ok := s.player(w, r)
	if !ok {
		return
	}
	var req ClanJoinRequest
	if r.ContentLength != 0 && !s.decode(w, r, &req) {
		return
	}
	message := ""
	if req.Message != nil {
		message = *req.Message
	}
	joined, err := s.deps.Clans.Join(r.Context(), p.PlayerID, clan, message)
	if err != nil {
		s.fail(w, r, err)
		return
	}
	detail, err := s.clanDetail(r.Context(), clan, p.PlayerID)
	if err != nil {
		s.fail(w, r, err)
		return
	}
	writeJSON(w, http.StatusOK, ClanJoinResult{Joined: joined, Clan: detail})
}

// CancelClanRequest implements ServerInterface.
func (s *Server) CancelClanRequest(w http.ResponseWriter, r *http.Request, clan int64) {
	p, _, ok := s.player(w, r)
	if !ok {
		return
	}
	if err := s.deps.Clans.CancelRequest(r.Context(), p.PlayerID, clan); err != nil {
		s.fail(w, r, err)
		return
	}
	w.WriteHeader(http.StatusNoContent)
}

// JoinClanWithCode implements ServerInterface.
func (s *Server) JoinClanWithCode(w http.ResponseWriter, r *http.Request) {
	p, _, ok := s.player(w, r)
	if !ok {
		return
	}
	var req ClanCodeRequest
	if !s.decode(w, r, &req) {
		return
	}
	c, err := s.deps.Clans.JoinWithCode(r.Context(), p.PlayerID, req.Code)
	if err != nil {
		s.fail(w, r, err)
		return
	}
	s.writeClan(w, r, http.StatusOK, c.ID, p.PlayerID)
}

// LeaveClan implements ServerInterface.
func (s *Server) LeaveClan(w http.ResponseWriter, r *http.Request) {
	p, _, ok := s.player(w, r)
	if !ok {
		return
	}
	if err := s.deps.Clans.Leave(r.Context(), p.PlayerID); err != nil {
		s.fail(w, r, err)
		return
	}
	w.WriteHeader(http.StatusNoContent)
}

// ListClanRequests implements ServerInterface.
func (s *Server) ListClanRequests(w http.ResponseWriter, r *http.Request, clan int64) {
	p, access, ok := s.player(w, r)
	if !ok {
		return
	}
	list, err := s.deps.Clans.Requests(r.Context(), clanActor(p, access), clan)
	if err != nil {
		s.fail(w, r, err)
		return
	}
	out := ClanRequestList{Requests: make([]ClanRequest, len(list))}
	for i, req := range list {
		out.Requests[i] = ClanRequest{Id: req.ID, Name: req.Name, Message: req.Message, CreatedAt: req.CreatedAt.UTC()}
	}
	writeJSON(w, http.StatusOK, out)
}

// AcceptClanRequest implements ServerInterface.
func (s *Server) AcceptClanRequest(w http.ResponseWriter, r *http.Request, clan int64, request int64) {
	s.clanAction(w, r, clan, func(ctx context.Context, actor clans.Actor) error {
		return s.deps.Clans.Accept(ctx, actor, clan, request)
	})
}

// DeclineClanRequest implements ServerInterface.
func (s *Server) DeclineClanRequest(w http.ResponseWriter, r *http.Request, clan int64, request int64) {
	p, access, ok := s.player(w, r)
	if !ok {
		return
	}
	if err := s.deps.Clans.Decline(r.Context(), clanActor(p, access), clan, request); err != nil {
		s.fail(w, r, err)
		return
	}
	w.WriteHeader(http.StatusNoContent)
}

// ListClanInvites implements ServerInterface.
func (s *Server) ListClanInvites(w http.ResponseWriter, r *http.Request, clan int64) {
	p, access, ok := s.player(w, r)
	if !ok {
		return
	}
	list, err := s.deps.Clans.Invites(r.Context(), clanActor(p, access), clan)
	if err != nil {
		s.fail(w, r, err)
		return
	}
	names := s.nameLookup(r.Context())
	out := ClanInviteList{Invites: make([]ClanInvite, len(list))}
	for i, inv := range list {
		out.Invites[i] = ClanInvite{Code: inv.Code, UsesLeft: inv.UsesLeft, ExpiresAt: nullTime(inv.ExpiresAt), CreatedAt: inv.CreatedAt.UTC(), CreatedByName: names(inv.CreatedBy)}
	}
	writeJSON(w, http.StatusOK, out)
}

// CreateClanInvite implements ServerInterface.
func (s *Server) CreateClanInvite(w http.ResponseWriter, r *http.Request, clan int64) {
	p, access, ok := s.player(w, r)
	if !ok {
		return
	}
	var req ClanInviteDraft
	if !s.decode(w, r, &req) {
		return
	}
	uses, hours := 1, 7*24
	if req.Uses != nil {
		uses = *req.Uses
	}
	if req.ExpiresInHours != nil {
		hours = *req.ExpiresInHours
	}
	inv, err := s.deps.Clans.CreateInvite(r.Context(), clanActor(p, access), clan, uses, time.Duration(hours)*time.Hour)
	if err != nil {
		s.fail(w, r, err)
		return
	}
	writeJSON(w, http.StatusCreated, ClanInvite{Code: inv.Code, UsesLeft: inv.UsesLeft, ExpiresAt: nullTime(inv.ExpiresAt), CreatedAt: inv.CreatedAt.UTC(), CreatedByName: s.nameLookup(r.Context())(inv.CreatedBy)})
}

// RevokeClanInvite implements ServerInterface.
func (s *Server) RevokeClanInvite(w http.ResponseWriter, r *http.Request, clan int64, code string) {
	p, access, ok := s.player(w, r)
	if !ok {
		return
	}
	if err := s.deps.Clans.RevokeInvite(r.Context(), clanActor(p, access), clan, code); err != nil {
		s.fail(w, r, err)
		return
	}
	w.WriteHeader(http.StatusNoContent)
}

// RemoveClanMember implements ServerInterface.
func (s *Server) RemoveClanMember(w http.ResponseWriter, r *http.Request, clan int64, member int64) {
	p, access, ok := s.player(w, r)
	if !ok {
		return
	}
	if err := s.deps.Clans.RemoveMember(r.Context(), clanActor(p, access), clan, member); err != nil {
		s.fail(w, r, err)
		return
	}
	// Removing the last member disbands the clan.
	if _, err := s.deps.Clans.Get(r.Context(), clan); errors.Is(err, clans.ErrNotFound) {
		w.WriteHeader(http.StatusNoContent)
		return
	}
	s.writeClan(w, r, http.StatusOK, clan, p.PlayerID)
}

// SetClanMemberRank implements ServerInterface.
func (s *Server) SetClanMemberRank(w http.ResponseWriter, r *http.Request, clan int64, member int64) {
	s.clanAction(w, r, clan, func(ctx context.Context, actor clans.Actor) error {
		var req ClanMemberRank
		if err := decodeJSON(r, &req); err != nil {
			return err
		}
		return s.deps.Clans.SetMemberRank(ctx, actor, clan, member, req.RankId)
	})
}

// HandOverClan implements ServerInterface.
func (s *Server) HandOverClan(w http.ResponseWriter, r *http.Request, clan int64) {
	s.clanAction(w, r, clan, func(ctx context.Context, actor clans.Actor) error {
		var req ClanHandOver
		if err := decodeJSON(r, &req); err != nil {
			return err
		}
		return s.deps.Clans.HandOver(ctx, actor, clan, req.MemberId)
	})
}

// CreateClanRank implements ServerInterface.
func (s *Server) CreateClanRank(w http.ResponseWriter, r *http.Request, clan int64) {
	s.clanAction(w, r, clan, func(ctx context.Context, actor clans.Actor) error {
		var req ClanRankDraft
		if err := decodeJSON(r, &req); err != nil {
			return err
		}
		return s.deps.Clans.CreateRank(ctx, actor, clan, rankDraft(req))
	})
}

// UpdateClanRank implements ServerInterface.
func (s *Server) UpdateClanRank(w http.ResponseWriter, r *http.Request, clan int64, rank int64) {
	s.clanAction(w, r, clan, func(ctx context.Context, actor clans.Actor) error {
		var req ClanRankDraft
		if err := decodeJSON(r, &req); err != nil {
			return err
		}
		return s.deps.Clans.UpdateRank(ctx, actor, clan, rank, rankDraft(req))
	})
}

// DeleteClanRank implements ServerInterface.
func (s *Server) DeleteClanRank(w http.ResponseWriter, r *http.Request, clan int64, rank int64) {
	s.clanAction(w, r, clan, func(ctx context.Context, actor clans.Actor) error {
		return s.deps.Clans.DeleteRank(ctx, actor, clan, rank)
	})
}

// OrderClanRanks implements ServerInterface.
func (s *Server) OrderClanRanks(w http.ResponseWriter, r *http.Request, clan int64) {
	s.clanAction(w, r, clan, func(ctx context.Context, actor clans.Actor) error {
		var req ClanRankOrder
		if err := decodeJSON(r, &req); err != nil {
			return err
		}
		return s.deps.Clans.ReorderRanks(ctx, actor, clan, req.Ids)
	})
}

// --- Helpers ------------------------------------------------------------------------

// player authenticates a signed-in player and reads their roles.
func (s *Server) player(w http.ResponseWriter, r *http.Request) (auth.Principal, roles.Access, bool) {
	p, err := s.deps.Auth.Authenticate(r.Context(), bearerToken(r))
	if err != nil {
		s.fail(w, r, err)
		return auth.Principal{}, roles.Access{}, false
	}
	access, err := s.deps.Roles.Access(r.Context(), p.PlayerID)
	if err != nil {
		s.fail(w, r, err)
		return auth.Principal{}, roles.Access{}, false
	}
	return p, access, true
}

// clanAction runs a change to a clan for a signed-in player and answers
// with the clan as they see it afterwards.
func (s *Server) clanAction(w http.ResponseWriter, r *http.Request, clan int64, fn func(context.Context, clans.Actor) error) {
	p, access, ok := s.player(w, r)
	if !ok {
		return
	}
	if err := fn(r.Context(), clanActor(p, access)); err != nil {
		s.fail(w, r, err)
		return
	}
	s.writeClan(w, r, http.StatusOK, clan, p.PlayerID)
}

func clanActor(p auth.Principal, access roles.Access) clans.Actor {
	return clans.Actor{PlayerID: p.PlayerID, Moderator: access.Has(roles.ModerateClans)}
}

// decodeJSON reads a JSON body for a clanAction, as an error it answers.
func decodeJSON(r *http.Request, v any) error {
	if err := json.NewDecoder(r.Body).Decode(v); err != nil {
		return &clans.Error{Status: http.StatusBadRequest, Code: "invalid_request", Message: "invalid JSON body: " + err.Error()}
	}
	return nil
}

func (s *Server) writeClan(w http.ResponseWriter, r *http.Request, status int, id int64, viewer string) {
	out, err := s.clanDetail(r.Context(), id, viewer)
	if err != nil {
		s.fail(w, r, err)
		return
	}
	w.Header().Set("Cache-Control", "no-cache")
	writeJSON(w, status, out)
}

// clanDetail describes a clan, and what viewer (if not "") can do in it.
func (s *Server) clanDetail(ctx context.Context, id int64, viewer string) (ClanDetail, error) {
	c, err := s.deps.Clans.Get(ctx, id)
	if err != nil {
		return ClanDetail{}, err
	}
	held, err := s.deps.Roles.HeldByAll(ctx)
	if err != nil {
		return ClanDetail{}, err
	}
	now := s.deps.Roles.Now()
	out := ClanDetail{
		Id: c.ID, Name: c.Name, Tag: c.Tag, Faction: c.Faction, FactionName: c.Faction, Description: c.Description,
		JoinMode: ClanDetailJoinMode(c.JoinMode), LogoUrl: logoURL(c.ID, c.LogoHash), CreatedAt: c.CreatedAt.UTC(),
		MaxMembers: s.maxClanMembers(), Ranks: make([]ClanRank, len(c.Ranks)), Members: make([]ClanMember, len(c.Members)),
		RankPermissions: make([]ClanPermissionInfo, len(clans.Catalog)),
	}
	for _, f := range s.deps.War.Ruleset().Factions {
		if f.ID == c.Faction {
			out.FactionName = f.Name
		}
	}
	for i, rk := range c.Ranks {
		out.Ranks[i] = ClanRank{Id: rk.ID, Name: rk.Name, Color: rk.Color, Position: rk.Position, Kind: ClanRankKind(rk.Kind), Permissions: rankPermissions(rk)}
	}
	for i, m := range c.Members {
		badges := []HeldRole{}
		for _, h := range heldRoles(held[m.PlayerID], now, false) {
			if h.Public {
				badges = append(badges, h)
			}
		}
		out.Members[i] = ClanMember{Id: m.ID, Name: m.Name, RankId: m.RankID, JoinedAt: m.JoinedAt.UTC(), Roles: badges}
	}
	for i, info := range clans.Catalog {
		out.RankPermissions[i] = ClanPermissionInfo{Id: string(info.ID), Label: info.Label, Help: info.Help}
	}
	if viewer == "" {
		return out, nil
	}
	access, err := s.deps.Roles.Access(ctx, viewer)
	if err != nil {
		return ClanDetail{}, err
	}
	v := ClanViewer{Permissions: []string{}, Moderator: access.Has(roles.ModerateClans)}
	if m, ok := c.MemberByPlayer(viewer); ok {
		rk := c.RankOf(m)
		v.MemberId, v.RankId = &m.ID, &rk.ID
		v.Permissions = rankPermissions(rk)
		v.Leader = rk.Kind == clans.KindLeader
		v.InClan = true
	} else {
		_, _, in, err := s.deps.Clans.Of(ctx, viewer)
		if err != nil {
			return ClanDetail{}, err
		}
		v.InClan = in
		reqs, err := s.deps.Clans.RequestedBy(ctx, viewer)
		if err != nil {
			return ClanDetail{}, err
		}
		v.Requested = slices.ContainsFunc(reqs, func(q db.ClanRequest) bool { return q.ClanID == c.ID })
	}
	out.Viewer = &v
	return out, nil
}

// rankPermissions lists a rank's permissions; the leader has them all.
func rankPermissions(rk clans.Rank) []string {
	out := []string{}
	for _, info := range clans.Catalog {
		if rk.Has(info.ID) {
			out = append(out, string(info.ID))
		}
	}
	return out
}

func (s *Server) maxClanMembers() int {
	if s.deps.Settings == nil {
		return 50
	}
	if n, ok := s.deps.Settings.Site()["clans.max_members"].(int); ok {
		return n
	}
	return 50
}

func logoURL(id int64, hash string) *string {
	if hash == "" {
		return nil
	}
	u := fmt.Sprintf("/api/v1/clans/%d/logo?v=%s", id, hash)
	return &u
}

func clanDraft(req ClanDraft) clans.Draft {
	d := clans.Draft{Name: req.Name, Tag: req.Tag, JoinMode: string(req.JoinMode)}
	if req.Description != nil {
		d.Description = *req.Description
	}
	return d
}

func rankDraft(req ClanRankDraft) clans.RankDraft {
	d := clans.RankDraft{Name: req.Name}
	if req.Color != nil {
		d.Color = *req.Color
	}
	for _, p := range req.Permissions {
		d.Permissions = append(d.Permissions, clans.Permission(p))
	}
	return d
}

// failClans answers for the clans service's errors.
func failClans(w http.ResponseWriter, err error) bool {
	var refused *clans.Error
	switch {
	case errors.As(err, &refused):
		writeError(w, refused.Status, refused.Code, refused.Message)
	case errors.Is(err, clans.ErrNotFound):
		writeError(w, http.StatusNotFound, "not_found", "no such clan, member, rank or request")
	default:
		return false
	}
	return true
}
