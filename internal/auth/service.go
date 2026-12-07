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
	}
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
	if errors.Is(err, errBusy) {
		return Challenge{}, fail(http.StatusServiceUnavailable, "busy", "the server is handling too many logins; try again shortly")
	}
	if err != nil {
		return Challenge{}, err
	}
	return Challenge{Nonce: nonce, ExpiresAt: expires, Fingerprint: key.Fingerprint()}, nil
}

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

// checkBan fails if the fingerprint is banned.
func (s *Service) checkBan(ctx context.Context, q *db.Queries, now time.Time, fingerprint string) error {
	ban, err := q.ActiveBan(ctx, db.ActiveBanParams{Fingerprint: fingerprint, Now: sql.NullTime{Time: now, Valid: true}})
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
	e := fail(http.StatusForbidden, "banned", "this key is banned from the galaxy")
	if ban.Source != "local" {
		e.Message = "this key is banned by a ban list the galaxy subscribes to; appeal to " + ban.Source
	}
	e.Details = details
	return e
}

// Session is a logged-in session.
type Session struct {
	Token       string
	ExpiresAt   time.Time
	Fingerprint string
}

// Login completes a login for an existing player.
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
		p, err := q.GetPlayer(ctx, fp)
		if errors.Is(err, sql.ErrNoRows) {
			e := fail(http.StatusNotFound, "not_registered", "no account for this key; register first")
			e.Details = map[string]any{"registration": s.cfg().Galaxy.Registration}
			return e
		}
		if err != nil {
			return err
		}
		if p.PublicKey == nil {
			// Added by fingerprint with `gm add`; this is their first login.
			if err := q.ClaimPlayer(ctx, db.ClaimPlayerParams{PublicKey: key.DER, Fingerprint: fp}); err != nil {
				return err
			}
			if err := q.CreateProgress(ctx, fp); err != nil {
				return err
			}
		}
		if p.Status == players.StatusPending {
			return fail(http.StatusForbidden, "pending_approval", "your account is waiting for a GM to approve it")
		}
		session, err = s.issue(ctx, q, now, fp)
		return err
	})
	return session, err
}

// Registration is a request to create an account.
type Registration struct {
	Signed
	Name       string
	InviteCode string
}

// Register creates an account for the signing key. If the galaxy needs
// GM approval, it returns pending=true and a Session with only the
// Fingerprint set.
func (s *Service) Register(ctx context.Context, ip string, reg Registration) (session Session, pending bool, err error) {
	now := s.now()
	key, err := s.verify(now, reg.Signed)
	if err != nil {
		return Session{}, false, err
	}
	fp := key.Fingerprint()
	name, err := players.CleanName(reg.Name)
	if err != nil {
		return Session{}, false, fail(http.StatusBadRequest, "invalid_name", "%v", err)
	}

	err = s.store.InTx(ctx, func(q *db.Queries) error {
		if err := s.checkBan(ctx, q, now, fp); err != nil {
			return err
		}
		existing, err := q.GetPlayer(ctx, fp)
		switch {
		case err == nil && existing.PublicKey != nil:
			return fail(http.StatusConflict, "already_registered", "this key already has an account; log in instead")
		case err == nil:
			// A GM added by fingerprint: claim the row, skipping the registration rules.
			if err := q.ClaimPlayer(ctx, db.ClaimPlayerParams{PublicKey: key.DER, Name: name, Fingerprint: fp}); err != nil {
				return err
			}
			if err := q.CreateProgress(ctx, fp); err != nil {
				return err
			}
			session, err = s.issue(ctx, q, now, fp)
			return err
		case !errors.Is(err, sql.ErrNoRows):
			return err
		}

		cfg := s.cfg()
		mode := cfg.Galaxy.Registration
		if mode == config.RegistrationOIDC {
			return fail(http.StatusNotImplemented, "not_implemented", "OpenID Connect registration is not available yet")
		}
		if cfg.Auth.RegistrationsPerHour == 0 {
			return fail(http.StatusForbidden, "registration_closed", "this galaxy is not accepting new players")
		}
		if ok, wait := s.registerLimit.allowN(now, ip, cfg.Auth.RegistrationsPerHour); !ok {
			return &Error{Status: http.StatusTooManyRequests, Code: "rate_limited", Message: "too many registrations from this address; try again later", RetryAfter: wait}
		}

		status := players.StatusActive
		switch mode {
		case config.RegistrationInvite:
			code := strings.TrimSpace(reg.InviteCode)
			if code == "" {
				return fail(http.StatusForbidden, "invite_required", "this galaxy needs an invite code to join")
			}
			n, err := q.UseInvite(ctx, db.UseInviteParams{Code: code, Now: sql.NullTime{Time: now, Valid: true}})
			if err != nil {
				return err
			}
			if n == 0 {
				return fail(http.StatusForbidden, "invite_invalid", "the invite code is unknown, used up or expired")
			}
		case config.RegistrationApproval:
			status = players.StatusPending
		}

		if err := players.Create(ctx, q, fp, key.DER, name, status, now); err != nil {
			return err
		}
		if status == players.StatusPending {
			pending = true
			session = Session{Fingerprint: fp} // no token until a GM approves
			return nil
		}
		session, err = s.issue(ctx, q, now, fp)
		return err
	})
	if err != nil {
		return Session{}, false, err
	}
	return session, pending, nil
}

