package api

import (
	"encoding/json"
	"net/http"

	"github.com/wet-hands/libretroopers-server/internal/auth"
	"github.com/wet-hands/libretroopers-server/internal/players"
)

// Browser sign-in (codes, providers, passkeys) and players' own account.

// authenticate resolves the request's session. On failure it has already
// answered.
func (s *Server) authenticate(w http.ResponseWriter, r *http.Request) (auth.Principal, bool) {
	p, err := s.deps.Auth.Authenticate(r.Context(), bearerToken(r))
	if err != nil {
		s.fail(w, r, err)
		return auth.Principal{}, false
	}
	return p, true
}

// RedeemLoginCode implements ServerInterface.
func (s *Server) RedeemLoginCode(w http.ResponseWriter, r *http.Request) {
	var req TokenRequest
	if !s.decode(w, r, &req) {
		return
	}
	sess, err := s.deps.Auth.Redeem(r.Context(), req.Code, req.CodeVerifier)
	if err != nil {
		s.fail(w, r, err)
		return
	}
	s.writeSession(w, r, http.StatusOK, sess)
}

// CreateHandoff implements ServerInterface.
func (s *Server) CreateHandoff(w http.ResponseWriter, r *http.Request) {
	p, ok := s.authenticate(w, r)
	if !ok {
		return
	}
	var req HandoffRequest
	if !s.decode(w, r, &req) {
		return
	}
	code, expires, err := s.deps.Auth.Handoff(r.Context(), p, req.CodeChallenge, req.RedirectUri)
	if err != nil {
		s.fail(w, r, err)
		return
	}
	writeJSON(w, http.StatusOK, Handoff{Code: code, ExpiresAt: expires})
}

// StartProviderLogin implements ServerInterface.
func (s *Server) StartProviderLogin(w http.ResponseWriter, r *http.Request, provider ProviderID) {
	var req ProviderStartRequest
	if !s.decode(w, r, &req) {
		return
	}
	u, err := s.deps.Auth.StartProvider(r.Context(), s.clientIP(r), provider, req.CodeChallenge)
	if err != nil {
		s.fail(w, r, err)
		return
	}
	writeJSON(w, http.StatusOK, ProviderStart{Url: u})
}

// ProviderCallback implements ServerInterface.
func (s *Server) ProviderCallback(w http.ResponseWriter, r *http.Request, params ProviderCallbackParams) {
	loc := s.deps.Auth.Callback(r.Context(), deref(params.State), deref(params.Code), deref(params.Error), deref(params.ErrorDescription))
	w.Header().Set("Cache-Control", "no-store")
	w.Header().Set("Referrer-Policy", "no-referrer")
	http.Redirect(w, r, loc, http.StatusSeeOther)
}

// ProviderSignup implements ServerInterface.
func (s *Server) ProviderSignup(w http.ResponseWriter, r *http.Request) {
	var req ProviderSignupRequest
	if !s.decode(w, r, &req) {
		return
	}
	sess, pending, err := s.deps.Auth.ProviderSignup(r.Context(), s.clientIP(r), req.Ticket, req.CodeVerifier, req.Name, deref(req.InviteCode))
	s.writeSignup(w, r, sess, pending, err)
}

func (s *Server) writeSignup(w http.ResponseWriter, r *http.Request, sess auth.Session, pending bool, err error) {
	if err != nil {
		s.fail(w, r, err)
		return
	}
	if pending {
		writeJSON(w, http.StatusAccepted, PendingApproval{Status: "pending_approval", PlayerId: sess.PlayerID})
		return
	}
	s.writeSession(w, r, http.StatusOK, sess)
}

// writePasskeyOptions answers with WebAuthn options.
func (s *Server) writePasskeyOptions(w http.ResponseWriter, r *http.Request, flow string, options any, err error) {
	if err != nil {
		s.fail(w, r, err)
		return
	}
	raw, err := json.Marshal(options)
	if err != nil {
		s.fail(w, r, err)
		return
	}
	var m map[string]any
	if err := json.Unmarshal(raw, &m); err != nil {
		s.fail(w, r, err)
		return
	}
	writeJSON(w, http.StatusOK, PasskeyOptions{Flow: flow, Options: m})
}

