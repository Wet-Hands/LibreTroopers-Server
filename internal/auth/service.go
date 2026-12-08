package auth

import (
	"context"
	"crypto/sha256"
	"database/sql"
	"encoding/base64"
	"errors"
	"fmt"
	"log/slog"
	"net/http"
	"strings"
	"time"

	"github.com/wet-hands/libretroopers-server/internal/config"
	"github.com/wet-hands/libretroopers-server/internal/players"
	"github.com/wet-hands/libretroopers-server/internal/roles"
	"github.com/wet-hands/libretroopers-server/internal/store"
	"github.com/wet-hands/libretroopers-server/internal/store/db"
)

// Timing and capacity limits for logins.
const (
	ChallengeTTL       = 60 * time.Second
	MaxClockSkew       = 5 * time.Minute
	MaxPendingLogins   = 100000
	ChallengesPerIP    = 30
	ChallengeWindow    = time.Minute
	RegistrationWindow = time.Hour
	// FlowsPerClient caps the browser sign-in steps (passkey ceremonies
	// and provider sign-ins) one address or account can start per
	// FlowWindow, so no one client can fill the pending-flow tables.
	FlowsPerClient = 20
	FlowWindow     = time.Minute
)

// Error is an auth failure with a stable code clients can act on.
type Error struct {
	Status     int
	Code       string
	Message    string
	Details    map[string]any
	RetryAfter time.Duration
}

func (e *Error) Error() string { return e.Code + ": " + e.Message }

func fail(status int, code, format string, args ...any) *Error {
	return &Error{Status: status, Code: code, Message: fmt.Sprintf(format, args...)}
}

// Service handles logins, registration and sessions.
type Service struct {
	store     *store.Store
	cfg       func() config.Config
	serverKey string
	now       func() time.Time

	challenges     *challenges
	challengeLimit *limiter
	registerLimit  *limiter
	flowLimit      *limiter

	codes         *flows[loginCode]
	tickets       *flows[signupTicket]
	providerFlows *flows[providerFlow]
	links         *flows[pendingLink]
	passkeyFlows  *flows[passkeyFlow]
	aiCodes       *flows[aiCode]
	aiClientLimit *limiter
	oidc          *discovery
	// http talks to sign-in providers.
	http   *http.Client
	logger *slog.Logger
}

// New returns an auth service. cfg returns the live config, which GMs
// can change while the server runs. serverKey is the galaxy's public key
// as the manifest shows it; it is part of every signed login message.
func New(st *store.Store, cfg func() config.Config, serverKey string) *Service {
	return &Service{
		store:          st,
		cfg:            cfg,
		serverKey:      serverKey,
		now:            func() time.Time { return time.Now().UTC() },
		challenges:     newChallenges(MaxPendingLogins, ChallengeTTL),
		challengeLimit: newLimiter(ChallengesPerIP, ChallengeWindow),
		registerLimit:  newLimiter(0, RegistrationWindow),
		flowLimit:      newLimiter(FlowsPerClient, FlowWindow),
		codes:          newFlows[loginCode](CodeTTL),
		tickets:        newFlows[signupTicket](TicketTTL),
		providerFlows:  newFlows[providerFlow](ProviderTTL),
		links:          newFlows[pendingLink](CodeTTL),
		passkeyFlows:   newFlows[passkeyFlow](PasskeyTTL),
		aiCodes:        newFlows[aiCode](AICodeTTL),
		aiClientLimit:  newLimiter(AIClientsPerIP, AIClientWindow),
		oidc:           &discovery{m: map[string]discovered{}},
		http:           &http.Client{Timeout: 15 * time.Second},
	}
}

// SetHTTPClient sets the client used to talk to sign-in providers.
func (s *Service) SetHTTPClient(c *http.Client) { s.http = c }

// SetLogger sets where the service logs.
func (s *Service) SetLogger(l *slog.Logger) { s.logger = l }

func (s *Service) log() *slog.Logger {
	if s.logger == nil {
		return slog.Default()
	}
	return s.logger
}

