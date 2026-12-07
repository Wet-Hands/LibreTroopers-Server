// Package siteassets keeps the images and fonts GMs upload for the
// website (logo, tab icon, link preview image, fonts) in the data
// folder. Each file is named after its contents' SHA-256, so a name
// always means the same bytes and browsers can cache files for good.
package siteassets

import (
	"bytes"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"regexp"
)

// DirName is the folder inside the data folder.
const DirName = "site-assets"

// MaxBytes caps one file.
const MaxBytes = 4 << 20

// Kinds of file.
const (
	Image = "image"
	Font  = "font"
)

// Types maps each file extension to its media type.
var Types = map[string]string{
	"png":   "image/png",
	"jpg":   "image/jpeg",
	"webp":  "image/webp",
	"woff2": "font/woff2",
}

var nameRE = regexp.MustCompile(`^[0-9a-f]{16}\.(png|jpg|webp|woff2)$`)

// ErrWrongType means the file isn't of a type the setting takes.
var ErrWrongType = errors.New("wrong file type")

// Store is the folder of uploaded files.
type Store struct {
	dir string
}

// Open makes sure the folder exists.
func Open(dataDir string) (*Store, error) {
	dir := filepath.Join(dataDir, DirName)
	if err := os.MkdirAll(dir, 0o700); err != nil {
		return nil, fmt.Errorf("site assets: %w", err)
	}
	return &Store{dir: dir}, nil
}

// Detect returns the extension for data if it is a file of kind: a PNG,
// JPEG or WebP image, or a WOFF2 font. It goes by the contents, not by
// what the uploader claims.
func Detect(kind string, data []byte) (string, error) {
	var ext string
	switch {
	case bytes.HasPrefix(data, []byte("\x89PNG\r\n\x1a\n")):
		ext = "png"
	case bytes.HasPrefix(data, []byte{0xff, 0xd8, 0xff}):
		ext = "jpg"
	case len(data) >= 12 && string(data[:4]) == "RIFF" && string(data[8:12]) == "WEBP":
		ext = "webp"
	case bytes.HasPrefix(data, []byte("wOF2")):
		ext = "woff2"
	}
	if ext == "" || (kind == Font) != (ext == "woff2") {
		return "", ErrWrongType
	}
	return ext, nil
}

// Put saves data and returns its name.
func (s *Store) Put(data []byte, ext string) (string, error) {
	sum := sha256.Sum256(data)
	name := hex.EncodeToString(sum[:8]) + "." + ext
	p := filepath.Join(s.dir, name)
	if _, err := os.Stat(p); err == nil {
		return name, nil
	}
	tmp, err := os.CreateTemp(s.dir, ".upload-*")
	if err != nil {
		return "", err
	}
	defer func() { _ = os.Remove(tmp.Name()) }()
	if _, err := tmp.Write(data); err != nil {
		_ = tmp.Close()
		return "", err
	}
	if err := tmp.Close(); err != nil {
		return "", err
	}
	return name, os.Rename(tmp.Name(), p)
}

// Path returns where name is on disk, if it is a valid name of a file
// that exists.
func (s *Store) Path(name string) (string, bool) {
	if !nameRE.MatchString(name) {
		return "", false
	}
	p := filepath.Join(s.dir, name)
	if _, err := os.Stat(p); err != nil {
		return "", false
	}
	return p, true
}

// Prune deletes the files not in keep.
func (s *Store) Prune(keep map[string]bool) error {
	entries, err := os.ReadDir(s.dir)
	if err != nil {
		return err
	}
	var errs []error
	for _, e := range entries {
		if nameRE.MatchString(e.Name()) && !keep[e.Name()] {
			errs = append(errs, os.Remove(filepath.Join(s.dir, e.Name())))
		}
	}
	return errors.Join(errs...)
}
