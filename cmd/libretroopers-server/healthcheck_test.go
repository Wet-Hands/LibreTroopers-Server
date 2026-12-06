package main

import (
	"net/http"
	"net/http/httptest"
	"testing"
)

func TestHealthURL(t *testing.T) {
	for listen, want := range map[string]string{
		":8080":          "http://127.0.0.1:8080/healthz",
		"0.0.0.0:9000":   "http://127.0.0.1:9000/healthz",
		"[::]:8080":      "http://[::1]:8080/healthz",
		"10.0.0.5:8080":  "http://10.0.0.5:8080/healthz",
		"localhost:8080": "http://localhost:8080/healthz",
	} {
		got, err := healthURL(listen)
		if err != nil || got != want {
			t.Errorf("healthURL(%q) = %q, %v; want %q", listen, got, err, want)
		}
	}
	if _, err := healthURL("8080"); err == nil {
		t.Error("want error for a listen address without a port")
	}
}

func TestHealthcheck(t *testing.T) {
	healthy := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {}))
	defer healthy.Close()
	sick := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(http.StatusServiceUnavailable)
	}))
	defer sick.Close()
	t.Setenv("LIBRETROOPERS_RULESET_PATH", "unused")

	if err := cmdHealthcheck([]string{"-config", "/dev/null", "-url", healthy.URL}); err != nil {
		t.Errorf("healthy server: %v", err)
	}
	if err := cmdHealthcheck([]string{"-config", "/dev/null", "-url", sick.URL}); err == nil {
		t.Error("503 should fail")
	}
	closed := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {}))
	closed.Close()
	if err := cmdHealthcheck([]string{"-config", "/dev/null", "-url", closed.URL}); err == nil {
		t.Error("unreachable server should fail")
	}
}
