package api

import (
	"net/http"

	"github.com/wet-hands/libretroopers-server/internal/auth"
	"github.com/wet-hands/libretroopers-server/internal/roles"
)

// AdminDeletePlayer implements ServerInterface.
func (s *Server) AdminDeletePlayer(w http.ResponseWriter, r *http.Request, player PlayerID) {
	p, _, ok := s.require(w, r, roles.ManageAccounts)
	if !ok {
		return
	}
	if err := s.deps.Admin.DeleteAccount(r.Context(), p.PlayerID, player); err != nil {
		s.fail(w, r, err)
		return
	}
	w.WriteHeader(http.StatusNoContent)
}

// AdminReplacePlayerKey implements ServerInterface.
func (s *Server) AdminReplacePlayerKey(w http.ResponseWriter, r *http.Request, player PlayerID) {
	p, _, ok := s.require(w, r, roles.ManageAccounts)
	if !ok {
		return
	}
	var req KeyRequest
	if !s.decode(w, r, &req) {
		return
	}
	pl, err := s.deps.Admin.ReplaceKey(r.Context(), p.PlayerID, player, req.Fingerprint)
	if err != nil {
		s.fail(w, r, err)
		return
	}
	s.writeAdminPlayer(w, r, pl)
}

// AdminAddGM implements ServerInterface.
func (s *Server) AdminAddGM(w http.ResponseWriter, r *http.Request) {
	p, _, ok := s.require(w, r, roles.Administrator)
	if !ok {
		return
	}
	var req KeyRequest
	if !s.decode(w, r, &req) {
		return
	}
	pl, err := s.deps.Admin.AddGM(r.Context(), p.PlayerID, req.Fingerprint)
	if err != nil {
		s.fail(w, r, err)
		return
	}
	s.writeAdminPlayer(w, r, pl)
}

// AdminGetAuth implements ServerInterface.
func (s *Server) AdminGetAuth(w http.ResponseWriter, r *http.Request) {
	if _, _, ok := s.require(w, r, roles.ManageSignIn); !ok {
		return
	}
	ctx := r.Context()
	provs, err := s.deps.Auth.ListProviders(ctx)
	if err != nil {
		s.fail(w, r, err)
		return
	}
	counts, err := s.deps.Auth.ProviderAccounts(ctx)
	if err != nil {
		s.fail(w, r, err)
		return
	}
	cfg := s.cfg()
	ps := auth.PasskeySetupFor(cfg)
	out := AdminAuth{
		CallbackUrl: s.deps.Auth.CallbackURL(),
		Passkeys:    PasskeyStatus{Enabled: cfg.Auth.Passkeys, RpId: ps.RPID, Origin: ps.Origin, Problem: optional(ps.Problem)},
		Providers:   make([]AdminProvider, len(provs)),
	}
	for i, p := range provs {
		out.Providers[i] = adminProvider(p, counts[p.ID])
	}
	writeJSON(w, http.StatusOK, out)
}

func adminProvider(p auth.Provider, accounts int64) AdminProvider {
	return AdminProvider{
		Id:          p.ID,
		Kind:        AdminProviderKind(p.Kind),
		Name:        p.Name,
		Enabled:     p.Enabled,
		Position:    p.Position,
		ClientId:    p.ClientID,
		HasSecret:   p.ClientSecret != "",
		Scopes:      append([]string{}, p.Scopes...),
		Issuer:      optional(p.Issuer),
		AuthUrl:     optional(p.AuthURL),
		TokenUrl:    optional(p.TokenURL),
		UserinfoUrl: optional(p.UserinfoURL),
		IdField:     optional(p.IDField),
		NameField:   optional(p.NameField),
		Accounts:    int(accounts),
		UpdatedBy:   p.UpdatedBy,
		UpdatedAt:   p.UpdatedAt.UTC(),
	}
}

// AdminPutProvider implements ServerInterface.
func (s *Server) AdminPutProvider(w http.ResponseWriter, r *http.Request, provider ProviderID) {
	gm, _, ok := s.require(w, r, roles.ManageSignIn)
	if !ok {
		return
	}
	var req ProviderInput
	if !s.decode(w, r, &req) {
		return
	}
	p := auth.Provider{
		ID:      provider,
		Kind:    string(req.Kind),
		Name:    req.Name,
		Enabled: req.Enabled,
		ProviderConfig: auth.ProviderConfig{
			ClientID:     req.ClientId,
			ClientSecret: deref(req.ClientSecret),
			Issuer:       deref(req.Issuer),
			AuthURL:      deref(req.AuthUrl),
			TokenURL:     deref(req.TokenUrl),
			UserinfoURL:  deref(req.UserinfoUrl),
			IDField:      deref(req.IdField),
			NameField:    deref(req.NameField),
		},
	}
	if req.Position != nil {
		p.Position = *req.Position
	}
	if req.Scopes != nil {
		p.Scopes = *req.Scopes
	}
	saved, err := s.deps.Auth.SaveProvider(r.Context(), gm.PlayerID, p, req.ClientSecret == nil)
	if err != nil {
		s.fail(w, r, err)
		return
	}
	counts, err := s.deps.Auth.ProviderAccounts(r.Context())
	if err != nil {
		s.fail(w, r, err)
		return
	}
	writeJSON(w, http.StatusOK, adminProvider(saved, counts[saved.ID]))
}

// AdminDeleteProvider implements ServerInterface.
func (s *Server) AdminDeleteProvider(w http.ResponseWriter, r *http.Request, provider ProviderID) {
	gm, _, ok := s.require(w, r, roles.ManageSignIn)
	if !ok {
		return
	}
	if err := s.deps.Auth.DeleteProvider(r.Context(), gm.PlayerID, provider); err != nil {
		s.fail(w, r, err)
		return
	}
	w.WriteHeader(http.StatusNoContent)
}
