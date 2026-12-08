package api

import (
	"errors"
	"net/http"
	"time"

	"github.com/wet-hands/libretroopers-server/internal/auth"
)

// AdminListAITokens implements ServerInterface.
func (s *Server) AdminListAITokens(w http.ResponseWriter, r *http.Request) {
	p, access, ok := s.require(w, r)
	if !ok {
		return
	}
	list, err := s.deps.Auth.ListAITokens(r.Context(), p, access)
	if err != nil {
		s.fail(w, r, err)
		return
	}
	names, err := s.playerNames(r)
	if err != nil {
		s.fail(w, r, err)
		return
	}
	out := AITokenList{Tokens: make([]AIToken, len(list))}
	for i, t := range list {
		out.Tokens[i] = apiAIToken(t, names)
	}
	writeJSON(w, http.StatusOK, out)
}

// AdminCreateAIToken implements ServerInterface.
func (s *Server) AdminCreateAIToken(w http.ResponseWriter, r *http.Request) {
	p, access, ok := s.require(w, r)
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
	secret, t, err := s.deps.Auth.CreateAIToken(r.Context(), p, access, req.Name, time.Duration(days)*24*time.Hour)
	if err != nil {
		s.fail(w, r, err)
		return
	}
	names, err := s.playerNames(r)
	if err != nil {
		s.fail(w, r, err)
		return
	}
	s.log.Info("AI token created", "token", t.ID, "by", p.PlayerID)
	writeJSON(w, http.StatusCreated, AITokenCreated{Token: apiAIToken(t, names), Secret: secret})
}

// AdminRevokeAIToken implements ServerInterface.
func (s *Server) AdminRevokeAIToken(w http.ResponseWriter, r *http.Request, id string) {
	p, access, ok := s.require(w, r)
	if !ok {
		return
	}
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
	if name := names[t.PlayerID]; name != "" {
		out.PlayerName = &name
	}
	return out
}
