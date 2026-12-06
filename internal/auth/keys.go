package auth

import (
	"crypto"
	"crypto/ed25519"
	"crypto/rsa"
	"crypto/sha256"
	"crypto/x509"
	"encoding/hex"
	"encoding/pem"
	"errors"
	"fmt"
	"strconv"
	"strings"
)

// Key types players can log in with. RSA is what Godot's built-in
// Crypto class can generate and sign with; Ed25519 needs a GDExtension.
// The server accepts both until the design settles on one.
const (
	KeyRSA     = "rsa"
	KeyEd25519 = "ed25519"
)

// RSA key size limits, in bits.
const (
	MinRSABits = 2048
	MaxRSABits = 8192
)

// KeyTypes lists the accepted key types, for the manifest.
var KeyTypes = []string{KeyRSA, KeyEd25519}

// PublicKey is a player's parsed public key.
type PublicKey struct {
	Type string
	// DER is the key's SubjectPublicKeyInfo encoding. It is what the
	// fingerprint hashes and what the database stores.
	DER []byte
	key crypto.PublicKey
}

// ParsePublicKey reads a PEM "PUBLIC KEY" block (SubjectPublicKeyInfo),
// which is what Godot's CryptoKey.save_to_string(true) produces.
func ParsePublicKey(pemText string) (PublicKey, error) {
	block, rest := pem.Decode([]byte(strings.TrimSpace(pemText)))
	if block == nil {
		return PublicKey{}, errors.New("not a PEM block")
	}
	if block.Type != "PUBLIC KEY" {
		return PublicKey{}, fmt.Errorf("PEM block is %q, want \"PUBLIC KEY\"", block.Type)
	}
	if len(strings.TrimSpace(string(rest))) > 0 {
		return PublicKey{}, errors.New("unexpected data after the PEM block")
	}
	return ParsePublicKeyDER(block.Bytes)
}

// ParsePublicKeyDER reads a SubjectPublicKeyInfo DER encoding.
func ParsePublicKeyDER(der []byte) (PublicKey, error) {
	parsed, err := x509.ParsePKIXPublicKey(der)
	if err != nil {
		return PublicKey{}, fmt.Errorf("parse public key: %w", err)
	}
	switch k := parsed.(type) {
	case *rsa.PublicKey:
		if bits := k.N.BitLen(); bits < MinRSABits || bits > MaxRSABits {
			return PublicKey{}, fmt.Errorf("RSA key is %d bits; want %d to %d", bits, MinRSABits, MaxRSABits)
		}
		return PublicKey{Type: KeyRSA, DER: der, key: k}, nil
	case ed25519.PublicKey:
		return PublicKey{Type: KeyEd25519, DER: der, key: k}, nil
	default:
		return PublicKey{}, fmt.Errorf("unsupported key type %T; use RSA or Ed25519", parsed)
	}
}

// Fingerprint is the player's ID on every server: the lowercase hex
// SHA-256 of the key's DER encoding.
func (k PublicKey) Fingerprint() string {
	sum := sha256.Sum256(k.DER)
	return hex.EncodeToString(sum[:])
}

// Verify checks sig over msg. RSA signatures are PKCS #1 v1.5 over the
// SHA-256 of msg (Godot's Crypto.sign with HASH_SHA256); Ed25519
// signatures are over msg itself.
func (k PublicKey) Verify(msg, sig []byte) bool {
	switch key := k.key.(type) {
	case *rsa.PublicKey:
		digest := sha256.Sum256(msg)
		return rsa.VerifyPKCS1v15(key, crypto.SHA256, digest[:], sig) == nil
	case ed25519.PublicKey:
		return ed25519.Verify(key, msg, sig)
	default:
		return false
	}
}

// LoginMessageHeader is the first line of every signed login message.
const LoginMessageHeader = "LibreTroopers login v1"

// LoginMessage is the exact text a player signs to log in. It names the
// galaxy's server key, so a signature made for one galaxy can't be
// replayed against another. Lines are joined with "\n", with no trailing
// newline, and encoded as UTF-8.
func LoginMessage(serverKey, nonce string, timestamp int64) string {
	return strings.Join([]string{
		LoginMessageHeader,
		"server_key: " + serverKey,
		"nonce: " + nonce,
		"timestamp: " + strconv.FormatInt(timestamp, 10),
	}, "\n")
}