// passkeyResponse reads the browser's answer to a passkey ceremony.
func (s *Server) passkeyResponse(w http.ResponseWriter, r *http.Request) (PasskeyResponse, json.RawMessage, bool) {
	var req PasskeyResponse
	if !s.decode(w, r, &req) {
		return req, nil, false
	}
	raw, err := json.Marshal(req.Credential)
	if err != nil || req.Flow == "" || len(req.Credential) == 0 {
		writeError(w, http.StatusBadRequest, "invalid_request", "flow and credential are required")
		return req, nil, false
	}
	return req, raw, true
}

// PasskeyLoginOptions implements ServerInterface.
func (s *Server) PasskeyLoginOptions(w http.ResponseWriter, r *http.Request) {
	flow, options, err := s.deps.Auth.PasskeyLoginOptions(r.Context(), s.clientIP(r))
	s.writePasskeyOptions(w, r, flow, options, err)
}

// PasskeyLogin implements ServerInterface.
func (s *Server) PasskeyLogin(w http.ResponseWriter, r *http.Request) {
	req, cred, ok := s.passkeyResponse(w, r)
	if !ok {
		return
	}
	sess, err := s.deps.Auth.PasskeyLogin(r.Context(), req.Flow, cred)
	if err != nil {
		s.fail(w, r, err)
		return
	}
	s.writeSession(w, r, http.StatusOK, sess)
}

// PasskeySignupOptions implements ServerInterface.
func (s *Server) PasskeySignupOptions(w http.ResponseWriter, r *http.Request) {
	var req SignupDetails
	if !s.decode(w, r, &req) {
		return
	}
	flow, options, err := s.deps.Auth.PasskeySignupOptions(r.Context(), s.clientIP(r), req.Name, deref(req.InviteCode))
	s.writePasskeyOptions(w, r, flow, options, err)
}

// PasskeySignup implements ServerInterface.
func (s *Server) PasskeySignup(w http.ResponseWriter, r *http.Request) {
	req, cred, ok := s.passkeyResponse(w, r)
	if !ok {
		return
	}
	sess, pending, err := s.deps.Auth.PasskeySignup(r.Context(), s.clientIP(r), req.Flow, cred, deref(req.Name))
	s.writeSignup(w, r, sess, pending, err)
}

// DeleteMe implements ServerInterface.
func (s *Server) DeleteMe(w http.ResponseWriter, r *http.Request) {
	p, ok := s.authenticate(w, r)
	if !ok {
		return
	}
	if err := s.deps.Auth.DeleteAccount(r.Context(), p); err != nil {
		s.fail(w, r, err)
		return
	}
	w.WriteHeader(http.StatusNoContent)
}

// ListMyCredentials implements ServerInterface.
func (s *Server) ListMyCredentials(w http.ResponseWriter, r *http.Request) {
	p, ok := s.authenticate(w, r)
	if !ok {
		return
	}
	creds, err := s.deps.Auth.Credentials(r.Context(), p)
	s.writeCredentials(w, r, creds, err)
}

func (s *Server) writeCredentials(w http.ResponseWriter, r *http.Request, c players.Credentials, err error) {
	if err != nil {
		s.fail(w, r, err)
		return
	}
	names, err := s.providerNames(r)
	if err != nil {
		s.fail(w, r, err)
		return
	}
	out := Credentials{
		Keys:       make([]KeyCredential, len(c.Keys)),
		Passkeys:   make([]PasskeyCredential, len(c.Passkeys)),
		Identities: make([]IdentityCredential, len(c.Identities)),
	}
	for i, k := range c.Keys {
		out.Keys[i] = KeyCredential{Fingerprint: k.Fingerprint, AddedAt: k.AddedAt.UTC(), LastUsedAt: nullTime(k.LastUsedAt)}
	}
	for i, pk := range c.Passkeys {
		out.Passkeys[i] = PasskeyCredential{Id: auth.PasskeyID(pk.ID), Name: pk.Name, AddedAt: pk.AddedAt.UTC(), LastUsedAt: nullTime(pk.LastUsedAt)}
	}
	for i, id := range c.Identities {
		out.Identities[i] = IdentityCredential{
			Id: auth.IdentityID(id), Provider: id.Provider, ProviderName: providerName(names, id.Provider),
			Display: id.Display, AddedAt: id.AddedAt.UTC(), LastUsedAt: nullTime(id.LastUsedAt),
		}
	}
	writeJSON(w, http.StatusOK, out)
}

