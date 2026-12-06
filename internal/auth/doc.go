// Package auth handles identity and sessions: challenge/verify login with
// the player's key (the signed message includes the galaxy's server key),
// hashed session tokens, the registration modes (open, invite, approval,
// oidc), per-IP rate limits, and one-time admin panel login links issued
// through the launcher.
package auth
