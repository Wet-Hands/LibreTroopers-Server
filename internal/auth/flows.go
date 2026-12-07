package auth

import (
	"context"
	"crypto/sha256"
	"crypto/subtle"
	"encoding/base64"
	"net"
	"net/http"
	"net/url"
	"regexp"
	"sync"
	"time"

	"github.com/wet-hands/libretroopers-server/internal/store/db"
)

// Lifetimes of the steps of a browser sign-in.
const (
	CodeTTL        = 2 * time.Minute
	TicketTTL      = 15 * time.Minute
	ProviderTTL    = 10 * time.Minute
	PasskeyTTL     = 5 * time.Minute
	MaxPendingFlow = 10000
)

// flows holds short-lived, single-use steps of a sign-in in memory, like
// challenges: a restart makes the player start again.
type flows[T any] struct {
	mu  sync.Mutex
	m   map[string]flowEntry[T]
	ttl time.Duration
}

type flowEntry[T any] struct {
	v       T
	expires time.Time
}

func newFlows[T any](ttl time.Duration) *flows[T] {
	return &flows[T]{m: map[string]flowEntry[T]{}, ttl: ttl}
}

// put stores v under a new random ID.
func (f *flows[T]) put(now time.Time, v T) (id string, expires time.Time, err error) {
	id, err = randomToken(32)
	if err != nil {
		return "", time.Time{}, err
	}
	f.mu.Lock()
	defer f.mu.Unlock()
	if len(f.m) >= MaxPendingFlow {
		for k, e := range f.m {
			if !now.Before(e.expires) {
				delete(f.m, k)
			}
		}
		if len(f.m) >= MaxPendingFlow {
			return "", time.Time{}, errBusy
		}
	}
	expires = now.Add(f.ttl)
	f.m[id] = flowEntry[T]{v: v, expires: expires}
	return id, expires, nil
}

// get returns the entry without using it up.
func (f *flows[T]) get(now time.Time, id string) (T, bool) {
	f.mu.Lock()
	defer f.mu.Unlock()
	e, ok := f.m[id]
	if !ok || !now.Before(e.expires) {
		delete(f.m, id)
		var zero T
		return zero, false
	}
	return e.v, true
}

// take removes and returns the entry.
func (f *flows[T]) take(now time.Time, id string) (T, bool) {
	v, ok := f.get(now, id)
	f.del(id)
	return v, ok
}

func (f *flows[T]) del(id string) {
	f.mu.Lock()
	defer f.mu.Unlock()
	delete(f.m, id)
}

var pkceRE = regexp.MustCompile(`^[A-Za-z0-9\-._~]{43,128}$`)
var challengeRE = regexp.MustCompile(`^[A-Za-z0-9_-]{43}$`)

// validChallenge reports whether c looks like an S256 code challenge.
func validChallenge(c string) bool { return challengeRE.MatchString(c) }

// verifierMatches reports whether verifier is the one challenge was made
// from (PKCE S256).
func verifierMatches(verifier, challenge string) bool {
	if !pkceRE.MatchString(verifier) {
		return false
	}
	sum := sha256.Sum256([]byte(verifier))
	got := base64.RawURLEncoding.EncodeToString(sum[:])
	return subtle.ConstantTimeCompare([]byte(got), []byte(challenge)) == 1
}

// loginCode is a finished sign-in waiting to become a session.
type loginCode struct {
	playerID  string
	challenge string
	// subjects are ban subjects of the way the player signed in.
	subjects []string
}

// newCode makes a sign-in code for the player, redeemable once with the
// verifier of challenge.
func (s *Service) newCode(now time.Time, playerID, challenge string, subjects ...string) (string, time.Time, error) {
	return s.codes.put(now, loginCode{playerID: playerID, challenge: challenge, subjects: subjects})
}

// Handoff makes a sign-in code for a launcher on the player's computer,
// which the web page passes on by redirecting to redirectURI.
func (s *Service) Handoff(ctx context.Context, p Principal, challenge, redirectURI string) (code string, expires time.Time, err error) {
	if !validChallenge(challenge) {
		return "", time.Time{}, fail(http.StatusBadRequest, "invalid_request", "code_challenge must be the unpadded base64url SHA-256 of the verifier")
	}
	if !LoopbackRedirect(redirectURI) {
		return "", time.Time{}, fail(http.StatusBadRequest, "invalid_redirect", "redirect_uri must be an http address on 127.0.0.1, [::1] or localhost")
	}
	return s.newCode(s.now(), p.PlayerID, challenge)
}

// LoopbackRedirect reports whether u is an http address on this
// computer, where a launcher can listen for the sign-in code.
func LoopbackRedirect(u string) bool {
	parsed, err := url.Parse(u)
	if err != nil || parsed.Scheme != "http" || parsed.User != nil || parsed.Fragment != "" {
		return false
	}
	host := parsed.Hostname()
	if host == "localhost" {
		return true
	}
	ip := net.ParseIP(host)
	return ip != nil && ip.IsLoopback()
}

// Redeem trades a sign-in code and its verifier for a session.
func (s *Service) Redeem(ctx context.Context, code, verifier string) (Session, error) {
	now := s.now()
	c, ok := s.codes.take(now, code)
	if !ok || !verifierMatches(verifier, c.challenge) {
		return Session{}, fail(http.StatusBadRequest, "invalid_code", "the sign-in code is unknown, used or expired, or the verifier doesn't match; sign in again")
	}
	var session Session
	err := s.store.InTx(ctx, func(q *db.Queries) error {
		var err error
		session, err = s.loginPlayer(ctx, q, now, c.playerID, c.subjects...)
		return err
	})
	return session, err
}