// Challenge is a nonce for the player to sign.
type Challenge struct {
	Nonce       string
	ExpiresAt   time.Time
	Fingerprint string
}

// NewChallenge starts a login for the given public key.
func (s *Service) NewChallenge(ip, publicKeyPEM string) (Challenge, error) {
	now := s.now()
	if ok, wait := s.challengeLimit.allow(now, ip); !ok {
		return Challenge{}, &Error{Status: http.StatusTooManyRequests, Code: "rate_limited", Message: "too many login attempts; try again shortly", RetryAfter: wait}
	}
	key, err := ParsePublicKey(publicKeyPEM)
	if err != nil {
		return Challenge{}, fail(http.StatusBadRequest, "invalid_key", "%v", err)
	}
	nonce, expires, err := s.challenges.add(now, key)
	if err != nil {
		return Challenge{}, err
	}
	return Challenge{Nonce: nonce, ExpiresAt: expires, Fingerprint: key.Fingerprint()}, nil
}

// allowFlow counts a sign-in step started by client (an address, or an
// account for signed-in players) against FlowsPerClient.
func (s *Service) allowFlow(client string) error {
	if ok, wait := s.flowLimit.allow(s.now(), client); !ok {
		return &Error{Status: http.StatusTooManyRequests, Code: "rate_limited", Message: "too many sign-in attempts; try again shortly", RetryAfter: wait}
	}
	return nil
}

// accountClient is the flow limiter's key for a signed-in player.
func accountClient(p Principal) string { return "account:" + p.PlayerID }

// Signed is a signature over LoginMessage(serverKey, Nonce, Timestamp).
type Signed struct {
	Nonce     string
	Timestamp int64
	// Signature is standard base64 (Godot's Marshalls.raw_to_base64).
	Signature string
}

// verify consumes the challenge and checks the signature. A nonce can be
// tried only once, whatever the outcome.
func (s *Service) verify(now time.Time, sg Signed) (PublicKey, error) {
	pending, ok := s.challenges.take(now, sg.Nonce)
	if !ok {
		return PublicKey{}, fail(http.StatusUnauthorized, "challenge_expired", "unknown or expired challenge; request a new one")
	}
	skew := now.Sub(time.Unix(sg.Timestamp, 0))
	if skew > MaxClockSkew || skew < -MaxClockSkew {
		return PublicKey{}, fail(http.StatusUnauthorized, "invalid_timestamp", "timestamp is more than %v from the server's clock; check the system clock", MaxClockSkew)
	}
	sig, err := base64.StdEncoding.DecodeString(sg.Signature)
	if err != nil {
		return PublicKey{}, fail(http.StatusUnauthorized, "invalid_signature", "signature is not valid base64")
	}
	if !pending.key.Verify([]byte(LoginMessage(s.serverKey, sg.Nonce, sg.Timestamp)), sig) {
		return PublicKey{}, fail(http.StatusUnauthorized, "invalid_signature", "signature does not match the login message")
	}
	return pending.key, nil
}

// checkBan fails if any of the subjects (an account ID, a key
// fingerprint, a provider identity) is banned.
func (s *Service) checkBan(ctx context.Context, q *db.Queries, now time.Time, subjects ...string) error {
	ban, err := q.ActiveBan(ctx, db.ActiveBanParams{Subjects: subjects, Now: sql.NullTime{Time: now, Valid: true}})
	if errors.Is(err, sql.ErrNoRows) {
		return nil
	}
	if err != nil {
		return err
	}
	details := map[string]any{"source": ban.Source, "category": ban.Category}
	if ban.ExpiresAt.Valid {
		details["expires_at"] = ban.ExpiresAt.Time.UTC().Format(time.RFC3339)
	}
	e := fail(http.StatusForbidden, "banned", "this account is banned from the galaxy")
	if ban.Source != "local" {
		e.Message = "this account is banned by a ban list the galaxy subscribes to; appeal to " + ban.Source
	}
	e.Details = details
	return e
}

// Session is a logged-in session. A Session for an account waiting for
// approval has only PlayerID set.
type Session struct {
	Token     string
	ExpiresAt time.Time
	PlayerID  string
}

