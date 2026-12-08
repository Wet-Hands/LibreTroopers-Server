package auth

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"net"
	"net/http"
	"net/url"
	"time"

	"github.com/go-webauthn/webauthn/protocol"
	"github.com/go-webauthn/webauthn/webauthn"

	"github.com/wet-hands/libretroopers-server/internal/admin"
	"github.com/wet-hands/libretroopers-server/internal/config"
	"github.com/wet-hands/libretroopers-server/internal/players"
	"github.com/wet-hands/libretroopers-server/internal/store/db"
)

// Passkeys are made for the galaxy's domain, from its public URL, and
// work on its website. Passkey sign-in in the browser hands over to a
// launcher like any other browser sign-in.

// PasskeySetup is what passkeys are made for, from the public URL, and
// why they can't work with it, if they can't.
type PasskeySetup struct {
	RPID    string
	Origin  string
	Problem string
}

// PasskeySetupFor works out the passkey setup for cfg.
func PasskeySetupFor(cfg config.Config) PasskeySetup {
	u, err := url.Parse(cfg.Galaxy.PublicURL)
	if err != nil || u.Host == "" {
		return PasskeySetup{Problem: "galaxy.public_url is not a full address"}
	}
	ps := PasskeySetup{RPID: u.Hostname(), Origin: u.Scheme + "://" + u.Host}
	switch {
	case net.ParseIP(ps.RPID) != nil:
		ps.Problem = "passkeys need a domain name in galaxy.public_url, not an IP address"
	case u.Scheme != "https" && ps.RPID != "localhost":
		ps.Problem = "browsers only allow passkeys on https:// sites (or localhost)"
	}
	return ps
}

// passkeyFlow is a passkey ceremony waiting for the browser's answer.
type passkeyFlow struct {
	session webauthn.SessionData
	// For a sign-up: the new account's ID and details.
	signup bool
	user   passkeyUser
	invite string
	// For adding a passkey to an account.
	addTo string
}

// passkeyUser is an account as WebAuthn sees it. The user handle is the
// account ID.
type passkeyUser struct {
	id    string
	name  string
	creds []webauthn.Credential
}

func (u passkeyUser) WebAuthnID() []byte                         { return []byte(u.id) }
func (u passkeyUser) WebAuthnName() string                       { return u.name }
func (u passkeyUser) WebAuthnDisplayName() string                { return u.name }
func (u passkeyUser) WebAuthnCredentials() []webauthn.Credential { return u.creds }

// webAuthn returns the WebAuthn relying party for the live config.
func (s *Service) webAuthn() (*webauthn.WebAuthn, error) {
	cfg := s.cfg()
	if !cfg.Auth.Passkeys {
		return nil, fail(http.StatusForbidden, "passkeys_disabled", "this galaxy doesn't use passkeys")
	}
	ps := PasskeySetupFor(cfg)
	if ps.Problem != "" {
		return nil, fail(http.StatusForbidden, "passkeys_disabled", "passkeys can't work on this galaxy: %s", ps.Problem)
	}
	return webauthn.New(&webauthn.Config{
		RPID:          ps.RPID,
		RPDisplayName: cfg.Galaxy.Name,
		RPOrigins:     []string{ps.Origin},
		AuthenticatorSelection: protocol.AuthenticatorSelection{
			ResidentKey:      protocol.ResidentKeyRequirementRequired,
			UserVerification: protocol.VerificationPreferred,
		},
	})
}

func passkeyFailed(err error) *Error {
	msg := "the passkey didn't check out"
	var pe *protocol.Error
	if errors.As(err, &pe) && pe.DevInfo != "" {
		msg += ": " + pe.DevInfo
	}
	return fail(http.StatusUnauthorized, "passkey_failed", "%s", msg)
}

// loadCredentials returns an account's passkeys as WebAuthn credentials.
func loadCredentials(ctx context.Context, q *db.Queries, playerID string) ([]webauthn.Credential, error) {
	rows, err := q.ListPlayerPasskeys(ctx, playerID)
	if err != nil {
		return nil, err
	}
	out := make([]webauthn.Credential, 0, len(rows))
	for _, r := range rows {
		var c webauthn.Credential
		if err := json.Unmarshal([]byte(r.Credential), &c); err != nil {
			return nil, err
		}
		out = append(out, c)
	}
	return out, nil
}

