package auth

import (
	"crypto/rand"
	"encoding/base64"
	"net/http"
	"sync"
	"time"
)

// errBusy means too many logins are in progress at once.
var errBusy = &Error{
	Status:     http.StatusServiceUnavailable,
	Code:       "busy",
	Message:    "the server is handling too many sign-ins; try again shortly",
	RetryAfter: 30 * time.Second,
}

// pendingChallenge is a nonce waiting for its signature.
type pendingChallenge struct {
	key     PublicKey
	expires time.Time
}

// challenges holds outstanding login nonces in memory. Each can be used
// once; a restart simply makes clients ask again.
type challenges struct {
	mu  sync.Mutex
	m   map[string]pendingChallenge
	max int
	ttl time.Duration
}

func newChallenges(max int, ttl time.Duration) *challenges {
	return &challenges{m: map[string]pendingChallenge{}, max: max, ttl: ttl}
}

func (c *challenges) add(now time.Time, key PublicKey) (nonce string, expires time.Time, err error) {
	nonce, err = randomToken(32)
	if err != nil {
		return "", time.Time{}, err
	}
	c.mu.Lock()
	defer c.mu.Unlock()
	if len(c.m) >= c.max {
		for n, p := range c.m {
			if !now.Before(p.expires) {
				delete(c.m, n)
			}
		}
		if len(c.m) >= c.max {
			return "", time.Time{}, errBusy
		}
	}
	expires = now.Add(c.ttl)
	c.m[nonce] = pendingChallenge{key: key, expires: expires}
	return nonce, expires, nil
}

// take removes and returns the challenge, if it exists and hasn't expired.
func (c *challenges) take(now time.Time, nonce string) (pendingChallenge, bool) {
	c.mu.Lock()
	defer c.mu.Unlock()
	p, ok := c.m[nonce]
	if !ok {
		return pendingChallenge{}, false
	}
	delete(c.m, nonce)
	if !now.Before(p.expires) {
		return pendingChallenge{}, false
	}
	return p, true
}

// limiter allows up to limit events per key in any sliding window.
type limiter struct {
	mu     sync.Mutex
	hits   map[string][]time.Time
	limit  int
	window time.Duration
}

func newLimiter(limit int, window time.Duration) *limiter {
	return &limiter{hits: map[string][]time.Time{}, limit: limit, window: window}
}

// allow records an event for key if it is within the limit. When it is
// not, retryAfter says when the next event would be allowed.
func (l *limiter) allow(now time.Time, key string) (ok bool, retryAfter time.Duration) {
	return l.allowN(now, key, l.limit)
}

// allowN is allow with a limit given per call, for limits GMs can change
// while the server runs. A limit below 1 counts as 1.
func (l *limiter) allowN(now time.Time, key string, limit int) (ok bool, retryAfter time.Duration) {
	limit = max(limit, 1)
	l.mu.Lock()
	defer l.mu.Unlock()
	if len(l.hits) > 10000 {
		for k, ts := range l.hits {
			if len(prune(ts, now, l.window)) == 0 {
				delete(l.hits, k)
			}
		}
	}
	ts := prune(l.hits[key], now, l.window)
	if len(ts) >= limit {
		l.hits[key] = ts
		ts = ts[len(ts)-limit:] // the limit may have dropped since these were recorded
		return false, ts[0].Add(l.window).Sub(now)
	}
	l.hits[key] = append(ts, now)
	return true, 0
}

// prune drops timestamps that have left the window. ts is in time order.
func prune(ts []time.Time, now time.Time, window time.Duration) []time.Time {
	i := 0
	for i < len(ts) && !ts[i].After(now.Add(-window)) {
		i++
	}
	return ts[i:]
}

func randomToken(n int) (string, error) {
	b := make([]byte, n)
	if _, err := rand.Read(b); err != nil {
		return "", err
	}
	return base64.RawURLEncoding.EncodeToString(b), nil
}