// notRegistered is the error for a way to log in that has no account.
func (s *Service) notRegistered(what string) *Error {
	e := fail(http.StatusNotFound, "not_registered", "no account for this %s; register first", what)
	e.Details = map[string]any{"registration": s.cfg().Galaxy.Registration}
	return e
}

// loginPlayer finishes a login once a way to log in has led to an
// account: it checks bans on the account and on subjects (the way used),
// that the account is approved, and issues a session.
func (s *Service) loginPlayer(ctx context.Context, q *db.Queries, now time.Time, playerID string, subjects ...string) (Session, error) {
	if err := s.checkBan(ctx, q, now, append(subjects, playerID)...); err != nil {
		return Session{}, err
	}
	p, err := q.GetPlayer(ctx, playerID)
	if err != nil {
		return Session{}, err
	}
	if p.Status == players.StatusPending {
		return Session{}, fail(http.StatusForbidden, "pending_approval", "your account is waiting for a GM to approve it")
	}
	return s.issue(ctx, q, now, playerID)
}

// Login completes a login with a key.
func (s *Service) Login(ctx context.Context, sg Signed) (Session, error) {
	now := s.now()
	key, err := s.verify(now, sg)
	if err != nil {
		return Session{}, err
	}
	fp := key.Fingerprint()

	var session Session
	err = s.store.InTx(ctx, func(q *db.Queries) error {
		if err := s.checkBan(ctx, q, now, fp); err != nil {
			return err
		}
		k, err := q.GetKey(ctx, fp)
		if errors.Is(err, sql.ErrNoRows) {
			return s.notRegistered("key")
		}
		if err != nil {
			return err
		}
		if err := s.useKey(ctx, q, now, k, key); err != nil {
			return err
		}
		session, err = s.loginPlayer(ctx, q, now, k.PlayerID, fp)
		return err
	})
	return session, err
}

// useKey records a key's use, and its public key if it was added by
// fingerprint and this is its first login.
func (s *Service) useKey(ctx context.Context, q *db.Queries, now time.Time, k db.PlayerKey, key PublicKey) error {
	if k.PublicKey == nil {
		if err := q.ClaimKey(ctx, db.ClaimKeyParams{PublicKey: key.DER, Fingerprint: k.Fingerprint}); err != nil {
			return err
		}
		if err := q.CreateProgress(ctx, k.PlayerID); err != nil {
			return err
		}
	}
	return q.TouchKey(ctx, db.TouchKeyParams{LastUsedAt: sql.NullTime{Time: now, Valid: true}, Fingerprint: k.Fingerprint})
}

// Registration is a request to create an account.
type Registration struct {
	Signed
	Name       string
	InviteCode string
}

// Ways to create an account, for the registration rules.
const (
	MethodKey      = "key"
	MethodPasskey  = "passkey"
	MethodProvider = "provider"
)

// signupAllowed checks that the galaxy takes new accounts made with
// method: the "oidc" mode only accepts providers.
func (s *Service) signupAllowed(method string) error {
	cfg := s.cfg()
	mode := cfg.Galaxy.Registration
	if mode == config.RegistrationOIDC && method != MethodProvider {
		e := fail(http.StatusForbidden, "provider_required", "new accounts on this galaxy sign up through a sign-in provider")
		e.Details = map[string]any{"registration": mode}
		return e
	}
	if cfg.Auth.RegistrationsPerHour == 0 {
		return fail(http.StatusForbidden, "registration_closed", "this galaxy is not accepting new players")
	}
	return nil
}