// PasskeyLoginOptions starts a passkey sign-in from address ip. Any of
// the galaxy's passkeys will do, so the browser offers the player theirs.
func (s *Service) PasskeyLoginOptions(ctx context.Context, ip string) (flow string, options any, err error) {
	wa, err := s.webAuthn()
	if err != nil {
		return "", nil, err
	}
	if err := s.allowFlow(ip); err != nil {
		return "", nil, err
	}
	assertion, session, err := wa.BeginDiscoverableLogin()
	if err != nil {
		return "", nil, err
	}
	flow, _, err = s.passkeyFlows.put(s.now(), passkeyFlow{session: *session})
	return flow, assertion, err
}

var errUnknownPasskey = errors.New("this passkey isn't registered on this galaxy")

// PasskeyLogin finishes a passkey sign-in.
func (s *Service) PasskeyLogin(ctx context.Context, flow string, credential json.RawMessage) (Session, error) {
	wa, err := s.webAuthn()
	if err != nil {
		return Session{}, err
	}
	now := s.now()
	f, ok := s.passkeyFlows.take(now, flow)
	if !ok || f.signup || f.addTo != "" {
		return Session{}, fail(http.StatusBadRequest, "flow_expired", "the passkey sign-in took too long; try again")
	}
	parsed, err := protocol.ParseCredentialRequestResponseBytes(credential)
	if err != nil {
		return Session{}, passkeyFailed(err)
	}
	var session Session
	err = s.store.InTx(ctx, func(q *db.Queries) error {
		var playerID string
		handler := func(rawID, userHandle []byte) (webauthn.User, error) {
			pk, err := q.GetPasskey(ctx, rawID)
			if errors.Is(err, sql.ErrNoRows) || (err == nil && pk.PlayerID != string(userHandle)) {
				return nil, errUnknownPasskey
			}
			if err != nil {
				return nil, err
			}
			creds, err := loadCredentials(ctx, q, pk.PlayerID)
			if err != nil {
				return nil, err
			}
			playerID = pk.PlayerID
			return passkeyUser{id: pk.PlayerID, creds: creds}, nil
		}
		_, cred, err := wa.ValidatePasskeyLogin(handler, f.session, parsed)
		if err != nil {
			if errors.Is(err, errUnknownPasskey) {
				return s.notRegistered("passkey")
			}
			return passkeyFailed(err)
		}
		raw, err := json.Marshal(cred)
		if err != nil {
			return err
		}
		if err := q.UsePasskey(ctx, db.UsePasskeyParams{Credential: string(raw), LastUsedAt: sql.NullTime{Time: now, Valid: true}, ID: cred.ID}); err != nil {
			return err
		}
		session, err = s.loginPlayer(ctx, q, now, playerID)
		return err
	})
	return session, err
}

// PasskeySignupOptions starts making an account with a passkey, from
// address ip. It checks what it can before the player makes the passkey.
func (s *Service) PasskeySignupOptions(ctx context.Context, ip, rawName, invite string) (flow string, options any, err error) {
	wa, err := s.webAuthn()
	if err != nil {
		return "", nil, err
	}
	if err := s.allowFlow(ip); err != nil {
		return "", nil, err
	}
	name, err := players.CleanName(rawName)
	if err != nil {
		return "", nil, fail(http.StatusBadRequest, "invalid_name", "%v", err)
	}
	if err := s.signupAllowed(MethodPasskey); err != nil {
		return "", nil, err
	}
	id, err := players.NewID()
	if err != nil {
		return "", nil, err
	}
	user := passkeyUser{id: id, name: name}
	creation, session, err := wa.BeginRegistration(user)
	if err != nil {
		return "", nil, err
	}
	flow, _, err = s.passkeyFlows.put(s.now(), passkeyFlow{session: *session, signup: true, user: user, invite: invite})
	return flow, creation, err
}

