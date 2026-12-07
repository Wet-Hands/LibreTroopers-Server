package auth

import (
	"context"
	"database/sql"
	"encoding/base64"
	"errors"
	"net/http"
	"strings"

	"github.com/wet-hands/libretroopers-server/internal/admin"
	"github.com/wet-hands/libretroopers-server/internal/players"
	"github.com/wet-hands/libretroopers-server/internal/store/db"
)

// What players do to their own account: see and change their ways to
// log in, and delete the account.

// Credentials returns the player's ways to log in.
func (s *Service) Credentials(ctx context.Context, p Principal) (players.Credentials, error) {
	return players.ListCredentials(ctx, s.store.Queries, p.PlayerID)
}

// AddKey adds the key that signed sg to the player's account. With
// replace, the account's other keys are removed and its other sessions
// end, for a player whose old key may have leaked.
func (s *Service) AddKey(ctx context.Context, p Principal, sg Signed, replace bool) (players.Credentials, error) {
	now := s.now()
	key, err := s.verify(now, sg)
	if err != nil {
		return players.Credentials{}, err
	}
	fp := key.Fingerprint()
	var out players.Credentials
	err = s.store.InTx(ctx, func(q *db.Queries) error {
		if err := s.checkBan(ctx, q, now, fp); err != nil {
			return err
		}
		k, err := q.GetKey(ctx, fp)
		switch {
		case err == nil && k.PlayerID != p.PlayerID:
			return fail(http.StatusConflict, "key_in_use", "that key belongs to another account")
		case err == nil:
			if k.PublicKey == nil {
				if err := q.ClaimKey(ctx, db.ClaimKeyParams{PublicKey: key.DER, Fingerprint: fp}); err != nil {
					return err
				}
			}
		case errors.Is(err, sql.ErrNoRows):
			if err := q.AddKey(ctx, db.AddKeyParams{Fingerprint: fp, PlayerID: p.PlayerID, PublicKey: key.DER, AddedAt: now}); err != nil {
				return err
			}
		default:
			return err
		}
		var old []string
		if replace {
			keys, err := q.ListPlayerKeys(ctx, p.PlayerID)
			if err != nil {
				return err
			}
			for _, k := range keys {
				if k.Fingerprint == fp {
					continue
				}
				if _, err := q.DeleteKey(ctx, db.DeleteKeyParams{Fingerprint: k.Fingerprint, PlayerID: p.PlayerID}); err != nil {
					return err
				}
				old = append(old, k.Fingerprint)
			}
			if err := q.DeleteOtherSessions(ctx, db.DeleteOtherSessionsParams{PlayerID: p.PlayerID, Keep: p.session}); err != nil {
				return err
			}
		}
		action, details := "account.key.add", map[string]any{"player": p.PlayerID, "fingerprint": fp}
		if replace {
			action, details["old"] = "account.key.replace", old
		}
		if err := admin.Audit(ctx, q, p.PlayerID, action, details); err != nil {
			return err
		}
		out, err = players.ListCredentials(ctx, q, p.PlayerID)
		return err
	})
	return out, err
}

// Kinds of credential, for RemoveCredential.
const (
	CredentialKey      = "key"
	CredentialPasskey  = "passkey"
	CredentialIdentity = "identity"
)

// PasskeyID is how the API names a passkey: its credential ID in
// base64url.
func PasskeyID(id []byte) string { return base64.RawURLEncoding.EncodeToString(id) }

// IdentityID is how the API names a provider identity.
func IdentityID(i db.PlayerIdentity) string {
	return base64.RawURLEncoding.EncodeToString([]byte(i.Issuer + "\n" + i.Subject))
}

// RemoveCredential removes one of the player's ways to log in. The last
// one can't be removed: delete the account instead.
func (s *Service) RemoveCredential(ctx context.Context, p Principal, kind, id string) (players.Credentials, error) {
	notFound := fail(http.StatusNotFound, "not_found", "no such %s on your account", kind)
	var out players.Credentials
	err := s.store.InTx(ctx, func(q *db.Queries) error {
		creds, err := players.ListCredentials(ctx, q, p.PlayerID)
		if err != nil {
			return err
		}
		if creds.Count() <= 1 {
			return fail(http.StatusConflict, "last_credential", "this is your account's only way to log in; add another first, or delete the account")
		}
		var n int64
		details := map[string]any{"player": p.PlayerID}
		switch kind {
		case CredentialKey:
			n, err = q.DeleteKey(ctx, db.DeleteKeyParams{Fingerprint: id, PlayerID: p.PlayerID})
			details["fingerprint"] = id
		case CredentialPasskey:
			raw, decErr := base64.RawURLEncoding.DecodeString(id)
			if decErr != nil {
				return notFound
			}
			n, err = q.DeletePasskey(ctx, db.DeletePasskeyParams{ID: raw, PlayerID: p.PlayerID})
		case CredentialIdentity:
			for _, i := range creds.Identities {
				if IdentityID(i) == id {
					n, err = q.DeleteIdentity(ctx, db.DeleteIdentityParams{PlayerID: p.PlayerID, Issuer: i.Issuer, Subject: i.Subject})
					details["provider"], details["display"] = i.Provider, i.Display
				}
			}
		default:
			return notFound
		}
		if err != nil {
			return err
		}
		if n == 0 {
			return notFound
		}
		if err := admin.Audit(ctx, q, p.PlayerID, "account."+kind+".remove", details); err != nil {
			return err
		}
		out, err = players.ListCredentials(ctx, q, p.PlayerID)
		return err
	})
	return out, err
}

// DeleteAccount deletes the player's own account.
func (s *Service) DeleteAccount(ctx context.Context, p Principal) error {
	return s.store.InTx(ctx, func(q *db.Queries) error {
		pl, err := q.GetPlayer(ctx, p.PlayerID)
		if err != nil {
			return err
		}
		if err := admin.DeleteAccount(ctx, q, pl); err != nil {
			return err
		}
		return admin.Audit(ctx, q, p.PlayerID, "account.delete", map[string]any{"player": p.PlayerID, "name": pl.Name})
	})
}

// trimName shortens a passkey name to what the database keeps.
func trimName(name, fallback string) string {
	name = strings.TrimSpace(name)
	if name == "" {
		return fallback
	}
	if r := []rune(name); len(r) > 64 {
		name = string(r[:64])
	}
	return name
}
