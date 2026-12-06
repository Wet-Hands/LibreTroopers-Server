// Package serverkey manages the galaxy's long-lived signing key.
//
// The key is generated on first start into the data folder. It signs
// mission tickets and the published ban list, and its public half is
// part of every login challenge so one galaxy can't replay a signature
// against another. Losing it means every player sees a changed-key
// warning, so GMs must back it up.
//
// Ed25519 is a placeholder until the design's open question on key type
// (what godot-core supports) is settled.
package serverkey

import (
	"crypto/ed25519"
	"crypto/rand"
	"crypto/sha256"
	"crypto/x509"
	"encoding/base64"
	"encoding/pem"
	"errors"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
)

// FileName is the key's file name inside the data folder.
const FileName = "server_key.pem"

// Key is the server's signing key.
type Key struct {
	private ed25519.PrivateKey
}

// LoadOrCreate reads the key from dataDir, generating and saving a new
// one if none exists. created reports whether a new key was made.
func LoadOrCreate(dataDir string) (key Key, created bool, err error) {
	path := filepath.Join(dataDir, FileName)
	key, err = Load(path)
	if err == nil {
		return key, false, nil
	}
	if !errors.Is(err, fs.ErrNotExist) {
		return Key{}, false, err
	}

	_, priv, err := ed25519.GenerateKey(rand.Reader)
	if err != nil {
		return Key{}, false, fmt.Errorf("generate server key: %w", err)
	}
	der, err := x509.MarshalPKCS8PrivateKey(priv)
	if err != nil {
		return Key{}, false, fmt.Errorf("encode server key: %w", err)
	}
	if err := os.MkdirAll(dataDir, 0o700); err != nil {
		return Key{}, false, err
	}
	block := pem.EncodeToMemory(&pem.Block{Type: "PRIVATE KEY", Bytes: der})
	// O_EXCL so two processes starting at once can't overwrite each other's key.
	f, err := os.OpenFile(path, os.O_WRONLY|os.O_CREATE|os.O_EXCL, 0o600)
	if err != nil {
		return Key{}, false, fmt.Errorf("save server key: %w", err)
	}
	if _, err := f.Write(block); err != nil {
		_ = f.Close()
		return Key{}, false, fmt.Errorf("save server key: %w", err)
	}
	if err := f.Close(); err != nil {
		return Key{}, false, fmt.Errorf("save server key: %w", err)
	}
	return Key{private: priv}, true, nil
}

// Load reads an existing key file.
func Load(path string) (Key, error) {
	raw, err := os.ReadFile(path)
	if err != nil {
		return Key{}, err
	}
	block, _ := pem.Decode(raw)
	if block == nil || block.Type != "PRIVATE KEY" {
		return Key{}, fmt.Errorf("%s: not a PEM private key", path)
	}
	parsed, err := x509.ParsePKCS8PrivateKey(block.Bytes)
	if err != nil {
		return Key{}, fmt.Errorf("%s: %w", path, err)
	}
	priv, ok := parsed.(ed25519.PrivateKey)
	if !ok {
		return Key{}, fmt.Errorf("%s: not an Ed25519 key", path)
	}
	return Key{private: priv}, nil
}

// Public returns the public key.
func (k Key) Public() ed25519.PublicKey {
	return k.private.Public().(ed25519.PublicKey)
}

// PublicString is the public key as clients see it in the manifest.
func (k Key) PublicString() string {
	return "ed25519:" + base64.RawURLEncoding.EncodeToString(k.Public())
}

// Fingerprint is a short, stable identifier for the public key.
func (k Key) Fingerprint() string {
	sum := sha256.Sum256(k.Public())
	return base64.RawURLEncoding.EncodeToString(sum[:16])
}

// Sign signs msg with the server key.
func (k Key) Sign(msg []byte) []byte {
	return ed25519.Sign(k.private, msg)
}
