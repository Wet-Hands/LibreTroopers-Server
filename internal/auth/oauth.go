package auth

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"strings"
	"time"

	"github.com/coreos/go-oidc/v3/oidc"
	"golang.org/x/oauth2"

	"github.com/wet-hands/libretroopers-server/internal/admin"
	"github.com/wet-hands/libretroopers-server/internal/players"
	"github.com/wet-hands/libretroopers-server/internal/store/db"
)

// Signing in with a provider happens in the browser:
//
//  1. The sign-in page asks StartProvider for the provider's address,
//     with the challenge of a verifier it keeps.
//  2. The provider sends the browser to CallbackPath, and Callback sends
//     it on to the sign-in page with a sign-in code, or with a sign-up
//     ticket when the provider account has no account here.
//  3. The page trades the code (Redeem) or the ticket and a name
//     (ProviderSignup) for a session, with its verifier.
//
// Linking a provider to an account works the same way, starting from
// StartLink: the callback sends the browser to the account page with a
// link code, and the page trades it and its verifier for the link
// (FinishLink), signed in as the account that started it. Without that
// last step, anyone could start a link to their own account and have
// someone else's browser finish it with that person's provider account.

// providerFlow is a sign-in waiting for the provider to send the
// browser back.
type providerFlow struct {
	provider string
	// linkTo is the account to add the identity to, when linking.
	linkTo string
	// challenge is the web page's, for the code, ticket or link code.
	challenge string
	// verifier and nonce are ours, for the provider.
	verifier string
	nonce    string
}

// signupTicket is a provider identity without an account, waiting for
// the player to choose a name.
type signupTicket struct {
	identity  identity
	provider  string
	challenge string
}

// pendingLink is a provider identity waiting to be added to the account
// that started linking it.
type pendingLink struct {
	playerID  string
	provider  string
	identity  identity
	challenge string
}

// identity is an account at a provider.
type identity struct {
	issuer  string
	subject string
	// display is a name to show for the identity, such as a username.
	display string
	// name suggests a name for a new account.
	name string
}

func (i identity) banSubject() string { return players.IdentitySubject(i.issuer, i.subject) }

// StartProvider begins signing in with a provider from address ip and
// returns the address to send the browser to.
func (s *Service) StartProvider(ctx context.Context, ip, providerID, challenge string) (string, error) {
	if !validChallenge(challenge) {
		return "", fail(http.StatusBadRequest, "invalid_request", "code_challenge must be the unpadded base64url SHA-256 of the verifier")
	}
	if err := s.allowFlow(ip); err != nil {
		return "", err
	}
	return s.startProvider(ctx, providerID, providerFlow{challenge: challenge})
}

// StartLink begins adding a provider account to the player's account.
// challenge is the web page's, for FinishLink.
func (s *Service) StartLink(ctx context.Context, p Principal, providerID, challenge string) (string, error) {
	if !validChallenge(challenge) {
		return "", fail(http.StatusBadRequest, "invalid_request", "code_challenge must be the unpadded base64url SHA-256 of the verifier")
	}
	if err := s.allowFlow(accountClient(p)); err != nil {
		return "", err
	}
	return s.startProvider(ctx, providerID, providerFlow{linkTo: p.PlayerID, challenge: challenge})
}

func (s *Service) startProvider(ctx context.Context, providerID string, flow providerFlow) (string, error) {
	p, err := s.enabledProvider(ctx, providerID)
	if err != nil {
		return "", err
	}
	conf, err := s.oauthConfig(ctx, p)
	if err != nil {
		return "", err
	}
	flow.provider = p.ID
	flow.verifier = oauth2.GenerateVerifier()
	if flow.nonce, err = randomToken(24); err != nil {
		return "", err
	}
	state, _, err := s.providerFlows.put(s.now(), flow)
	if err != nil {
		return "", err
	}
	opts := []oauth2.AuthCodeOption{oauth2.S256ChallengeOption(flow.verifier)}
	if p.Kind == ProviderOIDC {
		opts = append(opts, oidc.Nonce(flow.nonce))
	}
	return conf.AuthCodeURL(state, opts...), nil
}

// CallbackURL is the redirect URI to register with providers.
func (s *Service) CallbackURL() string {
	return strings.TrimRight(s.cfg().Galaxy.PublicURL, "/") + CallbackPath
}

