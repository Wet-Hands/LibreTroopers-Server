package api

import (
	"errors"
	"net/http"
	"net/url"
	"time"

	"github.com/wet-hands/libretroopers-server/internal/auth"
	"github.com/wet-hands/libretroopers-server/internal/roles"
)

// ListMyAITokens implements ServerInterface.
func (s *Server) ListMyAITokens(w http.ResponseWriter, r *http.Request) {
	p, ok := s.authenticate(w, r)
	if !ok {
		return
	}
	list, err := s.deps.Auth.PlayerAITokens(r.Context(), p.PlayerID)
	if err != nil {
		s.fail(w, r, err)
		return
	}
	s.writeAITokens(w, list, nil)
}

// CreateMyAIToken implements ServerInterface.
func (s *Server) CreateMyAIToken(w http.ResponseWriter, r *http.Request) {
	p, ok := s.authenticate(w, r)
	if !ok {
		return
	}
	var req AITokenRequest
	if !s.decode(w, r, &req) {
		return
	}
	days := 30
	if req.ExpiresInDays != nil {
		days = *req.ExpiresInDays
	}
	secret, t, err := s.deps.Auth.CreateAIToken(r.Context(), p, req.Name, time.Duration(days)*24*time.Hour)
	if err != nil {
		s.fail(w, r, err)
		return
	}
	s.log.Info("AI token created", "token", t.ID, "by", p.PlayerID)
	writeJSON(w, http.StatusCreated, AITokenCreated{Token: apiAIToken(t, nil), Secret: secret})
}

// RevokeMyAIToken implements ServerInterface.
func (s *Server) RevokeMyAIToken(w http.ResponseWriter, r *http.Request, id string) {
	p, ok := s.authenticate(w, r)
	if !ok {
		return
	}
	// Only their own: without Administrator, another's reads as unknown.
	s.revokeAIToken(w, r, p, roles.Access{}, id)
}

// AdminListAITokens implements ServerInterface.
func (s *Server) AdminListAITokens(w http.ResponseWriter, r *http.Request) {
	if _, _, ok := s.require(w, r, roles.Administrator); !ok {
		return
	}
	list, err := s.deps.Auth.AllAITokens(r.Context())
	if err != nil {
		s.fail(w, r, err)
		return
	}
	names, err := s.playerNames(r)
	if err != nil {
		s.fail(w, r, err)
		return
	}
	s.writeAITokens(w, list, names)
}

// AdminRevokeAIToken implements ServerInterface.
func (s *Server) AdminRevokeAIToken(w http.ResponseWriter, r *http.Request, id string) {
	p, access, ok := s.require(w, r, roles.Administrator)
	if !ok {
		return
	}
	s.revokeAIToken(w, r, p, access, id)
}

func (s *Server) revokeAIToken(w http.ResponseWriter, r *http.Request, p auth.Principal, access roles.Access, id string) {
	if err := s.deps.Auth.RevokeAIToken(r.Context(), p, access, id); err != nil {
		if errors.Is(err, auth.ErrUnknownAIToken) {
			writeError(w, http.StatusNotFound, "not_found", "no such AI token")
			return
		}
		s.fail(w, r, err)
		return
	}
	w.WriteHeader(http.StatusNoContent)
}

func (s *Server) writeAITokens(w http.ResponseWriter, list []auth.AIToken, names map[string]string) {
	out := AITokenList{Tokens: make([]AIToken, len(list))}
	for i, t := range list {
		out.Tokens[i] = apiAIToken(t, names)
	}
	writeJSON(w, http.StatusOK, out)
}

func apiAIToken(t auth.AIToken, names map[string]string) AIToken {
	out := AIToken{
		Id:         t.ID,
		PlayerId:   t.PlayerID,
		Name:       t.Name,
		Scope:      AITokenScope(t.Scope),
		CreatedAt:  t.CreatedAt.UTC(),
		ExpiresAt:  nullTime(t.ExpiresAt),
		LastUsedAt: nullTime(t.LastUsedAt),
	}
	if t.ClientID != "" {
		signedIn := true
		out.SignedIn = &signedIn
	}
	if name := names[t.PlayerID]; name != "" {
		out.PlayerName = &name
	}
	return out
}

// GetAIConnect implements ServerInterface.
func (s *Server) GetAIConnect(w http.ResponseWriter, r *http.Request, params GetAIConnectParams) {
	c, err := s.deps.Auth.AIClient(r.Context(), params.ClientId, params.RedirectUri)
	if err != nil {
		s.fail(w, r, err)
		return
	}
	state := ""
	if params.State != nil {
		state = *params.State
	}
	u, _ := url.Parse(params.RedirectUri) // AIClient checked it parses
	host := u.Host
	if u.Scheme != "https" && u.Scheme != "http" {
		host = u.Scheme + "://" + u.Host
	}
	writeJSON(w, http.StatusOK, AIConnectInfo{
		ClientName:   c.Name,
		RedirectUri:  params.RedirectUri,
		RedirectHost: host,
		DenyUrl: s.aiRedirect(params.RedirectUri, url.Values{
			"error": {"access_denied"}, "error_description": {"the player said no"},
		}, state),
	})
}

// ApproveAIConnect implements ServerInterface.
func (s *Server) ApproveAIConnect(w http.ResponseWriter, r *http.Request) {
	p, ok := s.authenticate(w, r)
	if !ok {
		return
	}
	var req AIConnectRequest
	if !s.decode(w, r, &req) {
		return
	}
	code, err := s.deps.Auth.ApproveAIClient(r.Context(), p, auth.AIApproval{
		ClientID:            req.ClientId,
		RedirectURI:         req.RedirectUri,
		CodeChallenge:       req.CodeChallenge,
		CodeChallengeMethod: req.CodeChallengeMethod,
		Scope:               deref(req.Scope),
		Resource:            deref(req.Resource),
	})
	if err != nil {
		s.fail(w, r, err)
		return
	}
	writeJSON(w, http.StatusOK, AIConnectApproved{
		RedirectUrl: s.aiRedirect(req.RedirectUri, url.Values{"code": {code}}, deref(req.State)),
	})
}

// aiRedirect adds an authorization response to a checked redirect URI,
// with the issuer (RFC 9207) so the assistant knows who answered.
func (s *Server) aiRedirect(redirectURI string, v url.Values, state string) string {
	u, _ := url.Parse(redirectURI)
	q := u.Query()
	for k, vs := range v {
		q[k] = vs
	}
	if state != "" {
		q.Set("state", state)
	}
	q.Set("iss", s.deps.Auth.AIIssuer())
	u.RawQuery = q.Encode()
	return u.String()
}
