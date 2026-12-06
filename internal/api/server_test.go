package api

import (
	"context"
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"path/filepath"
	"testing"

	"github.com/wet-hands/libretroopers-server/internal/config"
	"github.com/wet-hands/libretroopers-server/internal/serverkey"
	"github.com/wet-hands/libretroopers-server/internal/store"
)

func newTestServer(t *testing.T) (*httptest.Server, serverkey.Key) {
	t.Helper()
	dir := t.TempDir()
	cfg := config.Default()
	cfg.Galaxy.Name = "Test Galaxy"

	key, _, err := serverkey.LoadOrCreate(dir)
	if err != nil {
		t.Fatal(err)
	}
	st, err := store.Open(context.Background(), config.Database{Driver: config.DriverSQLite, DSN: filepath.Join(dir, "galaxy.db")})
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = st.Close() })

	web := http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		_, _ = io.WriteString(w, "web")
	})
	srv := httptest.NewServer(NewHandler(Deps{Config: cfg, Key: key, Store: st, Version: "test", Web: web}))
	t.Cleanup(srv.Close)
	return srv, key
}

func TestManifest(t *testing.T) {
	srv, key := newTestServer(t)

	resp, err := http.Get(srv.URL + "/.well-known/libretroopers.json")
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = resp.Body.Close() }()
	if resp.StatusCode != http.StatusOK {
		t.Fatalf("status %d", resp.StatusCode)
	}
	var m Manifest
	if err := json.NewDecoder(resp.Body).Decode(&m); err != nil {
		t.Fatal(err)
	}
	if m.Name != "Test Galaxy" || m.ServerKey != key.PublicString() || !m.Registration.Valid() {
		t.Errorf("manifest = %+v", m)
	}
}

func TestHealthzAndWebFallback(t *testing.T) {
	srv, _ := newTestServer(t)

	for path, want := range map[string]string{
		"/healthz":    "ok\n",
		"/":           "web",
		"/admin/wars": "web",
	} {
		resp, err := http.Get(srv.URL + path)
		if err != nil {
			t.Fatal(err)
		}
		body, _ := io.ReadAll(resp.Body)
		_ = resp.Body.Close()
		if resp.StatusCode != http.StatusOK || string(body) != want {
			t.Errorf("%s: %d %q, want %q", path, resp.StatusCode, body, want)
		}
	}
}