func (s *Service) oauthConfig(ctx context.Context, p Provider) (*oauth2.Config, error) {
	conf := &oauth2.Config{
		ClientID:     p.ClientID,
		ClientSecret: p.ClientSecret,
		RedirectURL:  s.CallbackURL(),
		Scopes:       p.Scopes,
	}
	switch p.Kind {
	case ProviderOIDC:
		op, err := s.discover(ctx, p.Issuer)
		if err != nil {
			return nil, fail(http.StatusBadGateway, "provider_unreachable", "couldn't reach %s: %v", p.Name, err)
		}
		conf.Endpoint = op.Endpoint()
	default:
		conf.Endpoint = oauth2.Endpoint{AuthURL: p.AuthURL, TokenURL: p.TokenURL}
	}
	return conf, nil
}

// Callback finishes the provider's part of a sign-in and returns where to
// send the browser: a path with the outcome in its fragment, so it stays
// out of server logs and Referer headers.
func (s *Service) Callback(ctx context.Context, state, code, providerError, providerErrorDescription string) string {
	now := s.now()
	flow, ok := s.providerFlows.take(now, state)
	if !ok {
		return pageWith("/login", url.Values{"error": {"flow_expired"}, "message": {"The sign-in took too long or was already used. Try again."}})
	}
	page := "/login"
	if flow.linkTo != "" {
		page = "/account"
	}
	failed := func(err error) string {
		var e *Error
		var ae *admin.Error
		switch {
		case errors.As(err, &e):
			return pageWith(page, url.Values{"error": {e.Code}, "message": {e.Message}})
		case errors.As(err, &ae):
			return pageWith(page, url.Values{"error": {ae.Code}, "message": {ae.Message}})
		}
		s.log().Warn("provider sign-in failed", "provider", flow.provider, "err", err)
		return pageWith(page, url.Values{"error": {"provider_failed"}, "message": {err.Error()}})
	}
	if providerError != "" {
		msg := providerErrorDescription
		if msg == "" {
			msg = providerError
		}
		return failed(fail(http.StatusBadGateway, "provider_error", "the provider said: %s", msg))
	}
	p, err := s.enabledProvider(ctx, flow.provider)
	if err != nil {
		return failed(err)
	}
	id, err := s.exchange(ctx, p, flow, code)
	if err != nil {
		return failed(err)
	}

	if flow.linkTo != "" {
		// The browser that came back may not be the one that started
		// the link: the account page finishes it, signed in.
		code, _, err := s.links.put(now, pendingLink{playerID: flow.linkTo, provider: p.ID, identity: id, challenge: flow.challenge})
		if err != nil {
			return failed(err)
		}
		return pageWith(page, url.Values{"link": {code}, "provider": {p.ID}})
	}

	var out url.Values
	err = s.store.InTx(ctx, func(q *db.Queries) error {
		if err := s.checkBan(ctx, q, now, id.banSubject()); err != nil {
			return err
		}
		known, err := q.GetIdentity(ctx, db.GetIdentityParams{Issuer: id.issuer, Subject: id.subject})
		if errors.Is(err, sql.ErrNoRows) {
			if s.cfg().Auth.RegistrationsPerHour == 0 {
				return fail(http.StatusForbidden, "registration_closed", "this galaxy is not accepting new players")
			}
			ticket, _, err := s.tickets.put(now, signupTicket{identity: id, provider: p.ID, challenge: flow.challenge})
			if err != nil {
				return err
			}
			out = url.Values{"signup": {ticket}, "name": {id.name}, "provider": {p.Name}}
			return nil
		}
		if err != nil {
			return err
		}
		if err := q.TouchIdentity(ctx, db.TouchIdentityParams{
			LastUsedAt: sql.NullTime{Time: now, Valid: true}, Display: id.display, Provider: p.ID,
			Issuer: id.issuer, Subject: id.subject,
		}); err != nil {
			return err
		}
		// Check now, so the page can say why; Redeem checks again.
		if err := s.checkBan(ctx, q, now, known.PlayerID); err != nil {
			return err
		}
		pl, err := q.GetPlayer(ctx, known.PlayerID)
		if err != nil {
			return err
		}
		if pl.Status == players.StatusPending {
			return fail(http.StatusForbidden, "pending_approval", "your account is waiting for a GM to approve it")
		}
		code, _, err := s.newCode(now, known.PlayerID, flow.challenge, id.banSubject())
		if err != nil {
			return err
		}
		out = url.Values{"code": {code}}
		return nil
	})
	if err != nil {
		return failed(err)
	}
	return pageWith(page, out)
}