// newAccount creates an account under the galaxy's registration rules:
// the mode, the hourly limit per address, invites and approval. method
// is how the player signs up. id is the account's ID, or "" for a new
// random one. The caller adds the way to log in.
func (s *Service) newAccount(ctx context.Context, q *db.Queries, now time.Time, ip, method, id, rawName, invite string) (string, bool, error) {
	name, err := players.CleanName(rawName)
	if err != nil {
		return "", false, fail(http.StatusBadRequest, "invalid_name", "%v", err)
	}
	if err := s.signupAllowed(method); err != nil {
		return "", false, err
	}
	cfg := s.cfg()
	mode := cfg.Galaxy.Registration
	if ok, wait := s.registerLimit.allowN(now, ip, cfg.Auth.RegistrationsPerHour); !ok {
		return "", false, &Error{Status: http.StatusTooManyRequests, Code: "rate_limited", Message: "too many registrations from this address; try again later", RetryAfter: wait}
	}

	status := players.StatusActive
	switch mode {
	case config.RegistrationInvite:
		code := strings.TrimSpace(invite)
		if code == "" {
			return "", false, fail(http.StatusForbidden, "invite_required", "this galaxy needs an invite code to join")
		}
		n, err := q.UseInvite(ctx, db.UseInviteParams{Code: code, Now: sql.NullTime{Time: now, Valid: true}})
		if err != nil {
			return "", false, err
		}
		if n == 0 {
			return "", false, fail(http.StatusForbidden, "invite_invalid", "the invite code is unknown, used up or expired")
		}
	case config.RegistrationApproval:
		status = players.StatusPending
	}
	id, err = players.Create(ctx, q, players.NewPlayer{ID: id, Name: name, Status: status, Now: now})
	return id, status == players.StatusPending, err
}

// finishSignup issues the session for a new account, unless it waits for
// approval.
func (s *Service) finishSignup(ctx context.Context, q *db.Queries, now time.Time, id string, pending bool) (Session, error) {
	if pending {
		return Session{PlayerID: id}, nil // no token until a GM approves
	}
	return s.issue(ctx, q, now, id)
}

// Register creates an account for the signing key. If the galaxy needs
// GM approval, it returns pending=true and a Session with only PlayerID.
func (s *Service) Register(ctx context.Context, ip string, reg Registration) (session Session, pending bool, err error) {
	now := s.now()
	key, err := s.verify(now, reg.Signed)
	if err != nil {
		return Session{}, false, err
	}
	fp := key.Fingerprint()

	err = s.store.InTx(ctx, func(q *db.Queries) error {
		if err := s.checkBan(ctx, q, now, fp); err != nil {
			return err
		}
		existing, err := q.GetKey(ctx, fp)
		switch {
		case err == nil && existing.PublicKey != nil:
			return fail(http.StatusConflict, "already_registered", "this key already has an account; log in instead")
		case err == nil:
			// A GM gave this key to an account by fingerprint: claim it,
			// skipping the registration rules.
			if err := s.useKey(ctx, q, now, existing, key); err != nil {
				return err
			}
			p, err := q.GetPlayer(ctx, existing.PlayerID)
			if err != nil {
				return err
			}
			if p.Name == "" {
				name, err := players.CleanName(reg.Name)
				if err != nil {
					return fail(http.StatusBadRequest, "invalid_name", "%v", err)
				}
				if err := q.SetPlayerName(ctx, db.SetPlayerNameParams{Name: name, ID: p.ID}); err != nil {
					return err
				}
			}
			session, err = s.loginPlayer(ctx, q, now, existing.PlayerID, fp)
			return err
		case !errors.Is(err, sql.ErrNoRows):
			return err
		}

		id, isPending, err := s.newAccount(ctx, q, now, ip, MethodKey, "", reg.Name, reg.InviteCode)
		if err != nil {
			return err
		}
		if err := q.AddKey(ctx, db.AddKeyParams{Fingerprint: fp, PlayerID: id, PublicKey: key.DER, AddedAt: now}); err != nil {
			return err
		}
		pending = isPending
		session, err = s.finishSignup(ctx, q, now, id, isPending)
		return err
	})
	if err != nil {
		return Session{}, false, err
	}
	return session, pending, nil
}