// IssueGMSession creates a session for an active GM without a login,
// lasting ttl. The command line uses it for admin panel login links.
func (s *Service) IssueGMSession(ctx context.Context, fingerprint string, ttl time.Duration) (Session, error) {
	if ttl <= 0 {
		return Session{}, errors.New("a session needs a positive lifetime")
	}
	var session Session
	err := s.store.InTx(ctx, func(q *db.Queries) error {
		p, err := q.GetPlayer(ctx, fingerprint)
		if errors.Is(err, sql.ErrNoRows) {
			return fmt.Errorf("no player with fingerprint %s", fingerprint)
		}
		if err != nil {
			return err
		}
		if p.Role != players.RoleGM || p.Status != players.StatusActive {
			return fmt.Errorf("%s is not an active GM", fingerprint)
		}
		now := s.now()
		if err := s.checkBan(ctx, q, now, fingerprint); err != nil {
			return err
		}
		session, err = s.issueFor(ctx, q, now, fingerprint, ttl)
		return err
	})
	return session, err
}

// issue creates a session token. Only its hash is stored.
func (s *Service) issue(ctx context.Context, q *db.Queries, now time.Time, fp string) (Session, error) {
	return s.issueFor(ctx, q, now, fp, time.Duration(s.cfg().Auth.SessionHours)*time.Hour)
}

func (s *Service) issueFor(ctx context.Context, q *db.Queries, now time.Time, fp string, ttl time.Duration) (Session, error) {
	token, err := randomToken(32)
	if err != nil {
		return Session{}, err
	}
	expires := now.Add(ttl)
	if err := q.CreateSession(ctx, db.CreateSessionParams{
		TokenHash:   hashToken(token),
		Fingerprint: fp,
		CreatedAt:   now,
		ExpiresAt:   expires,
	}); err != nil {
		return Session{}, err
	}
	return Session{Token: token, ExpiresAt: expires, Fingerprint: fp}, nil
}

func hashToken(token string) []byte {
	sum := sha256.Sum256([]byte(token))
	return sum[:]
}

// Principal is an authenticated player.
type Principal struct {
	Fingerprint string
	Role        string
}

// IsGM reports whether the player is a GM.
func (p Principal) IsGM() bool { return p.Role == players.RoleGM }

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
	p, err := s.store.GetPlayer(ctx, sess.Fingerprint)
	if err != nil {
		return Principal{}, err
	}
	if p.Status != players.StatusActive {
		return Principal{}, unauthorized
	}
	if err := s.checkBan(ctx, s.store.Queries, now, p.Fingerprint); err != nil {
		// A ban ends every session the key holds.
		if delErr := s.store.DeletePlayerSessions(ctx, p.Fingerprint); delErr != nil {
			return Principal{}, delErr
		}
		return Principal{}, err
	}
	return Principal{Fingerprint: p.Fingerprint, Role: p.Role}, nil
}

// Logout ends the session.
func (s *Service) Logout(ctx context.Context, token string) error {
	return s.store.DeleteSession(ctx, hashToken(token))
}

// RunJanitor deletes expired sessions every interval until ctx ends.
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
		}
	}
}