func pageWith(page string, v url.Values) string {
	return page + "#" + v.Encode()
}

// FinishLink adds the provider identity of a link code to the player's
// account. Only the account that started the link, with the verifier of
// its challenge, can finish it.
func (s *Service) FinishLink(ctx context.Context, p Principal, code, verifier string) (players.Credentials, error) {
	now := s.now()
	l, ok := s.links.take(now, code)
	if !ok || l.playerID != p.PlayerID || !verifierMatches(verifier, l.challenge) {
		return players.Credentials{}, fail(http.StatusBadRequest, "invalid_code", "the link code is unknown, used or expired, or wasn't started from this account; link again")
	}
	prov, err := s.enabledProvider(ctx, l.provider)
	if err != nil {
		return players.Credentials{}, err
	}
	if err := s.link(ctx, now, p.PlayerID, prov, l.identity); err != nil {
		return players.Credentials{}, err
	}
	return s.Credentials(ctx, p)
}

// link adds a provider identity to an account.
func (s *Service) link(ctx context.Context, now time.Time, playerID string, p Provider, id identity) error {
	return s.store.InTx(ctx, func(q *db.Queries) error {
		if err := s.checkBan(ctx, q, now, id.banSubject()); err != nil {
			return err
		}
		known, err := q.GetIdentity(ctx, db.GetIdentityParams{Issuer: id.issuer, Subject: id.subject})
		switch {
		case err == nil && known.PlayerID != playerID:
			return fail(http.StatusConflict, "identity_in_use", "that %s account already signs in to another account here", p.Name)
		case err == nil:
			return q.TouchIdentity(ctx, db.TouchIdentityParams{
				LastUsedAt: sql.NullTime{Time: now, Valid: true}, Display: id.display, Provider: p.ID,
				Issuer: id.issuer, Subject: id.subject,
			})
		case !errors.Is(err, sql.ErrNoRows):
			return err
		}
		if err := q.AddIdentity(ctx, db.AddIdentityParams{
			Issuer: id.issuer, Subject: id.subject, Provider: p.ID, PlayerID: playerID, Display: id.display, AddedAt: now,
		}); err != nil {
			return err
		}
		return admin.Audit(ctx, q, playerID, "account.identity.add", map[string]any{"player": playerID, "provider": p.ID, "display": id.display})
	})
}

// exchange trades the provider's code for the identity it signed in.
func (s *Service) exchange(ctx context.Context, p Provider, flow providerFlow, code string) (identity, error) {
	if code == "" {
		return identity{}, errors.New("the provider sent no code")
	}
	conf, err := s.oauthConfig(ctx, p)
	if err != nil {
		return identity{}, err
	}
	ctx = context.WithValue(ctx, oauth2.HTTPClient, s.http)
	tok, err := conf.Exchange(ctx, code, oauth2.VerifierOption(flow.verifier))
	if err != nil {
		return identity{}, fmt.Errorf("%s refused the sign-in: %w", p.Name, err)
	}
	if p.Kind == ProviderOIDC {
		return s.oidcIdentity(ctx, p, flow, tok)
	}
	return s.userinfoIdentity(ctx, p, tok)
}

func (s *Service) oidcIdentity(ctx context.Context, p Provider, flow providerFlow, tok *oauth2.Token) (identity, error) {
	raw, _ := tok.Extra("id_token").(string)
	if raw == "" {
		return identity{}, fmt.Errorf("%s sent no ID token", p.Name)
	}
	op, err := s.discover(ctx, p.Issuer)
	if err != nil {
		return identity{}, err
	}
	idt, err := op.VerifierContext(oidc.ClientContext(ctx, s.http), &oidc.Config{ClientID: p.ClientID, Now: s.now}).Verify(ctx, raw)
	if err != nil {
		return identity{}, fmt.Errorf("%s sent an ID token that doesn't check out: %w", p.Name, err)
	}
	if idt.Nonce != flow.nonce {
		return identity{}, fmt.Errorf("%s sent an ID token for another sign-in", p.Name)
	}
	var claims struct {
		Name              string `json:"name"`
		PreferredUsername string `json:"preferred_username"`
		Nickname          string `json:"nickname"`
		Email             string `json:"email"`
	}
	if err := idt.Claims(&claims); err != nil {
		return identity{}, err
	}
	return identity{
		issuer:  idt.Issuer,
		subject: idt.Subject,
		display: firstOf(claims.PreferredUsername, claims.Email, claims.Name, claims.Nickname),
		name:    firstOf(claims.PreferredUsername, claims.Nickname, claims.Name),
	}, nil
}