// AddMyKey implements ServerInterface.
func (s *Server) AddMyKey(w http.ResponseWriter, r *http.Request) {
	p, ok := s.authenticate(w, r)
	if !ok {
		return
	}
	var req AddKeyRequest
	if !s.decode(w, r, &req) {
		return
	}
	if req.Nonce == "" || req.Signature == "" {
		writeError(w, http.StatusBadRequest, "invalid_request", "nonce, timestamp and signature are required")
		return
	}
	replace := req.Replace != nil && *req.Replace
	creds, err := s.deps.Auth.AddKey(r.Context(), p, auth.Signed{Nonce: req.Nonce, Timestamp: req.Timestamp, Signature: req.Signature}, replace)
	s.writeCredentials(w, r, creds, err)
}

// RemoveMyKey implements ServerInterface.
func (s *Server) RemoveMyKey(w http.ResponseWriter, r *http.Request, fingerprint KeyFingerprint) {
	s.removeCredential(w, r, auth.CredentialKey, fingerprint)
}

// RemoveMyPasskey implements ServerInterface.
func (s *Server) RemoveMyPasskey(w http.ResponseWriter, r *http.Request, credential CredentialID) {
	s.removeCredential(w, r, auth.CredentialPasskey, credential)
}

// RemoveMyIdentity implements ServerInterface.
func (s *Server) RemoveMyIdentity(w http.ResponseWriter, r *http.Request, credential CredentialID) {
	s.removeCredential(w, r, auth.CredentialIdentity, credential)
}

func (s *Server) removeCredential(w http.ResponseWriter, r *http.Request, kind, id string) {
	p, ok := s.authenticate(w, r)
	if !ok {
		return
	}
	creds, err := s.deps.Auth.RemoveCredential(r.Context(), p, kind, id)
	s.writeCredentials(w, r, creds, err)
}

// MyPasskeyOptions implements ServerInterface.
func (s *Server) MyPasskeyOptions(w http.ResponseWriter, r *http.Request) {
	p, ok := s.authenticate(w, r)
	if !ok {
		return
	}
	flow, options, err := s.deps.Auth.PasskeyAddOptions(r.Context(), p)
	s.writePasskeyOptions(w, r, flow, options, err)
}

// AddMyPasskey implements ServerInterface.
func (s *Server) AddMyPasskey(w http.ResponseWriter, r *http.Request) {
	p, ok := s.authenticate(w, r)
	if !ok {
		return
	}
	req, cred, ok := s.passkeyResponse(w, r)
	if !ok {
		return
	}
	creds, err := s.deps.Auth.AddPasskey(r.Context(), p, req.Flow, cred, deref(req.Name))
	s.writeCredentials(w, r, creds, err)
}

// StartLinkProvider implements ServerInterface.
func (s *Server) StartLinkProvider(w http.ResponseWriter, r *http.Request, provider ProviderID) {
	p, ok := s.authenticate(w, r)
	if !ok {
		return
	}
	var req ProviderStartRequest
	if !s.decode(w, r, &req) {
		return
	}
	u, err := s.deps.Auth.StartLink(r.Context(), p, provider, req.CodeChallenge)
	if err != nil {
		s.fail(w, r, err)
		return
	}
	writeJSON(w, http.StatusOK, ProviderStart{Url: u})
}

// FinishLinkProvider implements ServerInterface.
func (s *Server) FinishLinkProvider(w http.ResponseWriter, r *http.Request) {
	p, ok := s.authenticate(w, r)
	if !ok {
		return
	}
	var req TokenRequest
	if !s.decode(w, r, &req) {
		return
	}
	creds, err := s.deps.Auth.FinishLink(r.Context(), p, req.Code, req.CodeVerifier)
	s.writeCredentials(w, r, creds, err)
}