// PasskeySignup finishes making an account with a passkey.
func (s *Service) PasskeySignup(ctx context.Context, ip, flow string, credential json.RawMessage, deviceName string) (session Session, pending bool, err error) {
	wa, err := s.webAuthn()
	if err != nil {
		return Session{}, false, err
	}
	now := s.now()
	f, ok := s.passkeyFlows.take(now, flow)
	if !ok || !f.signup {
		return Session{}, false, fail(http.StatusBadRequest, "flow_expired", "making the passkey took too long; try again")
	}
	parsed, err := protocol.ParseCredentialCreationResponseBytes(credential)
	if err != nil {
		return Session{}, false, passkeyFailed(err)
	}
	cred, err := wa.CreateCredential(f.user, f.session, parsed)
	if err != nil {
		return Session{}, false, passkeyFailed(err)
	}
	err = s.store.InTx(ctx, func(q *db.Queries) error {
		id, isPending, err := s.newAccount(ctx, q, now, ip, MethodPasskey, f.user.id, f.user.name, f.invite)
		if err != nil {
			return err
		}
		if err := addPasskey(ctx, q, now, id, cred, deviceName); err != nil {
			return err
		}
		pending = isPending
		session, err = s.finishSignup(ctx, q, now, id, isPending)
		return err
	})
	return session, pending, err
}

// PasskeyAddOptions starts adding a passkey to the player's account.
func (s *Service) PasskeyAddOptions(ctx context.Context, p Principal) (flow string, options any, err error) {
	wa, err := s.webAuthn()
	if err != nil {
		return "", nil, err
	}
	if err := s.allowFlow(accountClient(p)); err != nil {
		return "", nil, err
	}
	pl, err := s.store.GetPlayer(ctx, p.PlayerID)
	if err != nil {
		return "", nil, err
	}
	creds, err := loadCredentials(ctx, s.store.Queries, p.PlayerID)
	if err != nil {
		return "", nil, err
	}
	user := passkeyUser{id: pl.ID, name: pl.Name, creds: creds}
	exclude := make([]protocol.CredentialDescriptor, len(creds))
	for i, c := range creds {
		exclude[i] = c.Descriptor()
	}
	creation, session, err := wa.BeginRegistration(user, webauthn.WithExclusions(exclude))
	if err != nil {
		return "", nil, err
	}
	flow, _, err = s.passkeyFlows.put(s.now(), passkeyFlow{session: *session, user: user, addTo: p.PlayerID})
	return flow, creation, err
}

// AddPasskey finishes adding a passkey to the player's account.
func (s *Service) AddPasskey(ctx context.Context, p Principal, flow string, credential json.RawMessage, name string) (players.Credentials, error) {
	wa, err := s.webAuthn()
	if err != nil {
		return players.Credentials{}, err
	}
	now := s.now()
	f, ok := s.passkeyFlows.take(now, flow)
	if !ok || f.addTo != p.PlayerID {
		return players.Credentials{}, fail(http.StatusBadRequest, "flow_expired", "making the passkey took too long; try again")
	}
	parsed, err := protocol.ParseCredentialCreationResponseBytes(credential)
	if err != nil {
		return players.Credentials{}, passkeyFailed(err)
	}
	cred, err := wa.CreateCredential(f.user, f.session, parsed)
	if err != nil {
		return players.Credentials{}, passkeyFailed(err)
	}
	var out players.Credentials
	err = s.store.InTx(ctx, func(q *db.Queries) error {
		if err := addPasskey(ctx, q, now, p.PlayerID, cred, name); err != nil {
			return err
		}
		if err := admin.Audit(ctx, q, p.PlayerID, "account.passkey.add", map[string]any{"player": p.PlayerID, "name": trimName(name, "Passkey")}); err != nil {
			return err
		}
		out, err = players.ListCredentials(ctx, q, p.PlayerID)
		return err
	})
	return out, err
}

func addPasskey(ctx context.Context, q *db.Queries, now time.Time, playerID string, cred *webauthn.Credential, name string) error {
	raw, err := json.Marshal(cred)
	if err != nil {
		return err
	}
	return q.AddPasskey(ctx, db.AddPasskeyParams{ID: cred.ID, PlayerID: playerID, Name: trimName(name, "Passkey"), Credential: string(raw), AddedAt: now})
}