func (s *Service) userinfoIdentity(ctx context.Context, p Provider, tok *oauth2.Token) (identity, error) {
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, p.UserinfoURL, nil)
	if err != nil {
		return identity{}, err
	}
	tok.SetAuthHeader(req)
	req.Header.Set("Accept", "application/json")
	req.Header.Set("User-Agent", "LibreTroopers-Server")
	resp, err := s.http.Do(req)
	if err != nil {
		return identity{}, fmt.Errorf("couldn't read your %s account: %w", p.Name, err)
	}
	defer func() { _ = resp.Body.Close() }()
	body, err := io.ReadAll(io.LimitReader(resp.Body, 1<<20))
	if err != nil {
		return identity{}, err
	}
	if resp.StatusCode != http.StatusOK {
		return identity{}, fmt.Errorf("couldn't read your %s account: %s", p.Name, resp.Status)
	}
	dec := json.NewDecoder(strings.NewReader(string(body)))
	dec.UseNumber()
	var info map[string]any
	if err := dec.Decode(&info); err != nil {
		return identity{}, fmt.Errorf("%s's user info isn't a JSON object: %w", p.Name, err)
	}
	subject := field(info, p.IDField)
	if subject == "" {
		return identity{}, fmt.Errorf("%s's user info has no %q field", p.Name, p.IDField)
	}
	var name string
	for _, f := range strings.Split(p.NameField, ",") {
		if name = field(info, strings.TrimSpace(f)); name != "" {
			break
		}
	}
	return identity{issuer: p.UserinfoURL, subject: subject, display: name, name: name}, nil
}

// field reads a string or number field from user info.
func field(info map[string]any, name string) string {
	switch v := info[name].(type) {
	case string:
		return strings.TrimSpace(v)
	case json.Number:
		return v.String()
	}
	return ""
}

func firstOf(vs ...string) string {
	for _, v := range vs {
		if v = strings.TrimSpace(v); v != "" {
			return v
		}
	}
	return ""
}

// ProviderSignup creates an account for the provider identity of a
// sign-up ticket.
func (s *Service) ProviderSignup(ctx context.Context, ip, ticket, verifier, name, invite string) (session Session, pending bool, err error) {
	now := s.now()
	t, ok := s.tickets.get(now, ticket)
	if !ok || !verifierMatches(verifier, t.challenge) {
		return Session{}, false, fail(http.StatusBadRequest, "invalid_ticket", "the sign-up expired or was already used; sign in again")
	}
	err = s.store.InTx(ctx, func(q *db.Queries) error {
		if err := s.checkBan(ctx, q, now, t.identity.banSubject()); err != nil {
			return err
		}
		if _, err := q.GetIdentity(ctx, db.GetIdentityParams{Issuer: t.identity.issuer, Subject: t.identity.subject}); err == nil {
			return fail(http.StatusConflict, "already_registered", "this account already has an account here; sign in instead")
		}
		id, isPending, err := s.newAccount(ctx, q, now, ip, MethodProvider, "", name, invite)
		if err != nil {
			return err
		}
		if err := q.AddIdentity(ctx, db.AddIdentityParams{
			Issuer: t.identity.issuer, Subject: t.identity.subject, Provider: t.provider, PlayerID: id,
			Display: t.identity.display, AddedAt: now,
		}); err != nil {
			return err
		}
		pending = isPending
		session, err = s.finishSignup(ctx, q, now, id, isPending)
		return err
	})
	if err != nil {
		return Session{}, false, err
	}
	s.tickets.del(ticket)
	return session, pending, nil
}