// IssueGMSession creates a session for an active player who can use the
// admin panel, without a login, lasting ttl. The command line uses it for
// admin panel login links.
func (s *Service) IssueGMSession(ctx context.Context, playerID string, ttl time.Duration) (Session, error) {
	if ttl <= 0 {
		return Session{}, errors.New("a session needs a positive lifetime")
	}
	var session Session
	err := s.store.InTx(ctx, func(q *db.Queries) error {
		p, err := q.GetPlayer(ctx, playerID)
		if errors.Is(err, sql.ErrNoRows) {
			return fmt.Errorf("no player with ID %s", playerID)
		}
		if err != nil {
			return err
		}
		now := s.now()
		access, err := roles.Load(ctx, q, playerID, now)
		if err != nil {
			return err
		}
		if !access.Staff() || p.Status != players.StatusActive {
			return fmt.Errorf("%s is not an active player who can use the admin panel", playerID)
		}
		if err := s.checkBan(ctx, q, now, playerID); err != nil {
			return err
		}
		session, err = s.issueFor(ctx, q, now, playerID, ttl)
		return err
	})
	return session, err
}

// issue creates a session token. Only its hash is stored.
func (s *Service) issue(ctx context.Context, q *db.Queries, now time.Time, playerID string) (Session, error) {
	return s.issueFor(ctx, q, now, playerID, time.Duration(s.cfg().Auth.SessionHours)*time.Hour)
}

func (s *Service) issueFor(ctx context.Context, q *db.Queries, now time.Time, playerID string, ttl time.Duration) (Session, error) {
	token, err := randomToken(32)
	if err != nil {
		return Session{}, err
	}
	expires := now.Add(ttl)
	if err := q.CreateSession(ctx, db.CreateSessionParams{
		TokenHash: hashToken(token),
		PlayerID:  playerID,
		CreatedAt: now,
		ExpiresAt: expires,
	}); err != nil {
		return Session{}, err
	}
	return Session{Token: token, ExpiresAt: expires, PlayerID: playerID}, nil
}

func hashToken(token string) []byte {
	sum := sha256.Sum256([]byte(token))
	return sum[:]
}

// Principal is an authenticated player. What they may do comes from
// their roles (see package roles).
type Principal struct {
	PlayerID string
	// session is the hash of the session's token.
	session []byte
}

// Authenticate resolves a session token.
func (s *Service) Authenticate(ctx context.Context, token string) (Principal, error) {
	unauthorized := fail(http.StatusUnauthorized, "unauthorized", "missing, invalid or expired session; log in again")
	if token == "" {
		return Principal{}, unauthorized
	}
	now := s.now()
	sess, err := s.store.GetSession(ctx, db.GetSessionParams{TokenHash: hashToken(token), Now: now})
	if errors.Is(err, sql.ErrNoRows) {
		return Principal{}, unauthorized
	}
	if err != nil {
		return Principal{}, err
	}
	p, err := s.store.GetPlayer(ctx, sess.PlayerID)
	if err != nil {
		return Principal{}, err
	}
	if p.Status != players.StatusActive {
		return Principal{}, unauthorized
	}
	if err := s.checkBan(ctx, s.store.Queries, now, p.ID); err != nil {
		// A ban ends every session the account holds.
		if delErr := s.store.DeletePlayerSessions(ctx, p.ID); delErr != nil {
			return Principal{}, delErr
		}
		return Principal{}, err
	}
	return Principal{PlayerID: p.ID, session: sess.TokenHash}, nil
}

// Logout ends the session.
func (s *Service) Logout(ctx context.Context, token string) error {
	return s.store.DeleteSession(ctx, hashToken(token))
}

// RunJanitor deletes expired sessions, and AI tokens and assistants
// that can't be used, every interval until ctx ends.
func (s *Service) RunJanitor(ctx context.Context, interval time.Duration, log *slog.Logger) {
	t := time.NewTicker(interval)
	defer t.Stop()
	for {
		select {
		case <-ctx.Done():
			return
		case <-t.C:
			n, err := s.store.DeleteExpiredSessions(ctx, s.now())
			if err != nil {
				log.Error("delete expired sessions", "err", err)
			} else if n > 0 {
				log.Info("deleted expired sessions", "count", n)
			}
			tokens, clients, err := s.pruneAI(ctx)
			if err != nil {
				log.Error("delete expired AI tokens", "err", err)
			} else if tokens+clients > 0 {
				log.Info("deleted expired AI tokens and unused assistants", "tokens", tokens, "assistants", clients)
			}
		}
	}
}
